# Engineering Architecture

This document describes the system architecture of the `focus` command-line tool.

## Module Path
The confirmed Go module path is:
`github.com/petergabriel-dev/focus`

## Current Layout
The repository currently contains:
- `go.mod`: Go module configuration.
- `cmd/focus/main.go`: CLI entrypoint (prints identity and version).
- `docs/`: Design and engineering documentation.

<!-- TODO: internal/ packages (such as auth, provider, agent, tools, session, tui, config) will be introduced in subsequent milestones. -->
