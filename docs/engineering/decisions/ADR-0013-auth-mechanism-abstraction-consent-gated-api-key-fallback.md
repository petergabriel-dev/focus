---
id: ADR-0013
title: Auth Mechanism Abstraction & Consent-Gated API-Key Fallback
status: Active
date: 2026-06-15
---

# ADR-0013: Auth Mechanism Abstraction & Consent-Gated API-Key Fallback

## Decision

- Decouple `provider.CodexClient` from concrete OAuth credentials by introducing a `provider.Auth` interface describing required HTTP request headers and optional base URL resolution.
- Implement a secure, labeled API-key store in `internal/auth/keys.go` writing to `<config>/keys.json` with `0600` file permissions and atomic writes.
- Implement terminal usage exhaustion detection on `429` status codes (plus terminal keywords/codes in response payloads), classifying them as terminal `provider.UsageExhausted` errors while retrying transient errors internally with exponential backoff.
- Implement a consent-gated retry loop:
  - In headless print mode, fail clean with exit code `5` by default, or opt-in to retry on a specific key via `--on-exhausted=<key-id>`.
  - In interactive TUI mode, present a fallback consent overlay listing registered API keys and a warning about official OpenAI billing. Selecting a key retries the entire turn once on that key; declining ends the turn with the friendly error message.
- Ensure that the fallback key auth is scoped to the current turn only: once the turn terminates (finished, aborted, or error), the application resets to retry OAuth first.

## Why

- To mitigate the risk of ChatGPT subscription limits being hit or account billing blocks by providing a clean, non-silent fallback path to the official OpenAI API.
- To prevent billing/provider switches from happening silently, maintaining user control (headless requires explicit flag opt-in; TUI requires interactive consent).
- To reuse the existing Codex SSE stream parser, avoiding the complexity of true multi-vendor stream redirection (which is deferred to Phase 2).
- To preserve the credentials security posture (atomic writes, `0700` config dir, `0600` credential/key files) and secret redaction invariants (redacting long tokens in errors and event logs).

## Affects

Docs:

- `docs/design/02-auth-codex-oauth.md`
- `docs/design/03-provider-codex-responses.md`
- `docs/design/08-roadmap-deferred.md`

Code:

- `internal/auth/credentials.go`
- `internal/auth/keys.go`
- `internal/provider/codex.go`
- `internal/provider/types.go`
- `internal/app/app.go`
- `internal/app/runner.go`
- `internal/tui/tui.go`
- `cmd/focus/main.go`

## Consequences

- Good: Users can proceed with their work when hitting subscription rate limits by falling back to personal API keys.
- Good: Secure key storage and secret redaction invariants are fully preserved.
- Good: Headless execution remains clean, predictable, and pure (stdout contains only JSONL/text, exit code `5` denotes usage limit).
- Bad: Fallback to the official OpenAI API exposes model ID mismatches (mitigated by key-level default model overrides and reasoning level clamping).
- Bad: Retrying the turn once limits consecutive fallback chaining, though it aligns with the single-turn fallback scope constraint.

## Read when

- Refactoring authentication, credentials storage, or client configuration.
- Modifying rate-limit handling, retry strategies, or error parsing.
- Updating TUI overlay states, headless print behaviors, or exit codes.

## Supersedes

- None directly, but refactors the direct construction model from ADR-0006 to establish the abstraction seam for future Phase 2 provider expansion.
