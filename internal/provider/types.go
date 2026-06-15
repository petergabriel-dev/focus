package provider

// ThinkingLevel represents a reasoning-effort level.
type ThinkingLevel string

const (
	ThinkingLevelOff     ThinkingLevel = "off"
	ThinkingLevelMinimal ThinkingLevel = "minimal"
	ThinkingLevelLow     ThinkingLevel = "low"
	ThinkingLevelMedium  ThinkingLevel = "medium"
	ThinkingLevelHigh    ThinkingLevel = "high"
	ThinkingLevelXHigh   ThinkingLevel = "xhigh"
)

// ExtendedThinkingLevels is the canonical ladder of thinking levels.
var ExtendedThinkingLevels = []ThinkingLevel{
	ThinkingLevelOff,
	ThinkingLevelMinimal,
	ThinkingLevelLow,
	ThinkingLevelMedium,
	ThinkingLevelHigh,
	ThinkingLevelXHigh,
}

// Model represents a Codex Responses model definition.
type Model struct {
	ID               string
	BaseURL          string
	Reasoning        bool
	ThinkingLevelMap map[string]*string
	ContextWindow    int
}

func stringPtr(s string) *string {
	return &s
}

// Four subscription models as variables
var (
	ModelGPT53CodexSpark = Model{
		ID:            "gpt-5.3-codex-spark",
		BaseURL:       "https://chatgpt.com/backend-api",
		Reasoning:     true,
		ContextWindow: 128000,
		ThinkingLevelMap: map[string]*string{
			"off":   nil,
			"xhigh": stringPtr("xhigh"),
		},
	}
	ModelGPT54 = Model{
		ID:            "gpt-5.4",
		BaseURL:       "https://chatgpt.com/backend-api",
		Reasoning:     true,
		ContextWindow: 1000000,
		ThinkingLevelMap: map[string]*string{
			"off":   nil,
			"xhigh": stringPtr("xhigh"),
		},
	} // default
	ModelGPT54Mini = Model{
		ID:            "gpt-5.4-mini",
		BaseURL:       "https://chatgpt.com/backend-api",
		Reasoning:     true,
		ContextWindow: 400000,
		ThinkingLevelMap: map[string]*string{
			"off":   nil,
			"xhigh": stringPtr("xhigh"),
		},
	}
	ModelGPT55 = Model{
		ID:            "gpt-5.5",
		BaseURL:       "https://chatgpt.com/backend-api",
		Reasoning:     true,
		ContextWindow: 1000000,
		ThinkingLevelMap: map[string]*string{
			"off":   nil,
			"xhigh": stringPtr("xhigh"),
		},
	}
)

// DefaultModel returns the default subscription model (gpt-5.4).
func DefaultModel() Model {
	return ModelGPT54
}

// ModelByID resolves a model by its ID.
func ModelByID(id string) (Model, bool) {
	switch id {
	case ModelGPT53CodexSpark.ID:
		return ModelGPT53CodexSpark, true
	case ModelGPT54.ID:
		return ModelGPT54, true
	case ModelGPT54Mini.ID:
		return ModelGPT54Mini, true
	case ModelGPT55.ID:
		return ModelGPT55, true
	default:
		return Model{
			ID:            id,
			BaseURL:       "https://chatgpt.com/backend-api",
			ContextWindow: 128000, // Safe default for unknown models
		}, false
	}
}

// SupportedThinkingLevels returns the supported thinking levels for a model.
func SupportedThinkingLevels(model Model) []ThinkingLevel {
	if !model.Reasoning {
		return []ThinkingLevel{ThinkingLevelOff}
	}

	var supported []ThinkingLevel
	for _, level := range ExtendedThinkingLevels {
		mapped, exists := model.ThinkingLevelMap[string(level)]
		if exists && mapped == nil {
			continue
		}
		if level == ThinkingLevelXHigh {
			if exists {
				supported = append(supported, level)
			}
			continue
		}
		supported = append(supported, level)
	}
	return supported
}

// ClampThinkingLevel clamps a thinking level to the model's supported set.
func ClampThinkingLevel(model Model, level ThinkingLevel) ThinkingLevel {
	available := SupportedThinkingLevels(model)
	if len(available) == 0 {
		return ThinkingLevelOff
	}

	// Check if level is already available
	for _, av := range available {
		if av == level {
			return level
		}
	}

	// Find requestedIndex in ExtendedThinkingLevels
	requestedIndex := -1
	for i, ext := range ExtendedThinkingLevels {
		if ext == level {
			requestedIndex = i
			break
		}
	}
	if requestedIndex == -1 {
		return available[0]
	}

	// Search forward
	for i := requestedIndex; i < len(ExtendedThinkingLevels); i++ {
		candidate := ExtendedThinkingLevels[i]
		for _, av := range available {
			if av == candidate {
				return candidate
			}
		}
	}

	// Search backward
	for i := requestedIndex - 1; i >= 0; i-- {
		candidate := ExtendedThinkingLevels[i]
		for _, av := range available {
			if av == candidate {
				return candidate
			}
		}
	}

	return available[0]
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
	Model           Model
	SystemPrompt    string
	Messages        []UserMessage       // Backward compatibility / fallback
	Transcript      []TranscriptMessage // Multi-turn transcript input
	Tools           []ToolSchema        // Available tools
	ReasoningEffort ThinkingLevel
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
