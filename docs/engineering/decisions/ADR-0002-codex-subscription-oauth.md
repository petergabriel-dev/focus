---
id: ADR-0002
title: Codex subscription OAuth/PKCE authentication
status: Active
date: 2026-06-05
---

# ADR-0002: Codex subscription OAuth/PKCE authentication

## Decision

- Focus v1 will authenticate to Codex through ChatGPT-subscription OAuth/PKCE browser login.
- Focus v1 will store and refresh OAuth token material through the auth boundary.
- API-key fallback is deferred.
- We accept the unofficial integration risk: Terms-of-Service interpretation and protocol breakage may change outside Focus control.

## Why

- Pi evidence shows the first targeted Codex path uses subscription OAuth/PKCE, and Focus v1 is intentionally aligned to that first provider path.
- A single auth mechanism keeps the auth milestone narrow enough to unblock one authenticated Responses-over-SSE call.
- API-key fallback and a second auth mechanism would expand v1 scope and are tracked as deferred work.

## Affects

Docs:

- [`docs/design/00-overview.md`](../../design/00-overview.md)
- [`docs/design/01-architecture.md`](../../design/01-architecture.md)
- [`docs/design/02-auth-codex-oauth.md`](../../design/02-auth-codex-oauth.md)
- [`docs/design/03-provider-codex-responses.md`](../../design/03-provider-codex-responses.md)
- [`docs/design/08-roadmap-deferred.md`](../../design/08-roadmap-deferred.md)

Code:

- `internal/auth/`
- `internal/provider/`
- `internal/config/`
- `internal/app/`

## Consequences

- Good: v1 has one concrete credential path for the first provider milestone.
- Good: provider code can depend on a small auth contract instead of owning login or refresh behavior.
- Bad/risk: the OAuth/PKCE path is unofficial and may break or become unacceptable under future service-policy changes.
- Bad/risk: users who only want API-key authentication will not be supported in v1.

## Read when

- Implementing or changing Codex login, token storage, or token refresh.
- Touching provider credential inputs.
- Considering API-key fallback, a second auth mechanism, or protocol-level Codex auth details.

## Supersedes

- None.
