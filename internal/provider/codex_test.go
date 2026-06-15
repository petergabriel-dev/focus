package provider

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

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

func TestThinkingLevels(t *testing.T) {
	// 1. Test ModelByID
	t.Run("ModelByID", func(t *testing.T) {
		m, found := ModelByID("gpt-5.4")
		if !found {
			t.Fatal("Expected gpt-5.4 to be found")
		}
		if m.ID != "gpt-5.4" {
			t.Errorf("Expected model ID to be gpt-5.4, got %s", m.ID)
		}
		if !m.Reasoning {
			t.Errorf("Expected gpt-5.4 to support reasoning")
		}
		if m.ContextWindow != 1000000 {
			t.Errorf("Expected ContextWindow 1000000, got %d", m.ContextWindow)
		}

		m55, found := ModelByID("gpt-5.5")
		if !found {
			t.Fatal("Expected gpt-5.5 to be found")
		}
		if m55.ID != "gpt-5.5" {
			t.Errorf("Expected model ID to be gpt-5.5, got %s", m55.ID)
		}
		if m55.ContextWindow != 1000000 {
			t.Errorf("Expected ContextWindow 1000000, got %d", m55.ContextWindow)
		}

		mSpark, found := ModelByID("gpt-5.3-codex-spark")
		if !found {
			t.Fatal("Expected gpt-5.3-codex-spark to be found")
		}
		if mSpark.ContextWindow != 128000 {
			t.Errorf("Expected ContextWindow 128000, got %d", mSpark.ContextWindow)
		}

		mMini, found := ModelByID("gpt-5.4-mini")
		if !found {
			t.Fatal("Expected gpt-5.4-mini to be found")
		}
		if mMini.ContextWindow != 400000 {
			t.Errorf("Expected ContextWindow 400000, got %d", mMini.ContextWindow)
		}

		mUnknown, found := ModelByID("non-existent-model")
		if found {
			t.Error("Expected non-existent-model not to be found")
		}
		if mUnknown.ContextWindow != 128000 {
			t.Errorf("Expected fallback ContextWindow 128000, got %d", mUnknown.ContextWindow)
		}
	})

	// 2. Test SupportedThinkingLevels
	t.Run("SupportedThinkingLevels", func(t *testing.T) {
		models := []Model{ModelGPT53CodexSpark, ModelGPT54, ModelGPT54Mini, ModelGPT55}
		expectedLevels := []ThinkingLevel{
			ThinkingLevelMinimal,
			ThinkingLevelLow,
			ThinkingLevelMedium,
			ThinkingLevelHigh,
			ThinkingLevelXHigh,
		}

		for _, model := range models {
			levels := SupportedThinkingLevels(model)
			if len(levels) != len(expectedLevels) {
				t.Fatalf("Model %s: expected %d supported levels, got %d", model.ID, len(expectedLevels), len(levels))
			}
			for i, lvl := range levels {
				if lvl != expectedLevels[i] {
					t.Errorf("Model %s: expected level at %d to be %s, got %s", model.ID, i, expectedLevels[i], lvl)
				}
			}
		}

		nonReasoningModel := Model{
			ID:        "non-reasoning",
			Reasoning: false,
		}
		nonReasoningLevels := SupportedThinkingLevels(nonReasoningModel)
		if len(nonReasoningLevels) != 1 || nonReasoningLevels[0] != ThinkingLevelOff {
			t.Errorf("Expected non-reasoning model to support only 'off', got %v", nonReasoningLevels)
		}
	})

	// 3. Test ClampThinkingLevel
	t.Run("ClampThinkingLevel", func(t *testing.T) {
		// Reasoning model (gpt-5.4) supports minimal, low, medium, high, xhigh
		m := ModelGPT54

		// Supported should return itself
		if val := ClampThinkingLevel(m, ThinkingLevelMedium); val != ThinkingLevelMedium {
			t.Errorf("Expected Clamp(medium) -> medium, got %s", val)
		}
		if val := ClampThinkingLevel(m, ThinkingLevelXHigh); val != ThinkingLevelXHigh {
			t.Errorf("Expected Clamp(xhigh) -> xhigh, got %s", val)
		}

		// 'off' is unsupported by gpt-5.4, should clamp to nearest supported, which is 'minimal'
		if val := ClampThinkingLevel(m, ThinkingLevelOff); val != ThinkingLevelMinimal {
			t.Errorf("Expected Clamp(off) -> minimal, got %s", val)
		}

		// Unknown levels should return the first available (minimal)
		if val := ClampThinkingLevel(m, ThinkingLevel("invalid")); val != ThinkingLevelMinimal {
			t.Errorf("Expected Clamp(invalid) -> minimal, got %s", val)
		}

		// Non-reasoning model supports only 'off'
		nrm := Model{ID: "non-reasoning", Reasoning: false}
		if val := ClampThinkingLevel(nrm, ThinkingLevelHigh); val != ThinkingLevelOff {
			t.Errorf("Expected non-reasoning Clamp(high) -> off, got %s", val)
		}
		if val := ClampThinkingLevel(nrm, ThinkingLevelOff); val != ThinkingLevelOff {
			t.Errorf("Expected non-reasoning Clamp(off) -> off, got %s", val)
		}
	})
}

func TestBuildRequestReasoningEffort(t *testing.T) {
	creds := &auth.Credentials{
		Access: "test-access-token",
	}
	client := NewCodexClient(creds, http.DefaultClient)

	// Helper to extract reasoning from built request
	getReasoning := func(req *Request) (*requestBodyReasoning, bool) {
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
		return parsedBody.Reasoning, parsedBody.Reasoning != nil
	}

	// Case 1: Low effort
	t.Run("Low effort", func(t *testing.T) {
		req := &Request{
			Model:           ModelGPT54,
			ReasoningEffort: ThinkingLevelLow,
		}
		reasoning, present := getReasoning(req)
		if !present {
			t.Fatal("Expected reasoning block to be present")
		}
		if reasoning.Effort != "low" {
			t.Errorf("Expected effort to be 'low', got %q", reasoning.Effort)
		}
		if reasoning.Summary != "auto" {
			t.Errorf("Expected summary to be 'auto', got %q", reasoning.Summary)
		}
	})

	// Case 2: Off effort (omits reasoning block)
	t.Run("Off effort", func(t *testing.T) {
		req := &Request{
			Model:           ModelGPT54,
			ReasoningEffort: ThinkingLevelOff,
		}
		_, present := getReasoning(req)
		if present {
			t.Error("Expected reasoning block to be omitted (nil)")
		}
	})

	// Case 3: XHigh effort (wires via ThinkingLevelMap)
	t.Run("XHigh effort", func(t *testing.T) {
		req := &Request{
			Model:           ModelGPT54,
			ReasoningEffort: ThinkingLevelXHigh,
		}
		reasoning, present := getReasoning(req)
		if !present {
			t.Fatal("Expected reasoning block to be present")
		}
		if reasoning.Effort != "xhigh" {
			t.Errorf("Expected effort to be 'xhigh', got %q", reasoning.Effort)
		}
	})

	// Case 4: Empty effort (backwards compatible)
	t.Run("Empty effort", func(t *testing.T) {
		req := &Request{
			Model:           ModelGPT54,
			ReasoningEffort: "",
		}
		reasoning, present := getReasoning(req)
		if !present {
			t.Fatal("Expected reasoning block to be present")
		}
		if reasoning.Effort != "" {
			t.Errorf("Expected effort to be empty, got %q", reasoning.Effort)
		}
		if reasoning.Summary != "auto" {
			t.Errorf("Expected summary to be 'auto', got %q", reasoning.Summary)
		}
	})
}

func TestClassifiers(t *testing.T) {
	t.Run("isTerminalRateLimitError", func(t *testing.T) {
		tests := []struct {
			status int
			body   string
			want   bool
		}{
			{200, "", false},
			{429, "", false}, // bare 429 is transient
			{429, `{"code": "usage_limit_reached"}`, true},
			{429, `{"error": {"type": "usage_limit_reached"}}`, true},
			{429, "FreeUsageLimitError", true},
			{429, "GoUsageLimitError", true},
			{429, "Monthly usage limit reached", true},
			{429, "quota exceeded", true},
			{429, "billing", true},
			{500, "GoUsageLimitError", false}, // only 429 status checks body keywords
		}

		for _, tt := range tests {
			if got := isTerminalRateLimitError(tt.status, tt.body); got != tt.want {
				t.Errorf("isTerminalRateLimitError(%d, %q) = %t, want %t", tt.status, tt.body, got, tt.want)
			}
		}
	})

	t.Run("isRetryableError", func(t *testing.T) {
		tests := []struct {
			name   string
			err    error
			status int
			body   string
			want   bool
		}{
			{"network error", errors.New("connection reset"), 0, "", true},
			{"canceled context", context.Canceled, 0, "", false},
			{"500 server error", nil, 500, "", true},
			{"503 service unavailable", nil, 503, "", true},
			{"429 transient", nil, 429, "", true},
			{"429 terminal", nil, 429, "GoUsageLimitError", false},
			{"400 bad request", nil, 400, "", false},
			{"200 overloaded", nil, 200, "overloaded", true},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				var resp *http.Response
				if tt.status > 0 {
					resp = &http.Response{StatusCode: tt.status}
				}
				if got := isRetryableError(tt.err, resp, tt.body); got != tt.want {
					t.Errorf("isRetryableError() = %t, want %t", got, tt.want)
				}
			})
		}
	})

	t.Run("getRetryAfterDelayMs", func(t *testing.T) {
		resp := &http.Response{
			Header: make(http.Header),
		}

		// 1. None
		if delay := getRetryAfterDelayMs(resp); delay != 0 {
			t.Errorf("Expected 0 delay, got %d", delay)
		}

		// 2. retry-after-ms
		resp.Header.Set("retry-after-ms", "1500")
		if delay := getRetryAfterDelayMs(resp); delay != 1500 {
			t.Errorf("Expected 1500ms delay, got %d", delay)
		}

		// 3. retry-after (seconds)
		resp.Header.Del("retry-after-ms")
		resp.Header.Set("retry-after", "3")
		if delay := getRetryAfterDelayMs(resp); delay != 3000 {
			t.Errorf("Expected 3000ms delay, got %d", delay)
		}

		// 4. retry-after (HTTP time)
		resp.Header.Del("retry-after-ms")
		// 10 seconds in the future
		future := time.Now().Add(10 * time.Second).UTC().Format(http.TimeFormat)
		resp.Header.Set("retry-after", future)
		delay := getRetryAfterDelayMs(resp)
		// It should be roughly 10000ms (allow minor drift)
		if delay < 8000 || delay > 12000 {
			t.Errorf("Expected ~10000ms delay for HTTP date %q, got %d", future, delay)
		}
	})
}

func TestStreamRetryAndTerminal(t *testing.T) {
	creds := &auth.Credentials{
		Access: "token-secret-12345",
	}

	t.Run("transient errors retried then success", func(t *testing.T) {
		attempts := 0
		mockHTTP := &http.Client{
			Transport: &mockRoundTripper{
				roundTrip: func(req *http.Request) (*http.Response, error) {
					attempts++
					if attempts < 3 {
						// Return 503 transient error
						return &http.Response{
							StatusCode: 503,
							Body:       io.NopCloser(strings.NewReader("Transient Server Error")),
						}, nil
					}
					// Success on third attempt
					return &http.Response{
						StatusCode: 200,
						Body:       io.NopCloser(strings.NewReader("data: {}\n\ndata: [DONE]\n\n")),
					}, nil
				},
			},
		}

		client := NewCodexClient(creds, mockHTTP)
		stream, err := client.Stream(context.Background(), &Request{Model: ModelGPT54})
		if err != nil {
			t.Fatalf("Stream failed: %v", err)
		}
		if attempts != 3 {
			t.Errorf("Expected 3 attempts, got %d", attempts)
		}
		if stream == nil {
			t.Error("Expected non-nil stream")
		}
	})

	t.Run("terminal usage limit error raised immediately", func(t *testing.T) {
		attempts := 0
		mockHTTP := &http.Client{
			Transport: &mockRoundTripper{
				roundTrip: func(req *http.Request) (*http.Response, error) {
					attempts++
					return &http.Response{
						StatusCode: 429,
						Body: io.NopCloser(strings.NewReader(`{
							"error": {
								"type": "usage_limit_reached"
							},
							"plan_type": "pro",
							"resets_at": "2026-06-15T19:00:00Z"
						}`)),
					}, nil
				},
			},
		}

		client := NewCodexClient(creds, mockHTTP)
		_, err := client.Stream(context.Background(), &Request{Model: ModelGPT54})
		if err == nil {
			t.Fatal("Expected error, got nil")
		}

		usageErr, ok := err.(*UsageExhausted)
		if !ok {
			t.Fatalf("Expected UsageExhausted error, got %T: %v", err, err)
		}

		if usageErr.PlanType != "pro" {
			t.Errorf("Expected plan pro, got %q", usageErr.PlanType)
		}
		if usageErr.ResetsAt != "2026-06-15T19:00:00Z" {
			t.Errorf("Expected resets_at 2026-06-15T19:00:00Z, got %q", usageErr.ResetsAt)
		}
		if attempts != 1 {
			t.Errorf("Expected only 1 attempt for terminal error, got %d", attempts)
		}

		// Security check: Make sure raw credential token is never leaked in the error message
		if strings.Contains(err.Error(), creds.Access) {
			t.Errorf("Credential leaked in error message: %v", err)
		}
	})
}

