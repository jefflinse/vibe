package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jefflinse/vibe/internal/agent"
)

func todosEvent() agent.Event {
	return agent.Event{Kind: agent.EvTodos, Todos: []agent.TodoItem{
		{Content: "scaffold the thing", Status: agent.TodoActive},
		{Content: "make it glow", Status: agent.TodoPending},
		{Content: "pick a color", Status: agent.TodoBlocked},
		{Content: "ship it", Status: agent.TodoDone},
	}}
}

func TestDockRendersInsideInputBox(t *testing.T) {
	m := newTestModel()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.applyAgentEvent(todosEvent())

	lines := m.dockLines(80)
	if len(lines) != 4 {
		t.Fatalf("dock lines = %d, want 4", len(lines))
	}
	joined := ansi.Strip(strings.Join(lines, "\n"))
	for _, want := range []string{"scaffold the thing", "make it glow", "pick a color", "ship it"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in dock:\n%s", want, joined)
		}
	}
	for _, glyph := range []string{"◐", "○", "⚠", "✓"} {
		if !strings.Contains(joined, glyph) {
			t.Fatalf("missing status glyph %q", glyph)
		}
	}
	v := m.View()
	if !strings.Contains(v.Content, "scaffold the thing") {
		t.Fatal("dock not visible in full view")
	}
	// viewport shrink accounts for dock height
	if m.viewportHeight() != 30-2-(4+1+2)-1 {
		t.Fatalf("viewportHeight = %d, dock not subtracted", m.viewportHeight())
	}
}

func TestDockCapsAndMore(t *testing.T) {
	m := newTestModel()
	m.applyAgentEvent(agent.Event{Kind: agent.EvTodos, Todos: []agent.TodoItem{
		{Content: "one", Status: agent.TodoPending},
		{Content: "two", Status: agent.TodoPending},
		{Content: "three", Status: agent.TodoPending},
		{Content: "four", Status: agent.TodoPending},
		{Content: "five", Status: agent.TodoPending},
		{Content: "six", Status: agent.TodoPending},
		{Content: "seven", Status: agent.TodoPending},
	}})
	lines := m.dockLines(60)
	if len(lines) != 6 { // 5 items + "+2 more"
		t.Fatalf("lines = %d", len(lines))
	}
	if !strings.Contains(lines[5], "+2 more") {
		t.Fatalf("more-line = %q", lines[5])
	}
}

func TestDockFocusFlow(t *testing.T) {
	m := newTestModel()
	m.applyAgentEvent(todosEvent())

	// down from single-line composer (cursor at last line) → dock
	m.onKey(tea.KeyPressMsg{Code: tea.KeyDown})
	if m.dockFocus != 0 {
		t.Fatalf("dockFocus = %d, want 0", m.dockFocus)
	}
	// down through items, then wrap back to composer at the end
	m.onKey(tea.KeyPressMsg{Code: tea.KeyDown})
	m.onKey(tea.KeyPressMsg{Code: tea.KeyDown})
	if m.dockFocus != 2 {
		t.Fatalf("dockFocus = %d, want 2", m.dockFocus)
	}
	// enter toggles the blocked item to done
	m.onKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.todos[2].Status != agent.TodoDone {
		t.Fatalf("toggle failed: %+v", m.todos[2])
	}
	// enter again toggles back to pending (not blocked)
	m.onKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.todos[2].Status != agent.TodoPending {
		t.Fatalf("re-toggle failed: %+v", m.todos[2])
	}
	// esc returns to composer
	m.onKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.dockFocus != -1 {
		t.Fatal("esc did not return to composer")
	}

	// focused item renders with the marker
	m.onKey(tea.KeyPressMsg{Code: tea.KeyDown})
	line := ansi.Strip(m.dockLine(0, m.todos[0], 60))
	if !strings.Contains(line, "▸") {
		t.Fatalf("focused line missing marker: %q", line)
	}
	// typing snaps back to the composer
	m.onKey(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if m.dockFocus != -1 || m.composer.Value() != "x" {
		t.Fatalf("typing didn't return to composer: focus=%d value=%q", m.dockFocus, m.composer.Value())
	}
}

func TestEscInterruptStillWorksWithDock(t *testing.T) {
	m := newTestModel()
	m.applyAgentEvent(todosEvent())
	m.applyAgentEvent(agent.Event{Kind: agent.EvBusy})

	// dock focused: esc = back to composer, NOT interrupt
	m.onKey(tea.KeyPressMsg{Code: tea.KeyDown})
	m.onKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.dockFocus != -1 || !m.busy {
		t.Fatal("esc in dock should only leave the dock")
	}
	// composer focused + busy: esc = interrupt (agent channel closes)
	m.onKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.busy == false {
		t.Fatal("busy cleared unexpectedly")
	}
	select {
	case <-m.agent.Events:
		t.Fatal("unexpected agent event")
	default:
	}
	if !m.agent.InterruptedForTest() {
		t.Fatal("interrupt not requested")
	}
}

func TestClearWipesTodos(t *testing.T) {
	m := newTestModel()
	m.applyAgentEvent(todosEvent())
	m.submitCommand("/clear")
	if len(m.todos) != 0 || m.dockFocus != -1 {
		t.Fatalf("/clear left dock state: %+v focus=%d", m.todos, m.dockFocus)
	}
	if m.dockHeight() != 0 {
		t.Fatal("dock height not zero after clear")
	}
}
