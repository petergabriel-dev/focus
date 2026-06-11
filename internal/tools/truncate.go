package tools

const (
	// DefaultMaxLines is the default boundary for tool text output lines (2,000).
	DefaultMaxLines = 2000
	// DefaultMaxBytes is the default boundary for tool text output bytes (50 KiB).
	DefaultMaxBytes = 50 * 1024
)

// getLineStarts returns the byte offset of the start of each line in s.
func getLineStarts(s string) []int {
	if s == "" {
		return nil
	}
	var starts []int
	starts = append(starts, 0)
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' && i < len(s)-1 {
			starts = append(starts, i+1)
		}
	}
	return starts
}

// TruncateKeepHead truncates a string from the end, keeping up to maxLines and maxBytes.
// It returns the truncated string and a boolean indicating if truncation occurred.
func TruncateKeepHead(content string, maxLines, maxBytes int) (string, bool) {
	if maxLines <= 0 {
		maxLines = DefaultMaxLines
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}

	truncated := false

	// Byte truncation first
	if len(content) > maxBytes {
		idx := maxBytes
		// Adjust backward to a valid UTF-8 rune boundary if necessary
		for idx > 0 && idx > maxBytes-4 {
			if (content[idx] & 0xC0) != 0x80 {
				break
			}
			idx--
		}
		content = content[:idx]
		truncated = true
	}

	// Line truncation second
	lineStarts := getLineStarts(content)
	if len(lineStarts) > maxLines {
		content = content[:lineStarts[maxLines]]
		truncated = true
	}

	return content, truncated
}

// TruncateKeepTail truncates a string from the beginning, keeping up to maxLines and maxBytes from the end.
// It returns the truncated string and a boolean indicating if truncation occurred.
func TruncateKeepTail(content string, maxLines, maxBytes int) (string, bool) {
	if maxLines <= 0 {
		maxLines = DefaultMaxLines
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}

	truncated := false

	// Byte truncation first
	if len(content) > maxBytes {
		start := len(content) - maxBytes
		// Adjust forward to a valid UTF-8 rune boundary if we landed on a continuation byte
		for start < len(content) && (content[start]&0xC0) == 0x80 {
			start++
		}
		content = content[start:]
		truncated = true
	}

	// Line truncation second
	lineStarts := getLineStarts(content)
	if len(lineStarts) > maxLines {
		content = content[lineStarts[len(lineStarts)-maxLines]:]
		truncated = true
	}

	return content, truncated
}
