# Traps

This document logs pitfalls, toolchain quirks, and external system risks for developer awareness.

## Go Toolchain Mismatch
- **Symptom**: Build errors when running plain `go build` or `go test` in the development environment.
- **Cause**: The `go.mod` specifies Go 1.25.4, but the system-installed toolchain is Go 1.24.3. Go's default behavior (`GOTOOLCHAIN=auto`) tries to download Go 1.25.4 and fails since the environment is offline/sandboxed.
- **Remedy**: Always prefix commands with `GOTOOLCHAIN=local` (e.g. `GOTOOLCHAIN=local go build ./...`).

## Unofficial OAuth Flow Breakage
- **Risk**: Focus reuses the ChatGPT/Codex subscription OAuth client ID (`app_EMoamEEZ73f0CkXaXp7hrann`) and token endpoints (`auth.openai.com`).
- **Trap**: This flow is unofficial and subject to breaking changes, rate-limiting, or Terms of Service policy enforcement by OpenAI without warning.
- **Mitigation**: Keep the `internal/auth` package isolated behind a clean contract (`EnsureValid()`) so that migrating to alternative authentication schemes (like official API keys or user keychains) does not pollute the rest of the application.
