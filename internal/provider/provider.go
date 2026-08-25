// Package provider is vibe's model-vendor seam: adapters normalize each
// vendor's streaming/tool-call shape into one Chunk stream. Nothing above
// this line may depend on a specific vendor.
package provider

import (
	"context"
	"encoding/json"
	"iter"
)

// Role is a conversation role.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// Message is one turn in vendor-neutral form.
type Message struct {
	Role      Role
	Content   string
	ToolCalls []ToolCall
	ToolID    string
	IsError   bool
}

// ToolCall is a model-requested tool invocation. Args is always valid JSON.
type ToolCall struct {
	ID   string
	Name string
	Args json.RawMessage
}

// ToolDef describes a tool offered to the model.
type ToolDef struct {
	Name        string
	Description string
	Schema      json.RawMessage
}

// Request is one inference call.
type Request struct {
	Model    string
	System   string
	Messages []Message
	Tools    []ToolDef
}

// Usage is the vendor-reported token accounting for one call.
type Usage struct {
	InputTokens  int
	OutputTokens int
}

// ChunkKind discriminates stream chunks.
type ChunkKind int

const (
	ChunkText     ChunkKind = iota + 1 // delta of assistant text
	ChunkToolCall                      // one COMPLETE tool call (adapters coalesce deltas)
	ChunkStop                          // terminal; StopReason is set
	ChunkUsage                         // token usage (typically once, at end)
)

// Chunk is one element of a model stream.
type Chunk struct {
	Kind       ChunkKind
	Text       string
	ToolCall   *ToolCall
	StopReason string
	Usage      *Usage
}

// Provider streams model output. Errors are delivered in-stream; after a
// non-nil error the sequence ends. A stream with no error always ends with
// a ChunkStop.
type Provider interface {
	Stream(ctx context.Context, req Request) iter.Seq2[Chunk, error]
}
