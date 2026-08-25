package tui

import (
	"context"
	"os"
	"strconv"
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
	ctxWindow := 8192
	if v := os.Getenv("VIBE_CONTEXT_WINDOW"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			ctxWindow = n
		}
	}
	var choices []modelChoice
	if model == "" || ctxWindow == 8192 {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if infos, err := client.Discover(ctx); err == nil && len(infos) > 0 {
			if model == "" {
				model = openai.PickDefault(infos)
			}
			for _, mi := range infos {
				if mi.ID == model && mi.ContextWindow > 0 && os.Getenv("VIBE_CONTEXT_WINDOW") == "" {
					ctxWindow = mi.ContextWindow
					break
				}
			}
			// chat-capable choices for the /model palette rows
			for _, mi := range infos {
				if mi.Embedding {
					continue
				}
				choices = append(choices, modelChoice{ID: mi.ID, Loaded: mi.Loaded})
				if len(choices) >= 8 {
					break
				}
			}
		}
		cancel()
	}
	client.Model = model

	// unset: fill the terminal width. set: cap the chat column.
	widthCap := 0
	if v := os.Getenv("VIBE_WIDTH"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 20 {
			widthCap = n
		}
	}

	a := agent.New(client)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.Run(ctx)

	musicCh := make(chan music.State, 8)
	go music.Poll(ctx, musicCh)

	m := newModel(a, musicCh, model, ctxWindow)
	m.widthCap = widthCap
	m.modelChoices = choices
	m.onModelChange = func(id string) { client.Model = id }
	p := tea.NewProgram(m)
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
