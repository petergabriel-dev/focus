---
id: ADR-0008
title: Session Persistence Seam & Durability Model
status: Active
date: 2026-06-11
---

# ADR-0008: Session Persistence Seam & Durability Model

## Decision

- **Package Boundary**: Define the abstract `SessionStore` interface inside `internal/agent` and concrete session serialization and index capabilities inside `internal/session`. The dependency points strictly from `session` to `agent` (`internal/session` imports `internal/agent` to consume and implement `agent.Message` and `agent.SessionStore`).
- **Store vs. Manager**:
  - `agent.SessionStore`: A minimal persistence interface focused solely on active branching operations within a session (`AppendNode`, `UpdateHead`, `LoadBranchContext`).
  - `session.Manager`: Responsible for directory initialization, session listing, session opening, and cross-session operations (like `ForkNewSession`).
- **Data Schema**: Reuse `agent.Message` and `agent.ContentPart` structs directly as the on-disk node schema by adding JSON tags, preserving the normalized structures without intermediary schemas.
- **Durability & Crash-Ordering**:
  - `nodes.jsonl` uses `O_APPEND` + `fsync` (`Sync()`) per node append.
  - Metadata files (`branches.json`, `session.json`, `index.json`) use atomic replacement via a temporary file in the target directory (temp file -> `0600` permissions -> `Sync()` -> `Close()` -> `os.Rename`).
  - Append operations follow a strict write sequence: (1) append node in `nodes.jsonl` + `fsync`, (2) atomically replace `branches.json` advancing the branch head, (3) mirror active branch/head to `session.json` and `index.json`.
- **Session Security**: All session-related directories are set to mode `0700` (restricted to the owner), and all session files (`.json`, `.jsonl`) are written with mode `0600`.
- **Session Forking**: `ForkNewSession` preserves original node IDs of the copied ancestor path (from root to the chosen fork node) to allow independent branches. It stamps a `forkedFrom` field in `session.json` to link back to the source session and node.
- **Deferred Features**: Clone and bookmarks are deferred to Milestone 5. The active operations set for Milestone 4 includes create, resume, list, fork, switch branch, and navigate.

## Why

- **Loose Coupling**: Placing the interface in `internal/agent` ensures the core agent loop remains decoupled from filesystem details, enabling the TUI, CLI, and future RPC interfaces to leverage the same boundary.
- **Durable Crash-Safety**: A crash at any point during an append leaves at worst an unreferenced "orphan" node in `nodes.jsonl`, but never a branch head pointing to a non-existent node (avoiding dangling head state).
- **Security Compliance**: Restricting file modes to `0600` and `0700` keeps user transcripts secure. Since transcripts only contain conversation text, tool calls, and tool results, no authentication credentials or tokens are stored in the session files.
- **Parent-Walk Context Construction**: Constructing context by walking parent links rather than reading `nodes.jsonl` in physical file order allows multiple divergent branches to coexist in the same log file without interfering with each other.

## Affects

Docs:

- [06-sessions-branching.md](file:///Users/petergabrielrlopez/Documents/Projects/focus/docs/design/06-sessions-branching.md)
- [architecture.md](file:///Users/petergabrielrlopez/Documents/Projects/focus/docs/engineering/architecture.md)
- [invariants.md](file:///Users/petergabrielrlopez/Documents/Projects/focus/docs/engineering/invariants.md)
- [dev-workflow.md](file:///Users/petergabrielrlopez/Documents/Projects/focus/docs/engineering/dev-workflow.md)

Code:

- [internal/agent/store.go](file:///Users/petergabrielrlopez/Documents/Projects/focus/internal/agent/store.go)
- [internal/agent/types.go](file:///Users/petergabrielrlopez/Documents/Projects/focus/internal/agent/types.go)
- [internal/session/store.go](file:///Users/petergabrielrlopez/Documents/Projects/focus/internal/session/store.go)
- [internal/session/manager.go](file:///Users/petergabrielrlopez/Documents/Projects/focus/internal/session/manager.go)
- [cmd/focus/main.go](file:///Users/petergabrielrlopez/Documents/Projects/focus/cmd/focus/main.go)

## Consequences

- **Good**: Zero duplication between agent message structs and disk schema.
- **Good**: Crash-safe database-like transactional appends using standard OS filesystem primitives.
- **Good**: Support for complex branching and historical navigation with no performance degradation at interactive scales.
- **Bad/risk**: Node IDs are only unique within a single session directory, so index listings must be keyed by the combination of `(sessionId, nodeId)`.

## Read when

- Implementing or refactoring transcript persistence, branch navigation, or session management.
- Modifying the agent loop structure or integrating a new frontend.

## Supersedes

- None
