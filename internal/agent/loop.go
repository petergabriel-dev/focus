package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/petergabriel-dev/focus/internal/config"
	"github.com/petergabriel-dev/focus/internal/provider"
	"github.com/petergabriel-dev/focus/internal/tools"
)

// Provider matches the interface of provider.CodexClient for testing.
type Provider interface {
	Stream(ctx context.Context, req *provider.Request) (*provider.Stream, error)
}

// ToolRegistry matches the interface of tools.Registry for testing.
type ToolRegistry interface {
	Definitions() []tools.ToolDefinition
	Run(ctx context.Context, call tools.Call) tools.ToolResult
}

// Agent orchestrates the headless multi-turn coding loop.
type Agent struct {
	provider        Provider
	registry        ToolRegistry
	store           SessionStore
	promptSource    SystemPromptSource
	sink            EventSink
	clock           func() time.Time
	idGen           func() string
	Model           provider.Model
	ReasoningEffort provider.ThinkingLevel
}

func defaultIDGen() string {
	bytes := make([]byte, 16)
	_, _ = rand.Read(bytes)
	return hex.EncodeToString(bytes)
}

// NewAgent creates a new Agent instance.
func NewAgent(
	prov Provider,
	reg ToolRegistry,
	store SessionStore,
	prompt SystemPromptSource,
	sink EventSink,
	clock func() time.Time,
	idGen func() string,
) *Agent {
	if clock == nil {
		clock = time.Now
	}
	if idGen == nil {
		idGen = defaultIDGen
	}
	return &Agent{
		provider:     prov,
		registry:     reg,
		store:        store,
		promptSource: prompt,
		sink:         sink,
		clock:        clock,
		idGen:        idGen,
	}
}

func toProviderTranscript(messages []Message) []provider.TranscriptMessage {
	var transcript []provider.TranscriptMessage
	for _, m := range messages {
		pm := provider.TranscriptMessage{
			Role: m.Role,
		}
		var textParts []string
		for _, p := range m.Content {
			switch p.Type {
			case PartText:
				textParts = append(textParts, p.Text)
			case PartThinking:
				// Excluded from provider transcript
			case PartToolCall:
				itemID := p.ToolCall.ItemID
				if itemID == "" {
					itemID = p.ToolCall.CallID
				}
				pm.ToolCalls = append(pm.ToolCalls, provider.ToolCall{
					ID:        itemID,
					CallID:    p.ToolCall.CallID,
					Name:      p.ToolCall.Name,
					Arguments: p.ToolCall.Arguments,
				})
			case PartToolResult:
				pm.Results = append(pm.Results, provider.ToolResult{
					CallID:  p.ToolResult.CallID,
					Name:    p.ToolResult.Name,
					Content: p.ToolResult.Content,
					IsError: p.ToolResult.IsError,
				})
			}
		}
		pm.Content = strings.Join(textParts, "\n")
		transcript = append(transcript, pm)
	}
	return transcript
}

// Run executes a user turn on the specified branch.
// It iterates until a terminal state is reached or maxTurnSteps is hit.
func (a *Agent) Run(ctx context.Context, branchID string, userInput string, maxTurnSteps int) error {
	if maxTurnSteps <= 0 {
		maxTurnSteps = 25
	}

	a.sink.Emit(AgentEvent{Type: "turn_start", Payload: branchID})

	// 1. Resolve branch head
	contextMessages, err := a.store.LoadBranchContext(branchID)
	if err != nil {
		a.sink.Emit(AgentEvent{Type: "error", Payload: err.Error()})
		return fmt.Errorf("load branch context: %w", err)
	}

	// Check if compaction is enabled and if we should auto-compact
	settings, err := config.LoadSettings()
	if err == nil && settings.Compaction.Enabled && a.Model.ContextWindow > 0 {
		totalTokens := 0
		for _, msg := range contextMessages {
			totalTokens += EstimateMessageTokens(msg)
		}

		limit := a.Model.ContextWindow - settings.Compaction.ReserveTokens
		if totalTokens > limit {
			a.sink.Emit(AgentEvent{Type: "compaction_start"})
			clock := a.clock
			if clock == nil {
				clock = time.Now
			}
			idGen := a.idGen
			if idGen == nil {
				idGen = defaultIDGen
			}
			compactionErr := Compact(ctx, a.provider, a.store, branchID, settings.Compaction, a.Model, "Auto-compaction of history", idGen, clock)
			if compactionErr != nil {
				a.sink.Emit(AgentEvent{Type: "compaction_error", Payload: compactionErr.Error()})
				return fmt.Errorf("auto-compaction failed: %w", compactionErr)
			}
			a.sink.Emit(AgentEvent{Type: "compaction_success"})

			// Reload branch context after compaction
			contextMessages, err = a.store.LoadBranchContext(branchID)
			if err != nil {
				return fmt.Errorf("load branch context after auto-compaction: %w", err)
			}
		}
	}

	rawMessages, err := a.store.LoadRawBranchContext(branchID)
	if err != nil {
		return fmt.Errorf("load raw branch context: %w", err)
	}
	var headNodeID string
	if len(rawMessages) > 0 {
		headNodeID = rawMessages[len(rawMessages)-1].ID
	}

	turnID := a.idGen()

	// 2. Append User message if provided
	if userInput != "" {
		userMsg := Message{
			ID:        a.idGen(),
			ParentID:  headNodeID,
			TurnID:    turnID,
			Role:      "user",
			CreatedAt: a.clock(),
			Content: []ContentPart{
				{Type: PartText, Text: userInput},
			},
			Status: StatusComplete,
		}

		if appendErr := a.store.AppendNode(userMsg); appendErr != nil {
			a.sink.Emit(AgentEvent{Type: "error", Payload: appendErr.Error()})
			return fmt.Errorf("append user node: %w", appendErr)
		}
		if headErr := a.store.UpdateHead(branchID, userMsg.ID); headErr != nil {
			a.sink.Emit(AgentEvent{Type: "error", Payload: headErr.Error()})
			return fmt.Errorf("update head to user node: %w", headErr)
		}
		headNodeID = userMsg.ID
		a.sink.Emit(AgentEvent{Type: "user_message_appended", Payload: userMsg})
	} else if len(contextMessages) > 0 {
		// Retain active turnID if continuing
		turnID = contextMessages[len(contextMessages)-1].TurnID
	}

	// Multi-turn loop
	for step := 0; step < maxTurnSteps; step++ {
		// Check context cancellation before provider call
		if err := ctx.Err(); err != nil {
			a.sink.Emit(AgentEvent{Type: "aborted", Payload: err.Error()})
			return err
		}

		// Load updated branch context
		contextMessages, err = a.store.LoadBranchContext(branchID)
		if err != nil {
			return fmt.Errorf("load branch context step %d: %w", step, err)
		}

		// Resolve system prompt
		prompt, err := a.promptSource.ResolvePrompt()
		if err != nil {
			return fmt.Errorf("resolve prompt: %w", err)
		}

		// Gather tool schemas
		var schemas []provider.ToolSchema
		for _, def := range a.registry.Definitions() {
			schemas = append(schemas, provider.ToolSchema{
				Name:        def.Name,
				Description: def.Description,
				InputSchema: def.InputSchema,
			})
		}

		// Call provider stream
		model := a.Model
		if model.ID == "" {
			model = provider.DefaultModel()
		}
		req := &provider.Request{
			Model:           model,
			SystemPrompt:    prompt,
			Transcript:      toProviderTranscript(contextMessages),
			Tools:           schemas,
			ReasoningEffort: a.ReasoningEffort,
		}

		stream, err := a.provider.Stream(ctx, req)
		if err != nil {
			a.sink.Emit(AgentEvent{Type: "error", Payload: err.Error()})
			return err
		}

		// Stream assistant output
		asstMsg := Message{
			ID:        a.idGen(),
			ParentID:  headNodeID,
			TurnID:    turnID,
			Role:      "assistant",
			CreatedAt: a.clock(),
			Status:    StatusStreaming,
		}

		a.sink.Emit(AgentEvent{Type: "assistant_stream_start", Payload: asstMsg})

		// Keep track of tool calls by ID
		toolCallIndices := make(map[string]int)

		for ev := range stream.Events {
			switch ev.Type {
			case provider.EventThinkingStart:
				asstMsg.Content = append(asstMsg.Content, ContentPart{
					Type: PartThinking,
				})
				a.sink.Emit(AgentEvent{Type: "thinking_start", Payload: &asstMsg})

			case provider.EventThinkingDelta:
				if len(asstMsg.Content) == 0 || asstMsg.Content[len(asstMsg.Content)-1].Type != PartThinking {
					asstMsg.Content = append(asstMsg.Content, ContentPart{
						Type: PartThinking,
					})
				}
				lastIdx := len(asstMsg.Content) - 1
				asstMsg.Content[lastIdx].Text += ev.Delta
				a.sink.Emit(AgentEvent{Type: "thinking_delta", Payload: ev.Delta})

			case provider.EventThinkingEnd:
				a.sink.Emit(AgentEvent{Type: "thinking_end", Payload: &asstMsg})

			case provider.EventTextStart:
				asstMsg.Content = append(asstMsg.Content, ContentPart{
					Type: PartText,
				})
				a.sink.Emit(AgentEvent{Type: "text_start", Payload: &asstMsg})

			case provider.EventTextDelta:
				if len(asstMsg.Content) > 0 {
					lastIdx := len(asstMsg.Content) - 1
					if asstMsg.Content[lastIdx].Type == PartText {
						asstMsg.Content[lastIdx].Text += ev.Delta
					}
				}
				a.sink.Emit(AgentEvent{Type: "text_delta", Payload: ev.Delta})

			case provider.EventToolCallStart:
				tc := AgentToolCall{
					CallID: ev.ToolCall.CallID,
					ItemID: ev.ToolCall.ID,
					Name:   ev.ToolCall.Name,
					Status: "pending",
				}
				if tc.CallID == "" {
					tc.CallID = ev.ToolCall.ID
				}
				if tc.ItemID == "" {
					tc.ItemID = ev.ToolCall.CallID
				}
				asstMsg.Content = append(asstMsg.Content, ContentPart{
					Type:     PartToolCall,
					ToolCall: &tc,
				})
				idx := len(asstMsg.Content) - 1
				if ev.ToolCall.ID != "" {
					toolCallIndices[ev.ToolCall.ID] = idx
				}
				if ev.ToolCall.CallID != "" {
					toolCallIndices[ev.ToolCall.CallID] = idx
				}
				a.sink.Emit(AgentEvent{Type: "tool_call_start", Payload: ev.ToolCall})

			case provider.EventToolCallDelta:
				key := ev.ToolCall.ID
				if key == "" {
					key = ev.ToolCall.CallID
				}
				if idx, ok := toolCallIndices[key]; ok {
					asstMsg.Content[idx].ToolCall.Arguments += ev.Delta
				}
				a.sink.Emit(AgentEvent{Type: "tool_call_delta", Payload: ev.Delta})

			case provider.EventToolCallEnd:
				key := ev.ToolCall.ID
				if key == "" {
					key = ev.ToolCall.CallID
				}
				if idx, ok := toolCallIndices[key]; ok {
					asstMsg.Content[idx].ToolCall.Status = "ready"
				}
				a.sink.Emit(AgentEvent{Type: "tool_call_end", Payload: ev.ToolCall})

			case provider.EventError:
				if _, isExhausted := ev.Error.(*provider.UsageExhausted); isExhausted {
					a.sink.Emit(AgentEvent{Type: "error", Payload: ev.Error.Error()})
					return ev.Error
				}
				asstMsg.Status = StatusError
				if appendErr := a.store.AppendNode(asstMsg); appendErr != nil {
					a.sink.Emit(AgentEvent{Type: "error", Payload: fmt.Sprintf("persistence failure: %v", appendErr)})
				} else if headErr := a.store.UpdateHead(branchID, asstMsg.ID); headErr != nil {
					a.sink.Emit(AgentEvent{Type: "error", Payload: fmt.Sprintf("persistence failure: %v", headErr)})
				}
				a.sink.Emit(AgentEvent{Type: "error", Payload: ev.Error.Error()})
				return ev.Error
			}
		}

		// Finalize stream message
		finalMsg, streamErr := stream.Result()
		if streamErr != nil {
			if _, isExhausted := streamErr.(*provider.UsageExhausted); isExhausted {
				a.sink.Emit(AgentEvent{Type: "error", Payload: streamErr.Error()})
				return streamErr
			}
			asstMsg.Status = StatusError
			if appendErr := a.store.AppendNode(asstMsg); appendErr != nil {
				a.sink.Emit(AgentEvent{Type: "error", Payload: fmt.Sprintf("persistence failure: %v", appendErr)})
			} else if headErr := a.store.UpdateHead(branchID, asstMsg.ID); headErr != nil {
				a.sink.Emit(AgentEvent{Type: "error", Payload: fmt.Sprintf("persistence failure: %v", headErr)})
			}
			a.sink.Emit(AgentEvent{Type: "error", Payload: streamErr.Error()})
			return streamErr
		}

		asstMsg.Usage = finalMsg.Usage
		asstMsg.StopReason = finalMsg.StopReason

		// Handle context cancellation after stream completes
		if ctx.Err() != nil {
			asstMsg.Status = StatusAborted
			asstMsg.StopReason = provider.StopReasonAborted
			if appendErr := a.store.AppendNode(asstMsg); appendErr != nil {
				a.sink.Emit(AgentEvent{Type: "error", Payload: fmt.Sprintf("persistence failure: %v", appendErr)})
			} else if headErr := a.store.UpdateHead(branchID, asstMsg.ID); headErr != nil {
				a.sink.Emit(AgentEvent{Type: "error", Payload: fmt.Sprintf("persistence failure: %v", headErr)})
			}
			a.sink.Emit(AgentEvent{Type: "aborted", Payload: ctx.Err().Error()})
			return ctx.Err()
		}

		asstMsg.Status = StatusComplete

		if appendErr := a.store.AppendNode(asstMsg); appendErr != nil {
			return fmt.Errorf("append assistant node: %w", appendErr)
		}
		if headErr := a.store.UpdateHead(branchID, asstMsg.ID); headErr != nil {
			return fmt.Errorf("update head to assistant node: %w", headErr)
		}
		headNodeID = asstMsg.ID
		a.sink.Emit(AgentEvent{Type: "assistant_stream_done", Payload: asstMsg})

		// State check
		switch asstMsg.StopReason {
		case provider.StopReasonStop:
			// Turn completed successfully!
			a.sink.Emit(AgentEvent{Type: "turn_done", Payload: branchID})
			return nil

		case provider.StopReasonLength:
			// Limit reached - stops in recoverable AwaitUser state
			a.sink.Emit(AgentEvent{Type: "length_reached", Payload: branchID})
			return nil

		case provider.StopReasonToolUse:
			// Dispatch tools in parallel
			var toolCalls []AgentToolCall
			for _, part := range asstMsg.Content {
				if part.Type == PartToolCall {
					toolCalls = append(toolCalls, *part.ToolCall)
				}
			}

			if len(toolCalls) == 0 {
				a.sink.Emit(AgentEvent{Type: "turn_done", Payload: branchID})
				return nil
			}

			a.sink.Emit(AgentEvent{Type: "tool_exec_start", Payload: len(toolCalls)})

			results := make([]tools.ToolResult, len(toolCalls))
			var wg sync.WaitGroup

			for i, tc := range toolCalls {
				wg.Add(1)
				go func(idx int, call AgentToolCall) {
					defer wg.Done()
					results[idx] = a.registry.Run(ctx, tools.Call{
						ID:        call.CallID,
						Name:      call.Name,
						Arguments: call.Arguments,
					})
				}(i, tc)
			}
			wg.Wait()

			// Check cancellation after tools finish execution
			if ctx.Err() != nil {
				a.sink.Emit(AgentEvent{Type: "aborted", Payload: ctx.Err().Error()})
				return ctx.Err()
			}

			// Append results in exact assistant-message call order (deterministic)
			for _, res := range results {
				toolResVal := AgentToolResult{
					CallID:   res.CallID,
					Name:     res.Name,
					Content:  res.Content,
					IsError:  res.IsError,
					Metadata: res.Metadata,
				}

				resultMsg := Message{
					ID:        a.idGen(),
					ParentID:  headNodeID,
					TurnID:    turnID,
					Role:      "toolResult",
					CreatedAt: a.clock(),
					Content: []ContentPart{
						{
							Type:       PartToolResult,
							ToolResult: &toolResVal,
						},
					},
					Status: StatusComplete,
				}

				if appendErr := a.store.AppendNode(resultMsg); appendErr != nil {
					return fmt.Errorf("append tool result node: %w", appendErr)
				}
				if headErr := a.store.UpdateHead(branchID, resultMsg.ID); headErr != nil {
					return fmt.Errorf("update head to tool result: %w", headErr)
				}
				headNodeID = resultMsg.ID

				a.sink.Emit(AgentEvent{Type: "tool_result", Payload: toolResVal})
			}

			a.sink.Emit(AgentEvent{Type: "tool_exec_done", Payload: len(toolCalls)})

		default:
			// Unexpected stop reason or error
			a.sink.Emit(AgentEvent{Type: "turn_done", Payload: branchID})
			return nil
		}
	}

	// If step counter runs out, we transition to recoverable AwaitUser without error
	a.sink.Emit(AgentEvent{Type: "step_cap_reached", Payload: branchID})
	return nil
}
