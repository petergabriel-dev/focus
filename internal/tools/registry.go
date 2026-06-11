package tools

import (
	"context"
	"fmt"
)

// Registry maps tool names to Tool implementations and handles tool dispatch.
type Registry struct {
	tools map[string]Tool
	names []string // Preserves registration order
}

// NewRegistry constructs a new Tool Registry with the given tools.
func NewRegistry(tools ...Tool) *Registry {
	r := &Registry{
		tools: make(map[string]Tool),
		names: make([]string, 0, len(tools)),
	}
	for _, t := range tools {
		name := t.Definition().Name
		r.tools[name] = t
		r.names = append(r.names, name)
	}
	return r
}

// Definitions returns the definitions of all registered tools.
func (r *Registry) Definitions() []ToolDefinition {
	defs := make([]ToolDefinition, 0, len(r.names))
	for _, name := range r.names {
		defs = append(defs, r.tools[name].Definition())
	}
	return defs
}

// Run executes the requested tool call or returns an error ToolResult if unknown.
func (r *Registry) Run(ctx context.Context, call Call) ToolResult {
	tool, exists := r.tools[call.Name]
	if !exists {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: fmt.Sprintf("unknown_tool: tool %q is not registered", call.Name),
		}
	}
	return tool.Run(ctx, call)
}
