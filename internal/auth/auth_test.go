package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestEnsureValid(t *testing.T) {
	// Create a temporary directory for config
	tempDir, err := os.MkdirTemp("", "focus-public-auth-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	// Override environment variables
	origHome := os.Getenv("HOME")
	origXdg := os.Getenv("XDG_CONFIG_HOME")
	defer func() {
		os.Setenv("HOME", origHome)
		os.Setenv("XDG_CONFIG_HOME", origXdg)
	}()
	os.Setenv("HOME", tempDir)
	os.Setenv("XDG_CONFIG_HOME", "")

	// Prepare mock access token
	mockAccessToken := makeMockJWT(map[string]interface{}{
		"https://api.openai.com/auth": map[string]interface{}{
			"chatgpt_account_id": "public-test-acc",
		},
	})

	// Setup mock server
	var mockStatus int
	var mockResponseBody []byte
	var callCount int

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(mockStatus)
		_, _ = w.Write(mockResponseBody)
	}))
	defer ts.Close()

	// Redirect TokenURL
	origTokenURL := TokenURL
	TokenURL = ts.URL
	defer func() {
		TokenURL = origTokenURL
	}()

	t.Run("non-expired credentials bypass refresh", func(t *testing.T) {
		callCount = 0
		initial := &Credentials{
			Access:    "valid-access",
			Refresh:   "valid-refresh",
			Expires:   (time.Now().Add(1 * time.Hour).UnixNano() / int64(time.Millisecond)),
			AccountID: "public-test-acc",
		}
		if err := Save(initial); err != nil {
			t.Fatalf("failed to save initial: %v", err)
		}

		creds, err := EnsureValid(context.Background())
		if err != nil {
			t.Fatalf("EnsureValid failed: %v", err)
		}

		if creds.Access != "valid-access" {
			t.Errorf("expected original access token, got %q", creds.Access)
		}
		if callCount != 0 {
			t.Errorf("expected no refresh network call, got %d", callCount)
		}
	})

	t.Run("expired credentials trigger refresh and rewrite file", func(t *testing.T) {
		callCount = 0
		mockStatus = http.StatusOK
		respObj := map[string]interface{}{
			"access_token":  mockAccessToken,
			"refresh_token": "brand-new-refresh-token",
			"expires_in":    3600,
		}
		mockResponseBody, _ = json.Marshal(respObj)

		// Save an expired credential
		initial := &Credentials{
			Access:    "expired-access",
			Refresh:   "old-refresh",
			Expires:   (time.Now().Add(-1 * time.Hour).UnixNano() / int64(time.Millisecond)),
			AccountID: "public-test-acc",
		}
		if err := Save(initial); err != nil {
			t.Fatalf("failed to save expired: %v", err)
		}

		creds, err := EnsureValid(context.Background())
		if err != nil {
			t.Fatalf("EnsureValid failed: %v", err)
		}

		if creds.Access != mockAccessToken {
			t.Errorf("expected refreshed access token, got %q", creds.Access)
		}
		if creds.Refresh != "brand-new-refresh-token" {
			t.Errorf("expected new refresh token, got %q", creds.Refresh)
		}
		if callCount != 1 {
			t.Errorf("expected exactly 1 refresh call, got %d", callCount)
		}

		// Verify that file was rewritten
		loaded, err := Load()
		if err != nil {
			t.Fatalf("failed to load after refresh: %v", err)
		}
		if loaded.Access != mockAccessToken {
			t.Errorf("expected rewritten file to contain new access token")
		}
		if loaded.Refresh != "brand-new-refresh-token" {
			t.Errorf("expected rewritten file to contain new refresh token")
		}
	})

	t.Run("failed refresh returns needs-relogin error", func(t *testing.T) {
		callCount = 0
		mockStatus = http.StatusBadRequest
		respObj := map[string]interface{}{
			"error": "invalid_grant",
		}
		mockResponseBody, _ = json.Marshal(respObj)

		// Save an expired credential
		initial := &Credentials{
			Access:    "expired-access",
			Refresh:   "dead-refresh",
			Expires:   (time.Now().Add(-1 * time.Hour).UnixNano() / int64(time.Millisecond)),
			AccountID: "public-test-acc",
		}
		if err := Save(initial); err != nil {
			t.Fatalf("failed to save expired: %v", err)
		}

		_, err := EnsureValid(context.Background())
		if err == nil {
			t.Fatal("expected EnsureValid to fail, got nil")
		}

		if !errors.Is(err, ErrNeedsReLogin) {
			t.Errorf("expected error to wrap ErrNeedsReLogin, got: %v", err)
		}
	})
}
