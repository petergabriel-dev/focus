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

// CodexClient interacts with the OpenAI Codex Responses API.
type CodexClient struct {
	creds *auth.Credentials
	http  *http.Client
}

// NewCodexClient creates a new CodexClient.
func NewCodexClient(creds *auth.Credentials, httpClient *http.Client) *CodexClient {
	if httpClient == nil {
		httpClient = &http.Client{
			Transport: &http.Transport{
				ResponseHeaderTimeout: 10 * time.Second,
			},
		}
	}
	return &CodexClient{
		creds: creds,
		http:  httpClient,
	}
}

type requestBodyContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type requestBodyInput struct {
	Role    string               `json:"role"`
	Content []requestBodyContent `json:"content"`
}

type requestBodyText struct {
	Verbosity string `json:"verbosity"`
}

type requestBody struct {
	Model             string             `json:"model"`
	Store             bool               `json:"store"`
	Stream            bool               `json:"stream"`
	Instructions      string             `json:"instructions"`
	Input             []requestBodyInput `json:"input"`
	Text              requestBodyText    `json:"text"`
	Include           []string           `json:"include"`
	ToolChoice        string             `json:"tool_choice"`
	ParallelToolCalls bool               `json:"parallel_tool_calls"`
}

// BuildRequest constructs the HTTP request for the Codex Responses API.
func (c *CodexClient) BuildRequest(ctx context.Context, req *Request) (*http.Request, error) {
	var userMsg string
	if len(req.Messages) > 0 {
		userMsg = req.Messages[len(req.Messages)-1].Content
	}

	systemPrompt := req.SystemPrompt
	if systemPrompt == "" {
		systemPrompt = "You are a helpful assistant."
	}

	body := requestBody{
		Model:        req.Model.ID,
		Store:        false,
		Stream:       true,
		Instructions: systemPrompt,
		Input: []requestBodyInput{
			{
				Role: "user",
				Content: []requestBodyContent{
					{
						Type: "input_text",
						Text: userMsg,
					},
				},
			},
		},
		Text: requestBodyText{
			Verbosity: "low",
		},
		Include:           []string{"reasoning.encrypted_content"},
		ToolChoice:        "auto",
		ParallelToolCalls: true,
	}

	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request body: %w", err)
	}

	reqURL := resolveCodexURL(req.Model.BaseURL)
	httpReq, err := http.NewRequestWithContext(ctx, "POST", reqURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("create http request: %w", err)
	}

	httpReq.Header.Set("Authorization", "Bearer "+c.creds.Access)
	httpReq.Header.Set("chatgpt-account-id", c.creds.AccountID)
	httpReq.Header.Set("originator", "pi")
	httpReq.Header.Set("User-Agent", fmt.Sprintf("pi (%s 23.0.0; %s)", runtime.GOOS, runtime.GOARCH))
	httpReq.Header.Set("OpenAI-Beta", "responses=experimental")
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("Content-Type", "application/json")

	return httpReq, nil
}

// Stream executes the Request against the Codex Responses API and returns a Stream.
func (c *CodexClient) Stream(ctx context.Context, req *Request) (*Stream, error) {
	httpReq, err := c.BuildRequest(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("execute request: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		bodyBytes, _ := io.ReadAll(resp.Body)
		errStr := string(bodyBytes)

		isUsageLimit := resp.StatusCode == 429
		if !isUsageLimit {
			errStrLower := strings.ToLower(errStr)
			if strings.Contains(errStrLower, "usage_limit_reached") ||
				strings.Contains(errStrLower, "usage_not_included") ||
				strings.Contains(errStrLower, "rate_limit_exceeded") ||
				strings.Contains(errStrLower, "gousagelimiterror") ||
				strings.Contains(errStrLower, "freeusagelimiterror") ||
				strings.Contains(errStrLower, "usage limit") {
				isUsageLimit = true
			}
		}

		if isUsageLimit {
			return nil, errors.New("You have hit your ChatGPT usage limit. Please try again later.")
		}

		// Redact any tokens in error string
		redacted := redactTokens(errStr)
		if redacted == "" {
			redacted = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("provider error (HTTP %d): %s", resp.StatusCode, redacted)
	}

	return NewStream(ctx, resp.Body), nil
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
