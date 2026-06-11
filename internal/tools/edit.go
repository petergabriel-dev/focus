package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// EditSchemaJSON is the schema definition for the edit tool.
const EditSchemaJSON = `{
  "type": "object",
  "additionalProperties": false,
  "required": ["path", "edits"],
  "properties": {
    "path": {
      "type": "string",
      "minLength": 1,
      "description": "File path to edit. Relative paths resolve against the active working directory."
    },
    "edits": {
      "type": "array",
      "minItems": 1,
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["oldText", "newText"],
        "properties": {
          "oldText": {
            "type": "string",
            "minLength": 1,
            "description": "Exact text to replace. Must match exactly once in the original normalized file."
          },
          "newText": {
            "type": "string",
            "description": "Replacement text."
          }
        }
      }
    }
  }
}`

type editItem struct {
	OldText *string `json:"oldText"`
	NewText *string `json:"newText"`
}

type editArgs struct {
	Path  *string    `json:"path"`
	Edits []editItem `json:"edits"`
}

// EditTool implements the Tool interface for editing files.
type EditTool struct {
	fs      FileSystem
	baseDir string
	pm      *PathMutex
}

// NewEditTool creates a new EditTool instance.
func NewEditTool(fs FileSystem, baseDir string, pm *PathMutex) *EditTool {
	return &EditTool{
		fs:      fs,
		baseDir: baseDir,
		pm:      pm,
	}
}

// Definition returns the tool definition for edit.
func (t *EditTool) Definition() ToolDefinition {
	var schema map[string]any
	_ = json.Unmarshal([]byte(EditSchemaJSON), &schema)
	return ToolDefinition{
		Name:        "edit",
		Description: "Perform one or more exact text replacements in a single file atomically.",
		InputSchema: schema,
	}
}

type editRange struct {
	start     int
	end       int
	editIndex int
}

// Run executes the edit tool.
func (t *EditTool) Run(ctx context.Context, call Call) ToolResult {
	var args editArgs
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

	if len(args.Edits) == 0 {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: "validation_error: edits array must contain at least one item",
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

	// Lock the path
	unlock := t.pm.Lock(resolvedPath)
	defer unlock()

	// Stat the file
	info, err := t.fs.Stat(resolvedPath)
	if err != nil {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: fmt.Sprintf("not_found: file %q does not exist", *args.Path),
			Metadata: map[string]any{
				"resolvedPath": resolvedPath,
			},
		}
	}

	if info.IsDir() {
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

	data, err := t.fs.ReadFile(resolvedPath)
	if err != nil {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: fmt.Sprintf("permission_denied: cannot read file %q: %v", *args.Path, err),
			Metadata: map[string]any{
				"resolvedPath": resolvedPath,
			},
		}
	}

	// Verify UTF-8 and non-binary
	isBinary := false
	checkLen := len(data)
	if checkLen > 8000 {
		checkLen = 8000
	}
	for i := 0; i < checkLen; i++ {
		if data[i] == 0 {
			isBinary = true
			break
		}
	}
	if isBinary {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: fmt.Sprintf("validation_error: cannot edit binary file %q", *args.Path),
			Metadata: map[string]any{
				"resolvedPath": resolvedPath,
			},
		}
	}

	if !utf8.Valid(data) {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: fmt.Sprintf("decode_error: file %q contains invalid UTF-8 sequences", *args.Path),
			Metadata: map[string]any{
				"resolvedPath": resolvedPath,
			},
		}
	}

	originalStr := string(data)

	// Detect BOM
	hasBOM := strings.HasPrefix(originalStr, "\xEF\xBB\xBF")
	normalizedContent := originalStr
	if hasBOM {
		normalizedContent = originalStr[3:]
	}

	// Detect dominant line ending
	crlfCount := strings.Count(normalizedContent, "\r\n")
	lfCount := strings.Count(normalizedContent, "\n") - crlfCount
	lineEnding := "lf"
	if crlfCount > lfCount {
		lineEnding = "crlf"
	}

	// Normalize content line endings to LF for matching
	normalizedContent = strings.ReplaceAll(normalizedContent, "\r\n", "\n")

	// Validate and map edits
	ranges := make([]editRange, 0, len(args.Edits))
	normalizedNewTexts := make([]string, len(args.Edits))

	for i, edit := range args.Edits {
		if edit.OldText == nil || *edit.OldText == "" {
			return ToolResult{
				CallID:  call.ID,
				Name:    call.Name,
				IsError: true,
				Content: fmt.Sprintf("match_error: edit %d has empty oldText", i),
				Metadata: map[string]any{
					"resolvedPath": resolvedPath,
				},
			}
		}
		if edit.NewText == nil {
			return ToolResult{
				CallID:  call.ID,
				Name:    call.Name,
				IsError: true,
				Content: fmt.Sprintf("validation_error: edit %d has nil newText", i),
				Metadata: map[string]any{
					"resolvedPath": resolvedPath,
				},
			}
		}

		oldTextNorm := strings.ReplaceAll(*edit.OldText, "\r\n", "\n")
		newTextNorm := strings.ReplaceAll(*edit.NewText, "\r\n", "\n")

		if oldTextNorm == newTextNorm {
			return ToolResult{
				CallID:  call.ID,
				Name:    call.Name,
				IsError: true,
				Content: fmt.Sprintf("match_error: edit %d is a no-op (oldText matches newText)", i),
				Metadata: map[string]any{
					"resolvedPath": resolvedPath,
				},
			}
		}

		// Match exactly once in the original normalized content
		idx := strings.Index(normalizedContent, oldTextNorm)
		if idx == -1 {
			return ToolResult{
				CallID:  call.ID,
				Name:    call.Name,
				IsError: true,
				Content: fmt.Sprintf("match_error: oldText in edit %d not found in file", i),
				Metadata: map[string]any{
					"resolvedPath": resolvedPath,
				},
			}
		}

		// Check for duplicate match
		dupIdx := strings.Index(normalizedContent[idx+1:], oldTextNorm)
		if dupIdx != -1 {
			return ToolResult{
				CallID:  call.ID,
				Name:    call.Name,
				IsError: true,
				Content: fmt.Sprintf("match_error: oldText in edit %d matched multiple locations in file", i),
				Metadata: map[string]any{
					"resolvedPath": resolvedPath,
				},
			}
		}

		ranges = append(ranges, editRange{
			start:     idx,
			end:       idx + len(oldTextNorm),
			editIndex: i,
		})
		normalizedNewTexts[i] = newTextNorm
	}

	// Sort ranges by start position and check for overlapping
	sort.Slice(ranges, func(i, j int) bool {
		return ranges[i].start < ranges[j].start
	})

	for i := 0; i < len(ranges)-1; i++ {
		if ranges[i].end > ranges[i+1].start {
			return ToolResult{
				CallID:  call.ID,
				Name:    call.Name,
				IsError: true,
				Content: fmt.Sprintf("match_error: overlapping edit ranges between edit %d and edit %d", ranges[i].editIndex, ranges[i+1].editIndex),
				Metadata: map[string]any{
					"resolvedPath": resolvedPath,
				},
			}
		}
	}

	// Calculate first changed line
	firstChangedLine := 1
	if len(ranges) > 0 {
		minStart := ranges[0].start
		for _, r := range ranges {
			if r.start < minStart {
				minStart = r.start
			}
		}
		prefix := normalizedContent[:minStart]
		firstChangedLine = strings.Count(prefix, "\n") + 1
	}

	// Apply edits on the normalized content
	var sb strings.Builder
	lastIdx := 0
	for _, r := range ranges {
		sb.WriteString(normalizedContent[lastIdx:r.start])
		sb.WriteString(normalizedNewTexts[r.editIndex])
		lastIdx = r.end
	}
	sb.WriteString(normalizedContent[lastIdx:])
	newContent := sb.String()

	// Restore dominant line endings
	if lineEnding == "crlf" {
		newContent = strings.ReplaceAll(newContent, "\n", "\r\n")
	}

	// Restore BOM
	finalBytes := []byte(newContent)
	if hasBOM {
		finalBytes = append([]byte("\xEF\xBB\xBF"), finalBytes...)
	}

	// Write back atomically
	if writeErr := t.fs.WriteFile(resolvedPath, finalBytes, 0644); writeErr != nil {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: fmt.Sprintf("exit_error: failed to write edited file: %v", writeErr),
			Metadata: map[string]any{
				"resolvedPath": resolvedPath,
			},
		}
	}

	return ToolResult{
		CallID:  call.ID,
		Name:    call.Name,
		IsError: false,
		Content: fmt.Sprintf("Successfully applied %d edits to %s.", len(args.Edits), *args.Path),
		Metadata: map[string]any{
			"path":             *args.Path,
			"resolvedPath":     resolvedPath,
			"editCount":        len(args.Edits),
			"firstChangedLine": firstChangedLine,
			"lineEnding":       lineEnding,
		},
	}
}
