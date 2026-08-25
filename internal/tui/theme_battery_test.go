package tui

import (
	"strings"
	"testing"

	"github.com/jefflinse/vibe/internal/agent"
)

func TestThemeSwitchReswizzles(t *testing.T) {
	defer setTheme("synthwave")
	m := newTestModel()
	synth := accentHex(0)
	if synth != "#ff79c6" {
		t.Fatalf("synthwave first accent = %s", synth)
	}
	m.blocks = append(m.blocks, &block{kind: blkUser, text: "hey", accent: 0})
	m.View() // populate render cache
	if !setTheme("matrix") {
		t.Fatal("setTheme(matrix) failed")
	}
	m.clearBlockCaches()
	if got := accentHex(0); got != "#50fa7b" {
		t.Fatalf("matrix first accent = %s", got)
	}
	v := m.View()
	// matrix accent #50fa7b renders as the truecolor sequence 80;250;123
	if !strings.Contains(v.Content, "80;250;123") {
		t.Fatal("matrix accent color not present in re-rendered view")
	}
}

func TestThemeCommand(t *testing.T) {
	defer setTheme("synthwave")
	m := newTestModel()
	if _, handled := m.themeCommand("/theme"); !handled {
		t.Fatal("/theme not handled")
	}
	if _, handled := m.themeCommand("/theme citypop"); !handled {
		t.Fatal("/theme citypop not handled")
	}
	if th.name != "citypop" {
		t.Fatalf("theme = %s, want citypop", th.name)
	}
	m.themeCommand("/theme nope")
	if th.name != "citypop" {
		t.Fatalf("bogus theme switched theme to %s", th.name)
	}
	if _, handled := m.themeCommand("hello"); handled {
		t.Fatal("non-theme input treated as theme command")
	}
}

func TestBatteryStages(t *testing.T) {
	m := newTestModel()
	m.batt.window = 1000
	m.batt.update(400, &m.toasts)
	if m.batt.stage != 0 || len(m.toasts) != 0 {
		t.Fatalf("40%% should be silent: stage=%d toasts=%d", m.batt.stage, len(m.toasts))
	}
	m.batt.update(520, &m.toasts)
	if m.batt.stage != battStageDegrading || len(m.toasts) != 1 {
		t.Fatalf("52%%: stage=%d toasts=%d", m.batt.stage, len(m.toasts))
	}
	m.batt.update(660, &m.toasts)
	if m.batt.stage != battStageShit || len(m.toasts) != 2 {
		t.Fatalf("66%%: stage=%d toasts=%d", m.batt.stage, len(m.toasts))
	}
	if !strings.Contains(m.toasts[1].text, "SHIT") {
		t.Fatalf("stage-2 toast = %q", m.toasts[1].text)
	}
	m.batt.update(700, &m.toasts) // same stage, no new toast
	if len(m.toasts) != 2 {
		t.Fatalf("repeat stage added toast: %d", len(m.toasts))
	}
	m.batt.update(850, &m.toasts)
	m.batt.update(950, &m.toasts)
	if m.batt.stage != battStageDead || len(m.toasts) != 4 {
		t.Fatalf("95%%: stage=%d toasts=%d", m.batt.stage, len(m.toasts))
	}
	v := m.View()
	if !strings.Contains(v.Content, "DEAD SESSION WALKING") {
		t.Fatal("dead-session tagline not in view")
	}
	if !strings.Contains(v.Content, "95%") {
		t.Fatal("battery percentage not in view")
	}
	m.batt.reset()
	if m.batt.stage != 0 || m.batt.used != 0 {
		t.Fatal("reset failed")
	}
}

func TestToolBlockRendersDiff(t *testing.T) {
	defer setTheme("synthwave")
	m := newTestModel()
	m.applyAgentEvent(agent.Event{Kind: agent.EvToolStart, ToolName: "edit_file", Detail: "main.go"})
	m.applyAgentEvent(agent.Event{
		Kind: agent.EvToolEnd, ToolName: "edit_file", Detail: "edited main.go",
		Diff: []string{"-old line", "+new line"},
	})
	out := strings.Join(m.chatLines(60), "\n")
	if !strings.Contains(out, "+ new line") || !strings.Contains(out, "- old line") {
		t.Fatalf("diff lines missing from tool block:\n%s", out)
	}
}
