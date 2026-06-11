package tools

import (
	"testing"
)

func TestTruncateKeepHead(t *testing.T) {
	tests := []struct {
		name          string
		content       string
		maxLines      int
		maxBytes      int
		want          string
		wantTruncated bool
	}{
		{
			name:          "no truncation needed",
			content:       "line1\nline2\n",
			maxLines:      5,
			maxBytes:      100,
			want:          "line1\nline2\n",
			wantTruncated: false,
		},
		{
			name:          "truncate by lines",
			content:       "line1\nline2\nline3\nline4\n",
			maxLines:      2,
			maxBytes:      100,
			want:          "line1\nline2\n",
			wantTruncated: true,
		},
		{
			name:          "truncate by lines no trailing newline",
			content:       "line1\nline2\nline3",
			maxLines:      1,
			maxBytes:      100,
			want:          "line1\n",
			wantTruncated: true,
		},
		{
			name:          "truncate by bytes",
			content:       "1234567890",
			maxLines:      5,
			maxBytes:      5,
			want:          "12345",
			wantTruncated: true,
		},
		{
			name:          "truncate by bytes at UTF-8 boundary",
			content:       "hello 世界", // "世界" is 6 bytes in UTF-8 (世=3 bytes, 界=3 bytes)
			maxLines:      5,
			maxBytes:      9, // "hello " is 6, 世 is 3 -> 9. Should keep 世
			want:          "hello 世",
			wantTruncated: true,
		},
		{
			name:          "truncate by bytes in middle of UTF-8 rune",
			content:       "hello 世界",
			maxLines:      5,
			maxBytes:      8, // Lands in middle of "世". Should fallback to "hello "
			want:          "hello ",
			wantTruncated: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, trunc := TruncateKeepHead(tt.content, tt.maxLines, tt.maxBytes)
			if trunc != tt.wantTruncated {
				t.Errorf("TruncateKeepHead() truncated = %v, wantTruncated = %v", trunc, tt.wantTruncated)
			}
			if got != tt.want {
				t.Errorf("TruncateKeepHead() got = %q, want = %q", got, tt.want)
			}
		})
	}
}

func TestTruncateKeepTail(t *testing.T) {
	tests := []struct {
		name          string
		content       string
		maxLines      int
		maxBytes      int
		want          string
		wantTruncated bool
	}{
		{
			name:          "no truncation needed",
			content:       "line1\nline2\n",
			maxLines:      5,
			maxBytes:      100,
			want:          "line1\nline2\n",
			wantTruncated: false,
		},
		{
			name:          "truncate by lines",
			content:       "line1\nline2\nline3\nline4\n",
			maxLines:      2,
			maxBytes:      100,
			want:          "line3\nline4\n",
			wantTruncated: true,
		},
		{
			name:          "truncate by lines no trailing newline",
			content:       "line1\nline2\nline3",
			maxLines:      1,
			maxBytes:      100,
			want:          "line3",
			wantTruncated: true,
		},
		{
			name:          "truncate by bytes",
			content:       "1234567890",
			maxLines:      5,
			maxBytes:      5,
			want:          "67890",
			wantTruncated: true,
		},
		{
			name:          "truncate by bytes at UTF-8 boundary",
			content:       "hello 世界", // "hello " is 6, 世 is 3, 界 is 3. Total 12.
			maxLines:      5,
			maxBytes:      6, // should keep "世界"
			want:          "世界",
			wantTruncated: true,
		},
		{
			name:          "truncate by bytes in middle of UTF-8 rune",
			content:       "hello 世界",
			maxLines:      5,
			maxBytes:      5, // lands in middle of "世". Should keep "界" (offset starts after "世")
			want:          "界",
			wantTruncated: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, trunc := TruncateKeepTail(tt.content, tt.maxLines, tt.maxBytes)
			if trunc != tt.wantTruncated {
				t.Errorf("TruncateKeepTail() truncated = %v, wantTruncated = %v", trunc, tt.wantTruncated)
			}
			if got != tt.want {
				t.Errorf("TruncateKeepTail() got = %q, want = %q", got, tt.want)
			}
		})
	}
}
