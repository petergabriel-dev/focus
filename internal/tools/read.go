package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"
)

// ReadSchemaJSON is the schema definition for the read tool.
const ReadSchemaJSON = `{
  "type": "object",
  "additionalProperties": false,
  "required": ["path"],
  "properties": {
    "path": {
      "type": "string",
      "minLength": 1,
      "description": "File path to read. Relative paths resolve against the active working directory."
    },
    "offset": {
      "type": "integer",
      "minimum": 1,
      "description": "Optional 1-indexed first line to return for text files."
    },
    "limit": {
      "type": "integer",
      "minimum": 1,
      "description": "Optional maximum number of lines to return for text files."
    }
  }
}`

type readArgs struct {
	Path   *string `json:"path"`
	Offset *int    `json:"offset"`
	Limit  *int    `json:"limit"`
}

// ReadTool implements the Tool interface for reading files.
type ReadTool struct {
	fs      FileSystem
	baseDir string
}

// NewReadTool creates a new ReadTool instance.
func NewReadTool(fs FileSystem, baseDir string) *ReadTool {
	return &ReadTool{fs: fs, baseDir: baseDir}
}

// Definition returns the tool definition for read.
func (t *ReadTool) Definition() ToolDefinition {
	var schema map[string]any
	_ = json.Unmarshal([]byte(ReadSchemaJSON), &schema)
	return ToolDefinition{
		Name:        "read",
		Description: "Read a text or supported image file from the active working directory.",
		InputSchema: schema,
	}
}

// Run executes the read tool.
func (t *ReadTool) Run(ctx context.Context, call Call) ToolResult {
	var args readArgs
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

	offset := 1
	if args.Offset != nil {
		if *args.Offset < 1 {
			return ToolResult{
				CallID:  call.ID,
				Name:    call.Name,
				IsError: true,
				Content: "validation_error: offset must be >= 1",
			}
		}
		offset = *args.Offset
	}

	limit := -1
	if args.Limit != nil {
		if *args.Limit < 1 {
			return ToolResult{
				CallID:  call.ID,
				Name:    call.Name,
				IsError: true,
				Content: "validation_error: limit must be >= 1",
			}
		}
		limit = *args.Limit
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

	// Stat the path
	info, err := t.fs.Stat(resolvedPath)
	if err != nil {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: fmt.Sprintf("not_found: file %q does not exist", *args.Path),
			Metadata: map[string]any{
				"resolvedPath":       resolvedPath,
				"kind":               "unknown",
				"lineCountReturned":  0,
				"truncated":          false,
				"continuationOffset": nil,
			},
		}
	}

	if info.IsDir() {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: fmt.Sprintf("not_found: path %q is a directory", *args.Path),
			Metadata: map[string]any{
				"resolvedPath":       resolvedPath,
				"kind":               "directory",
				"lineCountReturned":  0,
				"truncated":          false,
				"continuationOffset": nil,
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
				"resolvedPath":       resolvedPath,
				"kind":               "unknown",
				"lineCountReturned":  0,
				"truncated":          false,
				"continuationOffset": nil,
			},
		}
	}

	// Check if file is binary by scanning for NUL byte in the first 8000 bytes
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
		// Detect content type
		mimeType := "application/octet-stream"
		if len(data) > 0 {
			mimeType = http.DetectContentType(data)
		}
		if strings.HasPrefix(mimeType, "image/") {
			return ToolResult{
				CallID:  call.ID,
				Name:    call.Name,
				IsError: false,
				Content: fmt.Sprintf("Image file read: %s (%s, %d bytes)", *args.Path, mimeType, len(data)),
				Metadata: map[string]any{
					"path":         *args.Path,
					"resolvedPath": resolvedPath,
					"kind":         "image",
					"mimeType":     mimeType,
					"size":         len(data),
				},
			}
		}

		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: fmt.Sprintf("validation_error: cannot read binary file %q", *args.Path),
			Metadata: map[string]any{
				"resolvedPath":       resolvedPath,
				"kind":               "binary",
				"lineCountReturned":  0,
				"truncated":          false,
				"continuationOffset": nil,
			},
		}
	}

	// Validate UTF-8 decoding
	if !utf8.Valid(data) {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: fmt.Sprintf("decode_error: file %q contains invalid UTF-8 sequences", *args.Path),
			Metadata: map[string]any{
				"resolvedPath":       resolvedPath,
				"kind":               "text",
				"lineCountReturned":  0,
				"truncated":          false,
				"continuationOffset": nil,
			},
		}
	}

	text := string(data)
	lineStarts := getLineStarts(text)
	totalLines := len(lineStarts)
	if totalLines == 0 {
		totalLines = 1 // Empty file treated as 1 empty line
	}

	if offset > totalLines {
		return ToolResult{
			CallID:  call.ID,
			Name:    call.Name,
			IsError: true,
			Content: fmt.Sprintf("validation_error: offset %d is out of bounds (file has %d lines)", offset, totalLines),
			Metadata: map[string]any{
				"resolvedPath":       resolvedPath,
				"kind":               "text",
				"lineCountReturned":  0,
				"truncated":          false,
				"continuationOffset": nil,
			},
		}
	}

	// Slice by offset and limit
	startIndex := 0
	if len(lineStarts) > 0 {
		startIndex = lineStarts[offset-1]
	}
	endIndex := len(text)
	if limit != -1 {
		endLine := offset - 1 + limit
		if endLine < len(lineStarts) {
			endIndex = lineStarts[endLine]
		}
	}

	slicedText := text[startIndex:endIndex]

	// Truncation detection & handling
	maxLines := DefaultMaxLines
	maxBytes := DefaultMaxBytes

	firstLineEndIdx := strings.Index(slicedText, "\n")
	var firstLineLen int
	if firstLineEndIdx == -1 {
		firstLineLen = len(slicedText)
	} else {
		firstLineLen = firstLineEndIdx
	}

	var finalContent string
	var truncated bool
	var firstLineExceeded bool

	if firstLineLen > maxBytes {
		// First line alone exceeds byte budget
		firstLineExceeded = true
		truncated = true
		truncatedFirstLine, _ := TruncateKeepHead(slicedText, 1, maxBytes)
		finalContent = truncatedFirstLine + "\n[Notice: The first requested line alone exceeded the byte budget of 50 KiB and was truncated.]\n"
	} else {
		// Normal truncation checking
		var truncatedText string
		truncatedText, truncated = TruncateKeepHead(slicedText, maxLines, maxBytes)
		finalContent = truncatedText
	}

	// Count lines actually returned
	actualLinesReturned := len(getLineStarts(slicedText))
	if truncated {
		if firstLineExceeded {
			actualLinesReturned = 1
		} else {
			// Recalculate based on truncated text (before notice)
			actualLinesReturned = len(getLineStarts(finalContent))
		}
	}

	var continuationOffset interface{} = nil
	if truncated {
		nextOffset := offset + actualLinesReturned
		continuationOffset = nextOffset
		if firstLineExceeded {
			continuationOffset = offset + 1
		}
		if !firstLineExceeded {
			finalContent = finalContent + fmt.Sprintf("\n[Notice: Output truncated. To see more, call 'read' with offset = %d and limit = %d.]\n", continuationOffset, maxLines)
		}
	}

	return ToolResult{
		CallID:  call.ID,
		Name:    call.Name,
		IsError: false,
		Content: finalContent,
		Metadata: map[string]any{
			"path":               *args.Path,
			"resolvedPath":       resolvedPath,
			"kind":               "text",
			"offset":             offset,
			"lineCountReturned":  actualLinesReturned,
			"truncated":          truncated,
			"continuationOffset": continuationOffset,
		},
	}
}
