# Engineering Development Workflow

This document records the developer setup and common commands.

## Setup Requirements
- **Go Toolchain**: Go 1.25.4 (darwin/arm64) is the verified machine toolchain.
- **Repository Clone URL**: `git@github-personal:petergabriel-dev/focus.git`

## Common Commands

### Build
To build all packages:
```bash
go build ./...
```

### Vet
To run standard Go static analysis:
```bash
go vet ./...
```

### Run
To run the CLI entrypoint directly:
```bash
go run ./cmd/focus
```

### Formatting
To check for format compliance:
```bash
gofmt -l .
```
