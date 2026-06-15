package agent

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/petergabriel-dev/focus/internal/provider"
	"github.com/petergabriel-dev/focus/internal/tools"
)

type mockProvider struct {
	mu       sync.Mutex
	fixtures []string
	calls    []*provider.Request
	idx      int
}

func (m *mockProvider) Stream(ctx context.Context, req *provider.Request) (*provider.Stream, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, req)
	if m.idx >= len(m.fixtures) {
		return nil, errors.New("no mock stream configured")
	}
	fixture := m.fixtures[m.idx]
	m.idx++
	body := io.NopCloser(strings.NewReader(fixture))
	return provider.NewStream(ctx, body), nil
}

type mockToolRegistry struct {
	mu      sync.Mutex
	results map[string]tools.ToolResult
	calls   []tools.Call
	onRun   func(call tools.Call)
}

func (m *mockToolRegistry) Definitions() []tools.ToolDefinition {
	return []tools.ToolDefinition{
		{Name: "read", Description: "read file", InputSchema: map[string]any{"type": "object"}},
		{Name: "write", Description: "write file", InputSchema: map[string]any{"type": "object"}},
		{Name: "edit", Description: "edit file", InputSchema: map[string]any{"type": "object"}},
	}
}

func (m *mockToolRegistry) Run(ctx context.Context, call tools.Call) tools.ToolResult {
	m.mu.Lock()
	m.calls = append(m.calls, call)
	res, exists := m.results[call.Name]
	onRun := m.onRun
	m.mu.Unlock()

	if onRun != nil {
		onRun(call)
	}

	if exists {
		res.CallID = call.ID
		res.Name = call.Name
		return res
	}

	return tools.ToolResult{
		CallID:  call.ID,
		Name:    call.Name,
		IsError: true,
		Content: "mock error",
	}
}

type mockEventSink struct {
	mu     sync.Mutex
	events []AgentEvent
}

func (s *mockEventSink) Emit(ev AgentEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, ev)
}

func TestStopNoTools(t *testing.T) {
	fixture := `data: {"type": "response.created", "response": {"id": "resp_1"}}

data: {"type": "response.output_item.added", "item": {"type": "message"}}

data: {"type": "response.output_text.delta", "delta": "hello developer"}

data: {"type": "response.output_item.done", "item": {"type": "message"}}

data: {"type": "response.completed", "response": {"id": "resp_1", "status": "completed"}}
`
	prov := &mockProvider{
		fixtures: []string{fixture},
	}
	reg := &mockToolRegistry{}
	store := NewMemorySessionStore()
	sink := &mockEventSink{}
	prompt := NewDefaultSystemPromptSource()

	agent := NewAgent(prov, reg, store, prompt, sink, nil, nil)

	err := agent.Run(context.Background(), "main", "hi", 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	ctx, _ := store.LoadBranchContext("main")
	if len(ctx) != 2 {
		t.Fatalf("expected 2 messages (user + assistant), got %d", len(ctx))
	}
	if ctx[0].Role != "user" || ctx[1].Role != "assistant" {
		t.Errorf("unexpected roles: %s, %s", ctx[0].Role, ctx[1].Role)
	}
	if ctx[1].StopReason != provider.StopReasonStop {
		t.Errorf("expected StopReasonStop, got %q", ctx[1].StopReason)
	}
}

func TestToolUseSuccess(t *testing.T) {
	fixture1 := `data: {"type": "response.created", "response": {"id": "resp_1"}}

data: {"type": "response.output_item.added", "item": {"id": "call_1", "type": "function_call", "name": "read"}}

data: {"type": "response.function_call_arguments.delta", "call_id": "call_1", "delta": "{\"path\":\"a.go\"}"}

data: {"type": "response.output_item.done", "item": {"id": "call_1", "type": "function_call"}}

data: {"type": "response.completed", "response": {"id": "resp_1", "status": "completed"}}
`
	fixture2 := `data: {"type": "response.created", "response": {"id": "resp_2"}}

data: {"type": "response.output_item.added", "item": {"type": "message"}}

data: {"type": "response.output_text.delta", "delta": "read successfully"}

data: {"type": "response.output_item.done", "item": {"type": "message"}}

data: {"type": "response.completed", "response": {"id": "resp_2", "status": "completed"}}
`
	prov := &mockProvider{
		fixtures: []string{fixture1, fixture2},
	}
	reg := &mockToolRegistry{
		results: map[string]tools.ToolResult{
			"read": {IsError: false, Content: "file content"},
		},
	}
	store := NewMemorySessionStore()
	sink := &mockEventSink{}
	prompt := NewDefaultSystemPromptSource()

	agent := NewAgent(prov, reg, store, prompt, sink, nil, nil)

	err := agent.Run(context.Background(), "main", "inspect file", 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	ctx, _ := store.LoadBranchContext("main")
	if len(ctx) != 4 {
		t.Fatalf("expected 4 messages, got %d", len(ctx))
	}
	if ctx[0].Role != "user" || ctx[1].Role != "assistant" || ctx[2].Role != "toolResult" || ctx[3].Role != "assistant" {
		t.Errorf("unexpected sequence: %s, %s, %s, %s", ctx[0].Role, ctx[1].Role, ctx[2].Role, ctx[3].Role)
	}
}

func TestToolCallsDeterministicOrder(t *testing.T) {
	fixture := `data: {"type": "response.created", "response": {"id": "resp_1"}}

data: {"type": "response.output_item.added", "item": {"id": "call_r", "type": "function_call", "name": "read"}}

data: {"type": "response.output_item.done", "item": {"id": "call_r", "type": "function_call"}}

data: {"type": "response.output_item.added", "item": {"id": "call_w", "type": "function_call", "name": "write"}}

data: {"type": "response.output_item.done", "item": {"id": "call_w", "type": "function_call"}}

data: {"type": "response.output_item.added", "item": {"id": "call_e", "type": "function_call", "name": "edit"}}

data: {"type": "response.output_item.done", "item": {"id": "call_e", "type": "function_call"}}

data: {"type": "response.completed", "response": {"id": "resp_1", "status": "completed"}}
`
	prov := &mockProvider{
		fixtures: []string{fixture},
	}

	reg := &mockToolRegistry{
		results: map[string]tools.ToolResult{
			"read":  {IsError: false, Content: "read done"},
			"write": {IsError: false, Content: "write done"},
			"edit":  {IsError: false, Content: "edit done"},
		},
		onRun: func(call tools.Call) {
			if call.Name == "read" {
				time.Sleep(20 * time.Millisecond)
			} else if call.Name == "write" {
				time.Sleep(5 * time.Millisecond)
			}
		},
	}
	store := NewMemorySessionStore()
	sink := &mockEventSink{}
	prompt := NewDefaultSystemPromptSource()

	agent := NewAgent(prov, reg, store, prompt, sink, nil, nil)

	_ = agent.Run(context.Background(), "main", "do files", 5)

	ctx, _ := store.LoadBranchContext("main")
	if len(ctx) != 5 {
		t.Fatalf("expected 5 messages, got %d", len(ctx))
	}

	r0 := ctx[2].Content[0].ToolResult.Name
	r1 := ctx[3].Content[0].ToolResult.Name
	r2 := ctx[4].Content[0].ToolResult.Name

	if r0 != "read" || r1 != "write" || r2 != "edit" {
		t.Errorf("expected result append order: read, write, edit; got %s, %s, %s", r0, r1, r2)
	}
}

func TestUnknownToolError(t *testing.T) {
	fixture1 := `data: {"type": "response.created", "response": {"id": "resp_1"}}

data: {"type": "response.output_item.added", "item": {"id": "call_u", "type": "function_call", "name": "unknown_tool"}}

data: {"type": "response.output_item.done", "item": {"id": "call_u", "type": "function_call"}}

data: {"type": "response.completed", "response": {"id": "resp_1", "status": "completed"}}
`
	fixture2 := `data: {"type": "response.created", "response": {"id": "resp_2"}}

data: {"type": "response.completed", "response": {"id": "resp_2", "status": "completed"}}
`
	prov := &mockProvider{
		fixtures: []string{fixture1, fixture2},
	}
	reg := tools.NewRegistry()
	store := NewMemorySessionStore()
	sink := &mockEventSink{}
	prompt := NewDefaultSystemPromptSource()

	agent := NewAgent(prov, reg, store, prompt, sink, nil, nil)

	_ = agent.Run(context.Background(), "main", "call unknown", 5)

	ctx, _ := store.LoadBranchContext("main")
	if len(ctx) < 3 {
		t.Fatalf("expected at least 3 messages, got %d", len(ctx))
	}
	toolResultMsg := ctx[2]
	if toolResultMsg.Role != "toolResult" {
		t.Fatalf("expected role toolResult, got %s", toolResultMsg.Role)
	}
	resPart := toolResultMsg.Content[0].ToolResult
	if !resPart.IsError {
		t.Error("expected tool result error, got success")
	}
	if !strings.Contains(resPart.Content, "unknown_tool") {
		t.Errorf("expected unknown_tool error string, got %q", resPart.Content)
	}
}

type cancelMockProvider struct {
	pr io.ReadCloser
}

func (m *cancelMockProvider) Stream(ctx context.Context, req *provider.Request) (*provider.Stream, error) {
	return provider.NewStream(ctx, m.pr), nil
}

func TestCancelDuringStreaming(t *testing.T) {
	pr, pw := io.Pipe()
	prov := &cancelMockProvider{pr: pr}
	reg := &mockToolRegistry{}
	store := NewMemorySessionStore()
	sink := &mockEventSink{}
	prompt := NewDefaultSystemPromptSource()

	agent := NewAgent(prov, reg, store, prompt, sink, nil, nil)

	ctx, cancel := context.WithCancel(context.Background())

	go func() {
		// Emit initial event, then cancel context
		_, _ = pw.Write([]byte("data: {\"type\": \"response.created\", \"response\": {\"id\": \"resp_1\"}}\n\n"))
		time.Sleep(10 * time.Millisecond)
		cancel()
		_ = pw.Close()
	}()

	err := agent.Run(ctx, "main", "hello", 5)
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled error, got %v", err)
	}

	msgs, _ := store.LoadBranchContext("main")
	if len(msgs) == 2 {
		asst := msgs[1]
		if asst.Status != StatusAborted {
			t.Errorf("expected assistant status to be Aborted, got %v", asst.Status)
		}
	}
}

func TestCancelDuringToolExec(t *testing.T) {
	fixture1 := `data: {"type": "response.created", "response": {"id": "resp_1"}}

data: {"type": "response.output_item.added", "item": {"id": "call_1", "type": "function_call", "name": "read"}}

data: {"type": "response.output_item.done", "item": {"id": "call_1", "type": "function_call"}}

data: {"type": "response.completed", "response": {"id": "resp_1", "status": "completed"}}
`
	prov := &mockProvider{
		fixtures: []string{fixture1},
	}

	ctx, cancel := context.WithCancel(context.Background())

	reg := &mockToolRegistry{
		results: map[string]tools.ToolResult{
			"read": {IsError: false, Content: "delayed read"},
		},
		onRun: func(call tools.Call) {
			cancel()
			time.Sleep(15 * time.Millisecond)
		},
	}
	store := NewMemorySessionStore()
	sink := &mockEventSink{}
	prompt := NewDefaultSystemPromptSource()

	agent := NewAgent(prov, reg, store, prompt, sink, nil, nil)

	err := agent.Run(ctx, "main", "slow read", 5)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got %v", err)
	}
}

func TestStepCapReached(t *testing.T) {
	fixture := `data: {"type": "response.created", "response": {"id": "resp_1"}}

data: {"type": "response.output_item.added", "item": {"id": "call_w", "type": "function_call", "name": "write"}}

data: {"type": "response.output_item.done", "item": {"id": "call_w", "type": "function_call"}}

data: {"type": "response.completed", "response": {"id": "resp_1", "status": "completed"}}
`

	prov := &mockProvider{
		fixtures: []string{fixture, fixture, fixture},
	}
	reg := &mockToolRegistry{
		results: map[string]tools.ToolResult{
			"write": {IsError: false, Content: "wrote file"},
		},
	}
	store := NewMemorySessionStore()
	sink := &mockEventSink{}
	prompt := NewDefaultSystemPromptSource()

	agent := NewAgent(prov, reg, store, prompt, sink, nil, nil)

	err := agent.Run(context.Background(), "main", "loop write", 2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	capReached := false
	sink.mu.Lock()
	for _, ev := range sink.events {
		if ev.Type == "step_cap_reached" {
			capReached = true
		}
	}
	sink.mu.Unlock()

	if !capReached {
		t.Error("expected step_cap_reached event to be emitted")
	}
}

func TestProviderUsageLimits(t *testing.T) {
	fixture := `data: {"type": "error", "message": "You have hit your ChatGPT usage limit", "code": "usage_limit_reached"}
`
	prov := &mockProvider{
		fixtures: []string{fixture},
	}
	reg := &mockToolRegistry{}
	store := NewMemorySessionStore()
	sink := &mockEventSink{}
	prompt := NewDefaultSystemPromptSource()

	agent := NewAgent(prov, reg, store, prompt, sink, nil, nil)

	err := agent.Run(context.Background(), "main", "hi", 5)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "usage limit") {
		t.Errorf("expected usage limit error, got %v", err)
	}
}

func TestSessionAppendFailure(t *testing.T) {
	fixture := `data: {"type": "response.created", "response": {"id": "resp_1"}}

data: {"type": "response.completed", "response": {"id": "resp_1", "status": "completed"}}
`
	prov := &mockProvider{
		fixtures: []string{fixture},
	}
	reg := &mockToolRegistry{}
	store := &failingStore{}
	sink := &mockEventSink{}
	prompt := NewDefaultSystemPromptSource()

	agent := NewAgent(prov, reg, store, prompt, sink, nil, nil)

	err := agent.Run(context.Background(), "main", "fail me", 5)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "forced append error") {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestProviderLengthLimit(t *testing.T) {
	fixture := `data: {"type": "response.created", "response": {"id": "resp_1"}}

data: {"type": "response.completed", "response": {"id": "resp_1", "status": "incomplete"}}
`
	prov := &mockProvider{
		fixtures: []string{fixture},
	}
	reg := &mockToolRegistry{}
	store := NewMemorySessionStore()
	sink := &mockEventSink{}
	prompt := NewDefaultSystemPromptSource()

	agent := NewAgent(prov, reg, store, prompt, sink, nil, nil)

	err := agent.Run(context.Background(), "main", "incomplete prompt", 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	ctx, _ := store.LoadBranchContext("main")
	if len(ctx) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(ctx))
	}
	asst := ctx[1]
	if asst.StopReason != provider.StopReasonLength {
		t.Errorf("expected StopReasonLength, got %q", asst.StopReason)
	}

	lengthEmitted := false
	sink.mu.Lock()
	for _, ev := range sink.events {
		if ev.Type == "length_reached" {
			lengthEmitted = true
		}
	}
	sink.mu.Unlock()

	if !lengthEmitted {
		t.Error("expected length_reached event to be emitted")
	}
}

var idCounter int64

func uniqueIDGen() string {
	val := atomic.AddInt64(&idCounter, 1)
	return hex.EncodeToString([]byte{byte(val)})
}

type failingStore struct{}

func (f *failingStore) AppendNode(node Message) error {
	return errors.New("forced append error")
}

func (f *failingStore) LoadBranchContext(branchID string) ([]Message, error) {
	return nil, nil
}

func (f *failingStore) LoadRawBranchContext(branchID string) ([]Message, error) {
	return nil, nil
}

func (f *failingStore) UpdateHead(branchID string, nodeID string) error {
	return nil
}

type failingErrorPathStore struct {
	SessionStore
}

func (s *failingErrorPathStore) AppendNode(node Message) error {
	if node.Role == "assistant" {
		return errors.New("forced append error")
	}
	return s.SessionStore.AppendNode(node)
}

func TestAgentLoop_HardenErrorPaths(t *testing.T) {
	fixture := `data: {"type": "error", "message": "Usage limit exceeded", "code": "usage_limit_reached"}
`
	prov := &mockProvider{
		fixtures: []string{fixture},
	}
	reg := &mockToolRegistry{}
	store := &failingErrorPathStore{SessionStore: NewMemorySessionStore()}
	sink := &mockEventSink{}
	prompt := NewDefaultSystemPromptSource()

	agent := NewAgent(prov, reg, store, prompt, sink, nil, nil)

	err := agent.Run(context.Background(), "main", "hello", 5)
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	if !strings.Contains(err.Error(), "Usage limit exceeded") {
		t.Errorf("expected original error not to be masked, got: %v", err)
	}

	foundPersistenceFailure := false
	sink.mu.Lock()
	for _, ev := range sink.events {
		if ev.Type == "error" && strings.Contains(ev.Payload.(string), "persistence failure: forced append error") {
			foundPersistenceFailure = true
		}
	}
	sink.mu.Unlock()

	if !foundPersistenceFailure {
		t.Error("expected persistence failure to be reported to the event sink")
	}
}

func TestAgentLoop_HardenAbortPath(t *testing.T) {
	pr, pw := io.Pipe()
	prov := &cancelMockProvider{pr: pr}
	reg := &mockToolRegistry{}
	store := &failingErrorPathStore{SessionStore: NewMemorySessionStore()}
	sink := &mockEventSink{}
	prompt := NewDefaultSystemPromptSource()

	agent := NewAgent(prov, reg, store, prompt, sink, nil, nil)

	ctx, cancel := context.WithCancel(context.Background())

	go func() {
		_, _ = pw.Write([]byte("data: {\"type\": \"response.created\", \"response\": {\"id\": \"resp_1\"}}\n\n"))
		time.Sleep(10 * time.Millisecond)
		cancel()
		_ = pw.Close()
	}()

	err := agent.Run(ctx, "main", "hello", 5)
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got %v", err)
	}

	foundPersistenceFailure := false
	sink.mu.Lock()
	for _, ev := range sink.events {
		if ev.Type == "error" && strings.Contains(ev.Payload.(string), "persistence failure: forced append error") {
			foundPersistenceFailure = true
		}
	}
	sink.mu.Unlock()

	if !foundPersistenceFailure {
		t.Error("expected persistence failure on abort path to be reported to the event sink")
	}
}

func TestAgentThinkingAndToolResultEvents(t *testing.T) {
	fixture1 := `data: {"type": "response.created", "response": {"id": "resp_thinking"}}

data: {"type": "response.reasoning_summary_part.added"}

data: {"type": "response.reasoning_summary_text.delta", "delta": "analysing requirements"}

data: {"type": "response.reasoning_summary_part.done"}

data: {"type": "response.output_item.added", "item": {"id": "call_t1", "type": "function_call", "name": "read"}}

data: {"type": "response.output_item.done", "item": {"id": "call_t1", "type": "function_call"}}

data: {"type": "response.completed", "response": {"id": "resp_thinking", "status": "completed"}}
`
	fixture2 := `data: {"type": "response.created", "response": {"id": "resp_done"}}

data: {"type": "response.output_item.added", "item": {"type": "message"}}

data: {"type": "response.output_text.delta", "delta": "done"}

data: {"type": "response.output_item.done", "item": {"type": "message"}}

data: {"type": "response.completed", "response": {"id": "resp_done", "status": "completed"}}
`

	prov := &mockProvider{
		fixtures: []string{fixture1, fixture2},
	}
	reg := &mockToolRegistry{
		results: map[string]tools.ToolResult{
			"read": {IsError: false, Content: "some content"},
		},
	}
	store := NewMemorySessionStore()
	sink := &mockEventSink{}
	prompt := NewDefaultSystemPromptSource()

	agent := NewAgent(prov, reg, store, prompt, sink, nil, nil)

	err := agent.Run(context.Background(), "main", "start", 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	ctxMsg, _ := store.LoadBranchContext("main")
	if len(ctxMsg) < 4 {
		t.Fatalf("Expected at least 4 messages in history, got %d", len(ctxMsg))
	}

	asstMsg1 := ctxMsg[1]
	if asstMsg1.Role != "assistant" {
		t.Fatalf("Expected second message to be assistant, got %s", asstMsg1.Role)
	}

	var foundThinking bool
	var thinkingContent string
	for _, p := range asstMsg1.Content {
		if p.Type == PartThinking {
			foundThinking = true
			thinkingContent = p.Text
		}
	}
	if !foundThinking {
		t.Error("Expected to find PartThinking part in assistant message content")
	}
	if thinkingContent != "analysing requirements" {
		t.Errorf("Expected thinking content to be 'analysing requirements', got %q", thinkingContent)
	}

	var foundToolResultEvent bool
	var emittedToolResult AgentToolResult
	sink.mu.Lock()
	for _, ev := range sink.events {
		if ev.Type == "tool_result" {
			foundToolResultEvent = true
			emittedToolResult = ev.Payload.(AgentToolResult)
		}
	}
	sink.mu.Unlock()

	if !foundToolResultEvent {
		t.Error("Expected to find tool_result event emitted to event sink")
	}
	if emittedToolResult.Name != "read" || emittedToolResult.Content != "some content" {
		t.Errorf("Unexpected emitted tool result: %+v", emittedToolResult)
	}

	providerTranscript := toProviderTranscript(ctxMsg)
	for _, pm := range providerTranscript {
		if strings.Contains(pm.Content, "analysing requirements") {
			t.Errorf("Expected provider transcript message to NOT contain thinking content, but got: %q", pm.Content)
		}
	}
}

func TestAgentReasoningEffort(t *testing.T) {
	fixture := `data: {"type": "response.created", "response": {"id": "resp_1"}}

data: {"type": "response.output_item.added", "item": {"type": "message"}}

data: {"type": "response.output_text.delta", "delta": "hello"}

data: {"type": "response.output_item.done", "item": {"type": "message"}}

data: {"type": "response.completed", "response": {"id": "resp_1", "status": "completed"}}
`
	prov := &mockProvider{
		fixtures: []string{fixture},
	}
	reg := &mockToolRegistry{}
	store := NewMemorySessionStore()
	sink := &mockEventSink{}
	prompt := NewDefaultSystemPromptSource()

	agent := NewAgent(prov, reg, store, prompt, sink, nil, nil)
	agent.ReasoningEffort = provider.ThinkingLevelLow

	err := agent.Run(context.Background(), "main", "hello", 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	prov.mu.Lock()
	defer prov.mu.Unlock()
	if len(prov.calls) != 1 {
		t.Fatalf("expected 1 call to provider, got %d", len(prov.calls))
	}
	if prov.calls[0].ReasoningEffort != provider.ThinkingLevelLow {
		t.Errorf("expected provider Request.ReasoningEffort to be 'low', got %q", prov.calls[0].ReasoningEffort)
	}
}

func TestAgent_AutoCompaction(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-agent-autocompact-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	t.Setenv("XDG_CONFIG_HOME", tempDir)

	// Setup settings file with compaction enabled
	configDir := filepath.Join(tempDir, "focus")
	if err := os.MkdirAll(configDir, 0755); err != nil {
		t.Fatalf("failed to create config dir: %v", err)
	}
	settingsPath := filepath.Join(configDir, "settings.json")
	settingsData := `{
		"compaction": {
			"enabled": true,
			"reserveTokens": 1000,
			"keepRecentTokens": 6
		}
	}`
	if err := os.WriteFile(settingsPath, []byte(settingsData), 0644); err != nil {
		t.Fatalf("failed to write settings: %v", err)
	}

	// Setup memory session store with messages that exceed token limit
	store := NewMemorySessionStore()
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

	// Set up provider mock that returns the summary
	fixtureCompaction := `data: {"type": "response.created", "response": {"id": "resp_compact"}}

data: {"type": "response.output_item.added", "item": {"type": "message"}}

data: {"type": "response.output_text.delta", "delta": "Compact summary of turn 1"}

data: {"type": "response.output_item.done", "item": {"type": "message"}}

data: {"type": "response.completed", "response": {"id": "resp_compact", "status": "completed"}}
`

	fixtureTurnResponse := `data: {"type": "response.created", "response": {"id": "resp_turn"}}

data: {"type": "response.output_item.added", "item": {"type": "message"}}

data: {"type": "response.output_text.delta", "delta": "Hello client"}

data: {"type": "response.output_item.done", "item": {"type": "message"}}

data: {"type": "response.completed", "response": {"id": "resp_turn", "status": "completed"}}
`

	prov := &mockProvider{
		fixtures: []string{fixtureCompaction, fixtureTurnResponse},
	}
	reg := &mockToolRegistry{}
	sink := &mockEventSink{}
	prompt := NewDefaultSystemPromptSource()

	clockVal := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	fakeClock := func() time.Time { return clockVal }
	idCounter := 0
	fakeIDGen := func() string {
		idCounter++
		return fmt.Sprintf("id_%d", idCounter)
	}

	agent := NewAgent(prov, reg, store, prompt, sink, fakeClock, fakeIDGen)
	agent.Model = provider.Model{
		ID:            "gpt-5.4",
		ContextWindow: 1008, // TotalTokens (9) > 1008 - 1000 (8) => should trigger auto-compaction
	}

	err = agent.Run(context.Background(), "main", "new message", 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify that the compaction node was created
	rawCtx, err := store.LoadRawBranchContext("main")
	if err != nil {
		t.Fatalf("LoadRawBranchContext failed: %v", err)
	}

	compactionNodeFound := false
	for _, n := range rawCtx {
		if n.Role == RoleCompaction {
			compactionNodeFound = true
			if n.FirstKeptNodeID != "msg_3" {
				t.Errorf("expected FirstKeptNodeID msg_3, got %s", n.FirstKeptNodeID)
			}
		}
	}
	if !compactionNodeFound {
		t.Error("expected compaction node to be found in raw context, but was not created")
	}
}

func TestUsageExhaustedErrorNoPersistence(t *testing.T) {
	store := NewMemorySessionStore()

	err := store.AppendNode(Message{
		ID:        "node_1",
		Role:      "user",
		CreatedAt: time.Now(),
		Content: []ContentPart{
			{Type: PartText, Text: "Initial prompt"},
		},
		Status: StatusComplete,
	})
	if err != nil {
		t.Fatalf("failed to append initial node: %v", err)
	}
	_ = store.UpdateHead("main", "node_1")

	exhaustedErr := &provider.UsageExhausted{
		Message:  "You have hit your ChatGPT usage limit. Resets at 2026-06-15T19:00:00Z.",
		PlanType: "pro",
		ResetsAt: "2026-06-15T19:00:00Z",
	}

	prov := &mockExhaustedProvider{
		err: exhaustedErr,
	}
	reg := &mockToolRegistry{}
	sink := &mockEventSink{}
	prompt := NewDefaultSystemPromptSource()

	agent := NewAgent(prov, reg, store, prompt, sink, nil, nil)
	agent.Model = provider.Model{ID: "gpt-5.4"}

	runErr := agent.Run(context.Background(), "main", "hello key", 1)
	if runErr == nil {
		t.Fatal("expected error, got nil")
	}

	if runErr.Error() != exhaustedErr.Error() {
		t.Errorf("expected UsageExhausted error, got: %v", runErr)
	}

	rawCtx, err := store.LoadRawBranchContext("main")
	if err != nil {
		t.Fatalf("LoadRawBranchContext failed: %v", err)
	}

	for _, n := range rawCtx {
		if n.Role == "assistant" {
			t.Error("expected no assistant node to be persisted, but found one")
		}
	}
}

type mockExhaustedProvider struct {
	err error
}

func (m *mockExhaustedProvider) Stream(ctx context.Context, req *provider.Request) (*provider.Stream, error) {
	return nil, m.err
}
