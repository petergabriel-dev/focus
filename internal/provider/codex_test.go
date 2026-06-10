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
