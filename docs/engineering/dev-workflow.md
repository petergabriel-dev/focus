# Engineering Development Workflow

This document records the developer setup and common commands.

## Setup Requirements
- **Go Toolchain**: Go 1.24.3 is the installed toolchain (offline/sandboxed environment). To build/vet/test without Go automatically trying to download Go 1.25.4 (as declared in `go.mod`), all Go commands MUST be prefixed with `GOTOOLCHAIN=local`.
- **Repository Clone URL**: `git@github-personal:petergabriel-dev/focus.git`

## CLI Commands

### Authentication
- **Login**: Authenticate with OpenAI Codex using browser PKCE flow:
  ```bash
  GOTOOLCHAIN=local go run ./cmd/focus login
  ```
- **Whoami**: Inspect the current authenticated status:
  ```bash
  GOTOOLCHAIN=local go run ./cmd/focus whoami
  ```

### Generation
- **Chat**: Stream a responses API completion for a given prompt:
  ```bash
  GOTOOLCHAIN=local go run ./cmd/focus chat "say hello in 3 words"
  ```


## Common Development Commands

### Build
To build all packages:
```bash
GOTOOLCHAIN=local go build ./...
```

### Vet
To run standard Go static analysis:
```bash
GOTOOLCHAIN=local go vet ./...
```

### Test
To run unit tests:
```bash
GOTOOLCHAIN=local go test -v ./...
```

### Formatting
To check for format compliance:
```bash
gofmt -l .
```
