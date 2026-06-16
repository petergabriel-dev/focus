package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/petergabriel-dev/focus/internal/agent"
	"github.com/petergabriel-dev/focus/internal/app"
	"github.com/petergabriel-dev/focus/internal/auth"
	"github.com/petergabriel-dev/focus/internal/provider"
	"github.com/petergabriel-dev/focus/internal/session"
)

func setupTUIApp(t *testing.T) (*app.App, string) {
	tempDir, err := os.MkdirTemp("", "focus-tui-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}

	t.Setenv("FOCUS_HOME", tempDir)
	t.Setenv("XDG_CONFIG_HOME", tempDir)
	creds := auth.Credentials{
		Access:    "mock_access",
		AccountID: "mock_account_id",
		Expires:   time.Now().Add(1*time.Hour).Unix() * 1000,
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

	newModel, _ = updatedModel.Update(tea.KeyMsg{Type: tea.KeyCtrlT})
	updatedModel = newModel.(Model)

	if !updatedModel.thinkingCollapsed {
		t.Error("expected thinking to be collapsed after Ctrl+T")
	}

	newModel, _ = updatedModel.Update(tea.KeyMsg{Type: tea.KeyCtrlT})
	updatedModel = newModel.(Model)

	if updatedModel.thinkingCollapsed {
		t.Error("expected thinking to be expanded after Ctrl+T again")
	}
}

func TestTUI_ShiftTabCycleEffort(t *testing.T) {
	a, tempDir := setupTUIApp(t)
	defer os.RemoveAll(tempDir)

	m := NewModel(a)

	if a.ActiveEffort() != provider.ThinkingLevelMedium {
		t.Errorf("expected default active effort to be medium, got %s", a.ActiveEffort())
	}

	// 1st Shift+Tab -> high
	newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	m = newModel.(Model)
	if a.ActiveEffort() != provider.ThinkingLevelHigh {
		t.Errorf("expected active effort high, got %s", a.ActiveEffort())
	}

	// 2nd Shift+Tab -> xhigh
	newModel, _ = m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	m = newModel.(Model)
	if a.ActiveEffort() != provider.ThinkingLevelXHigh {
		t.Errorf("expected active effort xhigh, got %s", a.ActiveEffort())
	}

	// 3rd Shift+Tab -> minimal
	newModel, _ = m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	m = newModel.(Model)
	if a.ActiveEffort() != provider.ThinkingLevelMinimal {
		t.Errorf("expected active effort minimal, got %s", a.ActiveEffort())
	}

	// 4th Shift+Tab -> low
	newModel, _ = m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	m = newModel.(Model)
	if a.ActiveEffort() != provider.ThinkingLevelLow {
		t.Errorf("expected active effort low, got %s", a.ActiveEffort())
	}

	// 5th Shift+Tab -> medium
	newModel, _ = m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	m = newModel.(Model)
	if a.ActiveEffort() != provider.ThinkingLevelMedium {
		t.Errorf("expected active effort medium, got %s", a.ActiveEffort())
	}

	// Check view reflects effort
	viewStr := m.View()
	if !strings.Contains(viewStr, "Effort: medium") {
		t.Errorf("expected header to contain 'Effort: medium', got: %q", viewStr)
	}
}

func TestTUI_SlashCommands(t *testing.T) {
	a, tempDir := setupTUIApp(t)
	defer os.RemoveAll(tempDir)

	m := NewModel(a)

	// 1. Test /quit command
	m.textarea.SetValue("/quit")
	newModel, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Error("expected cmd not to be nil for /quit")
	} else {
		msg := cmd()
		if _, ok := msg.(tea.QuitMsg); !ok {
			t.Errorf("expected tea.QuitMsg, got %T", msg)
		}
	}

	// Reset model
	m = NewModel(a)

	// Populate mock history so we can test clearing on /new and reloading on switch
	m.transcript = []transcriptItem{{role: "user", text: "dummy"}}
	m.updateViewportContent()

	// 2. Test /new command
	m.textarea.SetValue("/new")
	newModel, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updatedModel := newModel.(Model)

	if len(updatedModel.transcript) != 0 {
		t.Errorf("expected transcript to be cleared on /new, got %d items", len(updatedModel.transcript))
	}
	if updatedModel.activeBranch != "main" {
		t.Errorf("expected active branch to reset to 'main', got %q", updatedModel.activeBranch)
	}

	// 3. Test /resume command
	// First let's create a second session
	otherSessID, err := a.NewSession("other-session")
	if err != nil {
		t.Fatalf("failed to create other session: %v", err)
	}

	updatedModel.textarea.SetValue("/resume")
	newModel, _ = updatedModel.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updatedModel = newModel.(Model)

	if updatedModel.activeOverlay != overlayResumePicker {
		t.Errorf("expected activeOverlay to be overlayResumePicker, got %d", updatedModel.activeOverlay)
	}
	if len(updatedModel.overlayItems) < 2 {
		t.Errorf("expected at least 2 sessions in picker, got %d", len(updatedModel.overlayItems))
	}

	// Simulate selecting the second session (otherSessID)
	// Find its index in overlayItems
	otherIdx := -1
	for idx, item := range updatedModel.overlayItems {
		if strings.HasPrefix(item, otherSessID) {
			otherIdx = idx
			break
		}
	}
	if otherIdx == -1 {
		t.Fatalf("could not find other session %s in overlay items: %+v", otherSessID, updatedModel.overlayItems)
	}

	updatedModel.overlayCursor = otherIdx
	newModel, _ = updatedModel.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updatedModel = newModel.(Model)

	if updatedModel.activeOverlay != overlayNone {
		t.Error("expected overlay to close after selection")
	}

	// 4. Test /fork command
	updatedModel.textarea.SetValue("/fork my-feature")
	newModel, _ = updatedModel.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updatedModel = newModel.(Model)

	if updatedModel.activeBranch != "my-feature" {
		t.Errorf("expected active branch to be 'my-feature' after /fork, got %q", updatedModel.activeBranch)
	}

	// 5. Test /tree command
	updatedModel.textarea.SetValue("/tree")
	newModel, _ = updatedModel.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updatedModel = newModel.(Model)

	if updatedModel.activeOverlay != overlayBranchTree {
		t.Errorf("expected activeOverlay to be overlayBranchTree, got %d", updatedModel.activeOverlay)
	}

	// Select main branch
	mainIdx := -1
	for idx, item := range updatedModel.overlayItems {
		if strings.Contains(item, "main") {
			mainIdx = idx
			break
		}
	}
	if mainIdx == -1 {
		t.Fatalf("could not find main branch in tree overlay items: %+v", updatedModel.overlayItems)
	}

	updatedModel.overlayCursor = mainIdx
	newModel, _ = updatedModel.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updatedModel = newModel.(Model)

	if updatedModel.activeBranch != "main" {
		t.Errorf("expected active branch to switch back to 'main', got %q", updatedModel.activeBranch)
	}
	if updatedModel.activeOverlay != overlayNone {
		t.Error("expected overlay to close after selection")
	}

	// 6. Test /compact command TUI state transition
	updatedModel.textarea.SetValue("/compact focus on details")
	newModel, cmd = updatedModel.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updatedModel = newModel.(Model)

	if updatedModel.status != "thinking" {
		t.Errorf("expected status to be 'thinking' during compaction, got %q", updatedModel.status)
	}
	if cmd == nil {
		t.Error("expected non-nil cmd for /compact")
	}

	// Test compactFinishedMsg handling (success case)
	newModel, _ = updatedModel.Update(compactFinishedMsg{err: nil})
	updatedModel = newModel.(Model)
	if updatedModel.status != "idle" {
		t.Errorf("expected status to revert to 'idle' on successful compaction, got %q", updatedModel.status)
	}

	// Test compactFinishedMsg handling (error case)
	newModel, _ = updatedModel.Update(compactFinishedMsg{err: errors.New("mock error")})
	updatedModel = newModel.(Model)
	if updatedModel.status != "error" {
		t.Errorf("expected status to be 'error' on failed compaction, got %q", updatedModel.status)
	}
	if !strings.Contains(updatedModel.errorMessage, "mock error") {
		t.Errorf("expected error message to contain 'mock error', got %q", updatedModel.errorMessage)
	}
}

func TestTUI_ModelSelector(t *testing.T) {
	a, tempDir := setupTUIApp(t)
	defer os.RemoveAll(tempDir)

	m := NewModel(a)

	if a.ActiveModel().ID != "gpt-5.4" {
		t.Errorf("expected default model 'gpt-5.4', got %q", a.ActiveModel().ID)
	}

	newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	updatedModel := newModel.(Model)

	if updatedModel.activeOverlay != overlayModelSelector {
		t.Errorf("expected activeOverlay to be overlayModelSelector, got %d", updatedModel.activeOverlay)
	}
	if len(updatedModel.overlayItems) != 4 {
		t.Fatalf("expected 4 model options, got %d", len(updatedModel.overlayItems))
	}

	updatedModel.overlayCursor = 3
	newModel, _ = updatedModel.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updatedModel = newModel.(Model)

	if updatedModel.activeOverlay != overlayNone {
		t.Error("expected overlay to close after selecting model")
	}
	if a.ActiveModel().ID != "gpt-5.5" {
		t.Errorf("expected active model to switch to 'gpt-5.5', got %q", a.ActiveModel().ID)
	}

	newModel, _ = updatedModel.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	updatedModel = newModel.(Model)

	if a.ActiveModel().ID != "gpt-5.3-codex-spark" {
		t.Errorf("expected cycled active model to be 'gpt-5.3-codex-spark', got %q", a.ActiveModel().ID)
	}

	newModel, _ = updatedModel.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	updatedModel = newModel.(Model)
	if a.ActiveModel().ID != "gpt-5.4" {
		t.Errorf("expected cycled active model to be 'gpt-5.4', got %q", a.ActiveModel().ID)
	}

	viewStr := updatedModel.View()
	if !strings.Contains(viewStr, "Model: gpt-5.4") {
		t.Errorf("expected header to contain 'Model: gpt-5.4', got: %q", viewStr)
	}
}

type mockAgentRunner struct {
	sink agent.EventSink
}

func (m *mockAgentRunner) Run(ctx context.Context, branchID string, userInput string, maxTurnSteps int) error {
	return nil
}

func TestTUI_FallbackConsentOverlay(t *testing.T) {
	a, tempDir := setupTUIApp(t)
	defer os.RemoveAll(tempDir)

	// Register a fallback key
	fallbackKey := &auth.APIKey{
		Label:        "tui-fallback-key",
		Key:          "sk-tui-12345",
		Provider:     "openai",
		DefaultModel: "gpt-5.3-codex-spark",
	}
	if err := auth.AddKey(fallbackKey); err != nil {
		t.Fatalf("failed to add API key: %v", err)
	}

	m := NewModel(a)
	m.lastPrompt = "test prompt"

	// 1. Simulate receiving app.ExhaustedMsg
	exhausted := app.ExhaustedMsg{
		Message:  "ChatGPT limit reached.",
		PlanType: "Free",
		ResetsAt: "2026-06-15T23:59:59Z",
	}
	newModel, _ := m.Update(exhausted)
	updatedModel := newModel.(Model)

	if updatedModel.activeOverlay != overlayFallbackConsent {
		t.Errorf("expected activeOverlay to be overlayFallbackConsent, got %d", updatedModel.activeOverlay)
	}
	if len(updatedModel.overlayItems) != 2 {
		t.Fatalf("expected 2 overlay options (key + decline), got %d: %+v", len(updatedModel.overlayItems), updatedModel.overlayItems)
	}
	if updatedModel.overlayItems[0] != "tui-fallback-key" || updatedModel.overlayItems[1] != "Decline Fallback" {
		t.Errorf("expected options 'tui-fallback-key' and 'Decline Fallback', got %+v", updatedModel.overlayItems)
	}

	// Verify View contains warning & resets info
	viewStr := updatedModel.View()
	if !strings.Contains(viewStr, "ChatGPT limit reached.") {
		t.Errorf("expected view to contain exhaustion message, got: %q", viewStr)
	}
	if !strings.Contains(viewStr, "Resets at: 2026-06-15T23:59:59Z") {
		t.Errorf("expected view to contain resets time, got: %q", viewStr)
	}
	if !strings.Contains(viewStr, "Warning: Fallback key uses official OpenAI billing") {
		t.Errorf("expected view to contain billing warning, got: %q", viewStr)
	}

	// 2. Test Decline option
	updatedModel.overlayCursor = 1 // Decline Fallback
	declModel, _ := updatedModel.Update(tea.KeyMsg{Type: tea.KeyEnter})
	declModelUpdated := declModel.(Model)

	if declModelUpdated.activeOverlay != overlayNone {
		t.Error("expected overlay to close on decline")
	}
	if declModelUpdated.status != "error" {
		t.Errorf("expected status 'error' on decline, got %s", declModelUpdated.status)
	}
	if declModelUpdated.errorMessage != "ChatGPT limit reached." {
		t.Errorf("expected error message to be exhaustion message, got %q", declModelUpdated.errorMessage)
	}

	// 3. Test Select key option
	// Reset back to consent overlay
	newModel, _ = m.Update(exhausted)
	updatedModel = newModel.(Model)

	updatedModel.overlayCursor = 0 // tui-fallback-key
	selModel, cmd := updatedModel.Update(tea.KeyMsg{Type: tea.KeyEnter})
	selModelUpdated := selModel.(Model)

	if selModelUpdated.activeOverlay != overlayNone {
		t.Error("expected overlay to close on select key")
	}
	if selModelUpdated.status != "thinking" {
		t.Errorf("expected status 'thinking' on retry, got %s", selModelUpdated.status)
	}
	if cmd == nil {
		t.Error("expected non-nil cmd for StartTurn retry")
	}

	// Verify that fallback auth was correctly set on the app
	fbAuth := selModelUpdated.app.FallbackAuth()
	if fbAuth == nil {
		t.Error("expected fallback auth to be set on the app")
	} else {
		headers := fbAuth.RequestHeaders()
		if headers["Authorization"] != "Bearer sk-tui-12345" {
			t.Errorf("expected Authorization header Bearer sk-tui-12345, got %q", headers["Authorization"])
		}
	}

	// 4. Test no-keys-registered behavior
	// Clean up registered keys
	if err := auth.RemoveKey("tui-fallback-key"); err != nil {
		t.Fatalf("failed to remove API key: %v", err)
	}

	mNoKeys := NewModel(a)
	newModel, _ = mNoKeys.Update(exhausted)
	updatedModel = newModel.(Model)

	if len(updatedModel.overlayItems) != 1 {
		t.Fatalf("expected 1 overlay option (decline only), got %d: %+v", len(updatedModel.overlayItems), updatedModel.overlayItems)
	}
	if updatedModel.overlayItems[0] != "Decline Fallback" {
		t.Errorf("expected sole option 'Decline Fallback', got %q", updatedModel.overlayItems[0])
	}
}
