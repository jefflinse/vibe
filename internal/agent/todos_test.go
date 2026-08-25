package agent

import (
	"context"
	"iter"
	"testing"

	"github.com/jefflinse/vibe/internal/provider"
)

type todoProvider struct{ turns int }

func (f *todoProvider) Stream(_ context.Context, _ provider.Request) iter.Seq2[provider.Chunk, error] {
	f.turns++
	return func(yield func(provider.Chunk, error) bool) {
		if f.turns == 1 {
			yield(provider.Chunk{Kind: provider.ChunkToolCall, ToolCall: &provider.ToolCall{
				ID:   "t1",
				Name: "update_todos",
				Args: []byte(`{"todos":[{"content":"scaffold the thing","status":"active"},{"content":"make it glow","status":"pending"},{"content":"question of taste","status":"weird-status"},{"content":"","status":"done"}]}`),
			}}, nil)
			yield(provider.Chunk{Kind: provider.ChunkStop, StopReason: "tool_calls"}, nil)
			return
		}
		yield(provider.Chunk{Kind: provider.ChunkText, Text: "planned"}, nil)
		yield(provider.Chunk{Kind: provider.ChunkStop, StopReason: "stop"}, nil)
	}
}

func TestUpdateTodosFlow(t *testing.T) {
	a := New(&todoProvider{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.Run(ctx)

	a.Prompts <- "plan it"
	var gotTodos *[]TodoItem
	for ev := range a.Events {
		if ev.Kind == EvTodos {
			got := ev.Todos
			gotTodos = &got
		}
		if ev.Kind == EvIdle {
			break
		}
	}
	if gotTodos == nil {
		t.Fatal("no EvTodos event emitted")
	}
	if len(*gotTodos) != 3 {
		t.Fatalf("items = %+v (blank dropped, bogus→pending expected; 3 items)", *gotTodos)
	}
	if (*gotTodos)[0].Status != TodoActive || (*gotTodos)[2].Status != TodoPending {
		t.Fatalf("statuses wrong: %+v", *gotTodos)
	}
}

func TestParseTodos(t *testing.T) {
	items, err := parseTodos([]byte(`{"todos":[{"content":"a","status":"active"},{"content":"b","status":"blocked"},{"content":"c","status":"done"},{"content":"d","status":"bogus"},{"content":"e"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []struct{ content, status string }{
		{"a", TodoActive}, {"b", TodoBlocked}, {"c", TodoDone}, {"d", TodoPending}, {"e", TodoPending},
	}
	if len(items) != len(want) {
		t.Fatalf("got %d items: %+v", len(items), items)
	}
	for i, w := range want {
		if items[i].Content != w.content || items[i].Status != w.status {
			t.Fatalf("item %d = %+v, want %v", i, items[i], w)
		}
	}
	if _, err := parseTodos([]byte(`not json`)); err == nil {
		t.Fatal("bad json accepted")
	}
	empty, err := parseTodos([]byte(`{"todos":[]}`))
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty list: %+v err=%v", empty, err)
	}
	many, _ := parseTodos([]byte(`{"todos":[` + repeatTodos(30) + `]}`))
	if len(many) != maxTodoItems {
		t.Fatalf("cap not applied: %d", len(many))
	}
}

func repeatTodos(n int) string {
	s := ""
	for i := 0; i < n; i++ {
		if i > 0 {
			s += ","
		}
		s += `{"content":"x` + string(rune('a'+i%26)) + `","status":"pending"}`
	}
	return s
}

func TestUpdateTodosTool(t *testing.T) {
	result, _, err := updateTodosTool(nil, []byte(`{"todos":[{"content":"one","status":"active"},{"content":"two","status":"pending"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result != "plan updated: 2 items, 1 active" {
		t.Fatalf("summary = %q", result)
	}
	result, _, err = updateTodosTool(nil, []byte(`{"todos":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result != "plan cleared ✦" {
		t.Fatalf("clear summary = %q", result)
	}
}
