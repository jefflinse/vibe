package tui

import (
	"context"
	"iter"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jefflinse/vibe/internal/agent"
	"github.com/jefflinse/vibe/internal/music"
	"github.com/jefflinse/vibe/internal/provider"
)

type nullProvider struct{}

func (nullProvider) Stream(_ context.Context, _ provider.Request) iter.Seq2[provider.Chunk, error] {
	return func(func(provider.Chunk, error) bool) {}
}

// TestRenderSmoke drives the model through the interesting states
// (streaming, tools, errors, music, beats, scrolling) and renders after
// each one — View() must never panic and must produce a non-empty screen.
func TestRenderSmoke(t *testing.T) {
	a := agent.New(nullProvider{})
	m := newModel(a, make(chan music.State, 1), "test-model", 8192)

	step := func() {
		t.Helper()
		m.now = time.Now()
		v := m.View()
		if v.Content == "" {
			t.Fatal("View rendered empty content")
		}
	}

	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	step()

	m.applyAgentEvent(agent.Event{Kind: agent.EvBusy})
	m.applyAgentEvent(agent.Event{Kind: agent.EvAgentText, Text: "oh this is **fun** — `code` incoming"})
	step()

	m.applyAgentEvent(agent.Event{Kind: agent.EvToolStart, ToolName: "run_shell", Detail: "npm install sparkles"})
	m.beat.advance(time.Now())
	step()

	m.applyAgentEvent(agent.Event{Kind: agent.EvToolEnd, ToolName: "run_shell", Detail: "exit 0", Failed: false})
	m.applyAgentEvent(agent.Event{Kind: agent.EvAgentText, Text: " and done"})
	m.applyAgentEvent(agent.Event{Kind: agent.EvIdle})
	step()

	m.applyAgentEvent(agent.Event{Kind: agent.EvError, Message: "connection refused"})
	m.applyMusic(music.State{App: "Music", Track: "Neon Cassette", Artist: "Sunset Drive", BPM: 124, Playing: true})
	m.beat.advance(time.Now())
	step()

	m.applyMusic(music.State{})
	for range 30 {
		m.beat.advance(time.Now())
	}
	m.scrollBy(-5)
	step()
}
