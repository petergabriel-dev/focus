package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/petergabriel-dev/focus/internal/config"
	"github.com/petergabriel-dev/focus/internal/provider"
)

// Prompts & Constants
const (
	SummarizationSystemPrompt = "You are a context summarization assistant. Your task is to read a conversation between a user and an AI coding assistant, then produce a structured summary following the exact format specified.\n\nDo NOT continue the conversation. Do NOT respond to any questions in the conversation. ONLY output the structured summary."

	SummarizationPrompt = `The messages above are a conversation to summarize. Create a structured context checkpoint summary that another LLM will use to continue the work.

Use this EXACT format:

## Goal
[What is the user trying to accomplish? Can be multiple items if the session covers different tasks.]

## Constraints & Preferences
- [Any constraints, preferences, or requirements mentioned by user]
- [Or "(none)" if none were mentioned]

## Progress
### Done
- [x] [Completed tasks/changes]

### In Progress
- [ ] [Current work]

### Blocked
- [Issues preventing progress, if any]

## Key Decisions
- **[Decision]**: [Brief rationale]

## Next Steps
1. [Ordered list of what should happen next]

## Critical Context
- [Any data, examples, or references needed to continue]
- [Or "(none)" if not applicable]

Keep each section concise. Preserve exact file paths, function names, and error messages.`

	UpdateSummarizationPrompt = `The messages above are NEW conversation messages to incorporate into the existing summary provided in <previous-summary> tags.

Update the existing structured summary with new information. RULES:
- PRESERVE all existing information from the previous summary
- ADD new progress, decisions, and context from the new messages
- UPDATE the Progress section: move items from "In Progress" to "Done" when completed
- UPDATE "Next Steps" based on what was accomplished
- PRESERVE exact file paths, function names, and error messages
- If something is no longer relevant, you may remove it

Use this EXACT format:

## Goal
[Preserve existing goals, add new ones if the task expanded]

## Constraints & Preferences
- [Preserve existing, add new ones discovered]

## Progress
### Done
- [x] [Include previously done items AND newly completed items]

### In Progress
- [ ] [Current work - update based on progress]

### Blocked
- [Current blockers - remove if resolved]

## Key Decisions
- **[Decision]**: [Brief rationale] (preserve all previous, add new)

## Next Steps
1. [Update based on current state]

## Critical Context
- [Preserve important context, add new if needed]

Keep each section concise. Preserve exact file paths, function names, and error messages.`

	TurnPrefixSummarizationPrompt = `This is the PREFIX of a turn that was too large to keep. The SUFFIX (recent work) is retained.

Summarize the prefix to provide context for the retained suffix:

## Original Request
[What did the user ask for in this turn?]

## Early Progress
- [Key decisions and work done in the prefix]

## Context for Suffix
- [Information needed to understand the retained recent work]

Keep concise. Focus on what's needed to understand the kept suffix.`
)

// EstimateMessageTokens estimates token count using chars/4 heuristic
func EstimateMessageTokens(msg Message) int {
	var chars int
	for _, p := range msg.Content {
		switch p.Type {
		case PartText:
			chars += len(p.Text)
		case PartThinking:
			chars += len(p.Text)
		case PartToolCall:
			if p.ToolCall != nil {
				chars += len(p.ToolCall.Name) + len(p.ToolCall.Arguments)
			}
		case PartToolResult:
			if p.ToolResult != nil {
				chars += len(p.ToolResult.Name) + len(p.ToolResult.Content)
			}
		}
	}
	if msg.Role == RoleCompaction {
		chars += len(msg.Summary)
	}
	return (chars + 3) / 4
}

// truncateToolResult limits the size of tool results in the serialized summary request
func truncateToolResult(content string, maxChars int) string {
	if len(content) <= maxChars {
		return content
	}
	return fmt.Sprintf("%s\n\n[... %d more characters truncated]", content[:maxChars], len(content)-maxChars)
}

// redactTokens replaces words longer than 50 characters to prevent credential/token leaks
func redactTokens(msg string) string {
	words := strings.Fields(msg)
	for i, word := range words {
		if len(word) > 50 {
			words[i] = "[REDACTED]"
		}
	}
	return strings.Join(words, " ")
}

// serializeConversation converts LLM messages to plain text representation
func serializeConversation(messages []Message) string {
	var parts []string
	for _, msg := range messages {
		switch msg.Role {
		case "user":
			var textParts []string
			for _, p := range msg.Content {
				if p.Type == PartText {
					textParts = append(textParts, p.Text)
				}
			}
			content := strings.Join(textParts, "")
			if content != "" {
				parts = append(parts, fmt.Sprintf("[User]: %s", content))
			}
		case "assistant":
			var textParts []string
			var toolCalls []string
			for _, p := range msg.Content {
				if p.Type == PartText {
					textParts = append(textParts, p.Text)
				} else if p.Type == PartToolCall && p.ToolCall != nil {
					var args map[string]any
					_ = json.Unmarshal([]byte(p.ToolCall.Arguments), &args)
					var argsParts []string
					for k, v := range args {
						valBytes, _ := json.Marshal(v)
						argsParts = append(argsParts, fmt.Sprintf("%s=%s", k, string(valBytes)))
					}
					// Sort argument keys for determinism
					sort.Strings(argsParts)
					toolCalls = append(toolCalls, fmt.Sprintf("%s(%s)", p.ToolCall.Name, strings.Join(argsParts, ", ")))
				}
			}
			if len(textParts) > 0 {
				parts = append(parts, fmt.Sprintf("[Assistant]: %s", strings.Join(textParts, "\n")))
			}
			if len(toolCalls) > 0 {
				parts = append(parts, fmt.Sprintf("[Assistant tool calls]: %s", strings.Join(toolCalls, "; ")))
			}
		case "toolResult":
			var textParts []string
			for _, p := range msg.Content {
				if p.Type == PartToolResult && p.ToolResult != nil {
					textParts = append(textParts, p.ToolResult.Content)
				}
			}
			content := strings.Join(textParts, "")
			if content != "" {
				parts = append(parts, fmt.Sprintf("[Tool result]: %s", truncateToolResult(content, 2000)))
			}
		}
	}
	return strings.Join(parts, "\n\n")
}

type pathArgs struct {
	Path string `json:"path"`
}

// extractFileOperations tracks files read/modified in messages
func extractFileOperations(messages []Message) ([]string, []string) {
	readSet := make(map[string]bool)
	editSet := make(map[string]bool)

	for _, msg := range messages {
		if msg.Role == "assistant" {
			for _, p := range msg.Content {
				if p.Type == PartToolCall && p.ToolCall != nil {
					var args pathArgs
					if err := json.Unmarshal([]byte(p.ToolCall.Arguments), &args); err == nil && args.Path != "" {
						switch p.ToolCall.Name {
						case "read":
							readSet[args.Path] = true
						case "write", "edit":
							editSet[args.Path] = true
						}
					}
				}
			}
		}
	}

	var readFiles []string
	for r := range readSet {
		if !editSet[r] {
			readFiles = append(readFiles, r)
		}
	}
	var modifiedFiles []string
	for m := range editSet {
		modifiedFiles = append(modifiedFiles, m)
	}

	sort.Strings(readFiles)
	sort.Strings(modifiedFiles)
	return readFiles, modifiedFiles
}

func formatFileOperations(readFiles, modifiedFiles []string) string {
	var sections []string
	if len(readFiles) > 0 {
		sections = append(sections, fmt.Sprintf("<read-files>\n%s\n</read-files>", strings.Join(readFiles, "\n")))
	}
	if len(modifiedFiles) > 0 {
		sections = append(sections, fmt.Sprintf("<modified-files>\n%s\n</modified-files>", strings.Join(modifiedFiles, "\n")))
	}
	if len(sections) == 0 {
		return ""
	}
	return "\n\n" + strings.Join(sections, "\n\n")
}

func findTurnStartIndex(messages []Message, index int) int {
	for i := index; i >= 0; i-- {
		if messages[i].Role == "user" {
			return i
		}
	}
	return -1
}

// findCutPoint walks backwards from newest messages until keepRecentTokens budget is exceeded
func findCutPoint(messages []Message, keepRecentTokens int) (int, int, bool) {
	if len(messages) == 0 {
		return 0, -1, false
	}

	var cutPoints []int
	for i, m := range messages {
		// Valid cut points: user and assistant messages (never tool results)
		if m.Role == "user" || m.Role == "assistant" {
			cutPoints = append(cutPoints, i)
		}
	}

	if len(cutPoints) == 0 {
		return 0, -1, false
	}

	accumulated := 0
	cutIndex := cutPoints[0]

	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role != RoleCompaction {
			accumulated += EstimateMessageTokens(messages[i])
		}

		if accumulated >= keepRecentTokens {
			// Find closest valid cut point at or after this message
			for _, cp := range cutPoints {
				if cp >= i {
					cutIndex = cp
					break
				}
			}
			break
		}
	}

	cutMsg := messages[cutIndex]
	isUser := cutMsg.Role == "user"
	turnStartIdx := -1
	if !isUser {
		turnStartIdx = findTurnStartIndex(messages, cutIndex)
	}

	return cutIndex, turnStartIdx, !isUser && turnStartIdx != -1
}

// generateSummary calls LLM to summarize past history
func generateSummary(ctx context.Context, p Provider, messages []Message, reserveTokens int, model provider.Model, customInstructions string, previousSummary string) (string, error) {
	basePrompt := SummarizationPrompt
	if previousSummary != "" {
		basePrompt = UpdateSummarizationPrompt
	}
	if customInstructions != "" {
		basePrompt = fmt.Sprintf("%s\n\nAdditional focus: %s", basePrompt, customInstructions)
	}

	conversationText := redactTokens(serializeConversation(messages))
	promptText := fmt.Sprintf("<conversation>\n%s\n</conversation>\n\n", conversationText)
	if previousSummary != "" {
		promptText += fmt.Sprintf("<previous-summary>\n%s\n</previous-summary>\n\n", previousSummary)
	}
	promptText += basePrompt

	req := &provider.Request{
		Model:        model,
		SystemPrompt: SummarizationSystemPrompt,
		Transcript: []provider.TranscriptMessage{
			{
				Role:    "user",
				Content: promptText,
			},
		},
		ReasoningEffort: provider.ThinkingLevelOff,
	}

	stream, err := p.Stream(ctx, req)
	if err != nil {
		return "", err
	}

	finalMsg, err := stream.Result()
	if err != nil {
		return "", err
	}

	if finalMsg.StopReason == provider.StopReasonError {
		return "", fmt.Errorf("summarization failed")
	}

	return finalMsg.Content, nil
}

// generateTurnPrefixSummary summarizes prefix of split turn
func generateTurnPrefixSummary(ctx context.Context, p Provider, messages []Message, reserveTokens int, model provider.Model) (string, error) {
	conversationText := redactTokens(serializeConversation(messages))
	promptText := fmt.Sprintf("<conversation>\n%s\n</conversation>\n\n%s", conversationText, TurnPrefixSummarizationPrompt)

	req := &provider.Request{
		Model:        model,
		SystemPrompt: SummarizationSystemPrompt,
		Transcript: []provider.TranscriptMessage{
			{
				Role:    "user",
				Content: promptText,
			},
		},
		ReasoningEffort: provider.ThinkingLevelOff,
	}

	stream, err := p.Stream(ctx, req)
	if err != nil {
		return "", err
	}

	finalMsg, err := stream.Result()
	if err != nil {
		return "", err
	}

	if finalMsg.StopReason == provider.StopReasonError {
		return "", fmt.Errorf("turn prefix summarization failed")
	}

	return finalMsg.Content, nil
}

// Compact performs the actual compaction of the session branch history
func Compact(
	ctx context.Context,
	p Provider,
	store SessionStore,
	branchID string,
	compactionSettings config.CompactionSettings,
	model provider.Model,
	customInstructions string,
	idGen func() string,
	clock func() time.Time,
) error {
	pathEntries, err := store.LoadRawBranchContext(branchID)
	if err != nil {
		return err
	}

	if len(pathEntries) == 0 {
		return nil
	}

	// Find previous compaction index if any
	var prevCompactionIndex = -1
	for i := len(pathEntries) - 1; i >= 0; i-- {
		if pathEntries[i].Role == RoleCompaction {
			prevCompactionIndex = i
			break
		}
	}

	var previousSummary string
	boundaryStart := 0
	if prevCompactionIndex >= 0 {
		prevComp := pathEntries[prevCompactionIndex]
		previousSummary = prevComp.Summary
		firstKeptIndex := -1
		for i, msg := range pathEntries {
			if msg.ID == prevComp.FirstKeptNodeID {
				firstKeptIndex = i
				break
			}
		}
		if firstKeptIndex >= 0 {
			boundaryStart = firstKeptIndex
		} else {
			boundaryStart = prevCompactionIndex + 1
		}
	}
	boundaryEnd := len(pathEntries)

	// Calculate tokensBefore using the existing compacted context walk
	activeCtx, err := store.LoadBranchContext(branchID)
	if err != nil {
		return err
	}
	tokensBefore := 0
	for _, msg := range activeCtx {
		tokensBefore += EstimateMessageTokens(msg)
	}

	// Slice history from boundaryStart to boundaryEnd for cut point calculation
	subSlice := pathEntries[boundaryStart:boundaryEnd]
	firstKeptIdx, turnStartIdx, isSplitTurn := findCutPoint(subSlice, compactionSettings.KeepRecentTokens)

	absFirstKeptIdx := boundaryStart + firstKeptIdx
	absTurnStartIdx := -1
	if turnStartIdx >= 0 {
		absTurnStartIdx = boundaryStart + turnStartIdx
	}

	historyEnd := absFirstKeptIdx
	if isSplitTurn {
		historyEnd = absTurnStartIdx
	}

	var messagesToSummarize []Message
	for i := boundaryStart; i < historyEnd; i++ {
		if pathEntries[i].Role != RoleCompaction {
			messagesToSummarize = append(messagesToSummarize, pathEntries[i])
		}
	}

	var turnPrefixMessages []Message
	if isSplitTurn {
		for i := absTurnStartIdx; i < absFirstKeptIdx; i++ {
			if pathEntries[i].Role != RoleCompaction {
				turnPrefixMessages = append(turnPrefixMessages, pathEntries[i])
			}
		}
	}

	// Track file operations across messages to summarize and turn prefix
	readFiles, modifiedFiles := extractFileOperations(messagesToSummarize)
	if isSplitTurn {
		pfRead, pfMod := extractFileOperations(turnPrefixMessages)
		// Merge sets
		readSet := make(map[string]bool)
		editSet := make(map[string]bool)
		for _, f := range readFiles {
			readSet[f] = true
		}
		for _, f := range pfRead {
			readSet[f] = true
		}
		for _, f := range modifiedFiles {
			editSet[f] = true
		}
		for _, f := range pfMod {
			editSet[f] = true
		}

		readFiles = nil
		modifiedFiles = nil
		for r := range readSet {
			if !editSet[r] {
				readFiles = append(readFiles, r)
			}
		}
		for m := range editSet {
			modifiedFiles = append(modifiedFiles, m)
		}
		sort.Strings(readFiles)
		sort.Strings(modifiedFiles)
	}

	// Run summarization(s)
	var summary string
	if isSplitTurn && len(turnPrefixMessages) > 0 {
		var wg sync.WaitGroup
		var historyResult, turnPrefixResult string
		var err1, err2 error

		wg.Add(2)
		go func() {
			defer wg.Done()
			if len(messagesToSummarize) > 0 {
				historyResult, err1 = generateSummary(ctx, p, messagesToSummarize, compactionSettings.ReserveTokens, model, customInstructions, previousSummary)
			} else {
				historyResult = "No prior history."
			}
		}()

		go func() {
			defer wg.Done()
			turnPrefixResult, err2 = generateTurnPrefixSummary(ctx, p, turnPrefixMessages, compactionSettings.ReserveTokens, model)
		}()

		wg.Wait()

		if err1 != nil {
			return fmt.Errorf("history summarization failed: %w", err1)
		}
		if err2 != nil {
			return fmt.Errorf("turn prefix summarization failed: %w", err2)
		}

		summary = fmt.Sprintf("%s\n\n---\n\n**Turn Context (split turn):**\n\n%s", historyResult, turnPrefixResult)
	} else {
		var errSummarize error
		if len(messagesToSummarize) > 0 {
			summary, errSummarize = generateSummary(ctx, p, messagesToSummarize, compactionSettings.ReserveTokens, model, customInstructions, previousSummary)
			if errSummarize != nil {
				return fmt.Errorf("summarization failed: %w", errSummarize)
			}
		} else {
			summary = "No prior history."
		}
	}

	// Append file operations to summary
	summary += formatFileOperations(readFiles, modifiedFiles)

	// Write compaction node
	compactionNode := Message{
		ID:              idGen(),
		ParentID:        pathEntries[len(pathEntries)-1].ID,
		TurnID:          pathEntries[len(pathEntries)-1].TurnID,
		Role:            RoleCompaction,
		CreatedAt:       clock(),
		Status:          StatusComplete,
		Summary:         summary,
		FirstKeptNodeID: pathEntries[absFirstKeptIdx].ID,
		TokensBefore:    tokensBefore,
	}

	if err := store.AppendNode(compactionNode); err != nil {
		return err
	}
	return store.UpdateHead(branchID, compactionNode.ID)
}
