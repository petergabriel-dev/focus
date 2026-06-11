package provider

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestStreamSuccess(t *testing.T) {
	fixture := `data: {"type": "response.created", "response": {"id": "resp_123"}}

data: {"type": "response.output_item.added", "item": {"type": "message"}}

data: {"type": "response.output_text.delta", "delta": "hello"}

data: {"type": "response.output_text.delta", "delta": " world"}

data: {"type": "response.output_item.done", "item": {"type": "message"}}

data: {"type": "response.completed", "response": {"id": "resp_123", "status": "completed", "usage": {"input_tokens": 10, "output_tokens": 5, "total_tokens": 15, "input_tokens_details": {"cached_tokens": 2}}}}
`

	body := io.NopCloser(strings.NewReader(fixture))
	stream := NewStream(context.Background(), body)

	var events []Event
	for ev := range stream.Events {
		events = append(events, ev)
	}

	// Expecting events:
	// 1. TextStart (from response.output_item.added)
	// 2. TextDelta ("hello")
	// 3. TextDelta (" world")
	// 4. TextEnd (from response.output_item.done)
	// 5. Done (from response.completed)

	if len(events) != 5 {
		t.Fatalf("Expected 5 events, got %d", len(events))
	}

	if events[0].Type != EventTextStart {
		t.Errorf("Expected event 0 to be TextStart, got %v", events[0].Type)
	}

	if events[1].Type != EventTextDelta || events[1].Delta != "hello" {
		t.Errorf("Expected event 1 to be TextDelta 'hello', got %v %q", events[1].Type, events[1].Delta)
	}

	if events[2].Type != EventTextDelta || events[2].Delta != " world" {
		t.Errorf("Expected event 2 to be TextDelta ' world', got %v %q", events[2].Type, events[2].Delta)
	}

	if events[3].Type != EventTextEnd {
		t.Errorf("Expected event 3 to be TextEnd, got %v", events[3].Type)
	}

	if events[4].Type != EventDone {
		t.Errorf("Expected event 4 to be Done, got %v", events[4].Type)
	}

	// Verify Result
	msg, err := stream.Result()
	if err != nil {
		t.Fatalf("Expected no error from Result, got %v", err)
	}

	if msg.Content != "hello world" {
		t.Errorf("Expected content to be 'hello world', got %q", msg.Content)
	}

	if msg.ResponseID != "resp_123" {
		t.Errorf("Expected response ID 'resp_123', got %q", msg.ResponseID)
	}

	if msg.StopReason != StopReasonStop {
		t.Errorf("Expected StopReasonStop, got %q", msg.StopReason)
	}

	expectedUsage := Usage{
		Input:       8, // 10 - 2 cached
		Output:      5,
		CacheRead:   2,
		CacheWrite:  0,
		TotalTokens: 15,
	}

	if msg.Usage != expectedUsage {
		t.Errorf("Expected usage %+v, got %+v", expectedUsage, msg.Usage)
	}
}

func TestStreamWithToolCall(t *testing.T) {
	fixture := `data: {"type": "response.created", "response": {"id": "resp_123"}}

data: {"type": "response.output_item.added", "item": {"id": "call_abc", "type": "function_call", "name": "read"}}

data: {"type": "response.function_call_arguments.delta", "call_id": "call_abc", "delta": "{\"pa"}

data: {"type": "response.function_call_arguments.delta", "call_id": "call_abc", "delta": "th\":\"a.txt\"}"}

data: {"type": "response.output_item.done", "item": {"id": "call_abc", "type": "function_call", "arguments": "{\"path\":\"a.txt\"}"}}

data: {"type": "response.completed", "response": {"id": "resp_123", "status": "completed"}}
`

	body := io.NopCloser(strings.NewReader(fixture))
	stream := NewStream(context.Background(), body)

	var events []Event
	for ev := range stream.Events {
		events = append(events, ev)
	}

	// Expected events:
	// 1. ToolCallStart (from response.output_item.added)
	// 2. ToolCallDelta ("{\"pa")
	// 3. ToolCallDelta ("th\":\"a.txt\"}")
	// 4. ToolCallEnd (from response.output_item.done)
	// 5. Done (from response.completed)
	if len(events) != 5 {
		t.Fatalf("Expected 5 events, got %d", len(events))
	}

	if events[0].Type != EventToolCallStart {
		t.Errorf("Expected event 0 to be ToolCallStart, got %v", events[0].Type)
	}
	if events[0].ToolCall == nil || events[0].ToolCall.Name != "read" || events[0].ToolCall.ID != "call_abc" {
		t.Errorf("unexpected tool call start details: %+v", events[0].ToolCall)
	}

	if events[1].Type != EventToolCallDelta || events[1].Delta != "{\"pa" {
		t.Errorf("Expected event 1 to be ToolCallDelta '{\\\"pa', got %v %q", events[1].Type, events[1].Delta)
	}

	if events[2].Type != EventToolCallDelta || events[2].Delta != "th\":\"a.txt\"}" {
		t.Errorf("Expected event 2 to be ToolCallDelta, got %v %q", events[2].Type, events[2].Delta)
	}

	if events[3].Type != EventToolCallEnd {
		t.Errorf("Expected event 3 to be ToolCallEnd, got %v", events[3].Type)
	}
	if events[3].ToolCall == nil || events[3].ToolCall.Arguments != `{"path":"a.txt"}` {
		t.Errorf("expected arguments, got %v", events[3].ToolCall)
	}

	if events[4].Type != EventDone {
		t.Errorf("Expected event 4 to be Done, got %v", events[4].Type)
	}

	// Verify stop reason is StopReasonToolUse
	msg, err := stream.Result()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if msg.StopReason != StopReasonToolUse {
		t.Errorf("expected stop reason ToolUse, got %q", msg.StopReason)
	}
	if len(msg.ToolCalls) != 1 {
		t.Errorf("expected 1 tool call, got %d", len(msg.ToolCalls))
	} else {
		if msg.ToolCalls[0].ID != "call_abc" || msg.ToolCalls[0].Name != "read" || msg.ToolCalls[0].Arguments != `{"path":"a.txt"}` {
			t.Errorf("unexpected tool call details: %+v", msg.ToolCalls[0])
		}
	}
}

func TestStreamError(t *testing.T) {
	fixture := `data: {"type": "error", "message": "You have hit your ChatGPT usage limit", "code": "usage_limit_reached"}
`

	body := io.NopCloser(strings.NewReader(fixture))
	stream := NewStream(context.Background(), body)

	var events []Event
	for ev := range stream.Events {
		events = append(events, ev)
	}

	if len(events) != 1 {
		t.Fatalf("Expected 1 event, got %d", len(events))
	}

	if events[0].Type != EventError {
		t.Errorf("Expected event to be Error, got %v", events[0].Type)
	}

	if events[0].Error == nil {
		t.Fatalf("Expected event to carry an error")
	}

	if !strings.Contains(events[0].Error.Error(), "usage limit") {
		t.Errorf("Expected error message to contain 'usage limit', got %q", events[0].Error.Error())
	}

	// Verify Result
	_, err := stream.Result()
	if err == nil {
		t.Fatal("Expected error from Result, got nil")
	}
}

func TestStreamMalformedJSON(t *testing.T) {
	fixture := `data: {invalid json}
`

	body := io.NopCloser(strings.NewReader(fixture))
	stream := NewStream(context.Background(), body)

	var events []Event
	for ev := range stream.Events {
		events = append(events, ev)
	}

	if len(events) != 1 {
		t.Fatalf("Expected 1 event, got %d", len(events))
	}

	if events[0].Type != EventError {
		t.Errorf("Expected event to be Error, got %v", events[0].Type)
	}

	var protocolErr *ProtocolError
	if !errors.As(events[0].Error, &protocolErr) {
		t.Fatalf("Expected ProtocolError, got %T: %v", events[0].Error, events[0].Error)
	}

	if protocolErr.Payload != "{invalid json}" {
		t.Errorf("Expected payload '{invalid json}', got %q", protocolErr.Payload)
	}

	_, err := stream.Result()
	if err == nil {
		t.Fatal("Expected error from Result, got nil")
	}
}

func TestStreamWithThinking(t *testing.T) {
	fixture := `data: {"type": "response.created", "response": {"id": "resp_123"}}

data: {"type": "response.reasoning_summary_part.added"}

data: {"type": "response.reasoning_summary_text.delta", "delta": "thinking about"}

data: {"type": "response.reasoning_text.delta", "delta": " code design"}

data: {"type": "response.reasoning_summary_part.done"}

data: {"type": "response.completed", "response": {"id": "resp_123", "status": "completed"}}
`

	body := io.NopCloser(strings.NewReader(fixture))
	stream := NewStream(context.Background(), body)

	var events []Event
	for ev := range stream.Events {
		events = append(events, ev)
	}

	// Expected events:
	// 1. ThinkingStart (from response.reasoning_summary_part.added)
	// 2. ThinkingDelta ("thinking about")
	// 3. ThinkingDelta (" code design")
	// 4. ThinkingEnd (from response.reasoning_summary_part.done)
	// 5. Done (from response.completed)
	if len(events) != 5 {
		t.Fatalf("Expected 5 events, got %d", len(events))
	}

	if events[0].Type != EventThinkingStart {
		t.Errorf("Expected event 0 to be ThinkingStart, got %v", events[0].Type)
	}

	if events[1].Type != EventThinkingDelta || events[1].Delta != "thinking about" {
		t.Errorf("Expected event 1 to be ThinkingDelta 'thinking about', got %v %q", events[1].Type, events[1].Delta)
	}

	if events[2].Type != EventThinkingDelta || events[2].Delta != " code design" {
		t.Errorf("Expected event 2 to be ThinkingDelta ' code design', got %v %q", events[2].Type, events[2].Delta)
	}

	if events[3].Type != EventThinkingEnd {
		t.Errorf("Expected event 3 to be ThinkingEnd, got %v", events[3].Type)
	}

	if events[4].Type != EventDone {
		t.Errorf("Expected event 4 to be Done, got %v", events[4].Type)
	}

	msg, err := stream.Result()
	if err != nil {
		t.Fatalf("Expected no error, got %v", err)
	}
	if msg.ResponseID != "resp_123" {
		t.Errorf("Expected response ID 'resp_123', got %q", msg.ResponseID)
	}
}

