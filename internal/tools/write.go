package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// WriteSchemaJSON is the schema definition for the write tool.
const WriteSchemaJSON = `{
  "type": "object",
  "additionalProperties": false,
  "required": ["path", "content"],
  "properties": {
    "path": {
      "type": "string",
      "minLength": 1,
      "description": "File path to create or replace. Relative paths resolve against the active working directory."
    },
    "content": {
      "type": "string",
      "description": "Full UTF-8 file content to write."
    }
  }
}`

type writeArgs struct {
	Path    *string `json:"path"`
	Content *string `json:"content"`
}

// WriteTool implements the Tool interface for writing files.
type WriteTool struct {
	fs      FileSystem
	baseDir string
	pm      *PathMutex
}

// NewWriteTool creates a new WriteTool instance.
func NewWriteTool(fs FileSystem, baseDir string, pm *PathMutex) *WriteTool {
	return &WriteTool{
		fs:      fs,
		baseDir: baseDir,
		pm:      pm,
	}
}

// Definition returns the tool definition for write.
func (t *WriteTool) Definition() ToolDefinition {
	var schema map[string]any
	_ = json.Unmarshal([]byte(WriteSchemaJSON), &schema)
	return ToolDefinition{
		Name:        "write",
		Description: "Replace or create a file with exact UTF-8 text content.",
		InputSchema: schema,
	}
}

// Run executes the write tool.
func (t *WriteTool) Run(ctx context.Context, call Call) ToolResult {
	var args writeArgs
	if err := DecodeAndValidate(call.Arguments, &args); err != nil {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: err.Error(),
		}
	}

	if args.Path == nil || *args.Path == "" {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: "validation_error: path is required",
		}
	}

	if args.Content == nil {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: "validation_error: content is required",
		}
	}

	resolvedPath, err := ResolvePath(t.baseDir, *args.Path)
	if err != nil {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: fmt.Sprintf("validation_error: invalid path: %v", err),
		}
	}

	// Serialize writes/edits on the same resolved path
	unlock := t.pm.Lock(resolvedPath)
	defer unlock()

	// Check if path resolves to a directory
	info, err := t.fs.Stat(resolvedPath)
	if err == nil && info.IsDir() {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: fmt.Sprintf("validation_error: path %q is a directory", *args.Path),
			Metadata: map[string]any{
				"resolvedPath": resolvedPath,
			},
		}
	}

	// Determine if parent directories need to be created
	parentDir := filepath.Dir(resolvedPath)
	createdParentDirs := false

	pInfo, pErr := t.fs.Stat(parentDir)
	if pErr != nil {
		if os.IsNotExist(pErr) {
			if mkdirErr := t.fs.MkdirAll(parentDir, 0755); mkdirErr != nil {
				return ToolResult{
					CallID:  call.ID,
					Name:    call.Name,
					IsError: true,
					Content: fmt.Sprintf("exit_error: failed to create parent directories for %q: %v", *args.Path, mkdirErr),
					Metadata: map[string]any{
						"resolvedPath": resolvedPath,
					},
				}
			}
			createdParentDirs = true
		} else {
			return ToolResult{
				CallID:  call.ID,
				Name:    call.Name,
				IsError: true,
				Content: fmt.Sprintf("exit_error: failed to stat parent directory for %q: %v", *args.Path, pErr),
				Metadata: map[string]any{
					"resolvedPath": resolvedPath,
				},
			}
		}
	} else if !pInfo.IsDir() {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: fmt.Sprintf("validation_error: parent of %q is a file, not a directory", *args.Path),
			Metadata: map[string]any{
				"resolvedPath": resolvedPath,
			},
		}
	}

	// Write the file
	contentBytes := []byte(*args.Content)
	if writeErr := t.fs.WriteFile(resolvedPath, contentBytes, 0644); writeErr != nil {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: fmt.Sprintf("exit_error: failed to write file %q: %v", *args.Path, writeErr),
			Metadata: map[string]any{
				"resolvedPath": resolvedPath,
			},
		}
	}

	return ToolResult{
		CallID:  call.ID,
		Name:    call.Name,
		IsError: false,
		Content: fmt.Sprintf("Wrote %d bytes to %s.", len(contentBytes), *args.Path),
		Metadata: map[string]any{
			"path":                     *args.Path,
			"resolvedPath":             resolvedPath,
			"bytesWritten":             len(contentBytes),
			"createdParentDirectories": createdParentDirs,
		},
	}
}
