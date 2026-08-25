package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/jefflinse/vibe/internal/agent"
)

func TestInterruptEventRendering(t *testing.T) {
	m := newTestModel()
	m.applyAgentEvent(agent.Event{Kind: agent.EvBusy})
	m.applyAgentEvent(agent.Event{Kind: agent.EvAgentText, Text: "half a thought"})
	m.applyAgentEvent(agent.Event{Kind: agent.EvToolStart, ToolName: "run_shell", Detail: "sleep 999"})
	m.applyAgentEvent(agent.Event{Kind: agent.EvInterrupted})

	if m.busy {
		t.Fatal("busy stuck on after interrupt")
	}
	for _, b := range m.blocks {
		if b.kind == blkTool && b.running {
			t.Fatal("tool block left running after interrupt")
		}
	}
	out := strings.Join(m.chatLines(60), "\n")
	if !strings.Contains(out, "still good") {
		t.Fatalf("stopped block missing:\n%s", out)
	}
	_ = m.View() // must not panic
}

func TestEscInterruptsOnlyWhenBusy(t *testing.T) {
	m := newTestModel()

	// idle: esc is a no-op that must not quit or eat input
	m.composer.InsertString("keep me")
	after, cmd := m.onKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	if cmd != nil {
		t.Fatal("idle esc produced a command")
	}
	if _, ok := after.(*model); !ok {
		t.Fatalf("idle esc returned %T", after)
	}
	if m.composer.Value() != "keep me" {
		t.Fatal("idle esc wiped the composer")
	}

	// busy: esc requests the interrupt (non-blocking; agent unharmed)
	m.applyAgentEvent(agent.Event{Kind: agent.EvBusy})
	after2, _ := m.onKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	if _, ok := after2.(*model); !ok {
		t.Fatalf("busy esc returned %T", after2)
	}
}
