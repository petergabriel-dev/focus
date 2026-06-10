# Engineering Architecture

This document describes the system architecture of the `focus` command-line tool.

## Module Path
The confirmed Go module path is:
`github.com/petergabriel-dev/focus`

## Layout and Packages
- `cmd/focus/main.go`: CLI entrypoint with flag-based subcommand routing.
- `internal/config`: Exposes configuration root resolution (`~/.config/focus`) and credentials path helper. Sets up folders with `0700` permissions.
- `internal/auth`: Implements OAuth/PKCE login, refresh, credentials save/load (using atomic renames with `0600` permissions), and JWT account ID extraction.

## Credential File Path
OAuth credentials and token metadata are persisted in JSON format at:
`~/.config/focus/credentials.json`
