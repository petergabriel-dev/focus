package main

import (
	"testing"
	"time"
)

func TestParsePrintFlags(t *testing.T) {
	tests := []struct {
		name          string
		args          []string
		expectPrint   bool
		expectPrompt  string
		expectFormat  string
		expectTurns   int
		expectTimeout time.Duration
		expectCode    int
	}{
		{
			name:        "no print flag",
			args:        []string{"agent", "hello"},
			expectPrint: false,
		},
		{
			name:         "print flag boolean with prompt",
			args:         []string{"-p", "test prompt"},
			expectPrint:  true,
			expectPrompt: "test prompt",
			expectFormat: "text",
			expectTurns:  25,
		},
		{
			name:         "print flag with output format and resume",
			args:         []string{"--print", "--output-format", "json", "--resume", "sess-1", "test prompt"},
			expectPrint:  true,
			expectPrompt: "test prompt",
			expectFormat: "json",
			expectTurns:  25,
		},
		{
			name:          "print flag override model and effort",
			args:          []string{"-p", "--model", "gpt-5.4", "--effort", "high", "--max-turns", "10", "--timeout", "5s", "prompt"},
			expectPrint:   true,
			expectPrompt:  "prompt",
			expectFormat:  "text",
			expectTurns:   10,
			expectTimeout: 5 * time.Second,
		},
		{
			name:        "invalid flag",
			args:        []string{"-p", "--invalid-flag"},
			expectPrint: true,
			expectCode:  2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hasPrint, opts, code := parsePrintFlags(tt.args)
			if hasPrint != tt.expectPrint {
				t.Fatalf("expected hasPrint %t, got %t", tt.expectPrint, hasPrint)
			}

			if !hasPrint {
				return
			}

			if code != tt.expectCode {
				t.Errorf("expected exit code %d, got %d", tt.expectCode, code)
			}

			if code != 0 {
				return
			}

			if opts.Prompt != tt.expectPrompt {
				t.Errorf("expected prompt %q, got %q", tt.expectPrompt, opts.Prompt)
			}
			if opts.OutputFormat != tt.expectFormat {
				t.Errorf("expected format %q, got %q", tt.expectFormat, opts.OutputFormat)
			}
			if opts.MaxTurns != tt.expectTurns {
				t.Errorf("expected turns %d, got %d", tt.expectTurns, opts.MaxTurns)
			}
			if opts.Timeout != tt.expectTimeout {
				t.Errorf("expected timeout %v, got %v", tt.expectTimeout, opts.Timeout)
			}
		})
	}
}
