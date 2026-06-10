# Engineering Architecture

This document describes the system architecture of the `focus` command-line tool.

## Module Path
The confirmed Go module path is:
`github.com/petergabriel-dev/focus`

## Layout and Packages
- `cmd/focus/main.go`: CLI entrypoint with flag-based subcommand routing.
- `internal/config`: Exposes configuration root resolution (`~/.config/focus`) and credentials path helper. Sets up folders with `0700` permissions.
- `internal/auth`: Implements OAuth/PKCE login, refresh, credentials save/load (using atomic renames with `0600` permissions), and JWT account ID extraction.
- `internal/provider`: Codex Responses-over-SSE client. Accepts a valid `{accessToken, accountId}` credential input contract, builds authorized ChatGPT-backend payloads, and exposes an event-channel stream output (`Event`) for real-time delta consumption.

## Data Flow
When running the `focus chat <prompt>` subcommand:
1. `cmd/focus` invokes `auth.EnsureValid` to retrieve valid credentials.
2. `auth` checks/refreshes the persistent token material and returns a `Credentials` struct.
3. `cmd/focus` instantiates `provider.CodexClient` with the credentials, constructing a `provider.Request`.
4. `provider.CodexClient` calls `Stream`, issuing an authenticated request with the bearer token and `chatgpt-account-id` headers to `https://chatgpt.com/backend-api/codex/responses`.
5. `provider` parses the Server-Sent Events (SSE) stream, normalizes text deltas, and pumps `Event` objects into a channel.
6. `cmd/focus` ranges over the channel, printing streamed text deltas incrementally to stdout.

## Credential File Path
OAuth credentials and token metadata are persisted in JSON format at:
`~/.config/focus/credentials.json`
