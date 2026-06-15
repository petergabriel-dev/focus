package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/petergabriel-dev/focus/internal/auth"
)

// Auth defines the interface for authentication and base URL resolution.
type Auth interface {
	// RequestHeaders returns HTTP headers for authentication.
	RequestHeaders() map[string]string
	// BaseURL returns the custom base URL if defined, otherwise empty string.
	BaseURL() string
}

// OAuthAdapter wraps *auth.Credentials to implement the Auth interface.
type OAuthAdapter struct {
	*auth.Credentials
}

// RequestHeaders returns the HTTP headers required for OAuth.
func (a OAuthAdapter) RequestHeaders() map[string]string {
	if a.Credentials == nil {
		return nil
	}
	return a.Credentials.RequestHeaders()
}

// BaseURL returns empty string for OAuth (uses default model URL).
func (a OAuthAdapter) BaseURL() string {
	if a.Credentials == nil {
		return ""
	}
	return a.Credentials.BaseURL()
}

// CodexClient interacts with the OpenAI Codex Responses API.
type CodexClient struct {
	auth Auth
	http *http.Client
}

// NewCodexClient creates a new CodexClient.
func NewCodexClient(auth Auth, httpClient *http.Client) *CodexClient {
	if httpClient == nil {
		httpClient = &http.Client{
			Transport: &http.Transport{
				ResponseHeaderTimeout: 10 * time.Second,
			},
		}
	}
	return &CodexClient{
		auth: auth,
		http: httpClient,
	}
}

type requestBodyText struct {
	Verbosity string `json:"verbosity"`
}

type requestBodyReasoning struct {
	Effort  string `json:"effort,omitempty"`
	Summary string `json:"summary"`
}

type requestBody struct {
	Model             string                `json:"model"`
	Store             bool                  `json:"store"`
	Stream            bool                  `json:"stream"`
	Instructions      string                `json:"instructions"`
	Input             []any                 `json:"input"`
	Text              requestBodyText       `json:"text"`
	Include           []string              `json:"include"`
	Reasoning         *requestBodyReasoning `json:"reasoning,omitempty"`
	ToolChoice        string                `json:"tool_choice"`
	ParallelToolCalls bool                  `json:"parallel_tool_calls"`
	Tools             []any                 `json:"tools,omitempty"`
}

// BuildRequest constructs the HTTP request for the Codex Responses API.
func (c *CodexClient) BuildRequest(ctx context.Context, req *Request) (*http.Request, error) {
	var inputItems []any
	if len(req.Transcript) > 0 {
		for _, msg := range req.Transcript {
			switch msg.Role {
			case "system":
				inputItems = append(inputItems, map[string]any{
					"role": "system",
					"content": []map[string]any{
						{
							"type": "input_text",
							"text": msg.Content,
						},
					},
				})
			case "user":
				inputItems = append(inputItems, map[string]any{
					"role": "user",
					"content": []map[string]any{
						{
							"type": "input_text",
							"text": msg.Content,
						},
					},
				})
			case "assistant":
				if msg.Content != "" {
					inputItems = append(inputItems, map[string]any{
						"role": "assistant",
						"content": []map[string]any{
							{
								"type": "output_text",
								"text": msg.Content,
							},
						},
					})
				}
				for _, tc := range msg.ToolCalls {
					cid := tc.CallID
					if cid == "" {
						cid = tc.ID
					}
					inputItems = append(inputItems, map[string]any{
						"type":      "function_call",
						"id":        tc.ID,
						"call_id":   cid,
						"name":      tc.Name,
						"arguments": tc.Arguments,
					})
				}
			case "toolResult":
				for _, res := range msg.Results {
					inputItems = append(inputItems, map[string]any{
						"type":    "function_call_output",
						"call_id": res.CallID,
						"output":  res.Content,
					})
				}
			}
		}
	} else {
		var userMsg string
		if len(req.Messages) > 0 {
			userMsg = req.Messages[len(req.Messages)-1].Content
		}
		inputItems = append(inputItems, map[string]any{
			"role": "user",
			"content": []map[string]any{
				{
					"type": "input_text",
					"text": userMsg,
				},
			},
		})
	}

	var tools []any
	if len(req.Tools) > 0 {
		for _, t := range req.Tools {
			tools = append(tools, map[string]any{
				"type":        "function",
				"name":        t.Name,
				"description": t.Description,
				"parameters":  t.InputSchema,
			})
		}
	}

	systemPrompt := req.SystemPrompt
	if systemPrompt == "" {
		systemPrompt = "You are a helpful assistant."
	}

	var reasoning *requestBodyReasoning
	if req.ReasoningEffort != ThinkingLevelOff {
		effortStr := ""
		if req.ReasoningEffort != "" {
			effortStr = string(req.ReasoningEffort)
			if req.Model.ThinkingLevelMap != nil {
				if mapped, exists := req.Model.ThinkingLevelMap[effortStr]; exists {
					if mapped == nil {
						effortStr = ""
					} else {
						effortStr = *mapped
					}
				}
			}
		}
		if req.ReasoningEffort == "" {
			reasoning = &requestBodyReasoning{
				Summary: "auto",
			}
		} else if effortStr != "" {
			reasoning = &requestBodyReasoning{
				Effort:  effortStr,
				Summary: "auto",
			}
		}
	}

	body := requestBody{
		Model:        req.Model.ID,
		Store:        false,
		Stream:       true,
		Instructions: systemPrompt,
		Input:        inputItems,
		Text: requestBodyText{
			Verbosity: "low",
		},
		Include:           []string{"reasoning.encrypted_content"},
		Reasoning:         reasoning,
		ToolChoice:        "auto",
		ParallelToolCalls: true,
		Tools:             tools,
	}

	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request body: %w", err)
	}

	baseURL := req.Model.BaseURL
	if customURL := c.auth.BaseURL(); customURL != "" {
		baseURL = customURL
	}
	reqURL := resolveCodexURL(baseURL)
	httpReq, err := http.NewRequestWithContext(ctx, "POST", reqURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("create http request: %w", err)
	}

	for k, v := range c.auth.RequestHeaders() {
		httpReq.Header.Set(k, v)
	}
	httpReq.Header.Set("originator", "pi")
	httpReq.Header.Set("User-Agent", fmt.Sprintf("pi (%s 23.0.0; %s)", runtime.GOOS, runtime.GOARCH))
	httpReq.Header.Set("OpenAI-Beta", "responses=experimental")
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("Content-Type", "application/json")

	return httpReq, nil
}

// UsageExhausted represents a terminal usage limit or rate limit error.
type UsageExhausted struct {
	Message  string
	PlanType string
	ResetsAt string
}

func (e *UsageExhausted) Error() string {
	return e.Message
}

type errorPayload struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    string `json:"code"`
	} `json:"error"`
	Detail   string `json:"detail"`
	Code     string `json:"code"`
	Type     string `json:"type"`
	Message  string `json:"message"`
	PlanType string `json:"plan_type"`
	ResetsAt any    `json:"resets_at"`
}

func hasTerminalKeywords(body string) bool {
	bodyLower := strings.ToLower(body)
	terminalKeywords := []string{
		"gousagelimiterror",
		"freeusagelimiterror",
		"monthly usage limit reached",
		"available balance",
		"insufficient_quota",
		"out of budget",
		"quota exceeded",
		"billing",
		"usage_limit_reached",
		"usage_not_included",
		"rate_limit_exceeded",
		"usage limit",
	}
	for _, kw := range terminalKeywords {
		if strings.Contains(bodyLower, kw) {
			return true
		}
	}

	var payload errorPayload
	if err := json.Unmarshal([]byte(body), &payload); err == nil {
		errCode := strings.ToLower(payload.Code)
		errType := strings.ToLower(payload.Type)
		innerCode := strings.ToLower(payload.Error.Code)
		innerType := strings.ToLower(payload.Error.Type)

		terminalCodes := map[string]bool{
			"usage_limit_reached": true,
			"usage_not_included":  true,
			"rate_limit_exceeded": true,
			"insufficient_quota":  true,
		}
		if terminalCodes[errCode] || terminalCodes[errType] || terminalCodes[innerCode] || terminalCodes[innerType] {
			return true
		}
	}
	return false
}

func isTerminalRateLimitError(statusCode int, body string) bool {
	if statusCode == 429 {
		return hasTerminalKeywords(body)
	}
	return false
}

func isRetryableError(err error, resp *http.Response, body string) bool {
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return false
		}
		return true
	}
	if resp == nil {
		return false
	}

	switch resp.StatusCode {
	case 429:
		return !hasTerminalKeywords(body)
	case 500, 502, 503, 504:
		return true
	}

	bodyLower := strings.ToLower(body)
	if strings.Contains(bodyLower, "overloaded") {
		return true
	}

	return false
}

func getRetryAfterDelayMs(resp *http.Response) int64 {
	if resp == nil {
		return 0
	}

	if val := resp.Header.Get("retry-after-ms"); val != "" {
		var ms int64
		if _, err := fmt.Sscanf(val, "%d", &ms); err == nil {
			return ms
		}
	}

	if val := resp.Header.Get("retry-after"); val != "" {
		var secs int64
		if _, err := fmt.Sscanf(val, "%d", &secs); err == nil {
			return secs * 1000
		}

		if t, err := http.ParseTime(val); err == nil {
			delay := time.Until(t)
			if delay > 0 {
				return delay.Milliseconds()
			}
		}
	}

	return 0
}

func makeUsageExhaustedError(statusCode int, body string) *UsageExhausted {
	var payload errorPayload
	_ = json.Unmarshal([]byte(body), &payload)

	resetsAtStr := ""
	if payload.ResetsAt != nil {
		switch v := payload.ResetsAt.(type) {
		case string:
			resetsAtStr = v
		case float64:
			t := time.Unix(int64(v), 0)
			resetsAtStr = t.Format(time.RFC3339)
		}
	}

	var msgParts []string
	msgParts = append(msgParts, "You have hit your ChatGPT usage limit.")
	if payload.PlanType != "" {
		msgParts = append(msgParts, fmt.Sprintf("Plan: %s.", payload.PlanType))
	}
	if resetsAtStr != "" {
		msgParts = append(msgParts, fmt.Sprintf("Resets at: %s.", resetsAtStr))
	} else {
		msgParts = append(msgParts, "Please try again later.")
	}
	friendlyMsg := strings.Join(msgParts, " ")
	friendlyMsg = redactTokens(friendlyMsg)

	return &UsageExhausted{
		Message:  friendlyMsg,
		PlanType: payload.PlanType,
		ResetsAt: resetsAtStr,
	}
}

// Stream executes the Request against the Codex Responses API and returns a Stream.
func (c *CodexClient) Stream(ctx context.Context, req *Request) (*Stream, error) {
	backoff := 500 * time.Millisecond
	maxBackoff := 10 * time.Second
	maxAttempts := 5
	var lastErr error

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		httpReq, err := c.BuildRequest(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("build request: %w", err)
		}

		resp, err := c.http.Do(httpReq)
		lastErr = err

		var bodyBytes []byte
		var bodyStr string
		if resp != nil {
			defer resp.Body.Close()
			bodyBytes, _ = io.ReadAll(resp.Body)
			bodyStr = string(bodyBytes)
		}

		if err == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
			resp.Body = io.NopCloser(bytes.NewReader(bodyBytes))
			return NewStream(ctx, resp.Body), nil
		}

		isRetry := isRetryableError(err, resp, bodyStr)
		isTerminal := isTerminalRateLimitError(resp.StatusCode, bodyStr)

		if isTerminal {
			return nil, makeUsageExhaustedError(resp.StatusCode, bodyStr)
		}

		if !isRetry || attempt == maxAttempts {
			if err != nil {
				return nil, fmt.Errorf("execute request: %w", err)
			}

			if resp.StatusCode == 429 || hasTerminalKeywords(bodyStr) {
				return nil, makeUsageExhaustedError(resp.StatusCode, bodyStr)
			}

			redacted := redactTokens(bodyStr)
			if redacted == "" {
				redacted = fmt.Sprintf("HTTP %d", resp.StatusCode)
			}
			return nil, fmt.Errorf("provider error (HTTP %d): %s", resp.StatusCode, redacted)
		}

		delay := backoff
		if resp != nil {
			headerDelayMs := getRetryAfterDelayMs(resp)
			if headerDelayMs > 0 {
				headerDelay := time.Duration(headerDelayMs) * time.Millisecond
				if headerDelay > delay {
					delay = headerDelay
				}
			}
		}
		if delay > maxBackoff {
			delay = maxBackoff
		}

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}

		backoff *= 2
	}

	return nil, fmt.Errorf("execute request failed after %d attempts: %w", maxAttempts, lastErr)
}

func resolveCodexURL(baseURL string) string {
	raw := strings.TrimSpace(baseURL)
	if raw == "" {
		raw = "https://chatgpt.com/backend-api"
	}
	normalized := strings.TrimRight(raw, "/")
	if strings.HasSuffix(normalized, "/codex/responses") {
		return normalized
	}
	if strings.HasSuffix(normalized, "/codex") {
		return normalized + "/responses"
	}
	return normalized + "/codex/responses"
}
