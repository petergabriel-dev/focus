package provider

// Model represents a Codex Responses model definition.
type Model struct {
	ID      string
	BaseURL string
}

// Four subscription models as variables
var (
	ModelGPT53CodexSpark = Model{ID: "gpt-5.3-codex-spark", BaseURL: "https://chatgpt.com/backend-api"}
	ModelGPT54           = Model{ID: "gpt-5.4", BaseURL: "https://chatgpt.com/backend-api"} // default
	ModelGPT54Mini       = Model{ID: "gpt-5.4-mini", BaseURL: "https://chatgpt.com/backend-api"}
	ModelGPT55           = Model{ID: "gpt-5.5", BaseURL: "https://chatgpt.com/backend-api"}
)

// DefaultModel returns the default subscription model (gpt-5.4).
func DefaultModel() Model {
	return ModelGPT54
}

// ToolSchema represents a function schema for a tool.
type ToolSchema struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// ToolCall represents a tool call requested by the model.
type ToolCall struct {
	ID        string `json:"id"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ToolResult represents a tool execution result to feed back to the provider.
type ToolResult struct {
	CallID   string         `json:"callId"`
	Name     string         `json:"name"`
	Content  string         `json:"content"`
	IsError  bool           `json:"isError"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// TranscriptMessage represents a normalized message in the conversation history.
type TranscriptMessage struct {
	Role      string       // "user", "assistant", "toolResult"
	Content   string       // Text content (for user/assistant)
	ToolCalls []ToolCall   // Tool calls made by assistant (if any)
	Results   []ToolResult // Tool results (if Role == "toolResult")
}

// Request represents a model generation request.
type Request struct {
	Model        Model
	SystemPrompt string
	Messages     []UserMessage       // Backward compatibility / fallback
	Transcript   []TranscriptMessage // Multi-turn transcript input
	Tools        []ToolSchema        // Available tools
}

// UserMessage represents a text message from the user (for backward compatibility).
type UserMessage struct {
	Content string
}

// StopReason represents the reason generation stopped.
type StopReason string

const (
	StopReasonStop    StopReason = "stop"
	StopReasonLength  StopReason = "length"
	StopReasonToolUse StopReason = "toolUse"
	StopReasonError   StopReason = "error"
	StopReasonAborted StopReason = "aborted"
)

// Usage holds token usage metrics from the provider.
type Usage struct {
	Input       int
	Output      int
	CacheRead   int
	CacheWrite  int
	TotalTokens int
}

// AssistantMessage represents a generated response from the assistant.
type AssistantMessage struct {
	Content    string
	ToolCalls  []ToolCall
	StopReason StopReason
	ResponseID string
	Usage      Usage
}

// EventType represents the type of a streaming event.
type EventType string

const (
	EventStart         EventType = "Start"
	EventTextStart     EventType = "TextStart"
	EventTextDelta     EventType = "TextDelta"
	EventTextEnd       EventType = "TextEnd"
	EventToolCallStart EventType = "ToolCallStart"
	EventToolCallDelta EventType = "ToolCallDelta"
	EventToolCallEnd   EventType = "ToolCallEnd"
	EventThinkingStart EventType = "ThinkingStart"
	EventThinkingDelta EventType = "ThinkingDelta"
	EventThinkingEnd   EventType = "ThinkingEnd"
	EventDone          EventType = "Done"
	EventError         EventType = "Error"
)

// Event represents a parsed event streamed from the provider client.
type Event struct {
	Type     EventType
	Delta    string
	Message  *AssistantMessage
	ToolCall *ToolCall
	Error    error
}
