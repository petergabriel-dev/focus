package app

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/petergabriel-dev/focus/internal/provider"
)

func TestTextRenderer_Render(t *testing.T) {
	tests := []struct {
		name          string
		event         UIEvent
		expectStdout  string
		expectStderr  string
		containStderr string
	}{
		{
			name:         "text delta only to stdout",
			event:        TextDeltaMsg{Delta: "hello assistant output"},
			expectStdout: "hello assistant output",
			expectStderr: "",
		},
		{
			name:         "thinking delta only to stderr",
			event:        ThinkingDeltaMsg{Delta: "thinking delta"},
			expectStdout: "",
			expectStderr: "thinking delta",
		},
		{
			name:          "tool call start only to stderr",
			event:         ToolCallStartMsg{Name: "bash", ID: "call-999"},
			expectStdout:  "",
			containStderr: "Tool Call: bash (ID: call-999)",
		},
		{
			name:          "tool result only to stderr",
			event:         ToolResultMsg{Name: "bash", CallID: "call-999", Content: "done", IsError: false},
			expectStdout:  "",
			containStderr: "Tool Result: bash (ID: call-999) [success]",
		},
		{
			name:          "run finished only to stderr",
			event:         RunFinishedMsg{Usage: &provider.Usage{Input: 10, Output: 20, TotalTokens: 30}},
			expectStdout:  "",
			containStderr: "Token Usage: Input=10, Output=20, Total=30",
		},
		{
			name:          "run error only to stderr",
			event:         RunErrorMsg{Error: errors.New("execution failed")},
			expectStdout:  "",
			containStderr: "Error: execution failed",
		},
		{
			name:          "aborted only to stderr",
			event:         AbortedMsg{Reason: "timeout limit reached"},
			expectStdout:  "",
			containStderr: "Aborted: timeout limit reached",
		},
		{
			name:          "compaction start only to stderr",
			event:         CompactionMsg{Status: "start", Message: "compaction started"},
			expectStdout:  "",
			containStderr: "⚙ compaction started",
		},
		{
			name:          "compaction success only to stderr",
			event:         CompactionMsg{Status: "success", Message: "compaction complete"},
			expectStdout:  "",
			containStderr: "✔ compaction complete",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			renderer := NewTextRenderer(&stdout, &stderr)

			err := renderer.Render(tt.event)
			if err != nil {
				t.Fatalf("Render failed: %v", err)
			}

			gotStdout := stdout.String()
			gotStderr := stderr.String()

			if tt.expectStdout != "" && gotStdout != tt.expectStdout {
				t.Errorf("expected stdout %q, got %q", tt.expectStdout, gotStdout)
			}
			if tt.expectStdout == "" && gotStdout != "" {
				t.Errorf("expected empty stdout, got %q", gotStdout)
			}

			if tt.expectStderr != "" && gotStderr != tt.expectStderr {
				t.Errorf("expected stderr %q, got %q", tt.expectStderr, gotStderr)
			}
			if tt.containStderr != "" && !strings.Contains(gotStderr, tt.containStderr) {
				t.Errorf("expected stderr to contain %q, got %q", tt.containStderr, gotStderr)
			}
			if tt.expectStderr == "" && tt.containStderr == "" && gotStderr != "" {
				t.Errorf("expected empty stderr, got %q", gotStderr)
			}
		})
	}
}
