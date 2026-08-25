package agent

// EventKind discriminates agent events.
type EventKind int

const (
	EvBusy EventKind = iota + 1
	EvAgentText
	EvToolStart
	EvToolEnd
	EvIdle
	EvInterrupted
	EvError
	EvUsage
)

// Event is one agent lifecycle event, projected to the TUI over a
// buffered channel that is never closed; context cancellation is the
// sole shutdown signal.
type Event struct {
	Kind     EventKind
	Text     string // EvAgentText: delta
	ToolName string
	Detail   string // EvToolStart: args summary; EvToolEnd: result summary
	Diff     []string
	Failed   bool // EvToolEnd
	Message  string
	In       int // EvUsage: prompt tokens of the last request (≈ context consumed)
	Out      int // EvUsage: completion tokens
}
