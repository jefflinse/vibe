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
	EvTodos
	// Subagent lifecycle: Spawn creates the block, Text streams into
	// it, Tool reports worker tool activity, Done/Error finish it.
	EvSubagentSpawn
	EvSubagentText
	EvSubagentTool
	EvSubagentDone
	EvSubagentError
)

// TodoStatus values for TodoItem.
const (
	TodoPending = "pending"
	TodoActive  = "active"
	TodoDone    = "done"
	TodoBlocked = "blocked"
)

// TodoItem is one entry of the session's plan.
type TodoItem struct {
	Content string
	Status  string
}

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
	Todos    []TodoItem
	SubID    string // subagent events: which worker ("s1", "s2", …)
	Role     string // subagent events: display role
	Running  bool   // EvSubagentTool: started (true) or finished (false)
}
