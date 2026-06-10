---
id: ADR-0005
title: Branching session tree persistence
status: Active
date: 2026-06-05
---

# ADR-0005: Branching session tree persistence

## Decision

- Focus v1 will persist sessions as branching trees of message/tool nodes with parent links.
- v1 session storage will support create, resume, fork, switch, and navigate operations.
- The session store will be UI-independent and callable from the headless agent core and TUI adapters.
- Session compaction is deferred; v1 will reconstruct context by walking the selected branch.

## Why

- Branching is core to the intended v1 coding-agent workflow: users should resume work and explore alternate paths without losing the original path.
- Parent-linked node storage preserves tree semantics better than treating history as a flat transcript.
- Deferring compaction keeps the session milestone focused on durable persistence and navigation semantics.

## Affects

Docs:

- [`docs/design/00-overview.md`](../../design/00-overview.md)
- [`docs/design/01-architecture.md`](../../design/01-architecture.md)
- [`docs/design/04-agent-loop.md`](../../design/04-agent-loop.md)
- [`docs/design/05-tools.md`](../../design/05-tools.md)
- [`docs/design/06-sessions-branching.md`](../../design/06-sessions-branching.md)
- [`docs/design/07-tui-bubbletea.md`](../../design/07-tui-bubbletea.md)
- [`docs/design/08-roadmap-deferred.md`](../../design/08-roadmap-deferred.md)

Code:

- `internal/session/`
- `internal/agent/`
- `internal/tui/`
- `internal/config/`

## Consequences

- Good: users can resume, fork, switch, and navigate work in v1.
- Good: session behavior remains independent of terminal rendering and provider transport details.
- Bad/risk: storing full history without compaction may increase disk usage and context-reconstruction cost.
- Bad/risk: branch metadata and tree navigation add complexity compared with flat transcript persistence.

## Read when

- Implementing session storage, transcript reconstruction, or branch operations.
- Wiring sessions into the agent loop or TUI.
- Considering compaction, summarization, or flat-history persistence.

## Supersedes

- None.
