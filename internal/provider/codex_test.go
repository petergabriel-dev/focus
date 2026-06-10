package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/petergabriel-dev/focus/internal/auth"
)

func TestBuildRequest(t *testing.T) {
	creds := &auth.Credentials{
		Access:    "test-access-token",
		Refresh:   "test-refresh-token",
		Expires:   9999999999,
		AccountID: "test-account-id",
	}

	client := NewCodexClient(creds, http.DefaultClient)

	req := &Request{
		Model:        ModelGPT54,
		SystemPrompt: "Test System Prompt",
		Messages: []UserMessage{
			{Content: "Test User Prompt"},
		},
	}

	httpReq, err := client.BuildRequest(context.Background(), req)
	if err != nil {
		t.Fatalf("BuildRequest failed: %v", err)
	}

	// Verify headers
	expectedHeaders := map[string]string{
		"Authorization":      "Bearer test-access-token",
		"Chatgpt-Account-Id": "test-account-id",
		"Originator":         "pi",
		"Openai-Beta":        "responses=experimental",
		"Accept":             "text/event-stream",
		"Content-Type":       "application/json",
	}

	for key, expectedValue := range expectedHeaders {
		actualValue := httpReq.Header.Get(key)
		if actualValue != expectedValue {
			t.Errorf("Expected header %q to be %q, got %q", key, expectedValue, actualValue)
		}
	}

	userAgent := httpReq.Header.Get("User-Agent")
	if !strings.HasPrefix(userAgent, "pi (") {
		t.Errorf("Expected User-Agent to start with 'pi (', got %q", userAgent)
	}

	// Read and verify body
	bodyBytes, err := io.ReadAll(httpReq.Body)
	if err != nil {
		t.Fatalf("Failed to read body: %v", err)
	}

	var parsedBody requestBody
	if err := json.Unmarshal(bodyBytes, &parsedBody); err != nil {
		t.Fatalf("Failed to unmarshal body: %v", err)
	}

	// Assertions
	if parsedBody.Store {
		t.Errorf("Expected store to be false, got true")
	}

	if parsedBody.Instructions != "Test System Prompt" {
		t.Errorf("Expected instructions to be %q, got %q", "Test System Prompt", parsedBody.Instructions)
	}

	// Assert no system message in input
	for _, item := range parsedBody.Input {
		if item.Role == "system" || item.Role == "developer" {
			t.Errorf("Found disallowed system message in input: %v", item)
		}
	}

	if len(parsedBody.Input) != 1 {
		t.Errorf("Expected exactly 1 input item, got %d", len(parsedBody.Input))
	} else {
		inputItem := parsedBody.Input[0]
		if inputItem.Role != "user" {
			t.Errorf("Expected input item role to be 'user', got %q", inputItem.Role)
		}
		if len(inputItem.Content) != 1 {
			t.Errorf("Expected exactly 1 content in input item, got %d", len(inputItem.Content))
		} else {
			contentItem := inputItem.Content[0]
			if contentItem.Type != "input_text" {
				t.Errorf("Expected content type to be 'input_text', got %q", contentItem.Type)
			}
			if contentItem.Text != "Test User Prompt" {
				t.Errorf("Expected content text to be 'Test User Prompt', got %q", contentItem.Text)
			}
		}
	}
}

type mockRoundTripper struct {
	roundTrip func(req *http.Request) (*http.Response, error)
}

func (m *mockRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return m.roundTrip(req)
}

func TestStreamErrorMapping(t *testing.T) {
	creds := &auth.Credentials{
		Access:    "test-access-token",
		Refresh:   "test-refresh-token",
		Expires:   9999999999,
		AccountID: "test-account-id",
	}

	req := &Request{
		Model:        ModelGPT54,
		SystemPrompt: "Test System Prompt",
		Messages: []UserMessage{
			{Content: "Test User Prompt"},
		},
	}

	testCases := []struct {
		name           string
		statusCode     int
		responseBody   string
		expectedErrSub string
		absentSub      string
	}{
		{
			name:           "429 status code returns usage limit error",
			statusCode:     429,
			responseBody:   "rate limit exceeded",
			expectedErrSub: "You have hit your ChatGPT usage limit",
		},
		{
			name:           "400 with usage_limit_reached returns usage limit error",
			statusCode:     400,
			responseBody:   `{"error": {"code": "usage_limit_reached", "message": "out of quota"}}`,
			expectedErrSub: "You have hit your ChatGPT usage limit",
		},
		{
			name:           "500 with token in body redacts token",
			statusCode:     500,
			responseBody:   "error: invalid token eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIiwibmFtZSI6IkpvaG4gRG9lIiwiaWF0IjoxNTE2MjM5MDIyfQ.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c in request",
			expectedErrSub: "provider error (HTTP 500): error: invalid token [REDACTED] in request",
			absentSub:      "eyJhbGciOi",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			mockHTTP := &http.Client{
				Transport: &mockRoundTripper{
					roundTrip: func(req *http.Request) (*http.Response, error) {
						return &http.Response{
							StatusCode: tc.statusCode,
							Body:       io.NopCloser(strings.NewReader(tc.responseBody)),
							Header:     make(http.Header),
						}, nil
					},
				},
			}

			client := NewCodexClient(creds, mockHTTP)
			_, err := client.Stream(context.Background(), req)
			if err == nil {
				t.Fatal("Expected error, got nil")
			}

			if !strings.Contains(err.Error(), tc.expectedErrSub) {
				t.Errorf("Expected error to contain %q, got %q", tc.expectedErrSub, err.Error())
			}

			if tc.absentSub != "" && strings.Contains(err.Error(), tc.absentSub) {
				t.Errorf("Expected error NOT to contain token %q, got %q", tc.absentSub, err.Error())
			}
		})
	}
}

