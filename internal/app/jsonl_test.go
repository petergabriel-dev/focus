package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"github.com/petergabriel-dev/focus/internal/provider"
)

func TestJSONLRenderer_Render(t *testing.T) {
	sessionID := "test-session-123"

	tests := []struct {
		name         string
		event        UIEvent
		expectedType string
		verify       func(t *testing.T, decoded JSONLEvent)
	}{
		{
			name:         "text delta",
			event:        TextDeltaMsg{Delta: "hello world"},
			expectedType: "text_delta",
			verify: func(t *testing.T, decoded JSONLEvent) {
				if decoded.Text != "hello world" {
					t.Errorf("expected text 'hello world', got %q", decoded.Text)
				}
			},
		},
		{
			name:         "thinking delta",
			event:        ThinkingDeltaMsg{Delta: "thinking..."},
			expectedType: "thinking_delta",
			verify: func(t *testing.T, decoded JSONLEvent) {
				if decoded.Thinking != "thinking..." {
					t.Errorf("expected thinking 'thinking...', got %q", decoded.Thinking)
				}
			},
		},
		{
			name:         "tool call start",
			event:        ToolCallStartMsg{Name: "read", ID: "call-123"},
			expectedType: "tool_call",
			verify: func(t *testing.T, decoded JSONLEvent) {
				if decoded.ToolCall == nil {
					t.Fatalf("expected tool call to be non-nil")
				}
				if decoded.ToolCall.Name != "read" || decoded.ToolCall.ID != "call-123" {
					t.Errorf("unexpected tool call values: %+v", decoded.ToolCall)
				}
			},
		},
		{
			name:         "tool result",
			event:        ToolResultMsg{Name: "read", CallID: "call-123", Content: "file contents", IsError: false},
			expectedType: "tool_result",
			verify: func(t *testing.T, decoded JSONLEvent) {
				if decoded.ToolResult == nil {
					t.Fatalf("expected tool result to be non-nil")
				}
				if decoded.ToolResult.Name != "read" || decoded.ToolResult.ID != "call-123" || decoded.ToolResult.Content != "file contents" || decoded.ToolResult.IsError {
					t.Errorf("unexpected tool result values: %+v", decoded.ToolResult)
				}
			},
		},
		{
			name:         "run finished with usage",
			event:        RunFinishedMsg{Usage: &provider.Usage{Input: 10, Output: 20, TotalTokens: 30}},
			expectedType: "result",
			verify: func(t *testing.T, decoded JSONLEvent) {
				if decoded.Status != "success" {
					t.Errorf("expected status 'success', got %q", decoded.Status)
				}
				if decoded.Usage == nil {
					t.Fatalf("expected usage to be non-nil")
				}
				if decoded.Usage.Input != 10 || decoded.Usage.Output != 20 || decoded.Usage.TotalTokens != 30 {
					t.Errorf("unexpected usage: %+v", decoded.Usage)
				}
			},
		},
		{
			name:         "run finished without usage",
			event:        RunFinishedMsg{Usage: nil},
			expectedType: "result",
			verify: func(t *testing.T, decoded JSONLEvent) {
				if decoded.Status != "success" {
					t.Errorf("expected status 'success', got %q", decoded.Status)
				}
				if decoded.Usage != nil {
					t.Errorf("expected nil usage, got %+v", decoded.Usage)
				}
			},
		},
		{
			name:         "run error",
			event:        RunErrorMsg{Error: errors.New("something went wrong")},
			expectedType: "result",
			verify: func(t *testing.T, decoded JSONLEvent) {
				if decoded.Status != "error" {
					t.Errorf("expected status 'error', got %q", decoded.Status)
				}
				if decoded.Message != "something went wrong" {
					t.Errorf("expected error message 'something went wrong', got %q", decoded.Message)
				}
			},
		},
		{
			name:         "aborted",
			event:        AbortedMsg{Reason: "cancelled by user"},
			expectedType: "result",
			verify: func(t *testing.T, decoded JSONLEvent) {
				if decoded.Status != "aborted" {
					t.Errorf("expected status 'aborted', got %q", decoded.Status)
				}
				if decoded.Message != "cancelled by user" {
					t.Errorf("expected aborted message 'cancelled by user', got %q", decoded.Message)
				}
			},
		},
		{
			name:         "compaction event",
			event:        CompactionMsg{Status: "success", Message: "compaction complete"},
			expectedType: "compaction",
			verify: func(t *testing.T, decoded JSONLEvent) {
				if decoded.Status != "success" {
					t.Errorf("expected status 'success', got %q", decoded.Status)
				}
				if decoded.Message != "compaction complete" {
					t.Errorf("expected message 'compaction complete', got %q", decoded.Message)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			renderer := NewJSONLRenderer(&buf, sessionID)

			err := renderer.Render(tt.event)
			if err != nil {
				t.Fatalf("Render failed: %v", err)
			}

			var decoded JSONLEvent
			err = json.Unmarshal(buf.Bytes(), &decoded)
			if err != nil {
				t.Fatalf("failed to unmarshal rendered JSON: %v", err)
			}

			if decoded.Schema != SchemaVersion {
				t.Errorf("expected schema %q, got %q", SchemaVersion, decoded.Schema)
			}
			if decoded.SessionID != sessionID {
				t.Errorf("expected session ID %q, got %q", sessionID, decoded.SessionID)
			}
			if decoded.Type != tt.expectedType {
				t.Errorf("expected type %q, got %q", tt.expectedType, decoded.Type)
			}

			tt.verify(t, decoded)
		})
	}
}
