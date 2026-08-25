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

	// interruptCh is closed to request an interrupt (close broadcasts
	// to every watcher); each turn arms a fresh channel so a stray
	// request from an idle moment can never kill the next turn.
	interruptMu sync.Mutex
	interruptCh chan struct{}
}

func New(p provider.Provider) *Agent {
	return &Agent{
		prov:        p,
		Events:      make(chan Event, 256),
		Prompts:     make(chan string, 64),
		Controls:    make(chan Control, 8),
		interruptCh: make(chan struct{}),
	}
}

// RequestInterrupt asks the running turn to stop at the earliest safe
// point: the in-flight model stream is cancelled, queued tool calls get
// synthetic results, and partial text is kept. Safe from any
// goroutine; never blocks.
func (a *Agent) RequestInterrupt() {
	a.interruptMu.Lock()
	defer a.interruptMu.Unlock()
	select {
	case <-a.interruptCh:
	default:
		close(a.interruptCh)
	}
}

func (a *Agent) armInterrupt() chan struct{} {
	a.interruptMu.Lock()
	defer a.interruptMu.Unlock()
	a.interruptCh = make(chan struct{})
	return a.interruptCh
}

// InterruptedForTest reports whether an interrupt has been requested on
// the current interrupt channel.
func (a *Agent) InterruptedForTest() bool {
	a.interruptMu.Lock()
	defer a.interruptMu.Unlock()
	select {
	case <-a.interruptCh:
		return true
	default:
		return false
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
	// Nothing vibe spawns outlives the session — every run_shell process
	// group gets reaped on the way out, `npm start &` included.
	defer KillSpawnedGroups()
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
			if a.turn(ctx) {
				a.emit(ctx, Event{Kind: EvInterrupted})
			} else {
				a.emit(ctx, Event{Kind: EvIdle})
			}
		}
	}
}

func (a *Agent) emit(ctx context.Context, e Event) {
	select {
	case a.Events <- e:
	case <-ctx.Done():
	}
}

// turn runs one prompt to completion. It returns true if the user
// interrupted: partial assistant text is kept, unanswered tool calls
// get synthetic results (a dangling tool_call without a result is a
// protocol violation on the next request), and no error is reported.
func (a *Agent) turn(ctx context.Context) bool {
	interrupt := a.armInterrupt()
	for step := 0; step < maxSteps; step++ {
		select {
		case <-interrupt:
			return true
		default:
		}

		a.mu.Lock()
		msgs := make([]provider.Message, len(a.history))
		copy(msgs, a.history)
		vibe := a.vibe
		a.mu.Unlock()

		// tctx makes the whole step (stream + tool dispatch) cancellable;
		// the watcher fires on interrupt no matter where the step is.
		tctx, cancel := context.WithCancel(ctx)
		watchDone := make(chan struct{})
		go func() {
			select {
			case <-interrupt:
				cancel()
			case <-watchDone:
			case <-tctx.Done():
			}
		}()
		finishStep := func() { close(watchDone); cancel() }

		req := provider.Request{System: systemPrompt(vibe), Messages: msgs, Tools: toolDefs()}
		var text strings.Builder
		var calls []provider.ToolCall
		var streamErr error
		var usage *provider.Usage
		for chunk, err := range a.prov.Stream(tctx, req) {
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
			// A cancelled step reads as a stream error — distinguish the
			// interrupt (tctx died while the session lives) from a real one.
			interrupted := false
			select {
			case <-interrupt:
				interrupted = tctx.Err() != nil && ctx.Err() == nil
			default:
			}
			if text.Len() > 0 {
				a.mu.Lock()
				a.history = append(a.history, provider.Message{Role: provider.RoleAssistant, Content: text.String(), ToolCalls: calls})
				a.mu.Unlock()
			}
			finishStep()
			if interrupted {
				a.appendSyntheticResults(calls)
				return true
			}
			a.emit(ctx, Event{Kind: EvError, Message: streamErr.Error()})
			return false
		}

		a.mu.Lock()
		a.history = append(a.history, provider.Message{Role: provider.RoleAssistant, Content: text.String(), ToolCalls: calls})
		a.mu.Unlock()
		if len(calls) == 0 {
			finishStep()
			return false
		}
		stopped := false
		for i, call := range calls {
			select {
			case <-interrupt:
				a.appendSyntheticResults(calls[i:])
				stopped = true
			default:
			}
			if stopped {
				break
			}
			a.emit(ctx, Event{Kind: EvToolStart, ToolName: call.Name, Detail: summarizeArgs(call)})
			if call.Name == "update_todos" {
				if items, err := parseTodos(call.Args); err == nil {
					a.emit(ctx, Event{Kind: EvTodos, Todos: items})
				}
			}
			result, diff, err := dispatch(tctx, call)
			a.emit(ctx, Event{Kind: EvToolEnd, ToolName: call.Name, Detail: summarizeResult(result), Diff: diff, Failed: err != nil})
			if err != nil {
				result = "ERROR: " + err.Error()
			}
			a.mu.Lock()
			a.history = append(a.history, provider.Message{Role: provider.RoleTool, Content: result, ToolID: call.ID, IsError: err != nil})
			a.mu.Unlock()
		}
		finishStep()
		if stopped {
			return true
		}
	}
	a.emit(ctx, Event{Kind: EvError, Message: "hit the step limit — caught a loop, let's chill"})
	return false
}

// appendSyntheticResults records "never ran" tool answers so an
// interrupted turn leaves no dangling tool_calls in the history.
func (a *Agent) appendSyntheticResults(calls []provider.ToolCall) {
	for _, call := range calls {
		a.mu.Lock()
		a.history = append(a.history, provider.Message{
			Role:    provider.RoleTool,
			Content: "interrupted by the user — this call never ran",
			ToolID:  call.ID,
		})
		a.mu.Unlock()
	}
}
