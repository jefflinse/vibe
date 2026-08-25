package agent

import (
	"context"
	"iter"
	"os"
	"testing"

	"github.com/jefflinse/vibe/internal/provider"
)

// fakeProvider scripts one turn: stream some text, request one tool
// call, then on the second turn stream final text and stop.
type fakeProvider struct {
	turns int
}

func (f *fakeProvider) Stream(_ context.Context, _ provider.Request) iter.Seq2[provider.Chunk, error] {
	f.turns++
	return func(yield func(provider.Chunk, error) bool) {
		if f.turns == 1 {
			if !yield(provider.Chunk{Kind: provider.ChunkText, Text: "let's "}, nil) {
				return
			}
			if !yield(provider.Chunk{Kind: provider.ChunkText, Text: "make it glow"}, nil) {
				return
			}
			yield(provider.Chunk{Kind: provider.ChunkToolCall, ToolCall: &provider.ToolCall{
				ID: "call_1", Name: "write_file",
				Args: []byte(`{"path":"scratch.txt","content":"✦"}`),
			}}, nil)
			yield(provider.Chunk{Kind: provider.ChunkStop, StopReason: "tool_calls"}, nil)
			return
		}
		if !yield(provider.Chunk{Kind: provider.ChunkText, Text: "shipped ✦"}, nil) {
			return
		}
		yield(provider.Chunk{Kind: provider.ChunkStop, StopReason: "stop"}, nil)
	}
}

func TestAgentTurnEventFlow(t *testing.T) {
	t.Cleanup(func() { os.Remove("scratch.txt") })
	a := New(&fakeProvider{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.Run(ctx)

	a.Prompts <- "make something fun"

	want := []EventKind{EvBusy, EvAgentText, EvAgentText, EvToolStart, EvToolEnd, EvAgentText, EvIdle}
	for _, wantKind := range want {
		e := <-a.Events
		if e.Kind != wantKind {
			t.Fatalf("event = %d, want %d", e.Kind, wantKind)
		}
		if wantKind == EvToolEnd && e.Failed {
			t.Fatalf("tool call failed: %s", e.Detail)
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.history) != 4 {
		t.Fatalf("history length = %d, want 4 (user, assistant+call, tool, assistant)", len(a.history))
	}
	if a.history[2].Role != provider.RoleTool || a.history[2].ToolID != "call_1" {
		t.Fatalf("tool message malformed: %+v", a.history[2])
	}
}
