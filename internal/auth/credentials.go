package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/petergabriel-dev/focus/internal/config"
)

// ErrNoCredentials is returned when the credentials file does not exist or is empty.
var ErrNoCredentials = errors.New("no credentials found")

// Credentials holds OAuth token material and metadata.
type Credentials struct {
	Access    string `json:"access"`
	Refresh   string `json:"refresh"`
	Expires   int64  `json:"expires"` // ms-epoch (milliseconds since Unix epoch)
	AccountID string `json:"accountId"`
}

// IsExpired reports whether the credentials are expired relative to the given time.
// It is expired if now >= Expires (converted to milliseconds).
func (c *Credentials) IsExpired(t time.Time) bool {
	nowMs := t.UnixNano() / int64(time.Millisecond)
	return nowMs >= c.Expires
}

// Load reads the credentials from the resolved config credentials file.
// If the file does not exist, it returns ErrNoCredentials.
func Load() (*Credentials, error) {
	path, err := config.CredentialsPath()
	if err != nil {
		// Do not return raw path or parameters in a way that leaks secrets (path itself is fine, but be careful).
		return nil, fmt.Errorf("resolve credentials path: %w", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNoCredentials
		}
		return nil, fmt.Errorf("read credentials file: %w", err)
	}

	if len(data) == 0 {
		return nil, ErrNoCredentials
	}

	var creds Credentials
	if err := json.Unmarshal(data, &creds); err != nil {
		return nil, fmt.Errorf("unmarshal credentials: %w", err)
	}

	return &creds, nil
}

// Save writes the credentials to the resolved config credentials file.
// It uses a temp-file write followed by an atomic rename with mode 0600 permissions.
func Save(creds *Credentials) error {
	if creds == nil {
		return errors.New("cannot save nil credentials")
	}

	path, err := config.CredentialsPath()
	if err != nil {
		return fmt.Errorf("resolve credentials path: %w", err)
	}

	dir := filepath.Dir(path)
	// Create a temp file in the same directory to guarantee atomic rename
	tempFile, err := os.CreateTemp(dir, "credentials.*.json")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	defer func() {
		if tempFile != nil {
			tempFile.Close()
			os.Remove(tempFile.Name())
		}
	}()

	// Restrict permissions to 0600 on the temp file
	if err := tempFile.Chmod(0600); err != nil {
		return fmt.Errorf("chmod temp file: %w", err)
	}

	encoder := json.NewEncoder(tempFile)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(creds); err != nil {
		return fmt.Errorf("encode credentials: %w", err)
	}

	if err := tempFile.Sync(); err != nil {
		return fmt.Errorf("sync temp file: %w", err)
	}

	if err := tempFile.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	name := tempFile.Name()
	tempFile = nil // disable cleanup defer

	if err := os.Rename(name, path); err != nil {
		os.Remove(name) // clean up on failure
		return fmt.Errorf("atomic rename: %w", err)
	}

	return nil
}

// RequestHeaders returns the HTTP headers required for this credential.
func (c *Credentials) RequestHeaders() map[string]string {
	if c == nil {
		return nil
	}
	return map[string]string{
		"Authorization":      "Bearer " + c.Access,
		"chatgpt-account-id": c.AccountID,
	}
}

// BaseURL returns the custom base URL if any, or empty string.
func (c *Credentials) BaseURL() string {
	return ""
}
