package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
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
				Name:        "run_shell",
				Description: "run a shell command with bash and return combined output. good for installs, git, dev servers.",
				Schema:      json.RawMessage(`{"type":"object","properties":{"command":{"type":"string","description":"the command to run"}},"required":["command"]}`),
			},
			fn: runShellTool,
		},
	}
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
	out, err := exec.CommandContext(cctx, "bash", "-c", command).CombinedOutput()
	var sb strings.Builder
	if cctx.Err() == context.DeadlineExceeded {
		sb.WriteString("timed out after 120s\n")
	}
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			fmt.Fprintf(&sb, "exit %d\n", ee.ExitCode())
		} else {
			return "", nil, fmt.Errorf("failed to run: %w", err)
		}
	} else {
		sb.WriteString("exit 0\n")
	}
	if len(out) > maxShellBytes {
		sb.Write(out[:maxShellBytes])
		fmt.Fprintf(&sb, "\n…truncated (%d bytes shown of %d)", maxShellBytes, len(out))
	} else {
		sb.Write(out)
	}
	return sb.String(), nil, nil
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
