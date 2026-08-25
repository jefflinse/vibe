package agent

import (
	"context"
	"fmt"
	"iter"
	"strings"
	"testing"
	"time"

	"github.com/jefflinse/vibe/internal/provider"
)

// subFakeProvider scripts a spawn: the main agent calls spawn_subagent
// (role "docs"), the worker streams a two-delta answer with no tool
// calls, then the main agent wraps up.
type subFakeProvider struct{ spawned bool }

func isSubRequest(req provider.Request) bool {
	return strings.Contains(req.System, "vibe docs")
}

func (p *subFakeProvider) Stream(_ context.Context, req provider.Request) iter.Seq2[provider.Chunk, error] {
	if isSubRequest(req) {
		return func(yield func(provider.Chunk, error) bool) {
			yield(provider.Chunk{Kind: provider.ChunkText, Text: "docs "}, nil)
			yield(provider.Chunk{Kind: provider.ChunkText, Text: "shipped ✦"}, nil)
			yield(provider.Chunk{Kind: provider.ChunkStop, StopReason: "stop"}, nil)
		}
	}
	if !p.spawned {
		p.spawned = true
		return func(yield func(provider.Chunk, error) bool) {
			yield(provider.Chunk{Kind: provider.ChunkToolCall, ToolCall: &provider.ToolCall{
				ID:   "call_1",
				Name: "spawn_subagent",
				Args: []byte(`{"role":"docs","task":"document the thing"}`),
			}}, nil)
			yield(provider.Chunk{Kind: provider.ChunkStop, StopReason: "tool_calls"}, nil)
		}
	}
	return func(yield func(provider.Chunk, error) bool) {
		yield(provider.Chunk{Kind: provider.ChunkText, Text: "all done ✦"}, nil)
		yield(provider.Chunk{Kind: provider.ChunkStop, StopReason: "stop"}, nil)
	}
}

func TestSubagentLifecycle(t *testing.T) {
	a := New(&subFakeProvider{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.Run(ctx)

	a.Prompts <- "use a subagent"

	var kinds []EventKind
	var subText, subID string
	for {
		select {
		case e := <-a.Events:
			kinds = append(kinds, e.Kind)
			switch e.Kind {
			case EvSubagentSpawn:
				if e.SubID != "s1" || e.Role != "docs" {
					t.Fatalf("spawn event = %s/%s, want s1/docs", e.SubID, e.Role)
				}
			case EvSubagentText:
				subText += e.Text
				subID = e.SubID
			case EvIdle:
				goto done
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for EvIdle")
		}
	}
done:
	assertOrder := func(need ...EventKind) {
		t.Helper()
		rest := kinds
		for _, n := range need {
			for i, k := range rest {
				if k == n {
					rest = rest[i+1:]
					goto next
				}
			}
			t.Fatalf("event %d missing or out of order in %v", n, kinds)
		next:
		}
	}
	assertOrder(EvBusy, EvToolStart, EvSubagentSpawn, EvToolEnd, EvSubagentDone, EvAgentText, EvIdle)
	if subText != "docs shipped ✦" || subID != "s1" {
		t.Fatalf("subagent text = %q (id %q), want the worker's full stream on s1", subText, subID)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.history) != 5 {
		t.Fatalf("history length = %d, want 5 (user, assistant+call, tool, report, assistant)", len(a.history))
	}
	report := a.history[3]
	if report.Role != provider.RoleUser || !strings.Contains(report.Content, "[subagent s1 (docs) finished]") || !strings.Contains(report.Content, "docs shipped ✦") {
		t.Fatalf("worker report malformed: %+v", report)
	}
	if !strings.Contains(a.history[2].Content, "s1 (docs)") {
		t.Fatalf("spawn tool result should name the worker: %+v", a.history[2])
	}
}

// blockingSubProvider's worker never answers — it parks in Stream until
// its context dies, so the test can prove esc kills workers.
type blockingSubProvider struct{}

func (blockingSubProvider) Stream(ctx context.Context, req provider.Request) iter.Seq2[provider.Chunk, error] {
	if isSubRequest(req) {
		return func(yield func(provider.Chunk, error) bool) {
			<-ctx.Done()
			yield(provider.Chunk{}, ctx.Err())
		}
	}
	return func(yield func(provider.Chunk, error) bool) {
		yield(provider.Chunk{Kind: provider.ChunkToolCall, ToolCall: &provider.ToolCall{
			ID:   "call_1",
			Name: "spawn_subagent",
			Args: []byte(`{"role":"docs","task":"never finishes"}`),
		}}, nil)
		yield(provider.Chunk{Kind: provider.ChunkStop, StopReason: "tool_calls"}, nil)
	}
}

func TestInterruptKillsSubagents(t *testing.T) {
	a := New(blockingSubProvider{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.Run(ctx)

	a.Prompts <- "spawn something slow"
	for {
		select {
		case e := <-a.Events:
			if e.Kind == EvSubagentSpawn {
				goto spawned
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for the spawn")
		}
	}
spawned:
	a.RequestInterrupt()

	for {
		select {
		case e := <-a.Events:
			if e.Kind == EvInterrupted {
				goto interrupted
			}
		case <-time.After(5 * time.Second):
			t.Fatal("interrupt never surfaced — the turn is stuck waiting on the worker")
		}
	}
interrupted:
	a.subagentMu.Lock()
	sas := make([]*Subagent, len(a.subagents))
	copy(sas, a.subagents)
	a.subagentMu.Unlock()
	if len(sas) == 0 {
		t.Fatal("worker vanished from the registry before dying")
	}
	for _, sa := range sas {
		select {
		case <-sa.done:
		case <-time.After(2 * time.Second):
			t.Fatalf("worker %s survived the interrupt", sa.id)
		}
	}
}

func TestSubagentPromptNamesRole(t *testing.T) {
	for _, role := range []string{"docs", "backend", "custom-something"} {
		p := subagentPrompt(role)
		if !strings.Contains(p, fmt.Sprintf("vibe %s", role)) {
			t.Fatalf("prompt for %q lost the role: %q", role, p)
		}
	}
	if n := len(subagentToolDefs()); n != 5 {
		t.Fatalf("subagent toolbox = %d tools, want 5 (no dock, no spawning)", n)
	}
}
