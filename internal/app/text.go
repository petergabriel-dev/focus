package app

import (
	"fmt"
	"io"
)

// TextRenderer renders UIEvents in user-friendly text format.
type TextRenderer struct {
	stdout            io.Writer
	stderr            io.Writer
	hasRenderedResult bool
}

// NewTextRenderer creates a new TextRenderer.
func NewTextRenderer(stdout, stderr io.Writer) *TextRenderer {
	return &TextRenderer{
		stdout: stdout,
		stderr: stderr,
	}
}

// Render routes text deltas to stdout and all other events (thinking, tool statuses, errors) to stderr.
func (r *TextRenderer) Render(ev UIEvent) error {
	switch m := ev.(type) {
	case TextDeltaMsg:
		_, err := io.WriteString(r.stdout, m.Delta)
		return err

	case ThinkingDeltaMsg:
		_, err := io.WriteString(r.stderr, m.Delta)
		return err

	case ToolCallStartMsg:
		_, err := fmt.Fprintf(r.stderr, "\n▸ Tool Call: %s (ID: %s) started...\n", m.Name, m.ID)
		return err

	case ToolResultMsg:
		status := "success"
		if m.IsError {
			status = "error"
		}
		_, err := fmt.Fprintf(r.stderr, "◂ Tool Result: %s (ID: %s) [%s]\n", m.Name, m.CallID, status)
		return err

	case RunFinishedMsg:
		if r.hasRenderedResult {
			return nil
		}
		r.hasRenderedResult = true
		if m.Usage != nil {
			_, err := fmt.Fprintf(r.stderr, "\nCompleted successfully. Token Usage: Input=%d, Output=%d, Total=%d\n",
				m.Usage.Input, m.Usage.Output, m.Usage.TotalTokens)
			return err
		}
		_, err := fmt.Fprint(r.stderr, "\nCompleted successfully.\n")
		return err

	case RunErrorMsg:
		if r.hasRenderedResult {
			return nil
		}
		r.hasRenderedResult = true
		var errStr string
		if m.Error != nil {
			errStr = m.Error.Error()
		} else {
			errStr = "unknown error"
		}
		_, err := fmt.Fprintf(r.stderr, "\nError: %s\n", errStr)
		return err

	case ExhaustedMsg:
		if r.hasRenderedResult {
			return nil
		}
		r.hasRenderedResult = true
		_, err := fmt.Fprintf(r.stderr, "\nError: %s\n", m.Message)
		return err

	case AbortedMsg:
		if r.hasRenderedResult {
			return nil
		}
		r.hasRenderedResult = true
		_, err := fmt.Fprintf(r.stderr, "\nAborted: %s\n", m.Reason)
		return err

	case CompactionMsg:
		var prefix string
		if m.Status == "start" {
			prefix = "⚙"
		} else if m.Status == "success" {
			prefix = "✔"
		} else {
			prefix = "❌"
		}
		_, err := fmt.Fprintf(r.stderr, "%s %s\n", prefix, m.Message)
		return err
	}

	return nil
}
