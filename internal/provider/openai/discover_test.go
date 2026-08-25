package openai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPickDefault(t *testing.T) {
	cases := []struct {
		name  string
		infos []ModelInfo
		want  string
	}{
		{
			"loaded tool-capable wins over alphabetical",
			[]ModelInfo{
				{ID: "a/alpha", ToolUse: true},
				{ID: "z/zeta", Loaded: true, ToolUse: true},
			},
			"z/zeta",
		},
		{
			"embeddings never picked while chat models exist",
			[]ModelInfo{
				{ID: "text-embedding-foo", Embedding: true},
				{ID: "q/chat", ToolUse: true},
			},
			"q/chat",
		},
		{
			"tool-capable preferred when nothing loaded",
			[]ModelInfo{
				{ID: "a/plain"},
				{ID: "b/tools", ToolUse: true},
			},
			"b/tools",
		},
		{
			"non-embedding fallback when no tool info",
			[]ModelInfo{
				{ID: "text-embedding-foo", Embedding: true},
				{ID: "z/zeta"},
			},
			"z/zeta",
		},
		{
			"last resort: first anything",
			[]ModelInfo{{ID: "only-embedding", Embedding: true}},
			"only-embedding",
		},
		{
			"empty",
			nil,
			"",
		},
	}
	for _, c := range cases {
		if got := PickDefault(c.infos); got != c.want {
			t.Errorf("%s: PickDefault = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestListModelsFiltersEmbeddings(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":"text-embedding-nomic-v1.5"},{"id":"llm-chat"}]}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	infos, err := c.ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 2 {
		t.Fatalf("got %d infos", len(infos))
	}
	if !infos[1].Embedding || infos[0].Embedding {
		t.Fatalf("embedding flags wrong: %+v", infos)
	}
	if got := PickDefault(infos); got != "llm-chat" {
		t.Fatalf("PickDefault = %q, want llm-chat", got)
	}
}

func TestDiscoverNativePreferred(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v0/models" {
			w.Write([]byte(`{"data":[{"id":"z/loaded","type":"llm","state":"loaded","max_context_length":131072,"capabilities":["tool_use"]},{"id":"a/idle","type":"llm","state":"not-loaded","max_context_length":8192,"capabilities":["tool_use"]}]}`))
			return
		}
		w.Write([]byte(`{"data":[{"id":"openai-fallback"}]}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL + "/v1", HTTP: srv.Client()}
	infos, err := c.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 2 || !infos[0].Loaded && !infos[1].Loaded {
		t.Fatalf("native discovery failed: %+v", infos)
	}
	if got := PickDefault(infos); got != "z/loaded" {
		t.Fatalf("PickDefault = %q, want z/loaded", got)
	}
	for _, mi := range infos {
		if mi.ID == "z/loaded" && mi.ContextWindow != 131072 {
			t.Fatalf("context window not read: %+v", mi)
		}
	}
}

func TestDiscoverFallsBackWhenNativeMissing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v0/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":"openai-fallback","max_context_length":4096}]}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL + "/v1", HTTP: srv.Client()}
	infos, err := c.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 1 || infos[0].ID != "openai-fallback" {
		t.Fatalf("fallback discovery failed: %+v", infos)
	}
	if infos[0].ContextWindow != 4096 {
		t.Fatalf("window not parsed from fallback: %+v", infos[0])
	}
}
