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

