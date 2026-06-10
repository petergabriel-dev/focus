---
id: ADR-0001
title: Go rewrite without TypeScript extensibility surfaces
status: Active
date: 2026-06-05
---

# ADR-0001: Go rewrite without TypeScript extensibility surfaces

## Decision

- Focus v1 will be a new Go coding agent inspired by Pi's coding-agent, not a 1:1 TypeScript port.
- Focus v1 will not expose or preserve Pi TypeScript extensibility surfaces, including extensions, skills, prompt-template/theme extension APIs, Pi packages, or runtime TypeScript loading.
- The v1 architecture will prefer a compact Go-native headless core with explicit package boundaries.

## Why

- The v1 goal is a small native Go agent that proves auth, provider streaming, loop/tools, persisted branching sessions, and a TUI in a fixed build order.
- TypeScript compatibility would add runtime, API, and ecosystem constraints that do not help the v1 vertical slice.
- Pi remains useful evidence for agent shape and priorities without requiring package or extension compatibility.

## Affects

Docs:

- [`docs/design/00-overview.md`](../../design/00-overview.md)
- [`docs/design/01-architecture.md`](../../design/01-architecture.md)
- [`docs/design/08-roadmap-deferred.md`](../../design/08-roadmap-deferred.md)

Code:

- `cmd/focus/`
- `internal/app/`
- `internal/agent/`
- `internal/tui/`
- No TypeScript runtime-loading or Pi extension compatibility packages in v1.

## Consequences

- Good: Go package boundaries can stay small, testable, and dependency-directed.
- Good: implementation can follow the v1 build order without supporting external TypeScript APIs first.
- Bad/risk: Pi extensions, skills, themes, prompt templates, and packages will not be compatible with Focus v1.

## Read when

- Starting architecture, module, or package-layout work.
- Considering Pi compatibility or extensibility requirements.
- Adding any runtime extension, plugin, prompt-template, or theme surface.

## Supersedes

- None.
