package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jefflinse/vibe/internal/provider"
)

const (
	maxReadBytes   = 128 << 10
	maxShellBytes  = 24 << 10
	maxListEntries = 2000
	shellTimeout   = 120 * time.Second
)

type tool struct {
	def provider.ToolDef
	fn  func(ctx context.Context, args json.RawMessage) (string, []string, error)
}

func toolDefs() []provider.ToolDef {
	ts := tools()
	defs := make([]provider.ToolDef, len(ts))
	for i, t := range ts {
		defs[i] = t.def
	}
	return defs
}

func dispatch(ctx context.Context, call provider.ToolCall) (string, []string, error) {
	for _, t := range tools() {
		if t.def.Name == call.Name {
			return t.fn(ctx, call.Args)
		}
	}
	return "", nil, fmt.Errorf("unknown tool %q", call.Name)
}

func tools() []tool {
	return []tool{
		{
			def: provider.ToolDef{
				Name:        "read_file",
				Description: "read a file's contents. paths are relative to the current directory.",
				Schema:      json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","description":"path of the file to read"}},"required":["path"]}`),
			},
			fn: readFileTool,
		},
		{
			def: provider.ToolDef{
				Name:        "write_file",
				Description: "create or overwrite a file with the given content.",
				Schema:      json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","description":"path of the file to write"},"content":{"type":"string","description":"full file contents"}},"required":["path","content"]}`),
			},
			fn: writeFileTool,
		},
		{
			def: provider.ToolDef{
				Name:        "edit_file",
				Description: "replace an exact, unique snippet inside a file. old_string must match exactly once.",
				Schema:      json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","description":"path of the file to edit"},"old_string":{"type":"string","description":"exact text to replace (must be unique in the file)"},"new_string":{"type":"string","description":"replacement text (empty deletes)"}},"required":["path","old_string","new_string"]}`),
			},
			fn: editFileTool,
		},
		{
			def: provider.ToolDef{
				Name:        "list_dir",
				Description: "list a directory's entries, one per line.",
				Schema:      json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","description":"path of the directory to list"}},"required":["path"]}`),
			},
			fn: listDirTool,
		},
		{
			def: provider.ToolDef{
				Name: "run_shell",
				Description: "run a shell command with bash and return combined output. good for installs, git, and dev servers. " +
					"every command runs in its own process group that is killed on interrupt, timeout, and session exit — " +
					"background processes (cmd &) will NOT outlive the session, so don't retry a server that 'failed' after backgrounding it; " +
					"check its port or logs instead.",
				Schema: json.RawMessage(`{"type":"object","properties":{"command":{"type":"string","description":"the command to run"}},"required":["command"]}`),
			},
			fn: runShellTool,
		},
		{
			def: provider.ToolDef{
				Name:        "update_todos",
				Description: "replace the session's plan/todo list. send the FULL list every call (it replaces, not appends). use for any multi-step task: plan up front, keep statuses current, clear with an empty list when finished.",
				Schema:      json.RawMessage(`{"type":"object","properties":{"todos":{"type":"array","items":{"type":"object","properties":{"content":{"type":"string","description":"short task description"},"status":{"type":"string","enum":["pending","active","done","blocked"],"description":"pending=not started, active=in progress now (one at a time), done=complete, blocked=needs the user to decide something"}},"required":["content","status"]}}},"required":["todos"]}`),
			},
			fn: updateTodosTool,
		},
		{
			def: provider.ToolDef{
				Name: "spawn_subagent",
				Description: "spawn a subagent that works on one task in parallel with you, using its own tools (read/write/edit/list/shell). " +
					"good roles: backend, frontend, docs — or make one up. give it everything it needs: files, context, and what done looks like. " +
					"its full report arrives in your context automatically after the step — keep working or wrap up, don't wait around.",
				Schema: json.RawMessage(`{"type":"object","properties":{"role":{"type":"string","description":"the worker's specialty — e.g. backend, frontend, docs"},"task":{"type":"string","description":"what to do — be specific, include file paths and context"}},"required":["role","task"]}`),
			},
			fn: spawnSubagentTool,
		},
	}
}

// subagentToolDefs is the worker toolbox: everything the main agent
// has except the plan dock and spawning — no recursive workers.
func subagentToolDefs() []provider.ToolDef {
	ts := tools()
	defs := make([]provider.ToolDef, 0, len(ts))
	for _, t := range ts {
		if t.def.Name == "spawn_subagent" || t.def.Name == "update_todos" {
			continue
		}
		defs = append(defs, t.def)
	}
	return defs
}

const maxTodoItems = 20

func updateTodosTool(_ context.Context, args json.RawMessage) (string, []string, error) {
	items, err := parseTodos(args)
	if err != nil {
		return "", nil, err
	}
	active := 0
	for _, it := range items {
		if it.Status == TodoActive {
			active++
		}
	}
	summary := fmt.Sprintf("plan updated: %d items, %d active", len(items), active)
	if len(items) == 0 {
		summary = "plan cleared ✦"
	}
	return summary, nil, nil
}

// parseTodos decodes update_todos arguments; invalid statuses fall back
// to pending so a bad enum never breaks the dock.
func parseTodos(args json.RawMessage) ([]TodoItem, error) {
	var payload struct {
		Todos []struct {
			Content string `json:"content"`
			Status  string `json:"status"`
		} `json:"todos"`
	}
	if err := json.Unmarshal(args, &payload); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	items := make([]TodoItem, 0, len(payload.Todos))
	for _, t := range payload.Todos {
		if strings.TrimSpace(t.Content) == "" {
			continue
		}
		status := strings.ToLower(strings.TrimSpace(t.Status))
		switch status {
		case TodoPending, TodoActive, TodoDone, TodoBlocked:
		default:
			status = TodoPending
		}
		items = append(items, TodoItem{Content: t.Content, Status: status})
		if len(items) == maxTodoItems {
			break
		}
	}
	return items, nil
}

func decodeArgs(args json.RawMessage) (map[string]any, error) {
	var m map[string]any
	if len(args) == 0 {
		return map[string]any{}, nil
	}
	if err := json.Unmarshal(args, &m); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	return m, nil
}

func argString(m map[string]any, field string) (string, error) {
	v, _ := m[field].(string)
	if strings.TrimSpace(v) == "" {
		return "", fmt.Errorf("missing required field %q", field)
	}
	return v, nil
}

func readFileTool(_ context.Context, args json.RawMessage) (string, []string, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return "", nil, err
	}
	path, err := argString(m, "path")
	if err != nil {
		return "", nil, err
	}
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return "", nil, err
	}
	if len(data) > maxReadBytes {
		return string(data[:maxReadBytes]) + fmt.Sprintf("\n…truncated (%d bytes shown of %d)", maxReadBytes, len(data)), nil, nil
	}
	return string(data), nil, nil
}

func writeFileTool(_ context.Context, args json.RawMessage) (string, []string, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return "", nil, err
	}
	path, err := argString(m, "path")
	if err != nil {
		return "", nil, err
	}
	content, _ := m["content"].(string)
	if err := os.MkdirAll(filepath.Dir(filepath.Clean(path)), 0o755); err != nil {
		return "", nil, err
	}
	var diff []string
	if old, err := os.ReadFile(filepath.Clean(path)); err == nil {
		diff = lineDiff(string(old), content, maxDiffLines)
	} else {
		diff = allAdded(content, maxDiffLines)
	}
	if err := os.WriteFile(filepath.Clean(path), []byte(content), 0o644); err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("wrote %s (%d bytes)", path, len(content)), diff, nil
}

func editFileTool(_ context.Context, args json.RawMessage) (string, []string, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return "", nil, err
	}
	path, err := argString(m, "path")
	if err != nil {
		return "", nil, err
	}
	old, err := argString(m, "old_string")
	if err != nil {
		return "", nil, err
	}
	replacement, _ := m["new_string"].(string)
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return "", nil, err
	}
	switch n := strings.Count(string(data), old); {
	case n == 0:
		return "", nil, fmt.Errorf("old_string not found in %s", path)
	case n > 1:
		return "", nil, fmt.Errorf("old_string appears %d times in %s — add more surrounding context so it matches once", n, path)
	}
	updated := strings.Replace(string(data), old, replacement, 1)
	if err := os.WriteFile(filepath.Clean(path), []byte(updated), 0o644); err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("edited %s", path), lineDiff(string(data), updated, maxDiffLines), nil
}

func listDirTool(_ context.Context, args json.RawMessage) (string, []string, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return "", nil, err
	}
	path, err := argString(m, "path")
	if err != nil {
		return "", nil, err
	}
	entries, err := os.ReadDir(filepath.Clean(path))
	if err != nil {
		return "", nil, err
	}
	var sb strings.Builder
	for i, e := range entries {
		if i >= maxListEntries {
			sb.WriteString("…\n")
			break
		}
		info, infoErr := e.Info()
		switch {
		case e.IsDir():
			fmt.Fprintf(&sb, "%s/\n", e.Name())
		case infoErr == nil:
			fmt.Fprintf(&sb, "%s (%d bytes)\n", e.Name(), info.Size())
		default:
			fmt.Fprintf(&sb, "%s\n", e.Name())
		}
	}
	return sb.String(), nil, nil
}

func runShellTool(ctx context.Context, args json.RawMessage) (string, []string, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return "", nil, err
	}
	command, err := argString(m, "command")
	if err != nil {
		return "", nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, shellTimeout)
	defer cancel()
	out, exitCode, reason, err := runInGroup(cctx, command)
	if err != nil {
		return "", nil, err
	}
	var sb strings.Builder
	switch reason {
	case killedByTimeout:
		fmt.Fprintf(&sb, "timed out after %s (the whole process group was killed — backgrounded children included)\n", shellTimeout)
	case killedByInterrupt:
		sb.WriteString("interrupted — the whole process group was killed\n")
	}
	if exitCode >= 0 {
		fmt.Fprintf(&sb, "exit %d\n", exitCode)
	}
	if len(out) > maxShellBytes {
		sb.Write(out[:maxShellBytes])
		fmt.Fprintf(&sb, "\n…truncated (%d bytes shown of %d)", maxShellBytes, len(out))
	} else {
		sb.Write(out)
	}
	if reason != completed {
		// A killed run is a failed run: the model must see it didn't
		// finish (and not retry a server it backgrounded).
		return sb.String(), nil, fmt.Errorf("process group killed: %s", reason)
	}
	return sb.String(), nil, nil
}

// spawnedGroups tracks every process group run_shell created this
// session. Groups stay tracked after their direct child exits — that's
// the point: `npm start &` returns instantly, and the surviving server
// must still die when vibe does.
var spawnedGroups sync.Map // pgid int -> struct{}

// KillSpawnedGroups reaps every process group vibe ever spawned. The
// agent calls it on shutdown; killing an already-dead group is a
// harmless no-op.
func KillSpawnedGroups() {
	spawnedGroups.Range(func(k, _ any) bool {
		if pgid, ok := k.(int); ok {
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		}
		spawnedGroups.Delete(k)
		return true
	})
}

// killReason says how (or whether) the context ended the run.
type killReason int

const (
	completed killReason = iota
	killedByTimeout
	killedByInterrupt
)

func (k killReason) String() string {
	switch k {
	case killedByTimeout:
		return "timeout"
	case killedByInterrupt:
		return "interrupt"
	default:
		return "completed"
	}
}

// runInGroup executes the command in its OWN process group and returns
// combined output, exit code (-1 if unknown), and why the run ended.
// On timeout/interrupt the entire group gets SIGKILL — backgrounded
// children (`foo &`) cannot escape the tree, which is exactly how
// `npm start &` used to orphan itself.
func runInGroup(ctx context.Context, command string) ([]byte, int, killReason, error) {
	cmd := exec.Command("bash", "-c", command)
	// Own process group; on darwin the pgid equals the child's pid.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// THE DEATH-LOOP FIX: backgrounded children inherit the output pipe,
	// and cmd.Wait blocks until EVERY writer closes — `npm start &` would
	// park the tool until the 120s timeout, the model would see a hang,
	// retry, and orphan a server each time. WaitDelay force-closes the
	// pipes shortly after the direct child exits so Wait returns with
	// whatever output there was.
	cmd.WaitDelay = 250 * time.Millisecond
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		return nil, -1, completed, fmt.Errorf("failed to run: %w", err)
	}
	pgid := cmd.Process.Pid
	spawnedGroups.Store(pgid, struct{}{})

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	reason := completed
	var waitErr error
	select {
	case waitErr = <-done:
	case <-ctx.Done():
		reason = killedByInterrupt
		if ctx.Err() == context.DeadlineExceeded {
			reason = killedByTimeout
		}
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		<-done
	}
	exitCode := -1
	if ee, ok := waitErr.(*exec.ExitError); ok {
		exitCode = ee.ExitCode()
	} else if waitErr == nil {
		exitCode = 0
	}
	return out.Bytes(), exitCode, reason, nil
}

const maxDiffLines = 20

// lineDiff renders the changed region between two texts as +/- lines:
// common prefix and suffix are trimmed, the differing middle is shown.
// Exact for typical edit_file replacements and O(n) always.
func lineDiff(oldText, newText string, maxLines int) []string {
	o := strings.Split(oldText, "\n")
	n := strings.Split(newText, "\n")
	p := 0
	for p < len(o) && p < len(n) && o[p] == n[p] {
		p++
	}
	s := 0
	for s < len(o)-p && s < len(n)-p && o[len(o)-1-s] == n[len(n)-1-s] {
		s++
	}
	var out []string
	for _, l := range o[p : len(o)-s] {
		out = append(out, "-"+l)
	}
	for _, l := range n[p : len(n)-s] {
		out = append(out, "+"+l)
	}
	return capDiff(out, maxLines)
}

// allAdded renders a brand-new file as + lines.
func allAdded(text string, maxLines int) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		out = append(out, "+"+l)
	}
	return capDiff(out, maxLines)
}

func capDiff(lines []string, maxLines int) []string {
	lines = slices.Clone(lines)
	if len(lines) == 0 {
		return nil
	}
	if len(lines) > maxLines {
		rest := len(lines) - maxLines
		lines = append(lines[:maxLines], fmt.Sprintf("… %d more changed lines", rest))
	}
	return lines
}

func summarizeArgs(call provider.ToolCall) string {
	m, err := decodeArgs(call.Args)
	if err != nil {
		return ""
	}
	for _, key := range []string{"path", "command"} {
		if v, _ := m[key].(string); v != "" {
			return truncateFor(v, 60)
		}
	}
	compact, _ := json.Marshal(m)
	return truncateFor(string(compact), 60)
}

func summarizeResult(result string) string {
	line := strings.TrimSpace(result)
	if i := strings.Index(line, "\n"); i >= 0 {
		line = line[:i]
	}
	return truncateFor(line, 90)
}

func truncateFor(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

// spawnSubagentTool is an unreachable guard: the turn loop intercepts
// spawn_subagent before dispatch because spawning needs the Agent.
func spawnSubagentTool(_ context.Context, _ json.RawMessage) (string, []string, error) {
	return "", nil, fmt.Errorf("spawn_subagent is handled internally by the agent loop")
}
