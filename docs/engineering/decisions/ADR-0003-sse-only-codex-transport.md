---
id: ADR-0003
title: SSE-only Codex Responses transport
status: Active
date: 2026-06-05
---

# ADR-0003: SSE-only Codex Responses transport

## Decision

- Focus v1 will implement the first Codex Responses provider using streaming Server-Sent Events only.
- WebSocket transport is deferred and must not shape the v1 provider interface beyond keeping the agent-facing stream abstraction transport-neutral.
- Protocol-level endpoint, header, request-body, and event-mapping details belong in the provider design doc and Pi source citations already collected there.

## Why

- SSE is the narrower path needed to prove one authenticated streaming Responses call after the auth milestone.
- Deferring WebSocket avoids splitting effort across two transports before the loop, tools, sessions, and TUI are validated.
- A transport-neutral provider interface is sufficient for future WebSocket work without adding v1 implementation scope.

## Affects

Docs:

- [`docs/design/00-overview.md`](../../design/00-overview.md)
- [`docs/design/01-architecture.md`](../../design/01-architecture.md)
- [`docs/design/02-auth-codex-oauth.md`](../../design/02-auth-codex-oauth.md)
- [`docs/design/03-provider-codex-responses.md`](../../design/03-provider-codex-responses.md)
- [`docs/design/08-roadmap-deferred.md`](../../design/08-roadmap-deferred.md)

Code:

- `internal/provider/`
- `internal/auth/`
- `internal/agent/`

## Consequences

- Good: the provider milestone is limited to one streaming transport and one event-mapping path.
- Good: the agent loop can consume provider stream events without terminal or WebSocket concerns.
- Bad/risk: users or features needing WebSocket behavior must wait until post-v1 work.
- Bad/risk: future WebSocket support may require revisiting assumptions made by the SSE client.

## Read when

- Implementing the Codex Responses provider or stream parser.
- Designing agent-facing provider events.
- Considering WebSocket, alternate transports, or Codex/OpenAI protocol-specific changes.

## Supersedes

- None.
