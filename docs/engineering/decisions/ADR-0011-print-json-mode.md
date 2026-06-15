---
id: ADR-0011
title: Non-interactive Print/JSON mode
status: Active
date: 2026-06-15
---

# ADR-0011: Non-interactive Print/JSON mode

## Decision

- **Stdout Purity**: In print mode (`-p` / `--print`), stdout carries exclusively the agent's output (either raw text transcript for `text` format, or clean JSONL stream for `json` format). All diagnostic logs, status information, thinking blocks (in text format), and tool status are written to stderr.
- **Public JSONL Event Schema**: A stable, public-contract JSONL event schema is defined, completely decoupled from internal Go types. Internal events (`app.UIEvent`) are mapped to this public schema before serialization. Every JSONL object contains a version/schema envelope.
- **Non-Interactive Authentication**: The headless execution path must never trigger interactive browser-based OAuth flows. Token refresh using existing credentials is permitted, but if valid credentials are not found, the run terminates immediately.
- **Deterministic Exit Codes**:
  - `0`: Success (the assistant finished the run successfully).
  - `1`: Loop or tool error.
  - `2`: Usage / bad CLI arguments.
  - `3`: Authentication required (exits immediately without browser flow).
  - `4`: Runaway cap hit (max-turns or timeout reached).
- **Bounded Unattended Execution**: To protect against runaway loops, runs are bounded by a `--max-turns` limit (default 25) and a `--timeout` duration. If bounded limits are exceeded, the run exits with code `4`.
- **Persistence Parity**: Headless print runs load, update, and persist to the same session store under `~/.config/focus/` as the TUI. Runs can be seamlessly resumed or forked from either interface.
- **Root Flag Detection**: Detect `-p` / `--print` early in `cmd/focus` execution to dispatch to the headless runner, leaving the default TUI execution flow unaffected.

## Why

- **Pipeline Compatibility**: Strict stdout purity allows easy piping of Focus output to other tools (e.g., `focus -p "..." --output-format json | jq`).
- **Safety and Resource Limits**: Bounding runs prevents infinite loops from consuming excessive API tokens or system resources when Focus runs unattended in CI/CD or scripts.
- **Stability**: Standardizing the JSONL schema ensures external tools depending on Focus's structured output do not break when internal data structures are refactored.
- **Clean Separation**: Keeping TUI-specific and print-specific presentation logic isolated preserves codebase maintainability and prevents regressions in the TUI experience.

## Affects

Docs:

- `docs/design/08-roadmap-deferred.md`
- `docs/engineering/invariants.md`
- `docs/engineering/dev-workflow.md`
- `docs/engineering/traps.md`

Code:

- `cmd/focus/main.go`
- `internal/app/app.go`
- `internal/app/events.go`
- `internal/agent/agent.go`

## Consequences

- **Good**: Focus can be used in non-interactive environments, automated pipelines, and developer scripts.
- **Good**: Public events API has a stable JSON interface.
- **Good**: CLI behavior is deterministic and predictable.
- **Bad/Risk**: Added complexity in flag parsing and runner orchestration. Mitigated by early routing in `main.go`.

## Read when

- Implementing or refactoring the headless runner, JSONL/text output renderers, CLI flag parsing, or event definitions.
