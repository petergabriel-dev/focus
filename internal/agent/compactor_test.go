package agent

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/petergabriel-dev/focus/internal/config"
	"github.com/petergabriel-dev/focus/internal/provider"
)

type compactorMockProvider struct {
	mu    sync.Mutex
	calls []*provider.Request
}

func (m *compactorMockProvider) Stream(ctx context.Context, req *provider.Request) (*provider.Stream, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, req)

	// Determine response deterministically based on the prompt content
	var delta string
	prompt := req.Transcript[0].Content
	if strings.Contains(prompt, "Original Request") {
		delta = "Turn prefix summary text"
	} else if strings.Contains(prompt, "User request 1") {
		delta = "Compact summary of turn 1"
	} else {
		delta = "History summary text"
	}

	r := mockResponse(delta)
	body := io.NopCloser(strings.NewReader(r))
	return provider.NewStream(ctx, body), nil
}

func mockResponse(content string) string {
	return fmt.Sprintf(`data: {"type": "response.created", "response": {"id": "resp_sum"}}

data: {"type": "response.output_item.added", "item": {"type": "message"}}

data: {"type": "response.output_text.delta", "delta": %q}

data: {"type": "response.output_item.done", "item": {"type": "message"}}

data: {"type": "response.completed", "response": {"id": "resp_sum", "status": "completed"}}
`, content)
}

func TestCompactor_EstimateTokens(t *testing.T) {
	msg := Message{
		Role: "user",
		Content: []ContentPart{
			{Type: PartText, Text: "12345678"}, // 8 chars
		},
	}
	tokens := EstimateMessageTokens(msg)
	if tokens != 2 { // 8/4 = 2
		t.Errorf("expected 2 tokens, got %d", tokens)
	}

	msgTool := Message{
		Role: "assistant",
		Content: []ContentPart{
			{
				Type: PartToolCall,
				ToolCall: &AgentToolCall{
					Name:      "read",
					Arguments: `{"path":"/file.txt"}`, // 4 + 20 = 24 chars
				},
			},
		},
	}
	tokensTool := EstimateMessageTokens(msgTool)
	if tokensTool != 6 { // (24 + 3) / 4 = 6
		t.Errorf("expected 6 tokens, got %d", tokensTool)
	}
}

func TestCompactor_NeverSplitToolCall(t *testing.T) {
	// Setup history: user msg -> assistant msg (toolCall) -> toolResult msg -> assistant msg
	messages := []Message{
		{ID: "msg_1", Role: "user", Content: []ContentPart{{Type: PartText, Text: "hello"}}},
		{ID: "msg_2", Role: "assistant", Content: []ContentPart{
			{Type: PartToolCall, ToolCall: &AgentToolCall{Name: "read", Arguments: `{"path":"a"}`}},
		}},
		{ID: "msg_3", Role: "toolResult", Content: []ContentPart{
			{Type: PartToolResult, ToolResult: &AgentToolResult{Name: "read", Content: "output"}},
		}},
		{ID: "msg_4", Role: "assistant", Content: []ContentPart{{Type: PartText, Text: "done"}}},
	}

	// If we set keepRecentTokens to 2 tokens, it wants to keep only msg_4.
	firstKept, turnStart, isSplit := findCutPoint(messages, 2)
	if firstKept != 3 {
		t.Errorf("expected firstKept to be 3, got %d", firstKept)
	}
	if !isSplit {
		t.Errorf("expected isSplit to be true (since cut is assistant msg_4)")
	}
	if turnStart != 0 {
		t.Errorf("expected turnStart to be 0 (user msg_1), got %d", turnStart)
	}

	// If keepRecentTokens is 5 tokens, it wants to keep msg_3 too.
	// But msg_3 is toolResult (invalid), so it should fall back to cutting at msg_2 (assistant).
	firstKept, turnStart, isSplit = findCutPoint(messages, 5)
	if firstKept != 1 {
		t.Errorf("expected firstKept to be 1, got %d", firstKept)
	}
	if !isSplit {
		t.Errorf("expected isSplit to be true")
	}
	if turnStart != 0 {
		t.Errorf("expected turnStart to be 0 (user msg_1), got %d", turnStart)
	}
}

func TestCompactor_NormalCompaction(t *testing.T) {
	ctx := context.Background()
	store := NewMemorySessionStore()

	// Append some nodes:
	// msg_1 (user) -> msg_2 (assistant) -> msg_3 (user) -> msg_4 (assistant)
	nodes := []Message{
		{ID: "msg_1", ParentID: "", TurnID: "t1", Role: "user", Content: []ContentPart{{Type: PartText, Text: "User request 1"}}},
		{ID: "msg_2", ParentID: "msg_1", TurnID: "t1", Role: "assistant", Content: []ContentPart{{Type: PartText, Text: "Assistant response 1"}}},
		{ID: "msg_3", ParentID: "msg_2", TurnID: "t2", Role: "user", Content: []ContentPart{{Type: PartText, Text: "User request 2"}}},
		{ID: "msg_4", ParentID: "msg_3", TurnID: "t2", Role: "assistant", Content: []ContentPart{{Type: PartText, Text: "Assistant response 2"}}},
	}
	for _, n := range nodes {
		_ = store.AppendNode(n)
	}
	_ = store.UpdateHead("main", "msg_4")

	prov := &compactorMockProvider{}

	settings := config.CompactionSettings{
		Enabled:          true,
		ReserveTokens:    1000,
		KeepRecentTokens: 6, // Cut lands exactly on msg_3 (user)
	}

	clockVal := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	fakeClock := func() time.Time { return clockVal }
	fakeIDGen := func() string { return "msg_compact_node" }

	model := provider.Model{
		ID:            "gpt-5.4",
		ContextWindow: 1000000,
	}

	err := Compact(ctx, prov, store, "main", settings, model, "Focus on files", fakeIDGen, fakeClock)
	if err != nil {
		t.Fatalf("Compact failed: %v", err)
	}

	// Verify compaction node was appended
	rawCtx, err := store.LoadRawBranchContext("main")
	if err != nil {
		t.Fatalf("LoadRawBranchContext failed: %v", err)
	}

	lastNode := rawCtx[len(rawCtx)-1]
	if lastNode.Role != RoleCompaction {
		t.Fatalf("expected role compaction, got %s", lastNode.Role)
	}
	if lastNode.FirstKeptNodeID != "msg_3" {
		t.Errorf("expected FirstKeptNodeID msg_3, got %s", lastNode.FirstKeptNodeID)
	}
	if !strings.Contains(lastNode.Summary, "Compact summary of turn 1") {
		t.Errorf("expected summary to contain LLM response, got: %s", lastNode.Summary)
	}

	// Verify reconstructed context
	reconCtx, err := store.LoadBranchContext("main")
	if err != nil {
		t.Fatalf("LoadBranchContext failed: %v", err)
	}

	// Expected: summary -> msg_3 -> msg_4
	if len(reconCtx) != 3 {
		t.Fatalf("expected context length 3, got %d", len(reconCtx))
	}
	if reconCtx[0].Role != "system" || !strings.Contains(reconCtx[0].Content[0].Text, "Compact summary of turn 1") {
		t.Errorf("expected summary system message first, got: %+v", reconCtx[0])
	}
	if reconCtx[1].ID != "msg_3" {
		t.Errorf("expected msg_3, got: %s", reconCtx[1].ID)
	}
	if reconCtx[2].ID != "msg_4" {
		t.Errorf("expected msg_4, got: %s", reconCtx[2].ID)
	}
}

func TestCompactor_SplitTurnCompaction(t *testing.T) {
	ctx := context.Background()
	store := NewMemorySessionStore()

	// Setup nodes: user msg_1 -> assistant msg_2 (with tool call) -> user msg_3 -> assistant msg_4 -> toolResult msg_5 -> assistant msg_6
	// Put a tool call in msg_2 so it is part of the summarized history
	nodes := []Message{
		{ID: "msg_1", ParentID: "", TurnID: "t1", Role: "user", Content: []ContentPart{{Type: PartText, Text: "Initial request"}}},
		{ID: "msg_2", ParentID: "msg_1", TurnID: "t1", Role: "assistant", Content: []ContentPart{
			{Type: PartText, Text: "Initial response"},
			{Type: PartToolCall, ToolCall: &AgentToolCall{Name: "read", Arguments: `{"path":"file1.txt"}`}},
		}},
		{ID: "msg_3", ParentID: "msg_2", TurnID: "t2", Role: "user", Content: []ContentPart{{Type: PartText, Text: "Turn 2 request"}}},
		{ID: "msg_4", ParentID: "msg_3", TurnID: "t2", Role: "assistant", Content: []ContentPart{
			{Type: PartText, Text: "Turn 2 response text"},
		}},
		{ID: "msg_5", ParentID: "msg_4", TurnID: "t2", Role: "toolResult", Content: []ContentPart{
			{Type: PartToolResult, ToolResult: &AgentToolResult{Name: "read", Content: "file content"}},
		}},
		{ID: "msg_6", ParentID: "msg_5", TurnID: "t2", Role: "assistant", Content: []ContentPart{{Type: PartText, Text: "Turn 2 completion"}}},
	}
	for _, n := range nodes {
		_ = store.AppendNode(n)
	}
	_ = store.UpdateHead("main", "msg_6")

	prov := &compactorMockProvider{}

	settings := config.CompactionSettings{
		Enabled:          true,
		ReserveTokens:    1000,
		KeepRecentTokens: 10, // Will cut at msg_4 (index 3) and split turn 2
	}

	clockVal := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	fakeClock := func() time.Time { return clockVal }
	fakeIDGen := func() string { return "msg_compact_node_split" }

	model := provider.Model{
		ID:            "gpt-5.4",
		ContextWindow: 1000000,
	}

	err := Compact(ctx, prov, store, "main", settings, model, "", fakeIDGen, fakeClock)
	if err != nil {
		t.Fatalf("Compact failed: %v", err)
	}

	// Verify compaction node
	rawCtx, err := store.LoadRawBranchContext("main")
	if err != nil {
		t.Fatalf("LoadRawBranchContext failed: %v", err)
	}

	lastNode := rawCtx[len(rawCtx)-1]
	if lastNode.Role != RoleCompaction {
		t.Fatalf("expected role compaction, got %s", lastNode.Role)
	}
	if lastNode.FirstKeptNodeID != "msg_4" {
		t.Errorf("expected FirstKeptNodeID msg_4, got %s", lastNode.FirstKeptNodeID)
	}

	// Check summary content: should contain both history and turn prefix summaries
	if !strings.Contains(lastNode.Summary, "History summary text") {
		t.Errorf("expected summary to contain history summary, got: %s", lastNode.Summary)
	}
	if !strings.Contains(lastNode.Summary, "Turn prefix summary text") {
		t.Errorf("expected summary to contain turn prefix summary, got: %s", lastNode.Summary)
	}
	// Verify that it extracted read files
	if !strings.Contains(lastNode.Summary, "<read-files>\nfile1.txt\n</read-files>") {
		t.Errorf("expected summary to contain file ops read-files tag, got: %s", lastNode.Summary)
	}
}
