---
id: ADR-0010
title: Per-session model/effort persistence & reasoning-effort selector
status: Active
date: 2026-06-15
---

# ADR-0010: Per-session model/effort persistence & reasoning-effort selector

## Decision

- **Shift+Tab Cycles Effort**: Change the TUI keybinding `Shift+Tab` to cycle the active model's supported reasoning effort levels (`minimal`, `low`, `medium`, `high`, `xhigh`), wrapping around.
- **Ctrl+T Toggles Visibility**: Keep `Ctrl+T` as the sole keybinding to toggle the visibility of the thinking blocks.
- **Session Persistence**: Persist the active model and reasoning effort in the per-session `session.json` metadata file.
- **Clamp Before Use**: Clamp the active effort level against the active model's supported thinking levels before saving to disk or constructing a provider request. Models without reasoning support resolve to `"off"`, which completely omits the `reasoning` block from the provider request payload.
- **Fork Inheritance**: Ensure that forking a session copies both the configured model and clamped reasoning effort to the new session.
- **Backward Compatibility**: Keep the `SchemaVersion` unchanged and use Go's JSON `omitempty` tag so that existing sessions without these fields load without error and fallback to default model (`gpt-5.4`) and effort (`medium`).

## Why

- **State Retention**: Retaining the user's model selection and reasoning effort level across restarts and session switches is crucial for a smooth user experience.
- **Payload Safety**: Clamping prevents sending unsupported thinking levels to the OpenAI Codex backend, preventing API validation errors.
- **Crash Durability**: Reusing the atomic write pattern (temp file -> `0600` permissions -> `Sync` -> rename) guarantees that a crash during setting updates never corrupts the metadata file.

## Affects

Docs:

- `docs/engineering/architecture.md`
- `docs/engineering/invariants.md`
- `docs/engineering/dev-workflow.md`

Code:

- `internal/provider/types.go`
- `internal/provider/codex.go`
- `internal/agent/loop.go`
- `internal/session/store.go`
- `internal/session/manager.go`
- `internal/app/app.go`
- `internal/tui/tui.go`

## Consequences

- **Good**: Better UX since model and effort configurations are persistent.
- **Good**: Type-safe clamping of thinking levels based on per-model metadata.
- **Good**: Safe backward compatibility with pre-existing session files.
- **Bad/Risk**: The JSON schema of `session.json` evolves without a version bump. Mitigated by `omitempty` fields and defaulting logic on load.

## Read when

- Modifying model configuration, provider request payloads, session metadata serialization, or TUI keyboard bindings.
