package tools

import (
	"path/filepath"
	"testing"
)

func TestResolvePath(t *testing.T) {
	tests := []struct {
		name      string
		baseDir   string
		pathStr   string
		want      string
		expectErr bool
	}{
		{
			name:    "simple relative path",
			baseDir: "/work/project",
			pathStr: "src/main.go",
			want:    "/work/project/src/main.go",
		},
		{
			name:    "absolute path",
			baseDir: "/work/project",
			pathStr: "/other/path/file.txt",
			want:    "/other/path/file.txt",
		},
		{
			name:    "path with leading @",
			baseDir: "/work/project",
			pathStr: "@src/main.go",
			want:    "/work/project/src/main.go",
		},
		{
			name:    "path with dot dot",
			baseDir: "/work/project",
			pathStr: "../outside.txt",
			want:    "/work/outside.txt",
		},
		{
			name:      "empty path",
			baseDir:   "/work/project",
			pathStr:   "",
			expectErr: true,
		},
		{
			name:      "path with NUL byte",
			baseDir:   "/work/project",
			pathStr:   "file\x00name.txt",
			expectErr: true,
		},
		{
			name:      "path only @",
			baseDir:   "/work/project",
			pathStr:   "@",
			expectErr: true,
		},
		{
			name:    "unicode space normalization",
			baseDir: "/work/project",
			// 0x2000 (EN QUAD) and 0x3000 (IDEOGRAPHIC SPACE)
			pathStr: "src\u2000with\u3000spaces.go",
			want:    filepath.Clean("/work/project/src with spaces.go"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolvePath(tt.baseDir, tt.pathStr)
			if (err != nil) != tt.expectErr {
				t.Fatalf("ResolvePath() error = %v, expectErr %v", err, tt.expectErr)
			}
			if !tt.expectErr && got != tt.want {
				t.Errorf("ResolvePath() got = %q, want = %q", got, tt.want)
			}
		})
	}
}
