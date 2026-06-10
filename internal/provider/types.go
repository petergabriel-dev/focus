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

// Request represents a minimal model generation request for M2.
type Request struct {
	Model        Model
	SystemPrompt string
	Messages     []UserMessage
}

// UserMessage represents a text message from the user.
type UserMessage struct {
	Content string
}

// TextContent represents a text item in a user message.
type TextContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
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
	StopReason StopReason
	ResponseID string
	Usage      Usage
}

// EventType represents the type of a streaming event.
type EventType string

const (
	EventStart     EventType = "Start"
	EventTextStart EventType = "TextStart"
	EventTextDelta EventType = "TextDelta"
	EventTextEnd   EventType = "TextEnd"
	EventDone      EventType = "Done"
	EventError     EventType = "Error"
)

// Event represents a parsed event streamed from the provider client.
type Event struct {
	Type    EventType
	Delta   string
	Message *AssistantMessage
	Error   error
}
