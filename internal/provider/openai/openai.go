// Package openai speaks the OpenAI chat-completions protocol with
// streaming — one adapter covers LM Studio, llama.cpp, Ollama and hosted
// OpenAI-compatible endpoints.
package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jefflinse/vibe/internal/provider"
)

// Client is an OpenAI-compatible chat-completions client with streaming.
type Client struct {
	BaseURL string // e.g. http://localhost:1234/v1 (no trailing slash)
	APIKey  string // empty is fine for local servers
	Model   string
	HTTP    *http.Client // nil = sane default (no overall timeout; ctx governs)
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{}
}

// ModelInfo describes one model the server offers.
type ModelInfo struct {
	ID            string
	ContextWindow int  // 0 = unknown
	Loaded        bool // LM Studio native API reports load state
	ToolUse       bool // model advertises tool calling
	Embedding     bool // text-embedding model — never a valid chat default
}

// Discover queries the server for model metadata. It first tries LM
// Studio's native /api/v0/models (rich: load state, context window,
// capabilities), then falls back to the OpenAI-compatible /v1/models
// with embedding heuristics. Either way the result is sorted by ID.
func (c *Client) Discover(ctx context.Context) ([]ModelInfo, error) {
	if infos, err := c.listModelsNative(ctx); err == nil && len(infos) > 0 {
		return infos, nil
	}
	return c.ListModels(ctx)
}

// listModelsNative reads LM Studio's /api/v0/models, which the
// OpenAI-compatible endpoint doesn't exist at. Returns an error for any
// other server (which just means "use the fallback").
func (c *Client) listModelsNative(ctx context.Context) ([]ModelInfo, error) {
	root := strings.TrimSuffix(c.BaseURL, "/v1")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, root+"/api/v0/models", nil)
	if err != nil {
		return nil, err
	}
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("native models: %s", resp.Status)
	}
	var out struct {
		Data []struct {
			ID               string   `json:"id"`
			Type             string   `json:"type"`
			State            string   `json:"state"`
			MaxContextLength int      `json:"max_context_length"`
			Capabilities     []string `json:"capabilities"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	infos := make([]ModelInfo, 0, len(out.Data))
	for _, m := range out.Data {
		if m.ID == "" {
			continue
		}
		infos = append(infos, ModelInfo{
			ID:            m.ID,
			ContextWindow: m.MaxContextLength,
			Loaded:        m.State == "loaded",
			ToolUse:       slices.Contains(m.Capabilities, "tool_use"),
			Embedding:     m.Type == "embed",
		})
	}
	sort.Slice(infos, func(i, j int) bool { return infos[i].ID < infos[j].ID })
	return infos, nil
}

// ListModels returns the models the server offers via the
// OpenAI-compatible endpoint, sorted by ID.
func (c *Client) ListModels(ctx context.Context) ([]ModelInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/models", nil)
	if err != nil {
		return nil, err
	}
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<10))
		return nil, fmt.Errorf("openai: %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var out struct {
		Data []struct {
			ID               string `json:"id"`
			MaxContextLength int    `json:"max_context_length"`
			ContextLength    int    `json:"context_length"`
			MaxTokens        int    `json:"max_tokens"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	ids := make([]ModelInfo, 0, len(out.Data))
	for _, m := range out.Data {
		if m.ID == "" {
			continue
		}
		w := m.MaxContextLength
		if w == 0 {
			w = m.ContextLength
		}
		if w == 0 {
			w = m.MaxTokens
		}
		ids = append(ids, ModelInfo{ID: m.ID, ContextWindow: w, Embedding: looksLikeEmbedding(m.ID)})
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].ID < ids[j].ID })
	return ids, nil
}

// looksLikeEmbedding filters text-embedding/rerank models from the
// OpenAI-compatible list, where nothing else marks them — they can
// never be a valid chat default.
func looksLikeEmbedding(id string) bool {
	i := strings.ToLower(id)
	return strings.Contains(i, "embed") || strings.Contains(i, "bge-") || strings.Contains(i, "rerank")
}

// PickDefault chooses the model vibe uses when VIBE_MODEL is unset:
// the loaded tool-capable chat model if the server says one exists,
// else the alphabetically-first tool-capable chat model, else the
// first non-embedding model, else whatever is there.
func PickDefault(infos []ModelInfo) string {
	if len(infos) == 0 {
		return ""
	}
	var firstNonEmbed string
	for _, mi := range infos {
		if mi.Embedding {
			continue
		}
		if firstNonEmbed == "" {
			firstNonEmbed = mi.ID
		}
		if mi.Loaded && mi.ToolUse {
			return mi.ID
		}
	}
	for _, mi := range infos {
		if !mi.Embedding && mi.ToolUse {
			return mi.ID
		}
	}
	if firstNonEmbed != "" {
		return firstNonEmbed
	}
	return infos[0].ID
}

// ---- request wire types ----

type wireMsg struct {
	Role       string         `json:"role"`
	Content    *string        `json:"content"`
	ToolCalls  []wireToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

type wireToolCall struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Function wireFunc `json:"function"`
}

type wireFunc struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type wireTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

func buildBody(req provider.Request, model string, includeUsage bool) map[string]any {
	msgs := make([]wireMsg, 0, len(req.Messages)+1)
	if req.System != "" {
		s := req.System
		msgs = append(msgs, wireMsg{Role: "system", Content: &s})
	}
	for _, m := range req.Messages {
		w := wireMsg{Role: string(m.Role)}
		switch m.Role {
		case provider.RoleTool:
			content := m.Content
			if m.IsError && !strings.HasPrefix(content, "ERROR") {
				content = "ERROR: " + content
			}
			w.Content = &content
			w.ToolCallID = m.ToolID
		case provider.RoleAssistant:
			if m.Content != "" || len(m.ToolCalls) == 0 {
				s := m.Content
				w.Content = &s
			}
			for _, tc := range m.ToolCalls {
				w.ToolCalls = append(w.ToolCalls, wireToolCall{
					ID: tc.ID, Type: "function",
					Function: wireFunc{Name: tc.Name, Arguments: string(tc.Args)},
				})
			}
		default:
			s := m.Content
			w.Content = &s
		}
		msgs = append(msgs, w)
	}
	body := map[string]any{
		"model":    model,
		"messages": msgs,
		"stream":   true,
	}
	if includeUsage {
		body["stream_options"] = map[string]any{"include_usage": true}
	}
	if len(req.Tools) > 0 {
		tools := make([]wireTool, len(req.Tools))
		for i, t := range req.Tools {
			tools[i].Type = "function"
			tools[i].Function.Name = t.Name
			tools[i].Function.Description = t.Description
			tools[i].Function.Parameters = t.Schema
		}
		body["tools"] = tools
	}
	return body
}

// ---- response wire types ----

type sseChunk struct {
	Choices []struct {
		Delta struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Stream implements provider.Provider. Tool-call argument fragments are
// coalesced per index and emitted as complete calls; malformed argument
// JSON is wrapped (never propagated raw) so downstream marshaling is
// always safe and the tool layer can bounce the problem back to the
// model as a recoverable error.
func (c *Client) Stream(ctx context.Context, req provider.Request) iter.Seq2[provider.Chunk, error] {
	return func(yield func(provider.Chunk, error) bool) {
		resp, err := c.post(ctx, req, true)
		if err != nil {
			// Some OpenAI-compatible servers reject stream_options; retry
			// once without usage accounting rather than failing the call.
			if strings.Contains(err.Error(), "stream_options") {
				resp, err = c.post(ctx, req, false)
			}
			if err != nil {
				yield(provider.Chunk{}, err)
				return
			}
		}
		defer resp.Body.Close()

		type partial struct {
			id, name string
			args     strings.Builder
		}
		calls := map[int]*partial{}
		stop := ""
		var usage *provider.Usage

		flushCalls := func() bool {
			idxs := make([]int, 0, len(calls))
			for i := range calls {
				idxs = append(idxs, i)
			}
			sort.Ints(idxs)
			for n, i := range idxs {
				p := calls[i]
				id := p.id
				if id == "" {
					id = fmt.Sprintf("call_%d_%d", time.Now().UnixNano(), n)
				}
				tc := &provider.ToolCall{ID: id, Name: p.name, Args: safeJSON(p.args.String())}
				if !yield(provider.Chunk{Kind: provider.ChunkToolCall, ToolCall: tc}, nil) {
					return false
				}
			}
			calls = map[int]*partial{}
			return true
		}

		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 64<<10), 8<<20)
		for scanner.Scan() {
			line := scanner.Bytes()
			data, ok := bytes.CutPrefix(line, []byte("data:"))
			if !ok {
				continue // SSE comments, event: lines, blanks
			}
			data = bytes.TrimSpace(data)
			if string(data) == "[DONE]" {
				break
			}
			var ck sseChunk
			if err := json.Unmarshal(data, &ck); err != nil {
				yield(provider.Chunk{}, fmt.Errorf("openai: bad stream chunk: %w", err))
				return
			}
			if ck.Error != nil {
				yield(provider.Chunk{}, fmt.Errorf("openai: server error: %s", ck.Error.Message))
				return
			}
			if ck.Usage != nil {
				usage = &provider.Usage{InputTokens: ck.Usage.PromptTokens, OutputTokens: ck.Usage.CompletionTokens}
			}
			if len(ck.Choices) == 0 {
				continue
			}
			ch := ck.Choices[0]
			if ch.Delta.Content != "" {
				if !yield(provider.Chunk{Kind: provider.ChunkText, Text: ch.Delta.Content}, nil) {
					return
				}
			}
			for _, tc := range ch.Delta.ToolCalls {
				p := calls[tc.Index]
				if p == nil {
					p = &partial{}
					calls[tc.Index] = p
				}
				if tc.ID != "" {
					p.id = tc.ID
				}
				if tc.Function.Name != "" {
					p.name = tc.Function.Name
				}
				p.args.WriteString(tc.Function.Arguments)
			}
			if ch.FinishReason != nil && *ch.FinishReason != "" {
				stop = *ch.FinishReason
			}
		}
		if err := scanner.Err(); err != nil {
			yield(provider.Chunk{}, fmt.Errorf("openai: stream read: %w", err))
			return
		}
		if !flushCalls() {
			return
		}
		if usage != nil {
			if !yield(provider.Chunk{Kind: provider.ChunkUsage, Usage: usage}, nil) {
				return
			}
		}
		if stop == "" {
			stop = "stop"
		}
		yield(provider.Chunk{Kind: provider.ChunkStop, StopReason: stop}, nil)
	}
}

func (c *Client) post(ctx context.Context, req provider.Request, includeUsage bool) (*http.Response, error) {
	model := req.Model
	if model == "" {
		model = c.Model
	}
	if model == "" {
		return nil, fmt.Errorf("no model set — set VIBE_MODEL or point VIBE_API_BASE at a server with /models so vibe can discover one")
	}
	payload, err := json.Marshal(buildBody(req, model, includeUsage))
	if err != nil {
		return nil, err
	}
	hr, err := http.NewRequestWithContext(ctx, "POST", c.BaseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Accept", "text/event-stream")
	if c.APIKey != "" {
		hr.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	resp, err := c.httpClient().Do(hr)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		resp.Body.Close()
		return nil, fmt.Errorf("openai: %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	return resp, nil
}

// safeJSON guarantees valid JSON for tool-call arguments: valid input
// passes through; anything else is wrapped so the tool layer can reject
// it with the original text intact.
func safeJSON(s string) json.RawMessage {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return json.RawMessage(`{}`)
	}
	if json.Valid([]byte(trimmed)) {
		return json.RawMessage(trimmed)
	}
	wrapped, _ := json.Marshal(map[string]string{"_malformed": s})
	return wrapped
}
