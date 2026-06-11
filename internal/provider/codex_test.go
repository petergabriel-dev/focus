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

	if len(parsedBody.Input) != 1 {
		t.Errorf("Expected exactly 1 input item, got %d", len(parsedBody.Input))
	} else {
		inputItem, ok := parsedBody.Input[0].(map[string]any)
		if !ok {
			t.Fatalf("Expected input item to be map[string]any, got %T", parsedBody.Input[0])
		}
		if inputItem["role"] != "user" {
			t.Errorf("Expected input item role to be 'user', got %q", inputItem["role"])
		}
		content, ok := inputItem["content"].([]any)
		if !ok || len(content) != 1 {
			t.Fatalf("Expected exactly 1 content in input item, got %+v", inputItem["content"])
		}
		contentItem, ok := content[0].(map[string]any)
		if !ok {
			t.Fatalf("Expected content item to be map, got %T", content[0])
		}
		if contentItem["type"] != "input_text" {
			t.Errorf("Expected content type to be 'input_text', got %q", contentItem["type"])
		}
		if contentItem["text"] != "Test User Prompt" {
			t.Errorf("Expected content text to be 'Test User Prompt', got %q", contentItem["text"])
		}
	}
}

func TestBuildRequestWithTranscriptAndTools(t *testing.T) {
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
		Transcript: []TranscriptMessage{
			{
				Role:    "user",
				Content: "Hello",
			},
			{
				Role:    "assistant",
				Content: "Hi there!",
				ToolCalls: []ToolCall{
					{ID: "call_1", Name: "read", Arguments: `{"path":"a.txt"}`},
				},
			},
			{
				Role: "toolResult",
				Results: []ToolResult{
					{CallID: "call_1", Name: "read", Content: "file contents"},
				},
			},
		},
		Tools: []ToolSchema{
			{
				Name:        "read",
				Description: "Read file",
				InputSchema: map[string]any{"type": "object"},
			},
		},
	}

	httpReq, err := client.BuildRequest(context.Background(), req)
	if err != nil {
		t.Fatalf("BuildRequest failed: %v", err)
	}

	bodyBytes, err := io.ReadAll(httpReq.Body)
	if err != nil {
		t.Fatalf("Failed to read body: %v", err)
	}

	var parsedBody requestBody
	if err := json.Unmarshal(bodyBytes, &parsedBody); err != nil {
		t.Fatalf("Failed to unmarshal body: %v", err)
	}

	// Verify input items count
	// expected:
	// 1. user message ("Hello")
	// 2. assistant message ("Hi there!")
	// 3. function_call ("call_1")
	// 4. function_call_output ("call_1")
	if len(parsedBody.Input) != 4 {
		t.Errorf("expected 4 input items, got %d", len(parsedBody.Input))
	}

	// Verify tools count
	if len(parsedBody.Tools) != 1 {
		t.Errorf("expected 1 tool, got %d", len(parsedBody.Tools))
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
