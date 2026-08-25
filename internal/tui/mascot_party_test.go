package tui

import (
	"testing"
	"time"

	"github.com/jefflinse/vibe/internal/agent"
	"github.com/jefflinse/vibe/internal/music"
)

func TestMascotMoods(t *testing.T) {
	m := newTestModel()
	m.now = time.Now()

	// sleeping: idle, nothing playing
	if got := m.mascot(); got == "" {
		t.Fatal("sleep mascot empty")
	}

	// head-bob: music on, still idle
	m.applyMusic(music.State{App: "Music", Track: "T", BPM: 100, Playing: true})
	if got := m.mascot(); got == "" {
		t.Fatal("bob mascot empty")
	}

	// dance: agent busy
	m.applyAgentEvent(agent.Event{Kind: agent.EvBusy})
	if got := m.mascot(); got == "" {
		t.Fatal("dance mascot empty")
	}

	// panic beats dance
	m.lastErrAt = time.Now()
	if got := m.mascot(); got == "" {
		t.Fatal("panic mascot empty")
	}

	// rave beats everything
	m.dropUntil = time.Now().Add(2 * time.Second)
	if got := m.mascot(); got == "" {
		t.Fatal("rave mascot empty")
	}

	// panic expires
	m.dropUntil = time.Time{}
	m.lastErrAt = time.Now().Add(-5 * time.Second)
	_ = m.mascot() // busy dance again, must not panic
}

func TestPartyCommand(t *testing.T) {
	m := newTestModel()
	m.now = time.Now()
	m.submitCommand("/party")
	if !m.dropping() {
		t.Fatal("/party did not trigger the drop")
	}
	// extending an existing drop works too
	m.submitCommand("/party")
	if !m.dropping() {
		t.Fatal("/party did not extend the drop")
	}
	// and it expires
	m.now = m.now.Add(dropDuration + time.Second)
	if m.dropping() {
		t.Fatal("manual drop never expired")
	}
}

func TestThemeAutoToggle(t *testing.T) {
	defer setTheme("synthwave")
	m := newTestModel()
	m.themeCommand("/theme auto")
	if !m.autoTheme {
		t.Fatal("auto not enabled")
	}
	m.themeCommand("/theme auto")
	if m.autoTheme {
		t.Fatal("auto not disabled")
	}
	// bare /theme lists the packs including auto
	m.toasts = nil
	m.themeCommand("/theme")
	if len(m.toasts) != 1 || m.toasts[0].text != "themes: synthwave · citypop · nightdrive · candy · matrix · auto" {
		t.Fatalf("theme list toast wrong: %+v", m.toasts)
	}
}
