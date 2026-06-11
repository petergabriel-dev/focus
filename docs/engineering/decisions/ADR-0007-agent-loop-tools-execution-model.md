---
id: ADR-0007
title: M3 Agent-Loop & Tools Execution Model
status: Active
date: 2026-06-11
---

# ADR-0007: M3 Agent-Loop & Tools Execution Model

## Decision

- **Parallel Tool Dispatch & Deterministic Append Order**: Execute tool calls within a single model turn concurrently using goroutines. Append their execution results to the session transcript in the exact order they were listed in the assistant message, ensuring deterministic transcript construction independent of tool execution completion order.
- **Same-Path Mutation Serialization**: Mutating tools (`write`, `edit`) must serialize execution when targeting the same resolved filesystem path (via `PathMutex`), while operations on different paths run concurrently.
- **Step Cap**: Limit the multi-turn agent loop to 25 steps (`maxTurnSteps`). Upon reaching the cap, stop execution and transition to a recoverable `AwaitUser` state rather than throwing an error.
- **Dependency Injection (DI) Seams**: Decouple the filesystem, processes, system prompt sourcing, session storage, clocks, and ID generation by utilizing injectables (`FileSystem`, `ProcessRunner`, `SystemPromptSource`, `SessionStore`, and generator functions). Avoid direct imports of global system libraries (e.g. `os.Stat`, `exec.Command`) within the core tool or agent logic.
- **Bash Tool Safety Constraints**: Execute commands through the platform shell with child stdin redirected from `/dev/null` to prevent hangs. Clamp timeouts to a maximum of 600 seconds. Enable clean process-tree cancellation (killing parent and children processes) during abort or timeouts.
- **Built-in Prompt Sourcing**: Delegate system prompt resolution to the `SystemPromptSource` interface.
- **SessionStore Interface**: Define session transcript operations via the `SessionStore` interface. Use an in-memory implementation (`MemorySessionStore`) for Milestone 3, deferring JSONL persistence to Milestone 4.

## Why

- **Concurrency & Speed**: Dispatching tool calls concurrently improves responsiveness (e.g., executing multiple tests or reading different files concurrently).
- **Transcript Determinism**: Appending tool results in the assistant's call order ensures that agent executions remain reproducible, making unit testing and debugging simpler.
- **Data Integrity**: Serializing same-path writes/edits prevents file corruption and race conditions during concurrent file modifications.
- **Safety**: Redirecting stdin from `/dev/null` prevents interactive prompts (like prompts asking for user confirmation) from hanging the headless agent execution indefinitely. Clamping timeouts protects CPU resources from run-away processes.
- **Testability**: Injecting DI seams allows 100% unit-test coverage of error, timeout, parallel, and filesystem edge cases without side-effects or reliance on real external OS files/shells.

## Affects

Docs:

- `docs/engineering/architecture.md`
- `docs/engineering/invariants.md`
- `docs/engineering/traps.md`

Code:

- [internal/tools/tools.go](file:///Users/petergabrielrlopez/Documents/Projects/focus/internal/tools/tools.go)
- [internal/tools/registry.go](file:///Users/petergabrielrlopez/Documents/Projects/focus/internal/tools/registry.go)
- [internal/tools/fs.go](file:///Users/petergabrielrlopez/Documents/Projects/focus/internal/tools/fs.go)
- [internal/tools/process.go](file:///Users/petergabrielrlopez/Documents/Projects/focus/internal/tools/process.go)
- [internal/tools/mutex.go](file:///Users/petergabrielrlopez/Documents/Projects/focus/internal/tools/mutex.go)
- [internal/agent/loop.go](file:///Users/petergabrielrlopez/Documents/Projects/focus/internal/agent/loop.go)
- [internal/agent/store.go](file:///Users/petergabrielrlopez/Documents/Projects/focus/internal/agent/store.go)
- [internal/agent/types.go](file:///Users/petergabrielrlopez/Documents/Projects/focus/internal/agent/types.go)

## Consequences

- **Good**: Eliminates race conditions for same-file mutations.
- **Good**: Guaranteed deterministic message sequencing in branching session transcripts.
- **Good**: Prevents system hangs on commands requiring interactive input.
- **Good**: Recoverable loop cap enables users to resume/intervene without losing turn state.
- **Bad/risk**: Processes spawned by the `bash` tool that ignore group termination signals may become orphaned zombie processes if process group cleanup fails.

## Read when

- Modifying agent loop execution state transitions.
- Adding or refactoring new file-manipulation or command-execution tools.
- Modifying the SessionStore interface.

## Supersedes

- None
