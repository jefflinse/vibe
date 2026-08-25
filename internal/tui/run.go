package tui

import (
	"context"
	"os"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jefflinse/vibe/internal/agent"
	"github.com/jefflinse/vibe/internal/music"
	"github.com/jefflinse/vibe/internal/provider/openai"
)

// Run wires the agent, music poller and TUI together and blocks on the
// program. Provider config comes from the environment: VIBE_API_BASE
// (default http://localhost:1234/v1), VIBE_MODEL (default: first model
// the server lists), VIBE_API_KEY.
func Run() error {
	client := &openai.Client{
		BaseURL: strings.TrimRight(envOr("VIBE_API_BASE", "http://localhost:1234/v1"), "/"),
		APIKey:  os.Getenv("VIBE_API_KEY"),
	}
	model := os.Getenv("VIBE_MODEL")
	if model == "" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if ids, err := client.ListModels(ctx); err == nil && len(ids) > 0 {
			sort.Strings(ids)
			model = ids[0]
		}
		cancel()
	}
	client.Model = model

	a := agent.New(client)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.Run(ctx)

	musicCh := make(chan music.State, 8)
	go music.Poll(ctx, musicCh)

	p := tea.NewProgram(newModel(a, musicCh, model))
	_, err := p.Run()
	cancel()
	return err
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
