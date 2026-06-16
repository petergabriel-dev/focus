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
- **Add API Key**: Add a labeled API key for fallback authentication:
  ```bash
  GOTOOLCHAIN=local go run ./cmd/focus auth add-key --provider openai --name fallback-key "sk-..."
  ```
- **List API Keys**: List registered keys (masked) along with OAuth status:
  ```bash
  GOTOOLCHAIN=local go run ./cmd/focus auth list
  ```
- **Remove API Key**: Remove a registered API key by label:
  ```bash
  GOTOOLCHAIN=local go run ./cmd/focus auth remove-key fallback-key
  ```

### Generation
- **Chat**: Stream a responses API completion for a given prompt:
  ```bash
  GOTOOLCHAIN=local go run ./cmd/focus chat "say hello in 3 words"
  ```
- **Agent**: Run a multi-turn agent loop. A first run persists a new session:
  ```bash
  GOTOOLCHAIN=local go run ./cmd/focus agent "write a function to reverse a list"
  ```
- **Agent Continue**: Resume the most recent session in the current working directory:
  ```bash
  GOTOOLCHAIN=local go run ./cmd/focus agent --continue "improve the variable names"
  ```
- **Agent Resume**: Resume a specific session by ID:
  ```bash
  GOTOOLCHAIN=local go run ./cmd/focus agent --resume <session-id> "continue editing"
  ```
- **Agent Session**: Open or create a session by name:
  ```bash
  GOTOOLCHAIN=local go run ./cmd/focus agent --session "refactor-parser" "explain the parser"
  ```
- **Session List**: List all persisted sessions:
  ```bash
  GOTOOLCHAIN=local go run ./cmd/focus session list
  ```

### Interactive TUI
- **Start Bare TUI**: Run the TUI with session selector or auto-new session:
  ```bash
  GOTOOLCHAIN=local go run ./cmd/focus
  ```
- **Start Explicit TUI**: Run the TUI explicitly:
  ```bash
  GOTOOLCHAIN=local go run ./cmd/focus tui
  ```

#### Keyboard Controls & Navigation
- `Enter`: Submit prompt.
- `Ctrl+C` or `/quit`: Exits the TUI.
- `Ctrl+O`: Toggle full/compact tool outputs (expanded view of arguments/results).
- `Ctrl+T`: Toggle reasoning/thinking collapsible block expansion.
- `Shift+Tab`: Cycle the active model's supported reasoning effort levels (minimal -> low -> medium -> high -> xhigh, wrapping).
- `Ctrl+L`: Open the interactive model selector overlay. Selection persists per session.
- `Ctrl+P`: Cycle the active provider model directly. Selection persists per session.

#### TUI Slash Commands
Enter these commands in the prompt input field:
- `/new`: Reset active session and start a new workspace.
- `/resume`: Open the interactive session selector overlay.
- `/tree`: Print the session tree and branch mappings (in non-interactive/raw view or interactive branch selection).
- `/fork <branch>`: Fork a new branch from the active branch/node.
- `/quit`: Exit the TUI session.

### Non-Interactive Print/JSON Mode

Run the multi-turn agent loop in non-interactive print mode using `-p` or `--print`. The output format defaults to `text` and can be switched to `json` for structured JSONL streams.

- **Run in Text Mode (Default)**:
  ```bash
  GOTOOLCHAIN=local go run ./cmd/focus -p "list all go files"
  ```
- **Run in JSONL Mode**:
  ```bash
  GOTOOLCHAIN=local go run ./cmd/focus -p "list all go files" --output-format json
  ```
- **Resume a Session in Print Mode**:
  ```bash
  GOTOOLCHAIN=local go run ./cmd/focus -p --resume <session-id> "continue the session"
  ```
- **Override Model and Reasoning Effort**:
  ```bash
  GOTOOLCHAIN=local go run ./cmd/focus -p --model "gpt-5.3-codex-spark" --effort "high" "explain the architecture"
  ```
- **Apply Execution Bounds (Max turns and Timeout)**:
  ```bash
  GOTOOLCHAIN=local go run ./cmd/focus -p --max-turns 10 --timeout 30s "run a deep search"
  ```
- **Read Prompt from Standard Input**:
  ```bash
  echo "list all go files" | GOTOOLCHAIN=local go run ./cmd/focus -p
  ```
- **Fallback to API Key on ChatGPT Limit Exhaustion**:
  ```bash
  GOTOOLCHAIN=local go run ./cmd/focus -p --on-exhausted fallback-key "run the task"
  ```

### Exit Codes
When running in non-interactive print mode (`-p`/`--print`), `focus` exits with one of the following codes:
- `0`: Success.
- `1`: General runtime error.
- `2`: Invalid flag or CLI usage.
- `3`: Authentication required (requires browser login).
- `4`: Execution aborted (context timeout or max turns reached).
- `5`: Usage limit exhausted (ChatGPT subscription usage exhausted, no fallback key specified or fallback failed).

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
