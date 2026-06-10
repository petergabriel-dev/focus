package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func makeMockJWT(claims map[string]interface{}) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payloadBytes, _ := json.Marshal(claims)
	payload := base64.RawURLEncoding.EncodeToString(payloadBytes)
	signature := base64.RawURLEncoding.EncodeToString([]byte("signature"))
	return header + "." + payload + "." + signature
}

func TestBuildAuthorizeURL(t *testing.T) {
	state := "test-state"
	challenge := "test-challenge"

	urlStr := BuildAuthorizeURL(state, challenge)
	u, err := url.Parse(urlStr)
	if err != nil {
		t.Fatalf("failed to parse generated URL: %v", err)
	}

	if u.Scheme != "https" || u.Host != "auth.openai.com" || u.Path != "/oauth/authorize" {
		t.Errorf("unexpected URL base: %s://%s%s", u.Scheme, u.Host, u.Path)
	}

	q := u.Query()
	expectedParams := map[string]string{
		"response_type":               "code",
		"client_id":                   ClientID,
		"redirect_uri":                RedirectURI,
		"scope":                       Scope,
		"code_challenge":              challenge,
		"code_challenge_method":       "S256",
		"state":                       state,
		"id_token_add_organizations":  "true",
		"codex_cli_simplified_flow":   "true",
		"originator":                  "pi",
	}

	for key, val := range expectedParams {
		if got := q.Get(key); got != val {
			t.Errorf("expected param %q to be %q, got %q", key, val, got)
		}
	}
}

func TestExtractAccountID(t *testing.T) {
	tests := []struct {
		name      string
		jwt       string
		wantID    string
		expectErr bool
	}{
		{
			name: "valid claim",
			jwt: makeMockJWT(map[string]interface{}{
				"https://api.openai.com/auth": map[string]interface{}{
					"chatgpt_account_id": "acc-123456",
				},
			}),
			wantID:    "acc-123456",
			expectErr: false,
		},
		{
			name:      "invalid segment count",
			jwt:       "header.payload",
			expectErr: true,
		},
		{
			name: "missing main claim",
			jwt: makeMockJWT(map[string]interface{}{
				"some_other_claim": "hello",
			}),
			expectErr: true,
		},
		{
			name: "claim is not object",
			jwt: makeMockJWT(map[string]interface{}{
				"https://api.openai.com/auth": "not-an-object",
			}),
			expectErr: true,
		},
		{
			name: "missing chatgpt_account_id",
			jwt: makeMockJWT(map[string]interface{}{
				"https://api.openai.com/auth": map[string]interface{}{
					"other_key": "some-val",
				},
			}),
			expectErr: true,
		},
		{
			name: "chatgpt_account_id is not string",
			jwt: makeMockJWT(map[string]interface{}{
				"https://api.openai.com/auth": map[string]interface{}{
					"chatgpt_account_id": 12345,
				},
			}),
			expectErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotID, err := ExtractAccountID(tt.jwt)
			if (err != nil) != tt.expectErr {
				t.Fatalf("ExtractAccountID() err = %v, expectErr = %v", err, tt.expectErr)
			}
			if !tt.expectErr && gotID != tt.wantID {
				t.Errorf("ExtractAccountID() = %q, want %q", gotID, tt.wantID)
			}
		})
	}
}

func TestExchangeAndRefresh(t *testing.T) {
	// Generate a valid mock access token with claim
	mockAccessToken := makeMockJWT(map[string]interface{}{
		"https://api.openai.com/auth": map[string]interface{}{
			"chatgpt_account_id": "test-account-id",
		},
	})

	var mockStatus int
	var mockResponseBody []byte
	var lastRequestBody string

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Log the body of the request
		bodyBytes, _ := io.ReadAll(r.Body)
		lastRequestBody = string(bodyBytes)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(mockStatus)
		_, _ = w.Write(mockResponseBody)
	}))
	defer ts.Close()

	// Redirect TokenURL to the mock server
	origTokenURL := TokenURL
	TokenURL = ts.URL
	defer func() {
		TokenURL = origTokenURL
	}()

	t.Run("successful exchange", func(t *testing.T) {
		mockStatus = http.StatusOK
		respObj := map[string]interface{}{
			"access_token":  mockAccessToken,
			"refresh_token": "new-refresh-token",
			"expires_in":    3600,
		}
		mockResponseBody, _ = json.Marshal(respObj)

		creds, err := ExchangeCode(context.Background(), "test-code", "test-verifier")
		if err != nil {
			t.Fatalf("ExchangeCode failed: %v", err)
		}

		if creds.Access != mockAccessToken {
			t.Errorf("Access token mismatch")
		}
		if creds.Refresh != "new-refresh-token" {
			t.Errorf("Refresh token mismatch")
		}
		if creds.AccountID != "test-account-id" {
			t.Errorf("Account ID mismatch")
		}

		// Verify expires is roughly now + 3600s
		nowMs := time.Now().UnixNano() / int64(time.Millisecond)
		expectedExpiresMin := nowMs + 3590*1000
		expectedExpiresMax := nowMs + 3610*1000
		if creds.Expires < expectedExpiresMin || creds.Expires > expectedExpiresMax {
			t.Errorf("unexpected Expires: got %d, expected range [%d, %d]", creds.Expires, expectedExpiresMin, expectedExpiresMax)
		}

		// Verify request form parameters
		values, err := url.ParseQuery(lastRequestBody)
		if err != nil {
			t.Fatalf("failed to parse request query: %v", err)
		}
		if values.Get("grant_type") != "authorization_code" {
			t.Errorf("unexpected grant_type: %q", values.Get("grant_type"))
		}
		if values.Get("client_id") != ClientID {
			t.Errorf("unexpected client_id")
		}
		if values.Get("code") != "test-code" {
			t.Errorf("unexpected code")
		}
		if values.Get("code_verifier") != "test-verifier" {
			t.Errorf("unexpected code_verifier")
		}
		if values.Get("redirect_uri") != RedirectURI {
			t.Errorf("unexpected redirect_uri")
		}
	})

	t.Run("successful refresh", func(t *testing.T) {
		mockStatus = http.StatusOK
		respObj := map[string]interface{}{
			"access_token":  mockAccessToken,
			"refresh_token": "another-refresh-token",
			"expires_in":    1800,
		}
		mockResponseBody, _ = json.Marshal(respObj)

		creds, err := RefreshCredentials(context.Background(), "old-refresh-token")
		if err != nil {
			t.Fatalf("RefreshCredentials failed: %v", err)
		}

		if creds.Access != mockAccessToken {
			t.Errorf("Access token mismatch")
		}
		if creds.Refresh != "another-refresh-token" {
			t.Errorf("Refresh token mismatch")
		}

		values, err := url.ParseQuery(lastRequestBody)
		if err != nil {
			t.Fatalf("failed to parse request query: %v", err)
		}
		if values.Get("grant_type") != "refresh_token" {
			t.Errorf("unexpected grant_type: %q", values.Get("grant_type"))
		}
		if values.Get("refresh_token") != "old-refresh-token" {
			t.Errorf("unexpected refresh_token")
		}
	})

	t.Run("oauth error surface", func(t *testing.T) {
		mockStatus = http.StatusBadRequest
		respObj := map[string]interface{}{
			"error":             "invalid_grant",
			"error_description": "the provided authorization grant is invalid",
		}
		mockResponseBody, _ = json.Marshal(respObj)

		_, err := RefreshCredentials(context.Background(), "invalid-token")
		if err == nil {
			t.Fatal("expected error, got nil")
		}

		if !strings.Contains(err.Error(), "invalid_grant") || !strings.Contains(err.Error(), "the provided authorization grant is invalid") {
			t.Errorf("error %q did not surface correct oauth error details", err.Error())
		}

		// Ensure request secrets (like "invalid-token") are not leaked in the error string
		if strings.Contains(err.Error(), "invalid-token") {
			t.Errorf("error %q leaked the secret request body / parameters", err.Error())
		}
	})
}
