package agent

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/petergabriel-dev/focus/internal/provider"
)

func TestMessage_RoundTrip(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)

	// A message with text, toolCall, and toolResult parts
	msg := Message{
		ID:        "msg_123",
		ParentID:  "msg_parent",
		TurnID:    "turn_456",
		Role:      "assistant",
		CreatedAt: now,
		Content: []ContentPart{
			{
				Type: PartText,
				Text: "Hello world",
			},
			{
				Type: PartToolCall,
				ToolCall: &AgentToolCall{
					CallID:    "call_1",
					ItemID:    "item_1",
					Name:      "view_file",
					Arguments: `{"path":"foo.txt"}`,
					Status:    "complete",
				},
			},
			{
				Type: PartToolResult,
				ToolResult: &AgentToolResult{
					CallID:  "call_1",
					Name:    "view_file",
					Content: "file content",
					IsError: false,
				},
			},
		},
		Usage: provider.Usage{
			Input:  10,
			Output: 20,
		},
		StopReason: provider.StopReasonToolUse,
		Status:     StatusComplete,
	}

	data, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("failed to marshal: %v", err)
	}

	var decoded Message
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("failed to unmarshal: %v", err)
	}

	// Make sure decoded time is UTC for comparison
	decoded.CreatedAt = decoded.CreatedAt.UTC()

	if !reflect.DeepEqual(msg, decoded) {
		t.Errorf("mismatch:\nexpected %+v\ngot %+v", msg, decoded)
	}

	// Verify root node (ParentID == "") emits no parentId in JSON
	rootMsg := Message{
		ID:        "root_1",
		ParentID:  "",
		TurnID:    "turn_1",
		Role:      "user",
		CreatedAt: now,
		Content: []ContentPart{
			{
				Type: PartText,
				Text: "root text",
			},
		},
		Status: StatusComplete,
	}

	rootData, err := json.Marshal(rootMsg)
	if err != nil {
		t.Fatalf("failed to marshal root: %v", err)
	}

	rootJSON := string(rootData)
	if strings.Contains(rootJSON, "parentId") {
		t.Errorf("expected parentId to be omitted, but found it in JSON: %s", rootJSON)
	}

	var decodedRoot Message
	if err := json.Unmarshal(rootData, &decodedRoot); err != nil {
		t.Fatalf("failed to unmarshal root: %v", err)
	}

	if decodedRoot.ParentID != "" {
		t.Errorf("expected decoded ParentID to be empty, got %q", decodedRoot.ParentID)
	}
}
