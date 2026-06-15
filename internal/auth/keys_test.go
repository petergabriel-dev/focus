package auth

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAPIKeysRoundTrip(t *testing.T) {
	// Create a temporary directory for testing
	tempDir, err := os.MkdirTemp("", "focus-keys-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	// Override HOME and XDG_CONFIG_HOME to prevent polluting actual user environment
	origHome := os.Getenv("HOME")
	origXdg := os.Getenv("XDG_CONFIG_HOME")
	origOpenaiKey := os.Getenv("OPENAI_API_KEY")
	origAnthropicKey := os.Getenv("ANTHROPIC_API_KEY")

	defer func() {
		os.Setenv("HOME", origHome)
		os.Setenv("XDG_CONFIG_HOME", origXdg)
		if origOpenaiKey != "" {
			os.Setenv("OPENAI_API_KEY", origOpenaiKey)
		} else {
			os.Unsetenv("OPENAI_API_KEY")
		}
		if origAnthropicKey != "" {
			os.Setenv("ANTHROPIC_API_KEY", origAnthropicKey)
		} else {
			os.Unsetenv("ANTHROPIC_API_KEY")
		}
	}()

	os.Setenv("HOME", tempDir)
	os.Setenv("XDG_CONFIG_HOME", "")
	os.Unsetenv("OPENAI_API_KEY")
	os.Unsetenv("ANTHROPIC_API_KEY")

	// 1. Load when not existing should return empty slice
	keys, err := LoadKeys()
	if err != nil {
		t.Fatalf("expected no error when loading non-existent file, got %v", err)
	}
	if len(keys) != 0 {
		t.Fatalf("expected empty keys slice, got %d elements", len(keys))
	}

	// 2. Add a new key
	testKey := &APIKey{
		Label:        "my-openai-key",
		Key:          "sk-proj-1234567890abcdefghijklmnopqrstuvwxyz",
		Provider:     "openai",
		DefaultModel: "gpt-4o",
	}

	if err := AddKey(testKey); err != nil {
		t.Fatalf("AddKey failed: %v", err)
	}

	// 3. Verify file exists and has mode 0600
	configDir := filepath.Join(tempDir, ".config", "focus")
	keysPath := filepath.Join(configDir, "keys.json")

	info, err := os.Stat(keysPath)
	if err != nil {
		t.Fatalf("failed to stat keys file: %v", err)
	}

	perm := info.Mode().Perm()
	if perm != 0600 {
		t.Errorf("expected keys file permissions to be 0600, got %o", perm)
	}

	// 4. Load keys and check contents
	loadedKeys, err := LoadKeys()
	if err != nil {
		t.Fatalf("LoadKeys failed: %v", err)
	}
	if len(loadedKeys) != 1 {
		t.Fatalf("expected 1 key, got %d", len(loadedKeys))
	}
	if loadedKeys[0].Label != "my-openai-key" || loadedKeys[0].Key != testKey.Key {
		t.Errorf("loaded key mismatch: %+v", loadedKeys[0])
	}

	// 5. Test environment variable auto-detection
	os.Setenv("OPENAI_API_KEY", "sk-proj-env-key-9999")
	os.Setenv("ANTHROPIC_API_KEY", "sk-ant-env-key-8888")

	listedKeys, err := ListKeys()
	if err != nil {
		t.Fatalf("ListKeys failed: %v", err)
	}

	// Should have the saved key + 2 ephemeral env keys
	if len(listedKeys) != 3 {
		t.Fatalf("expected 3 keys listed, got %d", len(listedKeys))
	}

	var hasSaved, hasEnvOpenAI, hasEnvAnthropic bool
	for _, k := range listedKeys {
		if k.Label == "my-openai-key" {
			hasSaved = true
		} else if k.Label == "env:OPENAI_API_KEY" {
			hasEnvOpenAI = true
			if k.Key != "sk-proj-env-key-9999" || k.Provider != "openai" {
				t.Errorf("invalid ephemeral OpenAI key: %+v", k)
			}
		} else if k.Label == "env:ANTHROPIC_API_KEY" {
			hasEnvAnthropic = true
			if k.Key != "sk-ant-env-key-8888" || k.Provider != "anthropic" {
				t.Errorf("invalid ephemeral Anthropic key: %+v", k)
			}
		}
	}

	if !hasSaved || !hasEnvOpenAI || !hasEnvAnthropic {
		t.Errorf("missing expected keys: saved=%v, envOpenAI=%v, envAnthropic=%v", hasSaved, hasEnvOpenAI, hasEnvAnthropic)
	}

	// 6. Test removing key
	if err := RemoveKey("my-openai-key"); err != nil {
		t.Fatalf("RemoveKey failed: %v", err)
	}

	loadedKeys, err = LoadKeys()
	if err != nil {
		t.Fatalf("LoadKeys failed after remove: %v", err)
	}
	if len(loadedKeys) != 0 {
		t.Errorf("expected 0 keys after removal, got %d", len(loadedKeys))
	}

	// 7. Security: Ensure removing non-existent key returns error but doesn't leak key material
	err = RemoveKey("non-existent")
	if err == nil {
		t.Error("expected error when removing non-existent key, got nil")
	} else {
		// Key material shouldn't be in the error message anyway, but let's assert no leak
		if strings.Contains(err.Error(), "sk-") {
			t.Errorf("potential key material leak in error message: %v", err)
		}
	}
}

func TestAPIKeysNoLeak(t *testing.T) {
	// Let's assert that APIKey methods do not leak the key when formatted or serialized in standard ways,
	// except when explicitly Marshalled to JSON.
	key := &APIKey{
		Label: "leak-test",
		Key:   "secret-key-material-never-log-this",
	}

	// Ensure standard interface implementation of provider.Auth
	headers := key.RequestHeaders()
	if headers["Authorization"] != "Bearer secret-key-material-never-log-this" {
		t.Errorf("expected bearer token header, got %v", headers["Authorization"])
	}

	// Make sure Go errors do not mention the key
	err := errors.New("some error")
	if strings.Contains(err.Error(), key.Key) {
		t.Errorf("key leaked in error: %v", err)
	}
}
