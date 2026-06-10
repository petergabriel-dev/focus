---
id: ADR-0004
title: Bubble Tea terminal UI
status: Active
date: 2026-06-05
---

# ADR-0004: Bubble Tea terminal UI

## Decision

- Focus v1 will use Bubble Tea for the TUI event loop, Lip Gloss for styling/layout, and Bubbles for reusable widgets.
- The TUI will be the primary v1 interactive user experience.
- The TUI will consume a headless agent/session boundary and will not port Pi's TypeScript TUI renderer or embed provider, auth, tool, or persistence logic.

## Why

- The Charm stack fits a Go-native terminal application and keeps the UI aligned with the Go rewrite decision.
- A Bubble Tea adapter over a headless core preserves testability and leaves room for deferred non-TUI frontends later.
- Porting Pi's TypeScript renderer would conflict with the no TypeScript extensibility/compatibility decision and increase v1 scope.

## Affects

Docs:

- [`docs/design/00-overview.md`](../../design/00-overview.md)
- [`docs/design/01-architecture.md`](../../design/01-architecture.md)
- [`docs/design/06-sessions-branching.md`](../../design/06-sessions-branching.md)
- [`docs/design/07-tui-bubbletea.md`](../../design/07-tui-bubbletea.md)
- [`docs/design/08-roadmap-deferred.md`](../../design/08-roadmap-deferred.md)
- [`ADR-0001`](ADR-0001-go-rewrite-no-typescript-extensibility.md)

Code:

- `cmd/focus/`
- `internal/app/`
- `internal/tui/`
- `internal/agent/`
- `internal/session/`

## Consequences

- Good: v1 has a concrete Go TUI framework and a clear UI/core separation.
- Good: session and streaming interactions can be modeled as typed UI messages over application events.
- Bad/risk: terminal UX is constrained by Bubble Tea's event-loop model and available widgets.
- Bad/risk: non-interactive print/JSON, RPC, and SDK modes remain deferred.

## Read when

- Implementing TUI model/update/view behavior, styling, widgets, or keybindings.
- Changing the boundary between UI and the headless agent/session core.
- Considering alternative UI frameworks or non-TUI entry points.

## Supersedes

- None.
