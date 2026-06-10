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
