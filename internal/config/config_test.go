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
