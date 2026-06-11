package app

import (
	"context"
	"os"
	"path/filepath"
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
		Expires:   time.Now().Add(1 * time.Hour).Unix() * 1000,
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
