package auth

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCredentialsExpiry(t *testing.T) {
	now := time.Now()
	nowMs := now.UnixNano() / int64(time.Millisecond)

	tests := []struct {
		name    string
		expires int64
		t       time.Time
		want    bool
	}{
		{
			name:    "not expired (future)",
			expires: nowMs + 1000,
			t:       now,
			want:    false,
		},
		{
			name:    "expired (exact match)",
			expires: nowMs,
			t:       now,
			want:    true,
		},
		{
			name:    "expired (past)",
			expires: nowMs - 1000,
			t:       now,
			want:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			creds := &Credentials{
				Expires: tt.expires,
			}
			if got := creds.IsExpired(tt.t); got != tt.want {
				t.Errorf("IsExpired() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCredentialsRoundTrip(t *testing.T) {
	// Create a temporary directory for testing
	tempDir, err := os.MkdirTemp("", "focus-auth-test")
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

	// 1. Load when not existing
	_, err = Load()
	if !errors.Is(err, ErrNoCredentials) {
		t.Fatalf("expected ErrNoCredentials when loading non-existent file, got %v", err)
	}

	// 2. Save new credentials
	testCreds := &Credentials{
		Access:    "secret-access-token",
		Refresh:   "secret-refresh-token",
		Expires:   1234567890,
		AccountID: "user-account-id",
	}

	if err := Save(testCreds); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	// 3. Verify file exists, has mode 0600, and is the only file in the directory (except maybe temp files)
	configDir := filepath.Join(tempDir, ".config", "focus")
	credPath := filepath.Join(configDir, "credentials.json")

	info, err := os.Stat(credPath)
	if err != nil {
		t.Fatalf("failed to stat credentials file: %v", err)
	}

	perm := info.Mode().Perm()
	if perm != 0600 {
		t.Errorf("expected credentials file permissions to be 0600, got %o", perm)
	}

	// Check if there are any lingering temp files in the directory
	files, err := os.ReadDir(configDir)
	if err != nil {
		t.Fatalf("failed to read config dir: %v", err)
	}
	if len(files) != 1 || files[0].Name() != "credentials.json" {
		t.Errorf("expected only 'credentials.json' in config dir, found: %v", files)
	}

	// 4. Load back and verify fields
	loadedCreds, err := Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	if loadedCreds.Access != testCreds.Access {
		t.Errorf("Access mismatch: got %q, want %q", loadedCreds.Access, testCreds.Access)
	}
	if loadedCreds.Refresh != testCreds.Refresh {
		t.Errorf("Refresh mismatch: got %q, want %q", loadedCreds.Refresh, testCreds.Refresh)
	}
	if loadedCreds.Expires != testCreds.Expires {
		t.Errorf("Expires mismatch: got %d, want %d", loadedCreds.Expires, testCreds.Expires)
	}
	if loadedCreds.AccountID != testCreds.AccountID {
		t.Errorf("AccountID mismatch: got %q, want %q", loadedCreds.AccountID, testCreds.AccountID)
	}
}
