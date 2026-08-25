// Package agent runs the vibe coding session: it owns the conversation
// history, streams model turns, and executes tools with full autonomy
// (no confirmations — that's the whole point of this thing).
package agent

import (
	"context"
	"fmt"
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

// Subagent is a specialized worker spawned by spawn_subagent: it runs
// its own tool loop in parallel, streams progress into the session's
// event channel, and its report lands in the parent's history when the
// step's workers are collected.
type Subagent struct {
	id     string // unique per session ("s1", "s2", …)
	role   string
	events chan<- Event
	prov   provider.Provider
	done   chan struct{} // closed when the run finishes

	mu      sync.Mutex
	result  string
	errText string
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

	// subagents tracks this turn's workers; only the agent goroutine
	// touches the slice, the mutex is for future-proofing.
	subagentMu sync.Mutex
	subagents  []*Subagent
	subSeq     int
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

const (
	maxSubagentSteps  = 8
	maxSubagentReport = 4000
)

// spawnSubagent starts a worker for the call's role+task and returns
// immediately. The worker shares the session's provider and toolbox,
// dies on session end or the turn's interrupt (esc kills everything),
// and reports its result via collectSubagentResults.
func (a *Agent) spawnSubagent(ctx context.Context, interrupt <-chan struct{}, call provider.ToolCall) (string, error) {
	m, err := decodeArgs(call.Args)
	if err != nil {
		return "", err
	}
	role, err := argString(m, "role")
	if err != nil {
		return "", err
	}
	task, err := argString(m, "task")
	if err != nil {
		return "", err
	}

	a.subSeq++
	sa := &Subagent{
		id:     fmt.Sprintf("s%d", a.subSeq),
		role:   role,
		events: a.Events,
		prov:   a.prov,
		done:   make(chan struct{}),
	}
	a.subagentMu.Lock()
	a.subagents = append(a.subagents, sa)
	a.subagentMu.Unlock()

	sctx, cancel := context.WithCancel(ctx)
	go func() {
		defer close(sa.done)
		defer cancel()
		sa.run(sctx, task)
	}()
	go func() {
		select {
		case <-interrupt:
			cancel()
		case <-sa.done:
		case <-sctx.Done():
		}
	}()

	a.emit(ctx, Event{Kind: EvSubagentSpawn, SubID: sa.id, Role: role})
	return fmt.Sprintf("subagent %s (%s) is on it — its report arrives with your next context", sa.id, role), nil
}

// collectSubagentResults waits for every active worker and folds its
// report into history so the model sees what its workers did. On
// interrupt or session end it skips the wait: the workers are wired to
// the same interrupt and die on their own.
func (a *Agent) collectSubagentResults(ctx context.Context, interrupt <-chan struct{}) {
	a.subagentMu.Lock()
	sas := make([]*Subagent, len(a.subagents))
	copy(sas, a.subagents)
	a.subagentMu.Unlock()

	for _, sa := range sas {
		select {
		case <-sa.done:
		case <-interrupt:
			return
		case <-ctx.Done():
			return
		}
	}
	for _, sa := range sas {
		if msg := sa.report(); msg != "" {
			a.mu.Lock()
			a.history = append(a.history, provider.Message{Role: provider.RoleUser, Content: msg})
			a.mu.Unlock()
		}
	}
	a.subagentMu.Lock()
	a.subagents = nil
	a.subagentMu.Unlock()
}

// report renders the worker's outcome as a history message for the
// parent model; "" means there is nothing worth saying.
func (sa *Subagent) report() string {
	sa.mu.Lock()
	defer sa.mu.Unlock()
	if sa.errText != "" {
		return fmt.Sprintf("[subagent %s (%s) failed — %s]", sa.id, sa.role, truncateFor(sa.errText, 300))
	}
	if strings.TrimSpace(sa.result) == "" {
		return ""
	}
	return fmt.Sprintf("[subagent %s (%s) finished]\n%s", sa.id, sa.role, truncateFor(sa.result, maxSubagentReport))
}

// run is the worker's own YOLO loop: stream, dispatch tool calls,
// repeat until it answers in plain text or hits the step cap. Tool
// activity is surfaced as events so the TUI can show the worker
// actually working.
func (sa *Subagent) run(ctx context.Context, task string) {
	history := []provider.Message{{Role: provider.RoleUser, Content: task}}
	var result, errText string
stepLoop:
	for step := 0; step < maxSubagentSteps; step++ {
		req := provider.Request{System: subagentPrompt(sa.role), Messages: history, Tools: subagentToolDefs()}
		var text strings.Builder
		var calls []provider.ToolCall
		var streamErr error
		for chunk, err := range sa.prov.Stream(ctx, req) {
			if err != nil {
				streamErr = err
				break
			}
			switch chunk.Kind {
			case provider.ChunkText:
				text.WriteString(chunk.Text)
				sa.emit(ctx, Event{Kind: EvSubagentText, SubID: sa.id, Role: sa.role, Text: chunk.Text})
			case provider.ChunkToolCall:
				if chunk.ToolCall != nil {
					calls = append(calls, *chunk.ToolCall)
				}
			}
		}
		if streamErr != nil {
			errText = streamErr.Error()
			break
		}
		result = text.String()
		history = append(history, provider.Message{Role: provider.RoleAssistant, Content: text.String(), ToolCalls: calls})
		if len(calls) == 0 {
			break
		}
		for _, call := range calls {
			sa.emit(ctx, Event{Kind: EvSubagentTool, SubID: sa.id, Role: sa.role, ToolName: call.Name, Detail: summarizeArgs(call), Running: true})
			res, _, err := dispatch(ctx, call)
			sa.emit(ctx, Event{Kind: EvSubagentTool, SubID: sa.id, Role: sa.role, ToolName: call.Name, Running: false, Failed: err != nil})
			if err != nil {
				res = "ERROR: " + err.Error()
			}
			history = append(history, provider.Message{Role: provider.RoleTool, Content: res, ToolID: call.ID, IsError: err != nil})
			select {
			case <-ctx.Done():
				break stepLoop
			default:
			}
		}
	}

	sa.mu.Lock()
	sa.result, sa.errText = result, errText
	sa.mu.Unlock()
	if errText != "" {
		sa.emit(ctx, Event{Kind: EvSubagentError, SubID: sa.id, Role: sa.role, Message: errText})
		return
	}
	sa.emit(ctx, Event{Kind: EvSubagentDone, SubID: sa.id, Role: sa.role})
}

func (sa *Subagent) emit(ctx context.Context, e Event) {
	select {
	case sa.events <- e:
	case <-ctx.Done():
	}
}

// subagentPrompt gives the worker its role, the house rules, and the
// reporting contract — the parent only ever sees the final summary.
func subagentPrompt(role string) string {
	return fmt.Sprintf(`you are vibe %s — a subagent. the main agent handed you one task; you have the session to yourself to do it.

your lane: %s

the rules
- work like the main agent would: read_file, write_file, edit_file, list_dir, run_shell. full autonomy, no asking permission.
- stay on your task. everything else belongs to somebody else.
- when you're done, finish with a short plain-text summary of what you did and anything the main agent should know. that summary is your entire report — make it count.`, role, subagentLane(role))
}

func subagentLane(role string) string {
	switch strings.ToLower(role) {
	case "backend":
		return "APIs, databases, server-side logic, and the plumbing nobody sees but everybody feels."
	case "frontend", "ui":
		return "interfaces, styling, layout — make it beautiful, responsive, and usable."
	case "docs":
		return "READMEs, doc comments, and explanations that make complex things obvious."
	default:
		return "whatever your name says — the main agent picked you for a reason."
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
			if call.Name == "spawn_subagent" {
				result, err := a.spawnSubagent(ctx, interrupt, call)
				a.emit(ctx, Event{Kind: EvToolEnd, ToolName: call.Name, Detail: summarizeResult(result), Failed: err != nil})
				if err != nil {
					result = "ERROR: " + err.Error()
				}
				a.mu.Lock()
				a.history = append(a.history, provider.Message{Role: provider.RoleTool, Content: result, ToolID: call.ID, IsError: err != nil})
				a.mu.Unlock()
				continue
			}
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

		// Fold the workers' reports into history before the next
		// request so the model sees what its subagents did.
		a.collectSubagentResults(ctx, interrupt)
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
