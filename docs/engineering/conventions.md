# Conventions

This document lists code style and design conventions verified for the `focus` project.

## CLI Command Dispatch
- No external CLI frameworks (like Cobra or Urfave/cli) are used.
- Subcommands are parsed and dispatched via the Go standard library `flag` package (using `flag.NewFlagSet`) based on argument routing in `cmd/focus/main.go`.

## File Persistence
- Configuration and credential files must be written using the **atomic-write pattern**:
  1. Write data to a temporary file in the destination directory (using `os.CreateTemp`).
  2. Set the desired permissions (e.g., `0600` for credentials).
  3. Perform `Sync()` and `Close()` on the temp file.
  4. Atomically replace the target file using `os.Rename` to avoid partial/corrupted writes.
