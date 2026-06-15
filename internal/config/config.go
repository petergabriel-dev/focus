package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
)

// Dir returns the absolute path to the Focus configuration root directory (~/.config/focus).
// It resolves the directory in a fallback-aware manner:
//  1. If XDG_CONFIG_HOME is set, it uses $XDG_CONFIG_HOME/focus.
//  2. On macOS (darwin) and other Unix-like systems, if $HOME is set, it defaults to $HOME/.config/focus
//     to maintain XDG-style paths as specified in the design.
//  3. Otherwise, it falls back to os.UserConfigDir() joined with "focus".
//  4. If os.UserConfigDir() fails, it falls back to os.UserHomeDir() joined with ".config/focus".
//  5. If that also fails, it falls back to a ".focus" directory in the current working directory.
//
// It ensures that the configuration root directory exists with 0700 permissions.
func Dir() (string, error) {
	var configDir string

	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		configDir = filepath.Join(xdg, "focus")
	} else if runtime.GOOS == "darwin" || runtime.GOOS != "windows" {
		// Prefer XDG-style on macOS and Unix systems.
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			configDir = filepath.Join(home, ".config", "focus")
		}
	}

	if configDir == "" {
		if ucd, err := os.UserConfigDir(); err == nil && ucd != "" {
			configDir = filepath.Join(ucd, "focus")
		} else if home, err := os.UserHomeDir(); err == nil && home != "" {
			configDir = filepath.Join(home, ".config", "focus")
		} else {
			cwd, err := os.Getwd()
			if err == nil {
				configDir = filepath.Join(cwd, ".focus")
			} else {
				configDir = filepath.Join(os.TempDir(), "focus-config")
			}
		}
	}

	configDir, err := filepath.Abs(configDir)
	if err != nil {
		return "", err
	}

	// Ensure the directory exists
	if err := os.MkdirAll(configDir, 0700); err != nil {
		return "", err
	}

	// Explicit chmod to guarantee 0700 permissions regardless of umask
	if err := os.Chmod(configDir, 0700); err != nil {
		return "", err
	}

	return configDir, nil
}

// CredentialsPath returns the path to the credentials file within the config root.
// It ensures that the parent directory (config root) exists with 0700 permissions.
func CredentialsPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "credentials.json"), nil
}

// SessionsDir returns the path to the sessions directory within the config root.
// It ensures that the sessions directory exists with 0700 permissions.
func SessionsDir() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	sessionsDir := filepath.Join(dir, "sessions")
	if err := os.MkdirAll(sessionsDir, 0700); err != nil {
		return "", err
	}
	if err := os.Chmod(sessionsDir, 0700); err != nil {
		return "", err
	}
	return sessionsDir, nil
}

// SessionPath returns the path to the directory or a file within a session directory.
func SessionPath(sessionID string, parts ...string) (string, error) {
	sessionsDir, err := SessionsDir()
	if err != nil {
		return "", err
	}
	allParts := append([]string{sessionsDir, sessionID}, parts...)
	return filepath.Join(allParts...), nil
}

// CompactionSettings holds the settings for session compaction.
type CompactionSettings struct {
	Enabled          bool `json:"enabled"`
	ReserveTokens    int  `json:"reserveTokens"`
	KeepRecentTokens int  `json:"keepRecentTokens"`
}

// Settings holds the global Focus configuration settings.
type Settings struct {
	Compaction CompactionSettings `json:"compaction"`
}

// SettingsPath returns the path to the global settings file within the config root.
func SettingsPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "settings.json"), nil
}

// LoadSettings loads the settings from the global settings path, or returns default settings if it does not exist.
func LoadSettings() (*Settings, error) {
	path, err := SettingsPath()
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Settings{
				Compaction: CompactionSettings{
					Enabled:          true,
					ReserveTokens:    16384,
					KeepRecentTokens: 20000,
				},
			}, nil
		}
		return nil, err
	}

	var s Settings
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// Save writes the settings atomically to the global settings file path with 0600 permissions.
func (s *Settings) Save() error {
	path, err := SettingsPath()
	if err != nil {
		return err
	}

	dir := filepath.Dir(path)
	tmpFile, err := os.CreateTemp(dir, "atomic-settings-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	defer func() {
		if _, err := os.Stat(tmpPath); err == nil {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmpFile.Chmod(0600); err != nil {
		_ = tmpFile.Close()
		return err
	}

	encoder := json.NewEncoder(tmpFile)
	if err := encoder.Encode(s); err != nil {
		_ = tmpFile.Close()
		return err
	}

	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}

	return os.Rename(tmpPath, path)
}

// KeysPath returns the path to the keys.json file within the config root.
// It ensures that the parent directory (config root) exists with 0700 permissions.
func KeysPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "keys.json"), nil
}
