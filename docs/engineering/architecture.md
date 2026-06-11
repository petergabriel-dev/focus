# Engineering Architecture

This document describes the system architecture of the `focus` command-line tool.

## Go Module
The confirmed Go module path is:
`github.com/petergabriel-dev/focus`

## Layout and Packages
- `cmd/focus/main.go`: CLI entrypoint with flag-based subcommand routing (`login`, `whoami`, `chat`, `agent`).
- `internal/config`: Exposes configuration root resolution (`~/.config/focus`) and credentials path helper. Sets up folders with `0700` permissions.
- `internal/auth`: Implements OAuth/PKCE login, refresh, credentials save/load (using atomic renames with `0600` permissions), and JWT account ID extraction.
- `internal/provider`: Codex Responses-over-SSE client. Accepts a valid `{accessToken, accountId}` credential input contract, builds authorized ChatGPT-backend payloads, and exposes an event-channel stream output (`Event`) for real-time delta consumption. Supports transcript history and tool schemas.
- `internal/tools`: Implements model-callable tools (`read`, `write`, `edit`, `bash`) under a unified `Registry`. Encapsulates I/O using the `FileSystem` interface and command execution using the `ProcessRunner` interface. Ensures thread-safety on mutations to the same resolved path using `PathMutex`.
- `internal/agent`: Orchestrates the headless, multi-turn agent loop. Manages `Message` branching session history via the `SessionStore` interface, resolves system instructions using `SystemPromptSource`, and notifies the frontend of progress using `EventSink`.

## Tools execution behavior
The registry dispatches tool calls by name.
Mutating tools (`write`, `edit`) serialize operations on the same resolved path using a `PathMutex`.
Output is bounded (default 2,000 lines / 50 KiB), with read tool performing head truncation and bash tool/output snapshots performing tail truncation.
Expected errors (validation, missing files, non-zero exits) are returned to the agent loop as error results (`ToolResult{IsError: true}`).

## Data Flow
When running the `focus agent <prompt>` subcommand:
1. `cmd/focus` invokes `auth.EnsureValid` to retrieve valid credentials.
2. `cmd/focus` instantiates `tools.Registry` with real `FileSystem` and `ProcessRunner` dependencies, and creates a `MemorySessionStore` instance.
3. `cmd/focus` instantiates `agent.Agent` and invokes `Run(ctx, "main", prompt, 25)`.
4. `agent.Agent` resolves the system prompt and requests a streaming completion from the provider, supplying the normalized transcript and tool schemas.
5. `provider.CodexClient` parses the incoming SSE stream (handling both `fc_` item IDs and `call_` call IDs for deltas) and yields events to the agent loop.
6. The agent loop processes the assistant stream, printing text deltas and tool invocation statuses incrementally.
7. If the assistant stops with a `toolUse` reason, the agent loop dispatches tool calls in parallel (goroutines), serializing mutations targeting the same resolved path.
8. The tool results are appended to the branch context in the exact order the tool calls were listed in the assistant message, maintaining determinism.
9. The agent loop restarts the turn by sending the updated transcript (containing the tool results) back to the provider, repeating until a terminal stop state is reached or the step limit (max 25) is hit.

## Credential File Path
OAuth credentials and token metadata are persisted in JSON format at:
`~/.config/focus/credentials.json`
