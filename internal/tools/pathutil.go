package tools

import (
	"errors"
	"path/filepath"
	"strings"
)

// ResolvePath cleans and resolves a path relative to baseDir.
// It strips a leading '@' prefix if present, maps Unicode space variants
// to standard spaces, and rejects empty paths or paths with NUL bytes.
func ResolvePath(baseDir, pathStr string) (string, error) {
	if pathStr == "" {
		return "", errors.New("path cannot be empty")
	}
	if strings.ContainsRune(pathStr, 0) {
		return "", errors.New("path cannot contain NUL bytes")
	}

	// Remove leading '@' prefix
	if strings.HasPrefix(pathStr, "@") {
		pathStr = pathStr[1:]
	}
	if pathStr == "" {
		return "", errors.New("path cannot be empty after stripping @ prefix")
	}

	// Normalize Unicode spaces to ' '
	pathStr = strings.Map(func(r rune) rune {
		if isUnicodeSpace(r) {
			return ' '
		}
		return r
	}, pathStr)

	// Clean and resolve relative/absolute paths
	var resolved string
	if filepath.IsAbs(pathStr) {
		resolved = filepath.Clean(pathStr)
	} else {
		resolved = filepath.Clean(filepath.Join(baseDir, pathStr))
	}

	return resolved, nil
}

func isUnicodeSpace(r rune) bool {
	if r >= 0x2000 && r <= 0x200B { // Space-like runic characters
		return true
	}
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x85, 0xA0,
		0x1680, 0x202F, 0x205F, 0x3000:
		return true
	}
	return false
}
