package app

import (
	"encoding/json"
	"io"
)

// SchemaVersion defines the public event schema version for Focus.
const SchemaVersion = "focus.v1"

// JSONLToolCall represents a public tool call event structure, decoupled from internal provider types.
type JSONLToolCall struct {
	Name      string `json:"name"`
	ID        string `json:"id"`
	Arguments string `json:"arguments,omitempty"`
}

// JSONLToolResult represents a public tool execution result event structure.
type JSONLToolResult struct {
	Name    string `json:"name"`
	ID      string `json:"id"`
	Content string `json:"content"`
	IsError bool   `json:"is_error"`
}

// JSONLUsage represents public token usage statistics.
type JSONLUsage struct {
	Input       int `json:"input_tokens"`
	Output      int `json:"output_tokens"`
	CacheRead   int `json:"cache_read_tokens"`
	CacheWrite  int `json:"cache_write_tokens"`
	TotalTokens int `json:"total_tokens"`
}

// JSONLEvent is the envelope and payload structure for Focus public JSONL events.
type JSONLEvent struct {
	Schema     string           `json:"schema"`
	Type       string           `json:"type"`
	SessionID  string           `json:"session_id"`
	Text       string           `json:"text,omitempty"`
	Thinking   string           `json:"thinking,omitempty"`
	ToolCall   *JSONLToolCall   `json:"tool_call,omitempty"`
	ToolResult *JSONLToolResult `json:"tool_result,omitempty"`
	Status     string           `json:"status,omitempty"`
	Usage      *JSONLUsage      `json:"usage,omitempty"`
	Message    string           `json:"message,omitempty"`
}

// JSONLRenderer serializes UIEvents into one JSON object per line.
type JSONLRenderer struct {
	w                 io.Writer
	sessionID         string
	hasRenderedResult bool
}

// NewJSONLRenderer creates a new JSONLRenderer.
func NewJSONLRenderer(w io.Writer, sessionID string) *JSONLRenderer {
	return &JSONLRenderer{
		w:         w,
		sessionID: sessionID,
	}
}

// Render maps a UIEvent to a public JSONLEvent and writes it to the writer.
func (r *JSONLRenderer) Render(ev UIEvent) error {
	event := JSONLEvent{
		Schema:    SchemaVersion,
		SessionID: r.sessionID,
	}

	switch m := ev.(type) {
	case TextDeltaMsg:
		event.Type = "text_delta"
		event.Text = m.Delta

	case ThinkingDeltaMsg:
		event.Type = "thinking_delta"
		event.Thinking = m.Delta

	case ToolCallStartMsg:
		event.Type = "tool_call"
		event.ToolCall = &JSONLToolCall{
			Name: m.Name,
			ID:   m.ID,
		}

	case ToolResultMsg:
		event.Type = "tool_result"
		event.ToolResult = &JSONLToolResult{
			Name:    m.Name,
			ID:      m.CallID,
			Content: m.Content,
			IsError: m.IsError,
		}

	case RunFinishedMsg:
		event.Type = "result"
		event.Status = "success"
		if m.Usage != nil {
			event.Usage = &JSONLUsage{
				Input:       m.Usage.Input,
				Output:      m.Usage.Output,
				CacheRead:   m.Usage.CacheRead,
				CacheWrite:  m.Usage.CacheWrite,
				TotalTokens: m.Usage.TotalTokens,
			}
		}

	case RunErrorMsg:
		event.Type = "result"
		event.Status = "error"
		if m.Error != nil {
			event.Message = m.Error.Error()
		} else {
			event.Message = "unknown error"
		}

	case ExhaustedMsg:
		event.Type = "result"
		event.Status = "error"
		event.Message = m.Message

	case AbortedMsg:
		event.Type = "result"
		event.Status = "aborted"
		event.Message = m.Reason

	case CompactionMsg:
		event.Type = "compaction"
		event.Status = m.Status
		event.Message = m.Message

	default:
		// Ignore unrecognized UIEvents silently
		return nil
	}

	if event.Type == "result" {
		if r.hasRenderedResult {
			return nil
		}
		r.hasRenderedResult = true
	}

	encoder := json.NewEncoder(r.w)
	return encoder.Encode(event)
}
