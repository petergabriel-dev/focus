# Traps

This document logs pitfalls, toolchain quirks, and external system risks for developer awareness.

## Go Toolchain Mismatch
- **Symptom**: Build errors when running plain `go build` or `go test` in the development environment.
- **Cause**: The `go.mod` specifies Go 1.25.4, but the system-installed toolchain is Go 1.24.3. Go's default behavior (`GOTOOLCHAIN=auto`) tries to download Go 1.25.4 and fails since the environment is offline/sandboxed.
- **Remedy**: Always prefix commands with `GOTOOLCHAIN=local` (e.g. `GOTOOLCHAIN=local go build ./...`).

## Unofficial OAuth Flow Breakage
- **Risk**: Focus reuses the ChatGPT/Codex subscription OAuth client ID (`app_EMoamEEZ73f0CkXaXp7hrann`) and token endpoints (`auth.openai.com`).
- **Trap**: This flow is unofficial and subject to breaking changes, rate-limiting, or Terms of Service policy enforcement by OpenAI without warning.
- **Mitigation**: Keep the `internal/auth` package isolated behind a clean contract (`EnsureValid()`) so that migrating to alternative authentication schemes (like official API keys or user keychains) does not pollute the rest of the application.

## Mandatory store:false parameter
- **Symptom**: Codex Responses API rejects requests with a 400 Bad Request error.
- **Cause**: Codex ChatGPT-subscription backend rejects requests where `store: true` or missing, returning "Store must be set to false".
- **Remedy**: Ensure the request payload always explicitly sets `"store": false`.

## System Prompt in Top-Level Instructions
- **Symptom**: System prompt instructions are ignored by the model, or the request fails with a 400 Bad Request error.
- **Cause**: The backend expects system prompts only in the top-level `"instructions"` parameter, not as system/developer messages inside the `"input"` message list.
- **Remedy**: Map the system prompt only to `"instructions"` and omit system messages from the `"input"` array.

## Azure-OpenAI vs OpenAI-Codex Model ID Confusion
- **Symptom**: Connection failures, 404 errors, or wrong API URL resolution.
- **Cause**: ChatGPT subscription models (`gpt-5.4`, `gpt-5.5`, etc.) belong to the `openai-codex` provider group and require the `/codex/responses` endpoint. The `gpt-5.1-codex` model entries belong to the Azure OpenAI path, which has a different API path and authentication scheme.
- **Remedy**: Always target `https://chatgpt.com/backend-api/codex/responses` and use the four subscription model IDs (`gpt-5.3-codex-spark`, `gpt-5.4`, `gpt-5.4-mini`, `gpt-5.5`).

## Bash Tool Stdin Hang
- **Symptom**: Commands run by the `bash` tool hang indefinitely, especially interactive commands or tests that wait on stdin.
- **Cause**: By default, child processes inherit or block on standard input if not redirected.
- **Remedy**: Explicitly redirect the child process's stdin from `/dev/null` (e.g. `cmd.Stdin = nil` or `os.NewFile(0, os.DevNull)`) so that standard input EOF is reached immediately.

## Codex function_call SSE Shape & ID Mismatches
- **Symptom**: The agent enters an infinite loop executing empty tool calls, or the Codex API rejects requests with `400 Bad Request` citing invalid `input[N].id`.
- **Cause**: The Codex Responses API distinguishes between the item ID (prefixed with `fc_`) and the call ID (prefixed with `call_`). Streaming deltas in `response.function_call_arguments.delta` reference `item_id` (the `fc_` ID), not `call_id`. Furthermore, the next request's assistant message expects `"id"` to be the `fc_` ID and `"call_id"` to be the `call_` ID.
- **Remedy**: Track both IDs during stream parsing and map them to the same tool call index. Populate both `ID` (`fc_`) and `CallID` (`call_`) fields in the transcript messages.

## Codex reasoning.summary Parameter
- **Symptom**: Codex response stream fails to return reasoning/thinking tokens, or the API returns a 400 Bad Request error.
- **Cause**: Codex requires reasoning configuration to request summaries (e.g., `summary: "auto"`) in order to stream reasoning block events.
- **Remedy**: Ensure the request payload specifies `reasoning: { summary: "auto" }` for models that support reasoning/thinking.

## Bubble Tea TUI Output / Printing
- **Symptom**: User commands that output formatting get garbled or input keys are eaten, or standard print statements crash or cause visual corruption.
- **Cause**: Bubble Tea captures the terminal screen and redirects standard output to its alternative buffer. Standard prints (`fmt.Println`, `log.Println`) bypass the bubble tea render queue and corrupt the interface state.
- **Remedy**: Always stream status events and output updates strictly through Bubble Tea `tea.Msg` events, never print directly to standard output or error while the program is running.

## Bubble Tea Event Channel Subscriptions and Leaks
- **Symptom**: Goroutine leaks and CPU usage spikes after launching multiple sessions or terms.
- **Cause**: Bubble Tea models receive async events via a background goroutine publishing to a channel. If the model exits or the channel reader is not terminated properly, background publisher goroutines leak.
- **Remedy**: Wrap the stream reading in a context-aware cancel loop, ensure the channel is properly drained and context cancelled on termination (as implemented in `app.App`).

## Unattended Headless Bash Execution
- **Risk**: Unintended destructive commands or runaway processes may execute without supervision in non-interactive print mode.
- **Trap**: The `bash` tool executes shell commands. In TUI mode, the developer has interactive visibility and control. In print mode (`-p` / `--print`), the runner executes unattended; there is no human confirmation prompt before tool execution.
- **Mitigation/Remedy**: Callers executing Focus headlessly (e.g., in CI/CD pipelines, automated scripts) MUST run the process within a sandboxed environment (such as a Docker container, microVM, or restricted system user account) with bounded resources, read-only volumes where possible, and strictly restricted network access. Never run unattended print runs with root privileges or directly on production environments.

## Session Compaction Traps
- **Compaction Node Bypass**: When resolving the parent ID for a new user message or assistant message, using the last message of the reconstructed context (`LoadBranchContext`) will completely bypass and orphan the compaction node. Always resolve the parent ID using the actual head node ID of the branch from the raw context (`LoadRawBranchContext`).
- **SSE Streaming Mock Parsing**: Compactor mock provider fixtures must separate events with a double newline (`\n\n`) to parse as valid JSON. Missing double newlines will cause the SSE scanner to treat the entire fixture as a single chunk, failing to parse.
- **Compaction Summary Role Mapping**: Because the provider client translates transcript messages using a hardcoded role switch in `BuildRequest`, a synthetic summary message must be explicitly mapped to `"role": "system"` in `internal/provider/codex.go` to avoid being ignored.

## Transient vs. Terminal Rate Limit Classification Pitfall
- **Risk**: Ephemeral network rate limits or gateway errors could cause premature fallback prompts or headless turn failures.
- **Trap**: A status code `429` does not always mean the subscription quota is fully exhausted. It could be a transient limit (burst rate limit) that resolves in seconds.
- **Remedy**: Only escalate to fallback consent when the response body contains explicit terminal keywords (e.g., `insufficient_quota`, `monthly usage limit reached`, `billing`) or matching JSON error codes. Always retry bare `429` and `5xx` errors with exponential backoff, honoring the `retry-after` or `retry-after-ms` headers.

## Official-API Model ID Mismatch
- **Risk**: Model IDs used on the ChatGPT backend (such as `gpt-5.4` or `gpt-5.5`) do not exist on the official OpenAI public API endpoint.
- **Trap**: Retrying a turn on the official API using a ChatGPT subscription model ID will return a `404 Not Found` or `400 Bad Request` error.
- **Remedy**: The registered API key configuration must carry a `defaultModel` override (e.g., `gpt-4o` or `gpt-4o-mini`). The application must override the active model with the key's default model and re-clamp the reasoning effort level before retrying the turn.


