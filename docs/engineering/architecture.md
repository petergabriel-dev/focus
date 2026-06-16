# Engineering Architecture

This document describes the system architecture of the `focus` command-line tool.

## Go Module
The confirmed Go module path is:
`github.com/petergabriel-dev/focus`

## Layout and Packages
- `cmd/focus/main.go`: CLI entrypoint with flag-based subcommand routing (`login`, `whoami`, `chat`, `agent`).
- `internal/config`: Exposes configuration root resolution (`~/.config/focus`) and credentials path helper. Sets up folders with `0700` permissions.
- `internal/auth`: Implements OAuth/PKCE login, refresh, credentials save/load (using atomic renames with `0600` permissions), and JWT account ID extraction. Also implements the secure, labeled API-key store (persisted in `keys.json` with `0600` permissions) and env-detected ephemeral keys.
- `internal/provider`: Codex Responses-over-SSE client. Decoupled from concrete credentials using the `provider.Auth` interface which abstracts HTTP headers and base URL resolution. Accepts a `provider.Auth` instance, builds authorized backend payloads, and exposes an event-channel stream output (`Event`). Supports internal retries with exponential backoff on transient errors, classifying usage limits as terminal `provider.UsageExhausted` errors.
- `internal/tools`: Implements model-callable tools (`read`, `write`, `edit`, `bash`) under a unified `Registry`. Encapsulates I/O using the `FileSystem` interface and command execution using the `ProcessRunner` interface. Ensures thread-safety on mutations to the same resolved path using `PathMutex`.
- `internal/agent`: Orchestrates the headless, multi-turn agent loop. Defines the `SessionStore` interface and `Message` transcript structures.
- `internal/session`: Implements persistent branching session trees (`Store`) and session index/metadata management (`Manager`) satisfying `agent.SessionStore`. Implements durability with `O_APPEND+fsync` for nodes and atomic renames for metadata (`0600` permissions), session indexing, recovery, and session forking.
- `internal/app`: UI-agnostic application adapter. Wraps the agent loop and coordinates streaming events (`TextDeltaMsg`, `ThinkingDeltaMsg`, `StatusMsg`, etc.) over a thread-safe, buffered channel to the UI. Manages runtime settings like model selection and reasoning effort level, and handles session lifecycle loading/persistence.
- `internal/tui`: Interactive surface built on the Bubble Tea framework (`tea.Model`). Consumes the event stream from `internal/app`, displaying real-time agent output, collateral thinking blocks (collapsible), tool calls, and branch/session metadata. It supports slash commands, interactive selector overlays (for session creation/resume, branch switching), model selection controls, and a reasoning effort selector.

## On-Disk Layout
Session data is persisted under the config directory:
```text
~/.config/focus/sessions/index.json                # Summary index of all sessions
~/.config/focus/sessions/<session-id>/session.json   # Per-session metadata (workingDir, active branch, active node, model, reasoningEffort, forkedFrom info)
~/.config/focus/sessions/<session-id>/nodes.jsonl   # Append-only list of node records (user, assistant, toolResult messages)
~/.config/focus/sessions/<session-id>/branches.json  # Mapping of branch names to head node IDs
```

## Tools execution behavior
The registry dispatches tool calls by name.
Mutating tools (`write`, `edit`) serialize operations on the same resolved path using a `PathMutex`.
Output is bounded (default 2,000 lines / 50 KiB), with read tool performing head truncation and bash tool/output snapshots performing tail truncation.
Expected errors (validation, missing files, non-zero exits) are returned to the agent loop as error results (`ToolResult{IsError: true}`).

## Data Flow

### Headless Agent Execution
When running the `focus agent <prompt>` subcommand:
1. `cmd/focus` invokes `auth.EnsureValid` to retrieve valid credentials.
2. `cmd/focus` instantiates `tools.Registry` with real `FileSystem` and `ProcessRunner` dependencies, resolves or creates the session using `session.Manager`, and opens the session's `Store`.
3. `cmd/focus` instantiates `agent.Agent` with the `session.Store` and invokes `Run(ctx, activeBranch, prompt, 25)`.
4. `agent.Agent` resolves the system prompt and requests a streaming completion from the provider, supplying the normalized transcript and tool schemas.
5. `provider.CodexClient` parses the incoming SSE stream (handling both `fc_` item IDs and `call_` call IDs for deltas) and yields events to the agent loop.
6. The agent loop processes the assistant stream, printing text deltas and tool invocation statuses incrementally.
7. If the assistant stops with a `toolUse` reason, the agent loop dispatches tool calls in parallel (goroutines), serializing mutations targeting the same resolved path.
8. The tool results are appended to the branch context in the exact order the tool calls were listed in the assistant message, maintaining determinism.
9. The agent loop restarts the turn by sending the updated transcript (containing the tool results) back to the provider, repeating until a terminal stop state is reached or the step limit (max 25) is hit.

### Interactive TUI Execution
When running the interactive TUI (via bare `focus` or `focus tui`):
1. `cmd/focus` invokes `auth.EnsureValid` to gate access.
2. `cmd/focus` initializes `app.App` and the `tui.Model` using the `tea.NewProgram`.
3. The TUI program starts, showing the input box or a restore overlay if there are existing sessions.
4. The user submits a prompt, which starts a background goroutine via `app.App.StartTurn`.
5. `app.App` runs the agent loop, intercepting raw agent events and formatting/streaming them to a 256-buffered channel as typed messages.
6. The TUI's update loop listens for channel messages, modifying its local state (e.g. accumulating text or thinking blocks, recording tool rows) and triggering re-renders.
7. Keyboard shortcuts allow toggling expanded tool info (`Ctrl+O`), toggling thinking block visibility (`Ctrl+T`), cycling reasoning effort levels (`Shift+Tab`), opening the model selector (`Ctrl+L`), and cycling models (`Ctrl+P`).
8. Interactive overlays display lists of sessions or branches for switching/forking, intercepting keyboard focus.

### Model and Effort Level Plumbing
When a user changes the model or cycles the effort level in the TUI:
1. `tui` handles the keys (`Ctrl+L`/`Ctrl+P` for models, `Shift+Tab` for effort levels) and invokes `app.SetActiveModel` or `app.SetActiveEffort`.
2. `app` updates its in-memory state, clamps the effort level to the supported levels of the target model, and write-throughs the updated configurations to the active session `Store`.
3. `session.Store` updates `session.json` and performs a durable, atomic write to disk.
4. On the next turn, `app` sets the active model and effort on the runner `agent.Agent`.
5. `agent.Agent` passes the configured reasoning effort to the provider request.
6. `provider.CodexClient` maps the configured effort to the backend payload and omits the reasoning block if set to "off".

### Consent-Gated API-Key Fallback Flow
1. When a turn hits ChatGPT/OAuth usage exhaustion, the provider client classifies the `429` status or error payload as terminal and returns a `provider.UsageExhausted` error.
2. The agent loop propagates this error to `internal/app` as an `app.ExhaustedMsg` event without persisting partial turns.
3. In headless mode, the process exits with code `5` and prints the error event/message. If `--on-exhausted=<key-id>` is provided and matches a registered key, the runner catches the exhaustion, sets the fallback credentials, and automatically retries the turn once.
4. In interactive TUI mode, receiving `app.ExhaustedMsg` displays the fallback consent overlay, showing the ChatGPT usage limit error message, reset time (if available), and warning that the API-key path charges the user's official OpenAI account.
5. If the user selects a key, the TUI sets the fallback credentials on the app boundary, closes the overlay, and retries the entire turn. Once the turn completes (success, aborted, or error), the fallback credentials are cleared (`app.SetFallbackAuth(nil)`), ensuring the next turn retries OAuth first.
6. If the user declines, the overlay closes, the friendly exhaustion message is surfaced as a TUI error status, and no switch is persisted.


## Credential File Path
OAuth credentials and token metadata are persisted in JSON format at:
`~/.config/focus/credentials.json`
