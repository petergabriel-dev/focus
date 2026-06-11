package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// ProtocolError represents an error caused by invalid JSON or protocol violation.
type ProtocolError struct {
	Payload string
	Err     error
}

func (e *ProtocolError) Error() string {
	return fmt.Sprintf("invalid SSE JSON payload: %v", e.Err)
}

// Stream represents a stream of Events.
type Stream struct {
	Events <-chan Event
	resMsg *AssistantMessage
	resErr error
	done   chan struct{}
}

// Result returns the final AssistantMessage and error once the stream completes.
func (s *Stream) Result() (*AssistantMessage, error) {
	<-s.done
	return s.resMsg, s.resErr
}

// NewStream creates a new Stream and starts parsing the response body in a goroutine.
func NewStream(ctx context.Context, body io.ReadCloser) *Stream {
	eventsChan := make(chan Event, 100)
	doneChan := make(chan struct{})
	s := &Stream{
		Events: eventsChan,
		done:   doneChan,
	}

	go func() {
		defer body.Close()
		defer close(doneChan)
		defer close(eventsChan)

		var output AssistantMessage
		output.StopReason = StopReasonStop

		toolCallIndices := make(map[string]int)

		emitError := func(err error) {
			s.resErr = err
			s.resMsg = &output
			eventsChan <- Event{
				Type:    EventError,
				Message: &output,
				Error:   err,
			}
		}

		scanner := bufio.NewScanner(body)
		scanner.Split(splitSSEChunks)

		for scanner.Scan() {
			select {
			case <-ctx.Done():
				emitError(ctx.Err())
				return
			default:
			}

			chunk := scanner.Text()
			lines := strings.Split(chunk, "\n")
			var dataLines []string
			for _, line := range lines {
				if strings.HasPrefix(line, "data:") {
					dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
				}
			}

			if len(dataLines) == 0 {
				continue
			}

			data := strings.TrimSpace(strings.Join(dataLines, "\n"))
			if data == "" || data == "[DONE]" {
				continue
			}

			var parsed map[string]any
			if err := json.Unmarshal([]byte(data), &parsed); err != nil {
				emitError(&ProtocolError{Payload: data, Err: err})
				return
			}

			eventType, _ := parsed["type"].(string)
			switch eventType {
			case "response.created":
				if resp, ok := parsed["response"].(map[string]any); ok {
					if id, ok := resp["id"].(string); ok {
						output.ResponseID = id
					}
				}

			case "response.reasoning_summary_part.added", "reasoning_summary_part.added":
				eventsChan <- Event{Type: EventThinkingStart, Message: &output}

			case "response.reasoning_summary_text.delta", "reasoning_summary_text.delta",
				"response.reasoning_text.delta", "reasoning_text.delta":
				if delta, ok := parsed["delta"].(string); ok {
					eventsChan <- Event{Type: EventThinkingDelta, Delta: delta, Message: &output}
				}

			case "response.reasoning_summary_part.done", "reasoning_summary_part.done":
				eventsChan <- Event{Type: EventThinkingEnd, Message: &output}

			case "response.output_item.added":
				if item, ok := parsed["item"].(map[string]any); ok {
					if itemType, ok := item["type"].(string); ok {
						if itemType == "message" {
							eventsChan <- Event{Type: EventTextStart, Message: &output}
						} else if itemType == "function_call" {
							id, _ := item["id"].(string)
							callID, _ := item["call_id"].(string)
							name, _ := item["name"].(string)

							tc := ToolCall{ID: id, CallID: callID, Name: name}
							output.ToolCalls = append(output.ToolCalls, tc)
							idx := len(output.ToolCalls) - 1

							if id != "" {
								toolCallIndices[id] = idx
							}
							if callID != "" {
								toolCallIndices[callID] = idx
							}

							eventsChan <- Event{
								Type:     EventToolCallStart,
								Message:  &output,
								ToolCall: &output.ToolCalls[idx],
							}
						}
					}
				}

			case "response.output_text.delta":
				if delta, ok := parsed["delta"].(string); ok {
					output.Content += delta
					eventsChan <- Event{Type: EventTextDelta, Delta: delta, Message: &output}
				}

			case "response.function_call_arguments.delta":
				itemID, _ := parsed["item_id"].(string)
				callID, _ := parsed["call_id"].(string)
				delta, _ := parsed["delta"].(string)

				key := itemID
				if key == "" {
					key = callID
				}

				if idx, ok := toolCallIndices[key]; ok {
					output.ToolCalls[idx].Arguments += delta
					eventsChan <- Event{
						Type:     EventToolCallDelta,
						Delta:    delta,
						Message:  &output,
						ToolCall: &output.ToolCalls[idx],
					}
				}

			case "response.output_item.done":
				if item, ok := parsed["item"].(map[string]any); ok {
					if itemType, ok := item["type"].(string); ok {
						if itemType == "message" {
							eventsChan <- Event{Type: EventTextEnd, Message: &output}
						} else if itemType == "function_call" {
							id, _ := item["id"].(string)
							callID, _ := item["call_id"].(string)

							var idx int
							var ok bool
							if id != "" {
								idx, ok = toolCallIndices[id]
							}
							if !ok && callID != "" {
								idx, ok = toolCallIndices[callID]
							}

							if ok {
								if args, ok := item["arguments"].(string); ok && args != "" {
									output.ToolCalls[idx].Arguments = args
								}
								eventsChan <- Event{
									Type:     EventToolCallEnd,
									Message:  &output,
									ToolCall: &output.ToolCalls[idx],
								}
							}
						}
					}
				}

			case "response.done", "response.completed", "response.incomplete":
				if resp, ok := parsed["response"].(map[string]any); ok {
					if id, ok := resp["id"].(string); ok && id != "" {
						output.ResponseID = id
					}
					if status, ok := resp["status"].(string); ok {
						stopReason := mapStopReason(status)
						if stopReason == StopReasonStop && len(output.ToolCalls) > 0 {
							stopReason = StopReasonToolUse
						}
						output.StopReason = stopReason
					}
					if usageMap, ok := resp["usage"].(map[string]any); ok {
						var usage Usage
						if inputTokens, ok := usageMap["input_tokens"].(float64); ok {
							usage.Input = int(inputTokens)
						}
						if outputTokens, ok := usageMap["output_tokens"].(float64); ok {
							usage.Output = int(outputTokens)
						}
						if totalTokens, ok := usageMap["total_tokens"].(float64); ok {
							usage.TotalTokens = int(totalTokens)
						}
						if details, ok := usageMap["input_tokens_details"].(map[string]any); ok {
							if cached, ok := details["cached_tokens"].(float64); ok {
								usage.CacheRead = int(cached)
								usage.Input -= int(cached)
							}
						}
						output.Usage = usage
					}
				}
				s.resMsg = &output
				eventsChan <- Event{Type: EventDone, Message: &output}
				return

			case "error":
				errMsg, _ := parsed["message"].(string)
				errCode, _ := parsed["code"].(string)
				if errMsg == "" {
					errMsg = errCode
				}
				if errMsg == "" {
					errMsg = "unknown provider error"
				}
				emitError(errors.New(redactTokens(errMsg)))
				return

			case "response.failed":
				var errMsg, errCode string
				if resp, ok := parsed["response"].(map[string]any); ok {
					if errObj, ok := resp["error"].(map[string]any); ok {
						errMsg, _ = errObj["message"].(string)
						errCode, _ = errObj["code"].(string)
					}
				}
				if errMsg == "" {
					errMsg = errCode
				}
				if errMsg == "" {
					errMsg = "response failed"
				}
				emitError(errors.New(redactTokens(errMsg)))
				return
			}
		}

		if err := scanner.Err(); err != nil {
			if ctx.Err() != nil {
				emitError(ctx.Err())
			} else {
				emitError(err)
			}
			return
		}

		// Fallback end of stream if no explicit completion event was parsed
		s.resMsg = &output
		eventsChan <- Event{Type: EventDone, Message: &output}
	}()

	return s
}

func splitSSEChunks(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	if i := bytes.Index(data, []byte("\n\n")); i >= 0 {
		return i + 2, data[0:i], nil
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}

func mapStopReason(status string) StopReason {
	switch status {
	case "completed":
		return StopReasonStop
	case "incomplete":
		return StopReasonLength
	case "failed", "cancelled":
		return StopReasonError
	case "in_progress", "queued":
		return StopReasonStop
	default:
		return StopReasonStop
	}
}

func redactTokens(msg string) string {
	words := strings.Fields(msg)
	for i, word := range words {
		if len(word) > 50 {
			words[i] = "[REDACTED]"
		}
	}
	return strings.Join(words, " ")
}
