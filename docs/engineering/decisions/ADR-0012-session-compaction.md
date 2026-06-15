---
id: ADR-0012
title: Session Compaction
status: Active
date: 2026-06-15
---

# ADR-0012: Session Compaction

## Decision

- **Compaction Message Fields**: We add `Summary`, `FirstKeptNodeID`, and `TokensBefore` to the `Message` schema. We bump the session schema version to `2`, maintaining backward compatibility for reading version `1` files.
- **Global Settings Configuration**: We introduce a global settings file at `~/.config/focus/settings.json` storing settings like `compaction.enabled`, `compaction.reserveTokens`, and `compaction.keepRecentTokens`.
- **Safe Turn Boundary Cuts**: Compaction cut points must only land on clean turn boundaries (assistant message or user message), keeping tool call and tool result sequences fully intact.
- **Context Reconstruction**: During `LoadBranchContext`, we map the latest compaction node to a synthetic `"system"` message containing the history summary, followed by the kept history messages.
- **Headless and Auto-compaction Triggers**: Manual compaction is available in the TUI (via `/compact [instructions]`) and CLI (via `focus compact` subcommand and `/compact` prompt). Auto-compaction triggers at the start of a turn if the reconstructed history estimated token count exceeds `ContextWindow - ReserveTokens`.
- **Parallel Summarization**: To minimize turn latency, we parallelize prefix summarization (to summarize the active split turn) and history summarization using concurrent LLM requests.

## Why

- **Context Window Limits**: LLM context windows are finite and costly. Session compaction allows sessions to scale indefinitely without exceeding token limits or incurring massive input token charges.
- **Non-destructive History**: Forking and branching must remain fully safe and deterministic. Keeping the raw node history unmodified on disk allows sibling branches or older nodes to be reconstructed exactly as they were before compaction.
- **Latency Optimization**: Concurrently summarizing history and turn prefixes reduces the overall turn wait time significantly, improving TUI responsiveness.

## Affects

Docs:
- `docs/design/08-roadmap-deferred.md`
- `docs/engineering/invariants.md`
- `docs/engineering/traps.md`

Code:
- `internal/agent/types.go`
- `internal/session/store.go`
- `internal/agent/compactor.go`
- `internal/agent/loop.go`
- `internal/app/app.go`
- `internal/tui/tui.go`

## Consequences

- **Good**: Focus can handle very long, multi-file code editing sessions without running out of context or losing file operations history.
- **Good**: Fork safety and branch locality invariants are fully preserved.
- **Good**: Parallel prefix and history summarization runs highly efficiently.
- **Bad/Risk**: Latency overhead of compaction calls when context limits are hit. Mitigated by parallelization and background TUI status indication.

## Read when

- Implementing or refactoring session store context reconstruction, compaction logic, settings parsing, or turn execution.
