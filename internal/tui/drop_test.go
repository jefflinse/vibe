package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/jefflinse/vibe/internal/agent"
	"github.com/jefflinse/vibe/internal/music"
)

func newTestModel() *model {
	return newModel(agent.New(nullProvider{}), make(chan music.State, 1), "test-model", 8192)
}

func TestDropOnBPMSpike(t *testing.T) {
	m := newTestModel()
	m.now = time.Now()
	m.applyMusic(music.State{App: "Music", Track: "Slow Jam", Artist: "X", BPM: 82, Playing: true})
	if m.dropping() {
		t.Fatal("false drop on first track")
	}
	m.applyMusic(music.State{App: "Music", Track: "BANGER", Artist: "Y", BPM: 148, Playing: true})
	if !m.dropping() {
		t.Fatal("expected drop on +66 bpm track change")
	}
	v := m.View()
	if !strings.Contains(v.Content, "🔥") {
		t.Fatal("drop flourish not visible in view")
	}
	if !strings.Contains(v.Content, "╔") {
		t.Fatal("composer not double-bordered during drop")
	}
}

func TestNoDropOnSmallChange(t *testing.T) {
	m := newTestModel()
	m.now = time.Now()
	m.applyMusic(music.State{App: "Music", Track: "Slow Jam", Artist: "X", BPM: 82, Playing: true})
	m.applyMusic(music.State{App: "Music", Track: "Mellow Too", Artist: "Y", BPM: 92, Playing: true})
	if m.dropping() {
		t.Fatal("false drop on +10 bpm change")
	}
}

func TestPartyStartedFromSilence(t *testing.T) {
	m := newTestModel()
	m.now = time.Now()
	m.applyMusic(music.State{App: "Music", Track: "Slaps", Artist: "Y", BPM: 134, Playing: true})
	if !m.dropping() {
		t.Fatal("expected party-started drop from silence at 134 bpm")
	}
}

func TestDropExpires(t *testing.T) {
	m := newTestModel()
	m.now = time.Now()
	m.applyMusic(music.State{App: "Music", Track: "BANGER", Artist: "Y", BPM: 150, Playing: true})
	if !m.dropping() {
		t.Fatal("expected drop")
	}
	m.now = m.now.Add(dropDuration + time.Second)
	if m.dropping() {
		t.Fatal("drop did not expire")
	}
}
