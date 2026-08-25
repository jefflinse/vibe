package agent

import (
	"context"
	"iter"
	"testing"
	"time"

	"github.com/jefflinse/vibe/internal/provider"
)

func waitFor(t *testing.T, ch <-chan Event, want EventKind) Event {
	t.Helper()
	for {
		select {
		case e := <-ch:
			if e.Kind == want {
				return e
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for event %d", want)
		}
	}
}

// streamBlockProvider streams one text delta then parks until the
// context dies — the shape of a model mid-generation.
type streamBlockProvider struct{ turns int }

func (f *streamBlockProvider) Stream(ctx context.Context, _ provider.Request) iter.Seq2[provider.Chunk, error] {
	f.turns++
	return func(yield func(provider.Chunk, error) bool) {
		if !yield(provider.Chunk{Kind: provider.ChunkText, Text: "partial "}, nil) {
			return
		}
		if f.turns == 1 {
			<-ctx.Done()
			yield(provider.Chunk{}, ctx.Err())
			return
		}
		yield(provider.Chunk{Kind: provider.ChunkText, Text: "all good"}, nil)
		yield(provider.Chunk{Kind: provider.ChunkStop, StopReason: "stop"}, nil)
	}
}

func TestInterruptDuringStream(t *testing.T) {
	a := New(&streamBlockProvider{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.Run(ctx)

	a.Prompts <- "go"
	waitFor(t, a.Events, EvBusy)
	waitFor(t, a.Events, EvAgentText)
	a.RequestInterrupt()
	waitFor(t, a.Events, EvInterrupted)

	// the queue rides on: the agent works immediately after
	a.Prompts <- "again"
	waitFor(t, a.Events, EvBusy)
	waitFor(t, a.Events, EvAgentText)
	waitFor(t, a.Events, EvIdle)

	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.history) != 4 {
		t.Fatalf("history = %d entries, want 4", len(a.history))
	}
	if a.history[1].Role != provider.RoleAssistant || a.history[1].Content != "partial " {
		t.Fatalf("partial assistant text not preserved: %+v", a.history[1])
	}
	for _, m := range a.history {
		if m.Role == provider.RoleTool {
			t.Fatal("unexpected tool message")
		}
	}
}

// toolThenTalkProvider requests a slow shell command, then talks after
// the next turn.
type toolThenTalkProvider struct{ turns int }

func (f *toolThenTalkProvider) Stream(_ context.Context, _ provider.Request) iter.Seq2[provider.Chunk, error] {
	f.turns++
	return func(yield func(provider.Chunk, error) bool) {
		if f.turns == 1 {
			if !yield(provider.Chunk{Kind: provider.ChunkText, Text: "sleeping"}, nil) {
				return
			}
			if !yield(provider.Chunk{Kind: provider.ChunkToolCall, ToolCall: &provider.ToolCall{
				ID: "c1", Name: "run_shell", Args: []byte(`{"command":"sleep 10"}`),
			}}, nil) {
				return
			}
			yield(provider.Chunk{Kind: provider.ChunkStop, StopReason: "tool_calls"}, nil)
			return
		}
		yield(provider.Chunk{Kind: provider.ChunkText, Text: "recovered"}, nil)
		yield(provider.Chunk{Kind: provider.ChunkStop, StopReason: "stop"}, nil)
	}
}

func TestInterruptDuringToolRun(t *testing.T) {
	a := New(&toolThenTalkProvider{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.Run(ctx)

	a.Prompts <- "go"
	waitFor(t, a.Events, EvBusy)
	waitFor(t, a.Events, EvAgentText)
	waitFor(t, a.Events, EvToolStart)
	a.RequestInterrupt()

	// the sleeping shell gets killed (failed result), then the turn stops
	if e := waitFor(t, a.Events, EvToolEnd); !e.Failed {
		t.Fatal("killed sleep should report a failed tool result")
	}
	waitFor(t, a.Events, EvInterrupted)

	// transcript stays wire-valid: the assistant tool_calls are answered
	func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if len(a.history) < 3 {
			t.Fatalf("history too short: %d", len(a.history))
		}
		if len(a.history[1].ToolCalls) != 1 || a.history[2].Role != provider.RoleTool || a.history[2].ToolID != "c1" {
			t.Fatalf("dangling tool call: %+v", a.history[:3])
		}
	}()

	// and the agent still serves the next prompt
	a.Prompts <- "next"
	waitFor(t, a.Events, EvBusy)
	waitFor(t, a.Events, EvAgentText)
	waitFor(t, a.Events, EvIdle)
}

func TestStrayInterruptWhileIdleDoesNotKillNextTurn(t *testing.T) {
	a := New(&streamBlockProvider{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.Run(ctx)

	a.RequestInterrupt() // stray esc while idle

	a.Prompts <- "go"
	waitFor(t, a.Events, EvBusy)
	waitFor(t, a.Events, EvAgentText)
	// no EvInterrupted: park forever until we DO interrupt deliberately
	a.RequestInterrupt()
	waitFor(t, a.Events, EvInterrupted)
}
