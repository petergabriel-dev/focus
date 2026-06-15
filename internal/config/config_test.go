package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirAndCredentialsPath(t *testing.T) {
	// Create a temporary directory for testing
	tempDir, err := os.MkdirTemp("", "focus-config-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	// Override HOME and XDG_CONFIG_HOME to prevent polluting actual user environment
	origHome := os.Getenv("HOME")
	origXdg := os.Getenv("XDG_CONFIG_HOME")
	defer func() {
		os.Setenv("HOME", origHome)
		os.Setenv("XDG_CONFIG_HOME", origXdg)
	}()

	os.Setenv("HOME", tempDir)
	os.Setenv("XDG_CONFIG_HOME", "")

	// 1. Test CredentialsPath ends with focus/credentials.json
	credPath, err := CredentialsPath()
	if err != nil {
		t.Fatalf("CredentialsPath failed: %v", err)
	}

	expectedSuffix := filepath.Join("focus", "credentials.json")
	if !strings.HasSuffix(credPath, expectedSuffix) {
		t.Errorf("expected path to end with %q, got %q", expectedSuffix, credPath)
	}

	// 2. Test directory creation and mode 0700
	configDir := filepath.Dir(credPath)
	info, err := os.Stat(configDir)
	if err != nil {
		t.Fatalf("failed to stat config dir: %v", err)
	}

	if !info.IsDir() {
		t.Errorf("expected %q to be a directory", configDir)
	}

	// On Unix/macOS, check permissions.
	// Mode permissions are represented by the lower 9 bits.
	// We want 0700 (drwx------).
	mode := info.Mode().Perm()
	if mode != 0700 {
		t.Errorf("expected directory mode 0700, got %o", mode)
	}
}

func TestSessionsDirAndSessionPath(t *testing.T) {
	// Create a temporary directory for testing
	tempDir, err := os.MkdirTemp("", "focus-sessions-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	// Override HOME and XDG_CONFIG_HOME
	origHome := os.Getenv("HOME")
	origXdg := os.Getenv("XDG_CONFIG_HOME")
	defer func() {
		os.Setenv("HOME", origHome)
		os.Setenv("XDG_CONFIG_HOME", origXdg)
	}()

	os.Setenv("HOME", "")
	os.Setenv("XDG_CONFIG_HOME", tempDir)

	sessionsDir, err := SessionsDir()
	if err != nil {
		t.Fatalf("SessionsDir failed: %v", err)
	}

	expectedSessionsDir := filepath.Join(tempDir, "focus", "sessions")
	if sessionsDir != expectedSessionsDir {
		t.Errorf("expected sessions dir to be %q, got %q", expectedSessionsDir, sessionsDir)
	}

	info, err := os.Stat(sessionsDir)
	if err != nil {
		t.Fatalf("failed to stat sessions dir: %v", err)
	}

	if !info.IsDir() {
		t.Errorf("expected sessions dir to be a directory")
	}

	mode := info.Mode().Perm()
	if mode != 0700 {
		t.Errorf("expected sessions dir mode 0700, got %o", mode)
	}

	// Test SessionPath
	sessionJSONPath, err := SessionPath("sess_abc", "session.json")
	if err != nil {
		t.Fatalf("SessionPath failed: %v", err)
	}

	expectedJSONPath := filepath.Join(expectedSessionsDir, "sess_abc", "session.json")
	if sessionJSONPath != expectedJSONPath {
		t.Errorf("expected session.json path to be %q, got %q", expectedJSONPath, sessionJSONPath)
	}
}

func TestSettings(t *testing.T) {
	// Create a temporary directory for testing
	tempDir, err := os.MkdirTemp("", "focus-settings-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	// Override HOME and XDG_CONFIG_HOME
	origHome := os.Getenv("HOME")
	origXdg := os.Getenv("XDG_CONFIG_HOME")
	defer func() {
		os.Setenv("HOME", origHome)
		os.Setenv("XDG_CONFIG_HOME", origXdg)
	}()

	os.Setenv("HOME", "")
	os.Setenv("XDG_CONFIG_HOME", tempDir)

	// 1. Loading when file is missing -> returns defaults
	s, err := LoadSettings()
	if err != nil {
		t.Fatalf("LoadSettings failed on missing file: %v", err)
	}
	if !s.Compaction.Enabled {
		t.Errorf("expected compaction.enabled default to be true")
	}
	if s.Compaction.ReserveTokens != 16384 {
		t.Errorf("expected compaction.reserveTokens default to be 16384, got %d", s.Compaction.ReserveTokens)
	}
	if s.Compaction.KeepRecentTokens != 20000 {
		t.Errorf("expected compaction.keepRecentTokens default to be 20000, got %d", s.Compaction.KeepRecentTokens)
	}

	// 2. Modify, save, and reload -> should round-trip
	s.Compaction.Enabled = false
	s.Compaction.ReserveTokens = 5000
	s.Compaction.KeepRecentTokens = 15000

	if err := s.Save(); err != nil {
		t.Fatalf("Settings.Save failed: %v", err)
	}

	// Verify file permissions
	path, err := SettingsPath()
	if err != nil {
		t.Fatalf("SettingsPath failed: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("failed to stat settings.json: %v", err)
	}
	mode := info.Mode().Perm()
	if mode != 0600 {
		t.Errorf("expected settings.json file mode 0600, got %o", mode)
	}

	// Reload
	reloaded, err := LoadSettings()
	if err != nil {
		t.Fatalf("LoadSettings failed on saved file: %v", err)
	}
	if reloaded.Compaction.Enabled {
		t.Errorf("expected loaded compaction.enabled to be false")
	}
	if reloaded.Compaction.ReserveTokens != 5000 {
		t.Errorf("expected loaded compaction.reserveTokens to be 5000, got %d", reloaded.Compaction.ReserveTokens)
	}
	if reloaded.Compaction.KeepRecentTokens != 15000 {
		t.Errorf("expected loaded compaction.keepRecentTokens to be 15000, got %d", reloaded.Compaction.KeepRecentTokens)
	}
}
