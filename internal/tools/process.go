package tools

import (
	"context"
	"sync"
	"time"
)

// ProcessResult is the structured result of running a shell process.
type ProcessResult struct {
	ExitCode int
	Output   []byte // combined stdout + stderr
	TimedOut bool
	Aborted  bool
	Err      error
}

// ProcessRunner defines the interface for running shell commands.
type ProcessRunner interface {
	Run(ctx context.Context, command string, dir string, timeout time.Duration) ProcessResult
}

// FakeProcessCall records details of a call to FakeProcessRunner.
type FakeProcessCall struct {
	Command string
	Dir     string
	Timeout time.Duration
}

// FakeProcessRunner implements ProcessRunner for unit testing.
type FakeProcessRunner struct {
	mu      sync.Mutex
	Results map[string]ProcessResult
	Calls   []FakeProcessCall
}

// NewFakeProcessRunner constructs an initialized FakeProcessRunner.
func NewFakeProcessRunner() *FakeProcessRunner {
	return &FakeProcessRunner{
		Results: make(map[string]ProcessResult),
	}
}

// SetResult registers a fake process result for a specific command string.
func (f *FakeProcessRunner) SetResult(command string, res ProcessResult) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Results[command] = res
}

// Run simulates process execution.
func (f *FakeProcessRunner) Run(ctx context.Context, command string, dir string, timeout time.Duration) ProcessResult {
	f.mu.Lock()
	f.Calls = append(f.Calls, FakeProcessCall{
		Command: command,
		Dir:     dir,
		Timeout: timeout,
	})
	f.mu.Unlock()

	// Locate pre-configured result
	f.mu.Lock()
	res, exists := f.Results[command]
	f.mu.Unlock()

	if exists {
		return res
	}

	// Default mockup behavior: echo success
	return ProcessResult{
		ExitCode: 0,
		Output:   []byte("fake execution output for: " + command),
	}
}
