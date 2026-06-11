---
id: ADR-0009
title: M5 TUI Integration Model & App-TUI Boundary
status: Active
date: 2026-06-11
---

# ADR-0009: M5 TUI Integration Model & App-TUI Boundary

## Decision

- **Decoupled Architecture (App Seam)**: Define the `app.App` type inside `internal/app` as a UI-agnostic engine adapter. `app.App` runs the agent loop and transforms raw agent events (like text deltas, thinking deltas, tool calls, and completions) into structured, type-safe messages (`app.Msg`) published over a 256-buffered Go channel with strict context safety to prevent goroutine leaks.
- **Bubble Tea View (`internal/tui`)**: Implement the terminal interface using Bubble Tea (`tea.Model`), Bubbles, and Lip Gloss. The TUI consumes the `app.Msg` channel, accumulating outputs in local view states rather than importing agent packages or handling low-level Codex SSE streams directly.
- **Model/Configuration Management**: Support switching active models on-the-fly (`Ctrl+L` for popup list, `Ctrl+P` for cycling) within the TUI, which updates `app.App` configuration for the next turn.
- **Collapsible Thinking Sections**: Accumulate Codex reasoning deltas into assistant messages as separate blocks (`PartThinking`). Collapsible blocks in the TUI view can be toggled via `Ctrl+T`/`Shift+Tab` without affecting the underlying persistent session logs.
- **Bare Entry Guard (Auth Gate)**: Launch the TUI directly on bare `focus` or `focus tui` commands, gated strictly by a blocking call to `auth.EnsureValid`.

## Why

- **Thread-Safety & Separation of Concerns**: Decoupling the asynchronous agent loop from the Bubble Tea terminal render thread prevents race conditions, blocking updates, and terminal screen corruption.
- **Goroutine Leak Protection**: Gating event stream reading with a cancelled context prevents publishers from blocking indefinitely on channel writes when the TUI exits.
- **High Performance UI**: Restricting displayed tool arguments/results to 1000 characters prevents large tool outputs from causing terminal lag or memory issues, while preserving the full payload on-disk for provider transcripts.

## Affects

Docs:

- [07-tui-bubbletea.md](file:///Users/petergabrielrlopez/Documents/Projects/focus/docs/design/07-tui-bubbletea.md)
- [architecture.md](file:///Users/petergabrielrlopez/Documents/Projects/focus/docs/engineering/architecture.md)
- [invariants.md](file:///Users/petergabrielrlopez/Documents/Projects/focus/docs/engineering/invariants.md)
- [dev-workflow.md](file:///Users/petergabrielrlopez/Documents/Projects/focus/docs/engineering/dev-workflow.md)
- [traps.md](file:///Users/petergabrielrlopez/Documents/Projects/focus/docs/engineering/traps.md)

Code:

- [cmd/focus/main.go](file:///Users/petergabrielrlopez/Documents/Projects/focus/cmd/focus/main.go)
- [internal/app/app.go](file:///Users/petergabrielrlopez/Documents/Projects/focus/internal/app/app.go)
- [internal/tui/tui.go](file:///Users/petergabrielrlopez/Documents/Projects/focus/internal/tui/tui.go)

## Consequences

- **Good**: Clear separation of UI presentation from core agent loop execution.
- **Good**: Resilient model selection and session lifecycle commands directly accessible within the terminal.
- **Good**: Highly responsive rendering under large tool and reasoning outputs.
- **Bad/risk**: Adding a layer of channel message translation (`app.Msg`) introduces boilerplate and needs mapping whenever new event types are added to the provider or agent loop.

## Read when

- Modifying the interactive TUI layer, keyboard shortcuts, or event routing.
- Adding new agent actions, model overrides, or custom slash commands.

## Supersedes

- None
