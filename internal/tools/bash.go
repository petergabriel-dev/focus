package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// BashSchemaJSON is the schema definition for the bash tool.
const BashSchemaJSON = `{
  "type": "object",
  "additionalProperties": false,
  "required": ["command"],
  "properties": {
    "command": {
      "type": "string",
      "minLength": 1,
      "description": "Shell command to execute in the active working directory."
    },
    "timeout": {
      "type": "integer",
      "minimum": 1,
      "description": "Optional timeout in seconds. The process tree will be killed on timeout."
    }
  }
}`

type bashArgs struct {
	Command *string `json:"command"`
	Timeout *int    `json:"timeout"`
}

// BashTool implements the Tool interface for executing shell commands.
type BashTool struct {
	fs      FileSystem
	runner  ProcessRunner
	baseDir string
}

// NewBashTool creates a new BashTool instance.
func NewBashTool(fs FileSystem, runner ProcessRunner, baseDir string) *BashTool {
	return &BashTool{
		fs:      fs,
		runner:  runner,
		baseDir: baseDir,
	}
}

// Definition returns the tool definition for bash.
func (t *BashTool) Definition() ToolDefinition {
	var schema map[string]any
	_ = json.Unmarshal([]byte(BashSchemaJSON), &schema)
	return ToolDefinition{
		Name:        "bash",
		Description: "Run a shell command in the active working directory.",
		InputSchema: schema,
	}
}

// Run executes the bash tool.
func (t *BashTool) Run(ctx context.Context, call Call) ToolResult {
	var args bashArgs
	if err := DecodeAndValidate(call.Arguments, &args); err != nil {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: err.Error(),
		}
	}

	if args.Command == nil || *args.Command == "" {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: "validation_error: command is required",
		}
	}

	var timeoutVal time.Duration
	if args.Timeout != nil {
		tVal := *args.Timeout
		if tVal < 1 {
			return ToolResult{
				CallID:  call.ID,
				Name:    call.Name,
				IsError: true,
				Content: "validation_error: timeout must be >= 1",
			}
		}
		if tVal > 600 {
			tVal = 600
		}
		timeoutVal = time.Duration(tVal) * time.Second
	}

	// Verify working directory exists and is a directory
	info, err := t.fs.Stat(t.baseDir)
	if err != nil {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: fmt.Sprintf("validation_error: working directory %q does not exist", t.baseDir),
		}
	}
	if !info.IsDir() {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: fmt.Sprintf("validation_error: path %q is a file, not a directory", t.baseDir),
		}
	}

	// Execute process
	res := t.runner.Run(ctx, *args.Command, t.baseDir, timeoutVal)

	// Truncate output keeping tail
	truncatedContent, truncated := TruncateKeepTail(string(res.Output), DefaultMaxLines, DefaultMaxBytes)

	var fullOutputPath interface{} = nil
	if truncated {
		// Save full output to a temp file using the FileSystem injection
		tmpDir := os.TempDir()
		tmpPath := filepath.Join(tmpDir, fmt.Sprintf("focus-bash-%d.log", time.Now().UnixNano()))
		_ = t.fs.MkdirAll(tmpDir, 0755)
		if writeErr := t.fs.WriteFile(tmpPath, res.Output, 0600); writeErr == nil {
			fullOutputPath = tmpPath
		}
	}

	isError := false
	var content string

	if res.TimedOut {
		isError = true
		content = fmt.Sprintf("timeout: command timed out after %v\n\nOutput captured so far:\n%s", timeoutVal, truncatedContent)
	} else if res.Aborted {
		isError = true
		content = fmt.Sprintf("aborted: command execution was aborted\n\nOutput captured so far:\n%s", truncatedContent)
	} else if res.ExitCode != 0 {
		isError = true
		content = fmt.Sprintf("exit_error: command exited with code %d\n\nOutput:\n%s", res.ExitCode, truncatedContent)
	} else {
		content = truncatedContent
	}

	return ToolResult{
		CallID:  call.ID,
		Name:    call.Name,
		IsError: isError,
		Content: content,
		Metadata: map[string]any{
			"cwd":            t.baseDir,
			"exitCode":       res.ExitCode,
			"timedOut":       res.TimedOut,
			"aborted":        res.Aborted,
			"truncated":      truncated,
			"fullOutputPath": fullOutputPath,
		},
	}
}
