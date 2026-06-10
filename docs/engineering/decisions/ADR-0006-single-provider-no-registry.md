---
id: ADR-0006
title: Single-provider direct construction without registry
status: Active
date: 2026-06-10
---

# ADR-0006: Single-provider direct construction without registry

## Decision

- Focus v1 will construct the Codex Responses provider client directly.
- The Pi-style provider registry, provider factory, and lazy-loading indirection are deferred.
- We will maintain a minimal `Model` struct in `internal/provider` containing only `ID` and `BaseURL`.

## Why

- Focus v1 only requires a single provider (Codex Responses client). Adding an api-registry, provider factory, or lazy-loading abstractions introduces premature indirection and increases codebase footprint.
- Direct construction of `CodexClient` is lightweight, straightforward to test, and perfectly sufficient to implement the `chat` subcommand.

## Affects

Docs:

- [`docs/design/01-architecture.md`](../../design/01-architecture.md)
- [`docs/design/03-provider-codex-responses.md`](../../design/03-provider-codex-responses.md)

Code:

- [`internal/provider/types.go`](../../internal/provider/types.go)
- [`internal/provider/codex.go`](../../internal/provider/codex.go)
- [`cmd/focus/main.go`](../../cmd/focus/main.go)

## Consequences

- Good: Less boilerplate, keeping the implementation simple and understandable.
- Good: Straightforward unit tests with a mock HTTP roundtripper.
- Bad/risk: Refactoring will be required when introducing a second provider to define a generic provider interface.

## Read when

- Adding a second provider or refactoring model resolution.
- Modifying the provider initialization or CLI routing.

## Supersedes

- None.
