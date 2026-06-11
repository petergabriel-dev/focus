package tui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/petergabriel-dev/focus/internal/app"
	"github.com/petergabriel-dev/focus/internal/auth"
	"github.com/petergabriel-dev/focus/internal/session"
)

func setupTUIApp(t *testing.T) (*app.App, string) {
	tempDir, err := os.MkdirTemp("", "focus-tui-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}

	t.Setenv("FOCUS_HOME", tempDir)
	creds := auth.Credentials{
		Access:    "mock_access",
		AccountID: "mock_account_id",
		Expires:   time.Now().Add(1 * time.Hour).Unix() * 1000,
	}
	if err := auth.Save(&creds); err != nil {
		t.Fatalf("failed to save mock credentials: %v", err)
	}

	mgr := session.NewManager(filepath.Join(tempDir, "sessions"), nil, nil)
	sessionID, err := mgr.Create(tempDir, "tui-session")
	if err != nil {
		t.Fatalf("failed to create session: %v", err)
	}

	a := app.NewApp(mgr, tempDir)
	if err := a.ResumeSession(sessionID); err != nil {
		t.Fatalf("failed to resume session: %v", err)
	}

	return a, tempDir
}

func TestTUI_Update_SubmitPrompt(t *testing.T) {
	a, tempDir := setupTUIApp(t)
	defer os.RemoveAll(tempDir)

	m := NewModel(a)
	m.textarea.SetValue("hello focus")

	newModel, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updatedModel := newModel.(Model)

	if updatedModel.status != "thinking" {
		t.Errorf("expected status 'thinking' after submit, got %s", updatedModel.status)
	}

	if len(updatedModel.transcript) != 1 {
		t.Fatalf("expected 1 item in transcript, got %d", len(updatedModel.transcript))
	}

	if updatedModel.transcript[0].role != "user" || updatedModel.transcript[0].text != "hello focus" {
		t.Errorf("expected user prompt 'hello focus', got %+v", updatedModel.transcript[0])
	}

	if cmd == nil {
		t.Error("expected waitForEvent command to be returned on submit")
	}
}

func TestTUI_Update_TextDeltaApply(t *testing.T) {
	a, tempDir := setupTUIApp(t)
	defer os.RemoveAll(tempDir)

	m := NewModel(a)
	m.status = "thinking"

	newModel, _ := m.Update(app.TextDeltaMsg{Delta: "hello"})
	updatedModel := newModel.(Model)

	if updatedModel.status != "streaming" {
		t.Errorf("expected status 'streaming' after delta, got %s", updatedModel.status)
	}

	if len(updatedModel.transcript) != 1 {
		t.Fatalf("expected assistant message to be created, got %d", len(updatedModel.transcript))
	}

	if updatedModel.transcript[0].role != "assistant" || updatedModel.transcript[0].text != "hello" {
		t.Errorf("expected assistant text 'hello', got %+v", updatedModel.transcript[0])
	}

	newModel, _ = updatedModel.Update(app.TextDeltaMsg{Delta: " world"})
	updatedModel = newModel.(Model)

	if updatedModel.transcript[0].text != "hello world" {
		t.Errorf("expected text 'hello world', got %q", updatedModel.transcript[0].text)
	}
}

func TestTUI_Update_RunFinishedAndError(t *testing.T) {
	a, tempDir := setupTUIApp(t)
	defer os.RemoveAll(tempDir)

	m := NewModel(a)
	m.status = "streaming"

	newModel, _ := m.Update(app.RunFinishedMsg{})
	updatedModel := newModel.(Model)
	if updatedModel.status != "idle" {
		t.Errorf("expected status to be 'idle' on RunFinishedMsg, got %s", updatedModel.status)
	}

	m.status = "streaming"
	newModel, _ = m.Update(app.RunErrorMsg{Error: errors.New("provider failure")})
	updatedModel = newModel.(Model)
	if updatedModel.status != "error" {
		t.Errorf("expected status to be 'error' on RunErrorMsg, got %s", updatedModel.status)
	}
	if updatedModel.errorMessage != "provider failure" {
		t.Errorf("expected error message 'provider failure', got %q", updatedModel.errorMessage)
	}
}

func TestTUI_Update_Abort(t *testing.T) {
	a, tempDir := setupTUIApp(t)
	defer os.RemoveAll(tempDir)

	m := NewModel(a)
	m.status = "streaming"

	newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	updatedModel := newModel.(Model)
	if updatedModel.status != "aborting" {
		t.Errorf("expected status to be 'aborting' on Esc, got %s", updatedModel.status)
	}

	newModel, _ = updatedModel.Update(app.AbortedMsg{Reason: "context canceled"})
	updatedModel = newModel.(Model)
	if updatedModel.status != "idle" {
		t.Errorf("expected status to return to 'idle' on AbortedMsg, got %s", updatedModel.status)
	}
}

func TestTUI_GoldenView(t *testing.T) {
	a, tempDir := setupTUIApp(t)
	defer os.RemoveAll(tempDir)

	m := NewModel(a)
	m.width = 80
	m.height = 24
	m.activeBranch = "main"

	m.transcript = []transcriptItem{
		{role: "user", text: "explain git"},
		{role: "assistant", text: "Git is a VCS."},
	}
	m.updateViewportContent()

	viewStr := m.View()

	if !strings.Contains(viewStr, "Focus v0.1.0") {
		t.Error("expected View to render header with version")
	}
	if !strings.Contains(viewStr, "VCS") {
		t.Error("expected View to render assistant message content")
	}
	if !strings.Contains(viewStr, "explain git") {
		t.Error("expected View to render user prompt content")
	}
	if !strings.Contains(viewStr, "Idle") {
		t.Error("expected View to render status bar")
	}
	if !strings.Contains(viewStr, "Enter: Send") {
		t.Error("expected View to render footer key hints")
	}
}

func TestTUI_ToolCallAndCtrlOToggle(t *testing.T) {
	a, tempDir := setupTUIApp(t)
	defer os.RemoveAll(tempDir)

	m := NewModel(a)

	newModel, _ := m.Update(app.ToolCallStartMsg{Name: "read", ID: "call_t1"})
	updatedModel := newModel.(Model)

	if updatedModel.status != "tool:read" {
		t.Errorf("expected status 'tool:read', got %s", updatedModel.status)
	}

	if len(updatedModel.transcript) != 1 {
		t.Fatalf("expected assistant transcript item, got %d", len(updatedModel.transcript))
	}

	asstItem := updatedModel.transcript[0]
	if len(asstItem.tools) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(asstItem.tools))
	}

	toolCall := asstItem.tools[0]
	if toolCall.name != "read" || toolCall.id != "call_t1" || toolCall.expanded {
		t.Errorf("unexpected tool call state: %+v", toolCall)
	}

	newModel, _ = updatedModel.Update(app.ToolResultMsg{
		Name:    "read",
		CallID:  "call_t1",
		Content: "file content mock data that is long",
		IsError: false,
	})
	updatedModel = newModel.(Model)

	asstItem = updatedModel.transcript[0]
	toolCall = asstItem.tools[0]
	if toolCall.result != "file content mock data that is long" || toolCall.isError {
		t.Errorf("unexpected tool result state: %+v", toolCall)
	}

	newModel, _ = updatedModel.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	updatedModel = newModel.(Model)

	asstItem = updatedModel.transcript[0]
	if !asstItem.tools[0].expanded {
		t.Error("expected tool call to be expanded after pressing Ctrl+O")
	}

	newModel, _ = updatedModel.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	updatedModel = newModel.(Model)

	asstItem = updatedModel.transcript[0]
	if asstItem.tools[0].expanded {
		t.Error("expected tool call to be collapsed after pressing Ctrl+O again")
	}
}

func TestTUI_ThinkingDeltaAndToggle(t *testing.T) {
	a, tempDir := setupTUIApp(t)
	defer os.RemoveAll(tempDir)

	m := NewModel(a)

	newModel, _ := m.Update(app.ThinkingDeltaMsg{Delta: "reasoning step 1"})
	updatedModel := newModel.(Model)

	if updatedModel.status != "thinking" {
		t.Errorf("expected status 'thinking' after thinking delta, got %s", updatedModel.status)
	}

	if len(updatedModel.transcript) != 1 {
		t.Fatalf("expected assistant transcript item, got %d", len(updatedModel.transcript))
	}

	asstItem := updatedModel.transcript[0]
	if asstItem.thinking != "reasoning step 1" {
		t.Errorf("expected thinking 'reasoning step 1', got %q", asstItem.thinking)
	}

	if updatedModel.thinkingCollapsed {
		t.Error("expected thinking to be expanded by default")
	}

	newModel, _ = updatedModel.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	updatedModel = newModel.(Model)

	if !updatedModel.thinkingCollapsed {
		t.Error("expected thinking to be collapsed after Shift+Tab")
	}

	newModel, _ = updatedModel.Update(tea.KeyMsg{Type: tea.KeyCtrlT})
	updatedModel = newModel.(Model)

	if updatedModel.thinkingCollapsed {
		t.Error("expected thinking to be expanded after Ctrl+T")
	}
}


