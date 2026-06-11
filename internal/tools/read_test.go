package tools

import (
	"context"
	"strings"
	"testing"
)

func TestReadTool_Success(t *testing.T) {
	fs := NewFakeFileSystem()
	content := "line1\nline2\nline3\nline4\nline5\n"
	fs.AddFile("/work/test.txt", []byte(content))

	tool := NewReadTool(fs, "/work")

	// Read full file
	res := tool.Run(context.Background(), Call{
		ID:        "c1",
		Name:      "read",
		Arguments: `{"path": "test.txt"}`,
	})
	if res.IsError {
		t.Fatalf("expected no error, got: %v", res.Content)
	}
	if res.Content != content {
		t.Errorf("expected %q, got %q", content, res.Content)
	}

	// Read with offset and limit
	resOffset := tool.Run(context.Background(), Call{
		ID:        "c2",
		Name:      "read",
		Arguments: `{"path": "test.txt", "offset": 2, "limit": 2}`,
	})
	if resOffset.IsError {
		t.Fatalf("expected no error, got: %v", resOffset.Content)
	}
	wantOffset := "line2\nline3\n"
	if resOffset.Content != wantOffset {
		t.Errorf("expected %q, got %q", wantOffset, resOffset.Content)
	}
	meta := resOffset.Metadata
	if meta["offset"] != 2 || meta["lineCountReturned"] != 2 || meta["truncated"] != false {
		t.Errorf("unexpected metadata: %+v", meta)
	}
}

func TestReadTool_ErrorsAndValidation(t *testing.T) {
	fs := NewFakeFileSystem()
	fs.AddFile("/work/test.txt", []byte("line1\nline2"))
	fs.MkdirAll("/work/dir", 0755)

	// Create a dummy binary file
	binaryData := []byte{0x01, 0x02, 0x00, 0x04}
	fs.AddFile("/work/bin.dat", binaryData)

	// Create a dummy PNG image file
	pngData := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 20)...)
	fs.AddFile("/work/image.png", pngData)

	tool := NewReadTool(fs, "/work")

	tests := []struct {
		name         string
		args         string
		expectErr    bool
		expectKind   string
		expectErrMsg string
	}{
		{
			name:         "missing file",
			args:         `{"path": "missing.txt"}`,
			expectErr:    true,
			expectKind:   "unknown",
			expectErrMsg: "not_found",
		},
		{
			name:         "directory rejection",
			args:         `{"path": "dir"}`,
			expectErr:    true,
			expectKind:   "directory",
			expectErrMsg: "not_found",
		},
		{
			name:         "binary rejection",
			args:         `{"path": "bin.dat"}`,
			expectErr:    true,
			expectKind:   "binary",
			expectErrMsg: "cannot read binary",
		},
		{
			name:         "out of bounds offset",
			args:         `{"path": "test.txt", "offset": 10}`,
			expectErr:    true,
			expectKind:   "text",
			expectErrMsg: "out of bounds",
		},
		{
			name:      "image success",
			args:      `{"path": "image.png"}`,
			expectErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := tool.Run(context.Background(), Call{
				ID:        "c",
				Name:      "read",
				Arguments: tt.args,
			})
			if res.IsError != tt.expectErr {
				t.Fatalf("expected isError = %v, got %v: %q", tt.expectErr, res.IsError, res.Content)
			}
			if tt.expectErr {
				if !strings.Contains(res.Content, tt.expectErrMsg) {
					t.Errorf("expected error containing %q, got %q", tt.expectErrMsg, res.Content)
				}
				if res.Metadata["kind"] != tt.expectKind {
					t.Errorf("expected kind = %q, got %q", tt.expectKind, res.Metadata["kind"])
				}
			} else {
				if res.Metadata["kind"] != "image" {
					t.Errorf("expected kind = image, got %q", res.Metadata["kind"])
				}
				if !strings.Contains(res.Content, "Image file read") {
					t.Errorf("expected image success message, got %q", res.Content)
				}
			}
		})
	}
}

func TestReadTool_Truncation(t *testing.T) {
	fs := NewFakeFileSystem()

	// Create a large file with 3000 lines
	var sb strings.Builder
	for i := 1; i <= 3000; i++ {
		sb.WriteString("line\n")
	}
	fs.AddFile("/work/large.txt", []byte(sb.String()))

	// Create a file with a single massive line
	massiveLine := strings.Repeat("a", 60*1024) // 60 KiB
	fs.AddFile("/work/massive_line.txt", []byte(massiveLine))

	tool := NewReadTool(fs, "/work")

	// Test line truncation
	resLines := tool.Run(context.Background(), Call{
		ID:        "c_lines",
		Name:      "read",
		Arguments: `{"path": "large.txt"}`,
	})
	if resLines.IsError {
		t.Fatalf("expected success, got err: %v", resLines.Content)
	}
	if resLines.Metadata["truncated"] != true {
		t.Error("expected truncated metadata to be true")
	}
	if resLines.Metadata["lineCountReturned"] != 2000 {
		t.Errorf("expected 2000 lines returned, got %v", resLines.Metadata["lineCountReturned"])
	}
	if resLines.Metadata["continuationOffset"] != 2001 {
		t.Errorf("expected continuationOffset = 2001, got %v", resLines.Metadata["continuationOffset"])
	}
	if !strings.Contains(resLines.Content, "[Notice: Output truncated.") {
		t.Error("expected continuation notice in content")
	}

	// Test single massive line truncation (first line alone exceeds byte budget)
	resMassive := tool.Run(context.Background(), Call{
		ID:        "c_massive",
		Name:      "read",
		Arguments: `{"path": "massive_line.txt"}`,
	})
	if resMassive.IsError {
		t.Fatalf("expected success, got err: %v", resMassive.Content)
	}
	if resMassive.Metadata["truncated"] != true {
		t.Error("expected truncated metadata to be true")
	}
	if resMassive.Metadata["continuationOffset"] != 2 {
		t.Errorf("expected continuationOffset = 2, got %v", resMassive.Metadata["continuationOffset"])
	}
	if !strings.Contains(resMassive.Content, "[Notice: The first requested line alone exceeded the byte budget") {
		t.Error("expected massive line budget notice in content")
	}
}
