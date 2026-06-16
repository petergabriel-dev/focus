# Invariants

This document defines absolute guarantees and invariants maintained across the `focus` codebase.

## Credentials Security
- The credentials file (`credentials.json`) must be restricted to mode `0600` (readable/writeable by the owner only).
- Its parent directory (`~/.config/focus`) must be restricted to mode `0700`.
- Credentials (access tokens and refresh tokens) MUST NOT be printed to stdout/stderr, logged to files, or echoed inside error messages. Only `accountId` and expiry are allowed to be visible to the user.
- A missing or malformed `chatgpt_account_id` claim in the access token JWT must result in an immediate authentication failure. Partial credentials without a valid account ID must never be persisted.

## Transcript Order Determinism
- Tool results appended to the branching session transcript must follow the exact order in which the corresponding tool calls were declared in the assistant message, regardless of parallel execution completion order.

## Mutation Serialization
- Mutating tools (`write`, `edit`) that target the same resolved filesystem path must serialize their execution. Concurrent operations on different paths are allowed to run concurrently.

## Cancellation and Aborts
- A cancelled context (abort) must terminate the provider stream and cancel all in-flight tool runs immediately.

## Secret Redaction
- OAuth tokens, credentials, and sensitive configuration data must never be printed to standard output, included in events emitted to sinks, written to standard logs, or returned in tool results. Lengthy error message tokens (over 50 characters) must be redacted.

## Session Persistence
- **Node ID Uniqueness**: Node IDs must be unique within a single session tree. Since node IDs are preserved during session forks, IDs are only session-unique (the session manager index is keyed by `(sessionId, nodeId)`).
- **Append Ordering**: Nodes must be appended using a strict crash-ordering invariant: (1) write and `fsync` the node line in `nodes.jsonl`, (2) atomically replace `branches.json` to advance the head, (3) mirror the new active head/branch to `session.json` and `index.json`. A crash at any point results in at worst an orphan node, never a dangling head.
- **Context Construction**: Conversation context is reconstructed by walking `ParentID` links from the active leaf node back to the root node, then reversing the sequence into chronological order. Sibling branches and abandoned alternatives remain in `nodes.jsonl` but are excluded unless selected by traversal. The physical line order in `nodes.jsonl` must never be relied on for transcript order.

## Collateral Thinking (Reasoning)
- **Transcript Exclusion**: Collateral thinking blocks (`PartThinking` message parts) are parsed and displayed for human consumption but MUST be excluded from the provider transcript context (`toProviderTranscript`). The reasoning deltas must never be fed back to Codex as assistant transcript content.

## TUI Rendering & Limits
- **Tool Rendering Limits**: For visual performance and bounded rendering, tool argument and result outputs in the display-only tool rows must be truncated to 1000 characters. However, the complete arguments and results must be preserved in the persistent session log (`nodes.jsonl`) and the provider transcript context.
- **Terminal Isolation**: Standard output and error printing must be redirected or suppressed during Bubble Tea TUI execution to prevent screen corruption. All agent status updates must be routed strictly through the TUI's event stream channel.

## Interactive TUI Auth Gate
- **Blocking Authentication Check**: The bare `focus` and `focus tui` commands must perform a blocking check for credentials via `auth.EnsureValid` before initializing the Bubble Tea program to prevent starting interactive loops with invalid credentials.

## Per-Session Model & Effort Persistence
- **Defaults for New Sessions Only**: Default settings (e.g., model `gpt-5.4` and effort `medium`) are only seeded when creating a brand-new session. Stored session configurations must never be overwritten by default configurations on load or resume.
- **Thinking Level Clamping**: The active reasoning effort (thinking level) must always be clamped to the active model's supported set before execution or persistence. An unsupported effort level must never be sent to the backend. Models without reasoning support must always resolve/clamp to the `"off"` level, which omits the entire reasoning block from the payload.

## Print/JSON Mode Invariants
- **Stdout Purity**: In print/JSON mode (`-p` / `--print`), stdout carries exclusively the final text transcript (for text format) or a clean JSONL event stream (for JSON format). All diagnostic logs, status information, thinking blocks (in text format), and tool status are written to stderr.
- **Headless No Browser**: The headless execution path must never trigger browser-based OAuth logins or prompt interactively. If valid credentials are not present or refresh fails, it must fail fast with exit code `3`.
- **Exit Code Mapping**: The process must exit with one of the following deterministic exit codes:
  - `0`: Success (the assistant finished the run successfully).
  - `1`: Loop or tool error.
  - `2`: Usage / bad CLI arguments.
  - `3`: Authentication required.
  - `4`: Runaway cap hit (max-turns or timeout reached).

## Session Compaction
- **No History Mutation**: Compaction MUST NOT delete, mutate, or reorder existing nodes in `nodes.jsonl`. Full history stays on disk; compaction only changes what is sent to the provider.
- **Append Durability**: Compaction nodes follow the existing crash-ordering invariant — write/fsync the node line in `nodes.jsonl` -> atomically replace `branches.json`. A crash yields at worst an orphan node, never a dangling head.
- **Branch Locality**: Context reconstruction stays a per-leaf `ParentID` walk. A compaction node only affects its own descendants; sibling branches or forks of earlier nodes must be unaffected.
- **Turn-Boundary Safety**: Compaction cut points must only be placed on turn boundaries (user or assistant message). A compaction cut point must never split a tool call and its corresponding tool result.
- **Head Node Parenting**: The next message appended after a compaction node must point to the compaction node as its direct parent, not to the pre-compaction head node.

## Fallback Authentication & Key Fallback
- **Terminal-Only-Triggers-Fallback**: Only terminal usage limits (e.g. `429` status with terminal keywords/codes in payload) trigger fallback. Ephemeral/transient errors (standard rate limits or gateway errors) are retried internally with exponential backoff and never trigger the consent-gated fallback.
- **Key File 0600 Permissions**: Stored API keys in `keys.json` must be restricted to mode `0600` (readable/writable by the owner only).
- **This-Turn-Only Scope**: The fallback key selection applies to the current turn only. Once the turn completes (success, aborted, or error), the fallback credentials must be cleared, forcing the next turn to retry OAuth first.
- **Headless No Silent Switch**: Headless print mode must never silently switch providers or billings. It must fail clean by default (exit code `5`), unless explicitly opted in via `--on-exhausted=<key-id>`.

