package tui

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jefflinse/vibe/internal/agent"
	"github.com/jefflinse/vibe/internal/music"
)

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// plain strips styling so assertions survive chroma's per-rune spans.
func plain(s string) string { return ansiRe.ReplaceAllString(s, "") }

func newSubTestModel(t *testing.T) *model {
	t.Helper()
	m := newModel(agent.New(nullProvider{}), make(chan music.State, 1), "test-model", 8192)
	m.now = time.Now()
	return m
}

func findSubBlock(t *testing.T, m *model, subID string) *block {
	t.Helper()
	if b := m.findSub(subID); b != nil {
		return b
	}
	t.Fatalf("no subagent block for %s", subID)
	return nil
}

func TestSubagentBlockLifecycle(t *testing.T) {
	m := newSubTestModel(t)
	m.applyAgentEvent(agent.Event{Kind: agent.EvSubagentSpawn, SubID: "s1", Role: "docs"})
	b := findSubBlock(t, m, "s1")
	if !b.running {
		t.Fatal("spawned block should be live")
	}

	m.applyAgentEvent(agent.Event{Kind: agent.EvSubagentTool, SubID: "s1", ToolName: "write_file", Detail: "README.md", Running: true})
	if b.toolLine == "" {
		t.Fatal("worker tool activity should show while running")
	}
	running := strings.Join(b.renderLines(m, 80), "\n")
	if !strings.Contains(plain(running), "write_file") {
		t.Fatal("running render lost the tool line")
	}

	m.applyAgentEvent(agent.Event{Kind: agent.EvSubagentTool, SubID: "s1", ToolName: "write_file", Running: false})
	m.applyAgentEvent(agent.Event{Kind: agent.EvSubagentText, SubID: "s1", Text: "docs **shipped** ✦"})
	m.applyAgentEvent(agent.Event{Kind: agent.EvSubagentDone, SubID: "s1"})
	if b.running || b.failed {
		t.Fatal("done worker should be settled, not failed")
	}

	settled := plain(strings.Join(b.renderLines(m, 80), "\n"))
	for _, want := range []string{"vibe docs", "shipped"} {
		if !strings.Contains(settled, want) {
			t.Fatalf("settled render lost %q:\n%s", want, settled)
		}
	}
	if v := m.View(); v.Content == "" {
		t.Fatal("View rendered empty content")
	}
}

// TestSubagentErrorShownWithText guards the regression where a worker
// that streamed anything before failing never showed its error.
func TestSubagentErrorShownWithText(t *testing.T) {
	m := newSubTestModel(t)
	m.applyAgentEvent(agent.Event{Kind: agent.EvSubagentSpawn, SubID: "s2", Role: "backend"})
	m.applyAgentEvent(agent.Event{Kind: agent.EvSubagentText, SubID: "s2", Text: "partial wisdom"})
	m.applyAgentEvent(agent.Event{Kind: agent.EvSubagentError, SubID: "s2", Message: "connection exploded"})

	b := findSubBlock(t, m, "s2")
	if !b.failed {
		t.Fatal("error event should fail the block")
	}
	rendered := plain(strings.Join(b.renderLines(m, 80), "\n"))
	if !strings.Contains(rendered, "connection exploded") {
		t.Fatalf("error swallowed when text exists:\n%s", rendered)
	}
	if !strings.Contains(rendered, "partial wisdom") {
		t.Fatalf("partial text lost on failure:\n%s", rendered)
	}
}

// TestInterruptedSubagentBlockSettles: esc must settle the worker's box,
// not leave it pulsing forever.
func TestInterruptedSubagentBlockSettles(t *testing.T) {
	m := newSubTestModel(t)
	m.busy = true
	m.applyAgentEvent(agent.Event{Kind: agent.EvSubagentSpawn, SubID: "s3", Role: "ui"})
	m.applyAgentEvent(agent.Event{Kind: agent.EvSubagentTool, SubID: "s3", ToolName: "run_shell", Detail: "npm start", Running: true})
	m.applyAgentEvent(agent.Event{Kind: agent.EvInterrupted})

	b := findSubBlock(t, m, "s3")
	if b.running {
		t.Fatal("interrupt left the worker box live")
	}
	rendered := plain(strings.Join(b.renderLines(m, 80), "\n"))
	if !strings.Contains(rendered, "npm start") && b.toolLine != "" {
		t.Fatal("stale tool line survived the interrupt")
	}
}

// TestSubagentBlocksKeptApart: two workers, same role, one transcript —
// matching is by id, never by role.
func TestSubagentBlocksKeptApart(t *testing.T) {
	m := newSubTestModel(t)
	m.applyAgentEvent(agent.Event{Kind: agent.EvSubagentSpawn, SubID: "s1", Role: "docs"})
	m.applyAgentEvent(agent.Event{Kind: agent.EvSubagentSpawn, SubID: "s2", Role: "docs"})
	m.applyAgentEvent(agent.Event{Kind: agent.EvSubagentText, SubID: "s1", Text: "first worker"})
	m.applyAgentEvent(agent.Event{Kind: agent.EvSubagentText, SubID: "s2", Text: "second worker"})
	m.applyAgentEvent(agent.Event{Kind: agent.EvSubagentDone, SubID: "s1"})

	if b := findSubBlock(t, m, "s1"); b.running || b.text != "first worker" {
		t.Fatalf("s1 corrupted: %+v", b)
	}
	if b := findSubBlock(t, m, "s2"); !b.running || b.text != "second worker" {
		t.Fatalf("s2 corrupted: %+v", b)
	}
}
