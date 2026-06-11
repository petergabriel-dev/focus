package tools

import (
	"context"
)

// ToolDefinition represents a provider-neutral definition of a tool.
type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// Call represents a tool call requested by the model.
type Call struct {
	ID        string `json:"callId"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"` // JSON arguments string
}

// ToolResult represents a provider-neutral result returned by a tool execution.
type ToolResult struct {
	CallID   string         `json:"callId"`
	Name     string         `json:"name"`
	IsError  bool           `json:"isError"`
	Content  string         `json:"content"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// Tool is the interface that all Focus tools must implement.
type Tool interface {
	Definition() ToolDefinition
	Run(ctx context.Context, call Call) ToolResult
}
