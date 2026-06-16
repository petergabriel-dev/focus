package app

import (
	"bytes"
	"context"
	"errors"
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

func setupTestApp(t *testing.T) (*App, string, string) {
	tempDir, err := os.MkdirTemp("", "focus-runner-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}

	setupMockAuth(t, tempDir)

	mgr := session.NewManager(filepath.Join(tempDir, "sessions"), nil, nil)
	sessionID, err := mgr.Create(tempDir, "test-session")
	if err != nil {
		t.Fatalf("failed to create session: %v", err)
	}

	app := NewApp(mgr, tempDir)
	err = app.ResumeSession(sessionID)
	if err != nil {
		t.Fatalf("failed to resume session: %v", err)
	}

	// Pre-append a dummy node so LoadBranchContext works
	dummy := agent.Message{
		ID:        "root",
		Role:      "user",
		CreatedAt: time.Now(),
		Status:    agent.StatusComplete,
	}
	_ = app.store.AppendNode(dummy)
	_ = app.store.UpdateHead("main", "root")

	return app, sessionID, tempDir
}

func TestRunPrint_Success(t *testing.T) {
	app, sessionID, tempDir := setupTestApp(t)
	defer os.RemoveAll(tempDir)

	app.newAgentFunc = func(prov any, reg any, store agent.SessionStore, prompt agent.SystemPromptSource, sink agent.EventSink) agentRunner {
		return &mockAgentRunner{
			sink: sink,
			emitFunc: func(s agent.EventSink) {
				s.Emit(agent.AgentEvent{Type: "text_delta", Payload: "output text"})
			},
		}
	}

	var stdout, stderr bytes.Buffer
	opts := RunPrintOptions{
		Prompt:       "hello",
		OutputFormat: "text",
		ResumeID:     sessionID,
		Stdout:       &stdout,
		Stderr:       &stderr,
	}

	code := RunPrint(context.Background(), app, opts)
	if code != 0 {
		t.Errorf("expected exit code 0, got %d. stderr: %s", code, stderr.String())
	}
	if stdout.String() != "output text" {
		t.Errorf("expected stdout 'output text', got %q", stdout.String())
	}
}

func TestRunPrint_LoopError(t *testing.T) {
	app, sessionID, tempDir := setupTestApp(t)
	defer os.RemoveAll(tempDir)

	app.newAgentFunc = func(prov any, reg any, store agent.SessionStore, prompt agent.SystemPromptSource, sink agent.EventSink) agentRunner {
		return &mockAgentRunner{
			sink:      sink,
			runResult: errors.New("provider connection failed"),
		}
	}

	var stdout, stderr bytes.Buffer
	opts := RunPrintOptions{
		Prompt:       "hello",
		OutputFormat: "text",
		ResumeID:     sessionID,
		Stdout:       &stdout,
		Stderr:       &stderr,
	}

	code := RunPrint(context.Background(), app, opts)
	if code != 1 {
		t.Errorf("expected exit code 1, got %d", code)
	}
	if !strings.Contains(stderr.String(), "Error: provider connection failed") {
		t.Errorf("expected stderr to mention the error, got %q", stderr.String())
	}
}

func TestRunPrint_AuthMissing(t *testing.T) {
	app, sessionID, tempDir := setupTestApp(t)
	defer os.RemoveAll(tempDir)

	// Cause auth.EnsureValid to fail by pointing home to nonexistent dir
	t.Setenv("FOCUS_HOME", filepath.Join(tempDir, "nonexistent-home"))

	var stdout, stderr bytes.Buffer
	opts := RunPrintOptions{
		Prompt:       "hello",
		OutputFormat: "text",
		ResumeID:     sessionID,
		Stdout:       &stdout,
		Stderr:       &stderr,
	}

	code := RunPrint(context.Background(), app, opts)
	if code != 3 {
		t.Errorf("expected exit code 3, got %d. stderr: %s", code, stderr.String())
	}
}

func TestRunPrint_MaxTurnsExceeded(t *testing.T) {
	app, sessionID, tempDir := setupTestApp(t)
	defer os.RemoveAll(tempDir)

	app.newAgentFunc = func(prov any, reg any, store agent.SessionStore, prompt agent.SystemPromptSource, sink agent.EventSink) agentRunner {
		return &mockAgentRunner{
			sink: sink,
			emitFunc: func(s agent.EventSink) {
				s.Emit(agent.AgentEvent{Type: "step_cap_reached", Payload: "main"})
			},
		}
	}

	var stdout, stderr bytes.Buffer
	opts := RunPrintOptions{
		Prompt:       "hello",
		OutputFormat: "text",
		ResumeID:     sessionID,
		MaxTurns:     5,
		Stdout:       &stdout,
		Stderr:       &stderr,
	}

	code := RunPrint(context.Background(), app, opts)
	if code != 4 {
		t.Errorf("expected exit code 4, got %d. stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "Aborted: max turns exceeded") {
		t.Errorf("expected stderr to mention turn limit, got %q", stderr.String())
	}
}

func TestRunPrint_Timeout(t *testing.T) {
	app, sessionID, tempDir := setupTestApp(t)
	defer os.RemoveAll(tempDir)

	app.newAgentFunc = func(prov any, reg any, store agent.SessionStore, prompt agent.SystemPromptSource, sink agent.EventSink) agentRunner {
		return &mockAgentRunner{
			sink:      sink,
			runDelay:  1 * time.Second,
			runResult: context.DeadlineExceeded,
		}
	}

	var stdout, stderr bytes.Buffer
	opts := RunPrintOptions{
		Prompt:       "hello",
		OutputFormat: "text",
		ResumeID:     sessionID,
		Timeout:      10 * time.Millisecond,
		Stdout:       &stdout,
		Stderr:       &stderr,
	}

	code := RunPrint(context.Background(), app, opts)
	if code != 4 {
		t.Errorf("expected exit code 4, got %d. stderr: %s", code, stderr.String())
	}
}

func TestRunPrint_ResumePrecedenceAndValidation(t *testing.T) {
	app, sessionID, tempDir := setupTestApp(t)
	defer os.RemoveAll(tempDir)

	// 1. Invalid model -> exit 2
	opts := RunPrintOptions{
		Prompt:   "hello",
		Model:    "invalid-model-name",
		ResumeID: sessionID,
	}
	code := RunPrint(context.Background(), app, opts)
	if code != 2 {
		t.Errorf("expected exit code 2 for invalid model, got %d", code)
	}

	// 2. Invalid effort -> exit 2
	opts = RunPrintOptions{
		Prompt:   "hello",
		Effort:   "invalid-effort",
		ResumeID: sessionID,
	}
	code = RunPrint(context.Background(), app, opts)
	if code != 2 {
		t.Errorf("expected exit code 2 for invalid effort, got %d", code)
	}

	// 3. Valid overrides win and persist
	app.newAgentFunc = func(prov any, reg any, store agent.SessionStore, prompt agent.SystemPromptSource, sink agent.EventSink) agentRunner {
		return &mockAgentRunner{
			sink: sink,
		}
	}

	var stdout, stderr bytes.Buffer
	opts = RunPrintOptions{
		Prompt:   "hello",
		Model:    "gpt-5.3-codex-spark",
		Effort:   "xhigh",
		ResumeID: sessionID,
		Stdout:   &stdout,
		Stderr:   &stderr,
	}

	code = RunPrint(context.Background(), app, opts)
	if code != 0 {
		t.Errorf("expected exit code 0, got %d. stderr: %s", code, stderr.String())
	}

	// Check that overrides are active in app
	if app.ActiveModel().ID != "gpt-5.3-codex-spark" {
		t.Errorf("expected model to be overridden to gpt-5.3-codex-spark, got %s", app.ActiveModel().ID)
	}
	if app.ActiveEffort() != "xhigh" {
		t.Errorf("expected effort to be overridden to xhigh, got %s", app.ActiveEffort())
	}

	// Re-load the session to ensure they were persisted to session.json
	err := app.ResumeSession(sessionID)
	if err != nil {
		t.Fatalf("failed to resume session: %v", err)
	}
	if app.ActiveModel().ID != "gpt-5.3-codex-spark" {
		t.Errorf("expected persisted model to be gpt-5.3-codex-spark, got %s", app.ActiveModel().ID)
	}
	if app.ActiveEffort() != "xhigh" {
		t.Errorf("expected persisted effort to be xhigh, got %s", app.ActiveEffort())
	}
}

func TestRunPrint_ExhaustedFallback(t *testing.T) {
	app, sessionID, tempDir := setupTestApp(t)
	defer os.RemoveAll(tempDir)

	// Register a fallback API key
	fallbackKey := &auth.APIKey{
		Label:        "my-fallback-key",
		Key:          "sk-test-fallback-12345678",
		Provider:     "openai",
		DefaultModel: "gpt-5.3-codex-spark",
	}
	if err := auth.AddKey(fallbackKey); err != nil {
		t.Fatalf("failed to add API key: %v", err)
	}

	var calls []any
	app.newAgentFunc = func(prov any, reg any, store agent.SessionStore, prompt agent.SystemPromptSource, sink agent.EventSink) agentRunner {
		calls = append(calls, prov)
		if len(calls) == 1 {
			// First call gets usage limit error
			return &mockAgentRunner{
				sink: sink,
				runResult: &provider.UsageExhausted{
					Message:  "ChatGPT limit reached.",
					PlanType: "Free",
				},
			}
		}
		// Second call succeeds
		return &mockAgentRunner{
			sink: sink,
			emitFunc: func(s agent.EventSink) {
				s.Emit(agent.AgentEvent{Type: "text_delta", Payload: "success on fallback!"})
			},
		}
	}

	var stdout, stderr bytes.Buffer
	opts := RunPrintOptions{
		Prompt:         "hello",
		OutputFormat:   "text",
		ResumeID:       sessionID,
		Stdout:         &stdout,
		Stderr:         &stderr,
		OnExhaustedKey: "my-fallback-key",
	}

	code := RunPrint(context.Background(), app, opts)
	if code != 0 {
		t.Errorf("expected exit code 0 on successful fallback, got %d. stderr: %s", code, stderr.String())
	}

	if stdout.String() != "success on fallback!" {
		t.Errorf("expected stdout 'success on fallback!', got %q", stdout.String())
	}

	if len(calls) != 2 {
		t.Errorf("expected 2 calls, got %d", len(calls))
	}
}

func TestRunPrint_ExhaustedFallbackNotFound(t *testing.T) {
	app, sessionID, tempDir := setupTestApp(t)
	defer os.RemoveAll(tempDir)

	app.newAgentFunc = func(prov any, reg any, store agent.SessionStore, prompt agent.SystemPromptSource, sink agent.EventSink) agentRunner {
		return &mockAgentRunner{
			sink: sink,
			runResult: &provider.UsageExhausted{
				Message:  "ChatGPT limit reached.",
				PlanType: "Free",
			},
		}
	}

	var stdout, stderr bytes.Buffer
	opts := RunPrintOptions{
		Prompt:         "hello",
		OutputFormat:   "text",
		ResumeID:       sessionID,
		Stdout:         &stdout,
		Stderr:         &stderr,
		OnExhaustedKey: "non-existent-key",
	}

	code := RunPrint(context.Background(), app, opts)
	if code != 1 {
		t.Errorf("expected exit code 1 when fallback key not found, got %d", code)
	}
	if !strings.Contains(stderr.String(), `fallback API key "non-existent-key" not found`) {
		t.Errorf("expected stderr to report key not found, got %q", stderr.String())
	}
}

func TestRunPrint_ExhaustedNoFallback(t *testing.T) {
	app, sessionID, tempDir := setupTestApp(t)
	defer os.RemoveAll(tempDir)

	app.newAgentFunc = func(prov any, reg any, store agent.SessionStore, prompt agent.SystemPromptSource, sink agent.EventSink) agentRunner {
		return &mockAgentRunner{
			sink: sink,
			runResult: &provider.UsageExhausted{
				Message:  "ChatGPT limit reached.",
				PlanType: "Free",
			},
		}
	}

	var stdout, stderr bytes.Buffer
	opts := RunPrintOptions{
		Prompt:       "hello",
		OutputFormat: "text",
		ResumeID:     sessionID,
		Stdout:       &stdout,
		Stderr:       &stderr,
	}

	code := RunPrint(context.Background(), app, opts)
	if code != 5 {
		t.Errorf("expected exit code 5 on exhaustion without fallback, got %d", code)
	}
}
