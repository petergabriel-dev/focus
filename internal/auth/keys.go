package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/petergabriel-dev/focus/internal/config"
)

// APIKey represents a labeled API key for fallback authentication.
type APIKey struct {
	Label        string `json:"label"`
	Key          string `json:"key"`
	Provider     string `json:"provider"`
	DefaultModel string `json:"defaultModel"`
}

// RequestHeaders returns the HTTP headers required for this API key.
func (k *APIKey) RequestHeaders() map[string]string {
	if k == nil {
		return nil
	}
	return map[string]string{
		"Authorization": "Bearer " + k.Key,
	}
}

// BaseURL returns the custom base URL if defined, otherwise the official OpenAI API base URL.
func (k *APIKey) BaseURL() string {
	if k == nil {
		return ""
	}
	if k.Provider == "openai" || k.Provider == "" {
		return "https://api.openai.com/v1"
	}
	return ""
}

// LoadKeys reads the keys from keys.json. If the file doesn't exist, it returns an empty slice.
func LoadKeys() ([]*APIKey, error) {
	path, err := config.KeysPath()
	if err != nil {
		return nil, fmt.Errorf("resolve keys path: %w", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []*APIKey{}, nil
		}
		return nil, fmt.Errorf("read keys file: %w", err)
	}

	if len(data) == 0 {
		return []*APIKey{}, nil
	}

	var keys []*APIKey
	if err := json.Unmarshal(data, &keys); err != nil {
		return nil, fmt.Errorf("unmarshal keys: %w", err)
	}
	return keys, nil
}

// SaveKeys writes the keys to keys.json atomically.
func SaveKeys(keys []*APIKey) error {
	path, err := config.KeysPath()
	if err != nil {
		return fmt.Errorf("resolve keys path: %w", err)
	}

	dir := filepath.Dir(path)
	tempFile, err := os.CreateTemp(dir, "keys.*.json")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	defer func() {
		if tempFile != nil {
			tempFile.Close()
			os.Remove(tempFile.Name())
		}
	}()

	if err := tempFile.Chmod(0600); err != nil {
		return fmt.Errorf("chmod temp file: %w", err)
	}

	encoder := json.NewEncoder(tempFile)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(keys); err != nil {
		return fmt.Errorf("encode keys: %w", err)
	}

	if err := tempFile.Sync(); err != nil {
		return fmt.Errorf("sync temp file: %w", err)
	}

	if err := tempFile.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	name := tempFile.Name()
	tempFile = nil

	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return fmt.Errorf("atomic rename: %w", err)
	}
	return nil
}

// AddKey adds a new key to the store. If the label already exists, it is overwritten.
func AddKey(newKey *APIKey) error {
	if newKey.Label == "" {
		return errors.New("label cannot be empty")
	}
	if newKey.Key == "" {
		return errors.New("key cannot be empty")
	}
	keys, err := LoadKeys()
	if err != nil {
		return err
	}

	found := false
	for i, k := range keys {
		if k.Label == newKey.Label {
			keys[i] = newKey
			found = true
			break
		}
	}
	if !found {
		keys = append(keys, newKey)
	}

	return SaveKeys(keys)
}

// RemoveKey removes a key by label.
func RemoveKey(label string) error {
	keys, err := LoadKeys()
	if err != nil {
		return err
	}

	var newKeys []*APIKey
	found := false
	for _, k := range keys {
		if k.Label == label {
			found = true
			continue
		}
		newKeys = append(newKeys, k)
	}
	if !found {
		return fmt.Errorf("key with label %q not found", label)
	}

	return SaveKeys(newKeys)
}

// ListKeys returns all keys from the store plus env-detected ephemeral keys.
func ListKeys() ([]*APIKey, error) {
	keys, err := LoadKeys()
	if err != nil {
		return nil, err
	}

	// Detect OPENAI_API_KEY
	if val := os.Getenv("OPENAI_API_KEY"); val != "" {
		found := false
		for _, k := range keys {
			if k.Label == "env:OPENAI_API_KEY" {
				found = true
				break
			}
		}
		if !found {
			keys = append(keys, &APIKey{
				Label:        "env:OPENAI_API_KEY",
				Key:          val,
				Provider:     "openai",
				DefaultModel: "gpt-4o",
			})
		}
	}

	// Detect other common provider environment variables
	envVars := map[string]string{
		"ANTHROPIC_API_KEY": "anthropic",
		"GEMINI_API_KEY":    "gemini",
	}
	for envVar, provider := range envVars {
		if val := os.Getenv(envVar); val != "" {
			label := "env:" + envVar
			found := false
			for _, k := range keys {
				if k.Label == label {
					found = true
					break
				}
			}
			if !found {
				keys = append(keys, &APIKey{
					Label:        label,
					Key:          val,
					Provider:     provider,
					DefaultModel: "gpt-4o",
				})
			}
		}
	}

	return keys, nil
}
