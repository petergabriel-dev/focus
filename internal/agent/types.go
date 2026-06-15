package agent

import (
	"time"

	"github.com/petergabriel-dev/focus/internal/provider"
)

// MessageStatus represents the status of a transcript message.
type MessageStatus string

const (
	StatusStreaming MessageStatus = "streaming"
	StatusComplete  MessageStatus = "complete"
	StatusError     MessageStatus = "error"
	StatusAborted   MessageStatus = "aborted"
)

// PartType represents the type of content part.
type PartType string

const (
	PartText       PartType = "text"
	PartThinking   PartType = "thinking"
	PartToolCall   PartType = "toolCall"
	PartToolResult PartType = "toolResult"
)

// AgentToolCall represents an assistant requested tool call.
type AgentToolCall struct {
	CallID    string `json:"callId"`
	ItemID    string `json:"itemId"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	Status    string `json:"status"` // e.g., "pending", "running", "complete"
}

// AgentToolResult represents the execution output of a tool call.
type AgentToolResult struct {
	CallID   string         `json:"callId"`
	Name     string         `json:"name"`
	Content  string         `json:"content"`
	IsError  bool           `json:"isError"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// ContentPart represents an ordered part of a message.
type ContentPart struct {
	Type       PartType         `json:"type"`
	Text       string           `json:"text,omitempty"`
	ToolCall   *AgentToolCall   `json:"toolCall,omitempty"`
	ToolResult *AgentToolResult `json:"toolResult,omitempty"`
}

// Message represents a message node on a branching session transcript tree.
const RoleCompaction = "compaction"

type Message struct {
	ID              string              `json:"id"`
	ParentID        string              `json:"parentId,omitempty"`
	TurnID          string              `json:"turnId"`
	Role            string              `json:"role"` // "user", "assistant", "toolResult", "system", "compaction"
	CreatedAt       time.Time           `json:"createdAt"`
	Content         []ContentPart       `json:"content"`
	Usage           provider.Usage      `json:"usage,omitempty"`
	StopReason      provider.StopReason `json:"stopReason,omitempty"`
	Status          MessageStatus       `json:"status"`
	Summary         string              `json:"summary,omitempty"`
	FirstKeptNodeID string              `json:"firstKeptNodeId,omitempty"`
	TokensBefore    int                 `json:"tokensBefore,omitempty"`
}
