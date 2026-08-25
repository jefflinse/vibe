package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jefflinse/vibe/internal/music"
)

func TestFuzzyMatch(t *testing.T) {
	if score, _ := fuzzyMatch("", "anything"); score != 1000 {
		t.Fatal("empty pattern must match everything")
	}
	if score, _ := fuzzyMatch("zz", "theme"); score >= 0 {
		t.Fatal("non-subsequence must not match")
	}
	score, matched := fuzzyMatch("mt", "theme matrix")
	if score < 0 || matched == nil {
		t.Fatal("subsequence should match")
	}
	full, _ := fuzzyMatch("party", "party")
	prefix, _ := fuzzyMatch("par", "party")
	if full < prefix || prefix < 1 {
		t.Fatalf("scoring off: full=%d prefix=%d", full, prefix)
	}
}

func TestPaletteFiltersAndRenders(t *testing.T) {
	defer setTheme("synthwave")
	m := newTestModel()
	m.now = timeNow()
	m.composer.InsertString("/the")
	if !m.paletteOpen() {
		t.Fatal("palette not open for slash input")
	}
	items := m.paletteItems()
	if len(items) == 0 {
		t.Fatal("no items for /the")
	}
	for _, it := range items {
		if !strings.HasPrefix(it.title, "/theme") {
			t.Fatalf("unexpected item %q", it.title)
		}
	}
	// swatches render: matrix row carries its accent dots
	joined := ansi.Strip(strings.Join(m.paletteLines(90), "\n"))
	for _, name := range themeOrder {
		if !strings.Contains(joined, name) {
			t.Fatalf("theme %s missing from palette:\n%s", name, joined)
		}
	}

	m.composer.SetValue("/zzz")
	m.syncPalette()
	if len(m.paletteItems()) != 0 {
		t.Fatal("garbage pattern matched")
	}
	if !strings.Contains(strings.Join(m.paletteLines(90), "\n"), "nothing matches") {
		t.Fatal("no-match line missing")
	}
}

func TestPaletteKeyNavTabAndExec(t *testing.T) {
	m := newTestModel()
	m.now = timeNow()

	// arrows move the selection (full menu on bare "/")
	m.composer.SetValue("/")
	m.syncPalette()
	before := m.cmdSel
	m.onKey(tea.KeyPressMsg{Code: tea.KeyDown})
	if m.cmdSel <= before {
		t.Fatalf("down did not move selection: %d -> %d", before, m.cmdSel)
	}
	m.onKey(tea.KeyPressMsg{Code: tea.KeyUp})
	if m.cmdSel != before {
		t.Fatalf("up did not return: %d", m.cmdSel)
	}

	// tab completes the selected command
	m.composer.SetValue("/par")
	m.syncPalette()
	m.onKey(tea.KeyPressMsg{Code: tea.KeyTab})
	if v := m.composer.Value(); v != "/party " {
		t.Fatalf("tab completed to %q", v)
	}

	// enter executes it
	m.onKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !m.dropping() {
		t.Fatal("enter did not run /party")
	}
}

func TestPaletteReplacesDockWhileOpen(t *testing.T) {
	m := newTestModel()
	m.applyAgentEvent(todosEvent())
	m.composer.SetValue("/")
	m.syncPalette()
	if strings.Contains(strings.Join(m.paletteLines(90), "\n"), "scaffold") {
		t.Fatal("dock bled into palette")
	}
	if m.paletteHeight() == m.dockHeight() {
		t.Fatal("height math should differ between palette and dock")
	}
}

func TestRunSlashUnknownAndExact(t *testing.T) {
	m := newTestModel()
	m.submitCommand("/zzz")
	if len(m.toasts) == 0 {
		t.Fatal("unknown command produced no toast")
	}
	select {
	case <-m.agent.Prompts:
		t.Fatal("unknown slash leaked to the agent")
	default:
	}

	// exact match beats selection: "/party" runs /party even though
	// other rows might sort nearby
	m.submitCommand("/party")
	if !m.dropping() {
		t.Fatal("exact /party did not execute")
	}
}

func TestBPMOverrideCommand(t *testing.T) {
	m := newTestModel()
	m.now = timeNow()
	m.applyMusic(musicPlaying(120))

	m.submitCommand("/bpm 140")
	if m.bpmOverride != 140 || m.beat.bpm != 140 {
		t.Fatalf("override not applied: %d bpm=%f", m.bpmOverride, m.beat.bpm)
	}
	// override survives silent music and shows in the now-playing bar
	m.applyMusic(musicSilent())
	if m.beat.bpm != 140 {
		t.Fatal("override lost in silence")
	}
	v := ansi.Strip(m.nowPlayingView(100))
	if !strings.Contains(v, "140bpm") || !strings.Contains(v, "manual") {
		t.Fatalf("now-playing bar wrong: %q", v)
	}

	// metadata music BPM overridden too
	m.applyMusic(musicPlaying(95))
	if m.beat.bpm != 140 {
		t.Fatal("metadata beat the override")
	}

	// /bpm with no args returns to metadata
	m.submitCommand("/bpm")
	if m.bpmOverride != 0 || m.beat.bpm != 95 {
		t.Fatalf("clear failed: override=%d bpm=%f", m.bpmOverride, m.beat.bpm)
	}
}

func TestModelSwitchCommand(t *testing.T) {
	m := newTestModel()
	changed := ""
	m.onModelChange = func(id string) { changed = id }
	m.modelChoices = []modelChoice{{ID: "a/tiny", Loaded: false}, {ID: "z/big", Loaded: true}}

	m.submitCommand("/model z/big")
	if changed != "z/big" || m.modelName != "z/big" {
		t.Fatalf("switch failed: changed=%q name=%q", changed, m.modelName)
	}

	// palette row for the current model says so
	hint := ""
	for _, it := range m.allSlashItems() {
		if it.title == "/model z/big" {
			hint = ansi.Strip(it.hint)
		}
	}
	if hint != "● current" {
		t.Fatalf("current-model hint = %q", hint)
	}

	// bare /model just reports
	m.toasts = nil
	m.submitCommand("/model")
	if len(m.toasts) == 0 || !strings.Contains(m.toasts[0].text, "z/big") {
		t.Fatal("bare /model did not report")
	}
}

func timeNow() time.Time { return time.Now() }

func musicPlaying(bpm int) music.State {
	return music.State{App: "Music", Track: "T", Artist: "A", BPM: bpm, Playing: true}
}

func musicSilent() music.State { return music.State{} }
