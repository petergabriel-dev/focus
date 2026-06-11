package tools

import (
	"context"
	"strings"
	"testing"
)

type mockTool struct {
	name string
}

func (m *mockTool) Definition() ToolDefinition {
	return ToolDefinition{
		Name:        m.name,
		Description: "Mock description",
		InputSchema: map[string]any{"type": "object"},
	}
}

func (m *mockTool) Run(ctx context.Context, call Call) ToolResult {
	return ToolResult{
		CallID:  call.ID,
		Name:    call.Name,
		IsError: false,
		Content: "mock ran: " + call.Arguments,
	}
}

func TestRegistry(t *testing.T) {
	t1 := &mockTool{name: "tool1"}
	t2 := &mockTool{name: "tool2"}

	r := NewRegistry(t1, t2)

	// Test Definitions
	defs := r.Definitions()
	if len(defs) != 2 {
		t.Fatalf("expected 2 definitions, got %d", len(defs))
	}
	if defs[0].Name != "tool1" || defs[1].Name != "tool2" {
		t.Errorf("incorrect definitions: %+v", defs)
	}

	// Test Running a registered tool
	res := r.Run(context.Background(), Call{
		ID:        "call-1",
		Name:      "tool1",
		Arguments: `{"arg": 1}`,
	})
	if res.IsError {
		t.Errorf("expected no error, got error result: %+v", res)
	}
	if res.Content != `mock ran: {"arg": 1}` {
		t.Errorf("unexpected content: %q", res.Content)
	}

	// Test Running an unknown tool
	resUnknown := r.Run(context.Background(), Call{
		ID:        "call-2",
		Name:      "unknown",
		Arguments: `{}`,
	})
	if !resUnknown.IsError {
		t.Error("expected error for unknown tool, got success")
	}
	if !strings.Contains(resUnknown.Content, "unknown_tool") {
		t.Errorf("expected unknown_tool category in error, got: %q", resUnknown.Content)
	}
}
