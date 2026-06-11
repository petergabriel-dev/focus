package tools

import (
	"context"
	"strings"
	"testing"
)

func TestEditTool_Success(t *testing.T) {
	fs := NewFakeFileSystem()
	pm := NewPathMutex()

	// Create a text file with mixed line endings and UTF-8 BOM
	content := "\xEF\xBB\xBFline1\r\nline2\r\nline3\r\nline4\r\n"
	fs.AddFile("/work/app.go", []byte(content))

	tool := NewEditTool(fs, "/work", pm)

	// Apply 2 non-overlapping edits
	res := tool.Run(context.Background(), Call{
		ID:   "c1",
		Name: "edit",
		Arguments: `{
			"path": "app.go",
			"edits": [
				{"oldText": "line2", "newText": "lineTWO"},
				{"oldText": "line3", "newText": "lineTHREE"}
			]
		}`,
	})

	if res.IsError {
		t.Fatalf("expected success, got error: %s", res.Content)
	}

	meta := res.Metadata
	if meta["editCount"] != 2 || meta["firstChangedLine"] != 2 || meta["lineEnding"] != "crlf" {
		t.Errorf("unexpected metadata: %+v", meta)
	}

	// Read file and check if BOM and CRLF are preserved
	data, _ := fs.ReadFile("/work/app.go")
	wantContent := "\xEF\xBB\xBFline1\r\nlineTWO\r\nlineTHREE\r\nline4\r\n"
	if string(data) != wantContent {
		t.Errorf("expected %q, got %q", wantContent, string(data))
	}
}

func TestEditTool_Rejections(t *testing.T) {
	fs := NewFakeFileSystem()
	pm := NewPathMutex()

	// Setup initial file
	content := "line1\nline2\nline3\nline2\n"
	fs.AddFile("/work/app.go", []byte(content))

	tool := NewEditTool(fs, "/work", pm)

	tests := []struct {
		name         string
		arguments    string
		expectErrMsg string
	}{
		{
			name: "missing oldText",
			arguments: `{
				"path": "app.go",
				"edits": [{"oldText": "line99", "newText": "new"}]
			}`,
			expectErrMsg: "not found in file",
		},
		{
			name: "duplicate oldText match",
			arguments: `{
				"path": "app.go",
				"edits": [{"oldText": "line2", "newText": "new"}]
			}`,
			expectErrMsg: "matched multiple locations",
		},
		{
			name: "overlapping edits",
			arguments: `{
				"path": "app.go",
				"edits": [
					{"oldText": "line2\nline3", "newText": "newA"},
					{"oldText": "line3\nline2", "newText": "newB"}
				]
			}`,
			expectErrMsg: "overlapping edit ranges",
		},
		{
			name: "no-op edit",
			arguments: `{
				"path": "app.go",
				"edits": [{"oldText": "line1", "newText": "line1"}]
			}`,
			expectErrMsg: "is a no-op",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := tool.Run(context.Background(), Call{
				ID:        "c",
				Name:      "edit",
				Arguments: tt.arguments,
			})
			if !res.IsError {
				t.Fatalf("expected error for %s, got success", tt.name)
			}
			if !strings.Contains(res.Content, tt.expectErrMsg) {
				t.Errorf("expected error message containing %q, got %q", tt.expectErrMsg, res.Content)
			}

			// Verify that no partial write occurred (file content remains unchanged)
			data, _ := fs.ReadFile("/work/app.go")
			if string(data) != content {
				t.Errorf("file was modified despite error! Current content: %q", string(data))
			}
		})
	}
}
