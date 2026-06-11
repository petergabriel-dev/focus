package agent

// SystemPromptSource resolves the effective system prompt instructions.
type SystemPromptSource interface {
	ResolvePrompt() (string, error)
}

// DefaultSystemPromptSource is a built-in default coding-agent prompt source.
type DefaultSystemPromptSource struct{}

// NewDefaultSystemPromptSource creates a new DefaultSystemPromptSource.
func NewDefaultSystemPromptSource() *DefaultSystemPromptSource {
	return &DefaultSystemPromptSource{}
}

// ResolvePrompt returns the default system prompt instructions.
func (DefaultSystemPromptSource) ResolvePrompt() (string, error) {
	return "You are Focus, an agentic AI coding assistant. You pair program with a developer to write, edit, and inspect code in the codebase. You write clean, correct code and prefer using specific tools for file operations.", nil
}

// AgentEvent represents a turned/streamed event emitted by the agent loop.
type AgentEvent struct {
	Type    string
	Payload any
}

// EventSink publishes turn status/deltas to observers.
type EventSink interface {
	Emit(event AgentEvent)
}
