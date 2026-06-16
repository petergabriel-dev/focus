package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/petergabriel-dev/focus/internal/agent"
	"github.com/petergabriel-dev/focus/internal/auth"
	"github.com/petergabriel-dev/focus/internal/provider"
	"github.com/petergabriel-dev/focus/internal/session"
)

// mockAgentRunner implements agentRunner to emit controlled events and simulate a run.
type mockAgentRunner struct {
	sink      agent.EventSink
	runResult error
	runDelay  time.Duration
	emitFunc  func(sink agent.EventSink)
}

func (m *mockAgentRunner) Run(ctx context.Context, branchID string, userInput string, maxTurnSteps int) error {
	if m.emitFunc != nil {
		m.emitFunc(m.sink)
	}

	if m.runDelay > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(m.runDelay):
		}
	}

	if ctx.Err() != nil {
		return ctx.Err()
	}

	return m.runResult
}

// helper to create mock credentials and save to auth store in test env
func setupMockAuth(t *testing.T, tempDir string) {
	t.Setenv("FOCUS_HOME", tempDir)
	creds := auth.Credentials{
		Access:    "mock_access",
		AccountID: "mock_account_id",
		Expires:   time.Now().Add(1*time.Hour).Unix() * 1000,
	}
	if err := auth.Save(&creds); err != nil {
		t.Fatalf("failed to save mock credentials: %v", err)
	}
}

func TestApp_StartTurn_EventsAndFinished(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-app-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	setupMockAuth(t, tempDir)

	mgr := session.NewManager(filepath.Join(tempDir, "sessions"), nil, nil)
	sessionID, err := mgr.Create(tempDir, "test-session")
	if err != nil {
		t.Fatalf("failed to create session: %v", err)
	}

	app := NewApp(mgr, tempDir)
	if err := app.ResumeSession(sessionID); err != nil {
		t.Fatalf("failed to resume session: %v", err)
	}

	app.newAgentFunc = func(prov any, reg any, store agent.SessionStore, prompt agent.SystemPromptSource, sink agent.EventSink) agentRunner {
		return &mockAgentRunner{
			sink: sink,
			emitFunc: func(s agent.EventSink) {
				s.Emit(agent.AgentEvent{Type: "text_delta", Payload: "hello"})
				s.Emit(agent.AgentEvent{Type: "thinking_delta", Payload: "thinking"})
				s.Emit(agent.AgentEvent{Type: "tool_call_start", Payload: &provider.ToolCall{Name: "read", ID: "call_1"}})
				s.Emit(agent.AgentEvent{Type: "tool_result", Payload: agent.AgentToolResult{Name: "read", CallID: "call_1", Content: "file content", IsError: false}})
			},
		}
	}

	ch, err := app.StartTurn(context.Background(), "test prompt")
	if err != nil {
		t.Fatalf("StartTurn failed: %v", err)
	}

	var events []UIEvent
	for ev := range ch {
		events = append(events, ev)
	}

	if len(events) != 5 {
		t.Fatalf("Expected 5 UI events, got %d: %+v", len(events), events)
	}

	if td, ok := events[0].(TextDeltaMsg); !ok || td.Delta != "hello" {
		t.Errorf("Expected TextDeltaMsg 'hello', got %+v", events[0])
	}
	if th, ok := events[1].(ThinkingDeltaMsg); !ok || th.Delta != "thinking" {
		t.Errorf("Expected ThinkingDeltaMsg 'thinking', got %+v", events[1])
	}
	if tc, ok := events[2].(ToolCallStartMsg); !ok || tc.Name != "read" || tc.ID != "call_1" {
		t.Errorf("Expected ToolCallStartMsg, got %+v", events[2])
	}
	if tr, ok := events[3].(ToolResultMsg); !ok || tr.Name != "read" || tr.Content != "file content" || tr.IsError {
		t.Errorf("Expected ToolResultMsg, got %+v", events[3])
	}
	if _, ok := events[4].(RunFinishedMsg); !ok {
		t.Errorf("Expected RunFinishedMsg, got %+v", events[4])
	}
}

func TestApp_StartTurn_FallbackModelOverride(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-app-fallback-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	setupMockAuth(t, tempDir)

	mgr := session.NewManager(filepath.Join(tempDir, "sessions"), nil, nil)
	sessionID, err := mgr.Create(tempDir, "test-session")
	if err != nil {
		t.Fatalf("failed to create session: %v", err)
	}

	app := NewApp(mgr, tempDir)
	if err := app.ResumeSession(sessionID); err != nil {
		t.Fatalf("failed to resume session: %v", err)
	}

	// Set model and effort to something else first
	app.SetActiveModel(provider.ModelGPT54)
	app.SetActiveEffort(provider.ThinkingLevelHigh)

	// Set a fallback auth with a default model that has limited/no effort support (or another model)
	fallbackKey := &auth.APIKey{
		Label:        "fallback-key",
		Key:          "sk-test-12345",
		Provider:     "openai",
		DefaultModel: "gpt-5.3-codex-spark", // supports "off" and "xhigh" only
	}
	app.SetFallbackAuth(fallbackKey)

	var capturedAgent *agent.Agent
	app.newAgentFunc = func(prov any, reg any, store agent.SessionStore, prompt agent.SystemPromptSource, sink agent.EventSink) agentRunner {
		// Use real agent so type assertion in StartTurn succeeds
		ag := agent.NewAgent(prov.(agent.Provider), reg.(agent.ToolRegistry), store, prompt, sink, nil, nil)
		capturedAgent = ag
		return ag
	}

	ch, err := app.StartTurn(context.Background(), "test prompt")
	if err != nil {
		t.Fatalf("StartTurn failed: %v", err)
	}
	// Consume event channel to let StartTurn background goroutine complete
	for range ch {
	}

	if capturedAgent == nil {
		t.Fatal("expected agent to be created")
	}

	// The active model on the agent should have been overridden to DefaultModel
	if capturedAgent.Model.ID != "gpt-5.3-codex-spark" {
		t.Errorf("expected agent model to be overridden to gpt-5.3-codex-spark, got %s", capturedAgent.Model.ID)
	}

	// The active effort was set to ThinkingLevelHigh, but gpt-5.3-codex-spark only supports "off" and "xhigh".
	// Clamping High: since High (index 4) is not supported, it searches forward/backward and should clamp to xhigh or off.
	expectedClampedEffort := provider.ClampThinkingLevel(capturedAgent.Model, provider.ThinkingLevelHigh)
	if capturedAgent.ReasoningEffort != expectedClampedEffort {
		t.Errorf("expected reasoning effort to be clamped to %s, got %s", expectedClampedEffort, capturedAgent.ReasoningEffort)
	}
}

func TestApp_StartTurn_Cancel(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-app-cancel-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	setupMockAuth(t, tempDir)

	mgr := session.NewManager(filepath.Join(tempDir, "sessions"), nil, nil)
	sessionID, _ := mgr.Create(tempDir, "cancel-session")
	app := NewApp(mgr, tempDir)
	_ = app.ResumeSession(sessionID)

	app.newAgentFunc = func(prov any, reg any, store agent.SessionStore, prompt agent.SystemPromptSource, sink agent.EventSink) agentRunner {
		return &mockAgentRunner{
			sink:     sink,
			runDelay: 100 * time.Millisecond,
			emitFunc: func(s agent.EventSink) {
				s.Emit(agent.AgentEvent{Type: "text_delta", Payload: "starting..."})
			},
		}
	}

	ch, err := app.StartTurn(context.Background(), "hello")
	if err != nil {
		t.Fatalf("StartTurn failed: %v", err)
	}

	ev := <-ch
	if td, ok := ev.(TextDeltaMsg); !ok || td.Delta != "starting..." {
		t.Fatalf("expected first event to be TextDeltaMsg, got %+v", ev)
	}

	app.Cancel()

	var remaining []UIEvent
	for r := range ch {
		remaining = append(remaining, r)
	}

	if len(remaining) == 0 {
		t.Fatal("expected at least one event after cancel (AbortedMsg)")
	}

	var foundAbort bool
	for _, r := range remaining {
		if _, ok := r.(AbortedMsg); ok {
			foundAbort = true
			break
		}
	}
	if !foundAbort {
		t.Errorf("Expected AbortedMsg in remaining events, got %+v", remaining)
	}
}

type mockRoundTripper struct {
	roundTrip func(req *http.Request) (*http.Response, error)
}

func (m *mockRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return m.roundTrip(req)
}

func TestAppModelAndEffort(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-app-model-effort-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	setupMockAuth(t, tempDir)

	mgr := session.NewManager(filepath.Join(tempDir, "sessions"), nil, nil)
	sessionID, err := mgr.Create(tempDir, "test-session")
	if err != nil {
		t.Fatalf("failed to create session: %v", err)
	}

	// 1. Pre-seed the session store on disk with specific model and effort
	store, err := mgr.Open(sessionID)
	if err != nil {
		t.Fatalf("failed to open session: %v", err)
	}
	if err := store.SetModel("gpt-5.5"); err != nil {
		t.Fatalf("failed to set model: %v", err)
	}
	if err := store.SetReasoningEffort("low"); err != nil {
		t.Fatalf("failed to set effort: %v", err)
	}

	app := NewApp(mgr, tempDir)

	// 2. ResumeSession should load and clamp them
	if err := app.ResumeSession(sessionID); err != nil {
		t.Fatalf("failed to resume session: %v", err)
	}

	if app.ActiveModel().ID != "gpt-5.5" {
		t.Errorf("expected active model 'gpt-5.5', got %q", app.ActiveModel().ID)
	}
	if app.ActiveEffort() != provider.ThinkingLevelLow {
		t.Errorf("expected active effort 'low', got %q", app.ActiveEffort())
	}

	// 3. SetActiveModel should update store and re-clamp effort
	app.SetActiveModel(provider.ModelGPT53CodexSpark)
	if app.ActiveModel().ID != "gpt-5.3-codex-spark" {
		t.Errorf("expected active model 'gpt-5.3-codex-spark', got %q", app.ActiveModel().ID)
	}

	// Reopen to verify disk persistence
	verifyStore, err := mgr.Open(sessionID)
	if err != nil {
		t.Fatalf("failed to reopen session: %v", err)
	}
	if verifyStore.Model() != "gpt-5.3-codex-spark" {
		t.Errorf("expected store model 'gpt-5.3-codex-spark', got %q", verifyStore.Model())
	}

	// 4. SetActiveEffort should update store
	app.SetActiveEffort(provider.ThinkingLevelHigh)
	if app.ActiveEffort() != provider.ThinkingLevelHigh {
		t.Errorf("expected active effort 'high', got %q", app.ActiveEffort())
	}

	verifyStore2, err := mgr.Open(sessionID)
	if err != nil {
		t.Fatalf("failed to reopen session: %v", err)
	}
	if verifyStore2.ReasoningEffort() != "high" {
		t.Errorf("expected store effort 'high', got %q", verifyStore2.ReasoningEffort())
	}

	// 5. StartTurn sets realAgent.Model and ReasoningEffort
	var capturedModel string
	var capturedEffort string

	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		var parsed struct {
			Model     string `json:"model"`
			Reasoning *struct {
				Effort string `json:"effort"`
			} `json:"reasoning"`
		}
		json.Unmarshal(bodyBytes, &parsed)
		capturedModel = parsed.Model
		if parsed.Reasoning != nil {
			capturedEffort = parsed.Reasoning.Effort
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte(`data: {"type": "response.created", "response": {"id": "resp_1"}}

data: {"type": "response.completed", "response": {"id": "resp_1", "status": "completed"}}
`))
	}))
	defer mockServer.Close()

	// Update app's active model BaseURL to direct request to our mock server
	testModel := app.ActiveModel()
	testModel.BaseURL = mockServer.URL
	app.SetActiveModel(testModel)

	// We append a node to the store to avoid LoadBranchContext failures in StartTurn
	// We use verifyStore2 to append it
	dummyNode := agent.Message{
		ID:        "msg_root",
		Role:      "user",
		CreatedAt: time.Now(),
		Status:    agent.StatusComplete,
	}
	if err := verifyStore2.AppendNode(dummyNode); err != nil {
		t.Fatalf("failed to append node: %v", err)
	}
	if err := verifyStore2.UpdateHead("main", "msg_root"); err != nil {
		t.Fatalf("failed to update head: %v", err)
	}

	ch, err := app.StartTurn(context.Background(), "hello")
	if err != nil {
		t.Fatalf("StartTurn failed: %v", err)
	}

	// Wait for StartTurn to complete
	for range ch {
	}

	if capturedModel != "gpt-5.3-codex-spark" {
		t.Errorf("expected captured model to be 'gpt-5.3-codex-spark', got %q", capturedModel)
	}
	if capturedEffort != "high" {
		t.Errorf("expected captured effort to be 'high', got %q", capturedEffort)
	}
}

type customRunner struct {
	sink            agent.EventSink
	capturedTurns   int
	emitDonePayload any
}

func (c *customRunner) Run(ctx context.Context, branchID string, userInput string, maxTurnSteps int) error {
	c.capturedTurns = maxTurnSteps
	if c.emitDonePayload != nil {
		c.sink.Emit(agent.AgentEvent{Type: "assistant_stream_done", Payload: c.emitDonePayload})
	}
	return nil
}

func TestApp_MaxTurnsAndUsage(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-app-turns-usage-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	setupMockAuth(t, tempDir)

	mgr := session.NewManager(filepath.Join(tempDir, "sessions"), nil, nil)
	sessionID, _ := mgr.Create(tempDir, "test-session")
	app := NewApp(mgr, tempDir)
	_ = app.ResumeSession(sessionID)

	// Verify default max-turns
	if app.MaxTurns() != 25 {
		t.Errorf("expected default maxTurns 25, got %d", app.MaxTurns())
	}

	// Set custom max-turns
	app.SetMaxTurns(10)
	if app.MaxTurns() != 10 {
		t.Errorf("expected maxTurns 10, got %d", app.MaxTurns())
	}

	runner := &customRunner{}
	app.newAgentFunc = func(prov any, reg any, store agent.SessionStore, prompt agent.SystemPromptSource, sink agent.EventSink) agentRunner {
		runner.sink = sink
		return runner
	}

	// Test 1: usage available
	runner.emitDonePayload = agent.Message{
		Usage: provider.Usage{
			Input:       10,
			Output:      20,
			TotalTokens: 30,
		},
	}

	ch, err := app.StartTurn(context.Background(), "test prompt")
	if err != nil {
		t.Fatalf("StartTurn failed: %v", err)
	}
	var events []UIEvent
	for ev := range ch {
		events = append(events, ev)
	}
	if runner.capturedTurns != 10 {
		t.Errorf("expected captured max turns to be 10, got %d", runner.capturedTurns)
	}
	if len(events) == 0 {
		t.Fatalf("expected events, got 0")
	}
	lastEvent := events[len(events)-1]
	finishedMsg, ok := lastEvent.(RunFinishedMsg)
	if !ok {
		t.Fatalf("expected RunFinishedMsg, got %+v", lastEvent)
	}
	if finishedMsg.Usage == nil {
		t.Fatalf("expected non-nil usage")
	}
	if finishedMsg.Usage.Input != 10 || finishedMsg.Usage.Output != 20 || finishedMsg.Usage.TotalTokens != 30 {
		t.Errorf("unexpected usage: %+v", finishedMsg.Usage)
	}

	// Test 2: usage not available
	runner2 := &customRunner{}
	app.newAgentFunc = func(prov any, reg any, store agent.SessionStore, prompt agent.SystemPromptSource, sink agent.EventSink) agentRunner {
		runner2.sink = sink
		return runner2
	}

	ch2, err := app.StartTurn(context.Background(), "test prompt")
	if err != nil {
		t.Fatalf("StartTurn failed: %v", err)
	}
	var events2 []UIEvent
	for ev := range ch2 {
		events2 = append(events2, ev)
	}
	if len(events2) == 0 {
		t.Fatalf("expected events2, got 0")
	}
	finishedMsg2, ok := events2[len(events2)-1].(RunFinishedMsg)
	if !ok {
		t.Fatalf("expected RunFinishedMsg, got %+v", events2[len(events2)-1])
	}
	if finishedMsg2.Usage != nil {
		t.Errorf("expected nil usage, got %+v", finishedMsg2.Usage)
	}
}

func TestApp_Compact(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-app-compact-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	t.Setenv("XDG_CONFIG_HOME", tempDir)
	setupMockAuth(t, tempDir)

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

	mgr := session.NewManager(filepath.Join(tempDir, "sessions"), nil, nil)
	sessionID, err := mgr.Create(tempDir, "test-session")
	if err != nil {
		t.Fatalf("failed to create session: %v", err)
	}

	app := NewApp(mgr, tempDir)
	if err := app.ResumeSession(sessionID); err != nil {
		t.Fatalf("failed to resume session: %v", err)
	}

	// Add nodes: user msg -> assistant msg -> user msg -> assistant msg
	nodes := []agent.Message{
		{ID: "msg_1", ParentID: "", TurnID: "t1", Role: "user", Content: []agent.ContentPart{{Type: agent.PartText, Text: "User request 1"}}},
		{ID: "msg_2", ParentID: "msg_1", TurnID: "t1", Role: "assistant", Content: []agent.ContentPart{{Type: agent.PartText, Text: "Assistant response 1"}}},
		{ID: "msg_3", ParentID: "msg_2", TurnID: "t2", Role: "user", Content: []agent.ContentPart{{Type: agent.PartText, Text: "User request 2"}}},
		{ID: "msg_4", ParentID: "msg_3", TurnID: "t2", Role: "assistant", Content: []agent.ContentPart{{Type: agent.PartText, Text: "Assistant response 2"}}},
	}
	store := app.store
	for _, n := range nodes {
		_ = store.AppendNode(n)
	}
	_ = store.UpdateHead("main", "msg_4")

	// Set up mock HTTP client for Codex client
	sseFixture := `data: {"type": "response.created", "response": {"id": "resp_123"}}

data: {"type": "response.output_item.added", "item": {"type": "message"}}

data: {"type": "response.output_text.delta", "delta": "Compact summary of turn 1"}

data: {"type": "response.output_item.done", "item": {"type": "message"}}

data: {"type": "response.completed", "response": {"id": "resp_123", "status": "completed", "usage": {"input_tokens": 10, "output_tokens": 5, "total_tokens": 15}}}
`

	mockHTTP := &http.Client{
		Transport: &mockRoundTripper{
			roundTrip: func(req *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
					Body:       io.NopCloser(strings.NewReader(sseFixture)),
				}, nil
			},
		},
	}
	app.httpClient = mockHTTP

	// Call Compact
	err = app.Compact("instructions")
	if err != nil {
		t.Fatalf("Compact failed: %v", err)
	}

	// Verify compaction node was appended
	rawCtx, err := store.LoadRawBranchContext("main")
	if err != nil {
		t.Fatalf("LoadRawBranchContext failed: %v", err)
	}

	lastNode := rawCtx[len(rawCtx)-1]
	if lastNode.Role != "compaction" {
		t.Fatalf("expected last node to be compaction, got: %s", lastNode.Role)
	}
	if lastNode.FirstKeptNodeID != "msg_3" {
		t.Errorf("expected FirstKeptNodeID msg_3, got: %s", lastNode.FirstKeptNodeID)
	}
}

func TestApp_UsageExhaustedPropagation(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-app-exhausted-prop-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	setupMockAuth(t, tempDir)

	mgr := session.NewManager(filepath.Join(tempDir, "sessions"), nil, nil)
	sessionID, _ := mgr.Create(tempDir, "test-session")
	app := NewApp(mgr, tempDir)
	_ = app.ResumeSession(sessionID)

	exhaustedErr := &provider.UsageExhausted{
		Message:  "Usage limit hit",
		PlanType: "pro",
		ResetsAt: "2026-06-15T19:00:00Z",
	}

	app.newAgentFunc = func(prov any, reg any, store agent.SessionStore, prompt agent.SystemPromptSource, sink agent.EventSink) agentRunner {
		return &customErrorRunner{err: exhaustedErr}
	}

	ch, err := app.StartTurn(context.Background(), "test prompt")
	if err != nil {
		t.Fatalf("StartTurn failed: %v", err)
	}

	var events []UIEvent
	for ev := range ch {
		events = append(events, ev)
	}

	if len(events) == 0 {
		t.Fatalf("expected events, got 0")
	}

	lastEvent := events[len(events)-1]
	exhaustedMsg, ok := lastEvent.(ExhaustedMsg)
	if !ok {
		t.Fatalf("expected ExhaustedMsg, got %+v", lastEvent)
	}

	if exhaustedMsg.Message != "Usage limit hit" {
		t.Errorf("expected message 'Usage limit hit', got %q", exhaustedMsg.Message)
	}
	if exhaustedMsg.PlanType != "pro" {
		t.Errorf("expected plan 'pro', got %q", exhaustedMsg.PlanType)
	}
	if exhaustedMsg.ResetsAt != "2026-06-15T19:00:00Z" {
		t.Errorf("expected resetsAt '2026-06-15T19:00:00Z', got %q", exhaustedMsg.ResetsAt)
	}
}

type customErrorRunner struct {
	err error
}

func (c *customErrorRunner) Run(ctx context.Context, branchID string, userInput string, maxTurnSteps int) error {
	return c.err
}
