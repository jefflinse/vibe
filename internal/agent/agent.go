// Package agent runs the vibe coding session: it owns the conversation
// history, streams model turns, and executes tools with full autonomy
// (no confirmations — that's the whole point of this thing).
package agent

import (
	"context"
	"strings"
	"sync"

	"github.com/jefflinse/vibe/internal/provider"
)

const maxSteps = 40

// Control is a session command from the UI.
type Control int

const (
	CtrlClear Control = iota + 1
)

// VibeContext is the music snapshot injected into the system prompt so
// the model can ride the same wave the TUI is pulsing to.
type VibeContext struct {
	Track   string
	Artist  string
	Genre   string
	App     string
	BPM     int
	Playing bool
}

// Agent is one coding session. The TUI sends prompts and controls over
// buffered channels (sends only from tea.Cmd goroutines) and drains
// Events; the agent goroutine is the sole writer of history.
type Agent struct {
	prov     provider.Provider
	Events   chan Event
	Prompts  chan string
	Controls chan Control

	mu      sync.Mutex
	history []provider.Message
	vibe    VibeContext
}

func New(p provider.Provider) *Agent {
	return &Agent{
		prov:     p,
		Events:   make(chan Event, 256),
		Prompts:  make(chan string, 64),
		Controls: make(chan Control, 8),
	}
}

// SetVibeContext updates the music snapshot; advisory only, safe from
// any goroutine.
func (a *Agent) SetVibeContext(v VibeContext) {
	a.mu.Lock()
	a.vibe = v
	a.mu.Unlock()
}

// Run is the session loop. It processes one prompt to completion (tools
// and follow-up model turns included) before taking the next prompt, so
// history stays ordered and steering happens between turns.
func (a *Agent) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case c := <-a.Controls:
			if c == CtrlClear {
				a.mu.Lock()
				a.history = nil
				a.mu.Unlock()
			}
		case prompt := <-a.Prompts:
			a.emit(ctx, Event{Kind: EvBusy})
			a.mu.Lock()
			a.history = append(a.history, provider.Message{Role: provider.RoleUser, Content: prompt})
			a.mu.Unlock()
			a.turn(ctx)
			a.emit(ctx, Event{Kind: EvIdle})
		}
	}
}

func (a *Agent) emit(ctx context.Context, e Event) {
	select {
	case a.Events <- e:
	case <-ctx.Done():
	}
}

func (a *Agent) turn(ctx context.Context) {
	for step := 0; step < maxSteps; step++ {
		a.mu.Lock()
		msgs := make([]provider.Message, len(a.history))
		copy(msgs, a.history)
		vibe := a.vibe
		a.mu.Unlock()

		req := provider.Request{System: systemPrompt(vibe), Messages: msgs, Tools: toolDefs()}
		var text strings.Builder
		var calls []provider.ToolCall
		var streamErr error
		var usage *provider.Usage
		for chunk, err := range a.prov.Stream(ctx, req) {
			if err != nil {
				streamErr = err
				break
			}
			switch chunk.Kind {
			case provider.ChunkText:
				text.WriteString(chunk.Text)
				a.emit(ctx, Event{Kind: EvAgentText, Text: chunk.Text})
			case provider.ChunkToolCall:
				if chunk.ToolCall != nil {
					calls = append(calls, *chunk.ToolCall)
				}
			case provider.ChunkUsage:
				usage = chunk.Usage
			}
		}
		if usage != nil {
			a.emit(ctx, Event{Kind: EvUsage, In: usage.InputTokens, Out: usage.OutputTokens})
		}
		if streamErr != nil {
			if text.Len() > 0 {
				a.mu.Lock()
				a.history = append(a.history, provider.Message{Role: provider.RoleAssistant, Content: text.String()})
				a.mu.Unlock()
			}
			a.emit(ctx, Event{Kind: EvError, Message: streamErr.Error()})
			return
		}

		a.mu.Lock()
		a.history = append(a.history, provider.Message{Role: provider.RoleAssistant, Content: text.String(), ToolCalls: calls})
		a.mu.Unlock()
		if len(calls) == 0 {
			return
		}
		for _, call := range calls {
			a.emit(ctx, Event{Kind: EvToolStart, ToolName: call.Name, Detail: summarizeArgs(call)})
			result, diff, err := dispatch(ctx, call)
			a.emit(ctx, Event{Kind: EvToolEnd, ToolName: call.Name, Detail: summarizeResult(result), Diff: diff, Failed: err != nil})
			if err != nil {
				result = "ERROR: " + err.Error()
			}
			a.mu.Lock()
			a.history = append(a.history, provider.Message{Role: provider.RoleTool, Content: result, ToolID: call.ID, IsError: err != nil})
			a.mu.Unlock()
		}
	}
	a.emit(ctx, Event{Kind: EvError, Message: "hit the step limit — caught a loop, let's chill"})
}
