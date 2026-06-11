package tools

import (
	"context"
	"strings"
	"testing"
)

func TestBashTool_SuccessAndNonZeroExit(t *testing.T) {
	fs := NewFakeFileSystem()
	fs.MkdirAll("/work", 0755)

	runner := NewFakeProcessRunner()
	tool := NewBashTool(fs, runner, "/work")

	// 1. Success execution (echo)
	runner.SetResult("echo 'hello'", ProcessResult{
		ExitCode: 0,
		Output:   []byte("hello\n"),
	})

	resSuccess := tool.Run(context.Background(), Call{
		ID:        "c1",
		Name:      "bash",
		Arguments: `{"command": "echo 'hello'"}`,
	})

	if resSuccess.IsError {
		t.Fatalf("expected success, got error: %s", resSuccess.Content)
	}
	if resSuccess.Content != "hello\n" {
		t.Errorf("expected 'hello\\n', got %q", resSuccess.Content)
	}

	// 2. Non-zero exit code execution
	runner.SetResult("false", ProcessResult{
		ExitCode: 1,
		Output:   []byte(""),
	})

	resFail := tool.Run(context.Background(), Call{
		ID:        "c2",
		Name:      "bash",
		Arguments: `{"command": "false"}`,
	})

	if !resFail.IsError {
		t.Fatal("expected error, got success")
	}
	if !strings.Contains(resFail.Content, "exit_error: command exited with code 1") {
		t.Errorf("unexpected content: %q", resFail.Content)
	}
	if resFail.Metadata["exitCode"] != 1 {
		t.Errorf("expected exitCode = 1, got %+v", resFail.Metadata["exitCode"])
	}
}

func TestBashTool_TimeoutAndAbort(t *testing.T) {
	fs := NewFakeFileSystem()
	fs.MkdirAll("/work", 0755)

	runner := NewFakeProcessRunner()
	tool := NewBashTool(fs, runner, "/work")

	// 1. Timeout
	runner.SetResult("sleep 10", ProcessResult{
		ExitCode: -1,
		Output:   []byte("started sleeping...\n"),
		TimedOut: true,
	})

	resTimeout := tool.Run(context.Background(), Call{
		ID:        "c1",
		Name:      "bash",
		Arguments: `{"command": "sleep 10", "timeout": 2}`,
	})

	if !resTimeout.IsError {
		t.Fatal("expected error on timeout, got success")
	}
	if !strings.Contains(resTimeout.Content, "timeout:") {
		t.Errorf("expected timeout message, got %q", resTimeout.Content)
	}
	if resTimeout.Metadata["timedOut"] != true {
		t.Error("expected timedOut to be true in metadata")
	}

	// 2. Abort (cancellation)
	runner.SetResult("longrun", ProcessResult{
		ExitCode: -1,
		Output:   []byte("partial output\n"),
		Aborted:  true,
	})

	resAbort := tool.Run(context.Background(), Call{
		ID:        "c2",
		Name:      "bash",
		Arguments: `{"command": "longrun"}`,
	})

	if !resAbort.IsError {
		t.Fatal("expected error on abort, got success")
	}
	if !strings.Contains(resAbort.Content, "aborted:") {
		t.Errorf("expected aborted message, got %q", resAbort.Content)
	}
	if resAbort.Metadata["aborted"] != true {
		t.Error("expected aborted to be true in metadata")
	}
}

func TestBashTool_MissingCwdAndTruncation(t *testing.T) {
	fs := NewFakeFileSystem()
	// CWD "/work" is NOT created

	runner := NewFakeProcessRunner()
	tool := NewBashTool(fs, runner, "/work")

	// 1. Missing working directory
	resCwd := tool.Run(context.Background(), Call{
		ID:        "c1",
		Name:      "bash",
		Arguments: `{"command": "ls"}`,
	})

	if !resCwd.IsError {
		t.Fatal("expected error for missing working directory")
	}
	if !strings.Contains(resCwd.Content, "working directory") {
		t.Errorf("expected working directory error, got %q", resCwd.Content)
	}

	// Create CWD
	fs.MkdirAll("/work", 0755)

	// 2. Truncation
	var sb strings.Builder
	for i := 0; i < 3000; i++ {
		sb.WriteString("output line\n")
	}
	runner.SetResult("large", ProcessResult{
		ExitCode: 0,
		Output:   []byte(sb.String()),
	})

	resTrunc := tool.Run(context.Background(), Call{
		ID:        "c2",
		Name:      "bash",
		Arguments: `{"command": "large"}`,
	})

	if resTrunc.IsError {
		t.Fatalf("expected success, got error: %s", resTrunc.Content)
	}
	meta := resTrunc.Metadata
	if meta["truncated"] != true {
		t.Error("expected truncated to be true in metadata")
	}
	if meta["fullOutputPath"] == nil {
		t.Error("expected fullOutputPath to be populated")
	}

	// Read fullOutputPath from fake filesystem
	fullPath := meta["fullOutputPath"].(string)
	data, err := fs.ReadFile(fullPath)
	if err != nil {
		t.Fatalf("failed to read fullOutputPath: %v", err)
	}
	if len(data) != len(sb.String()) {
		t.Errorf("expected full file size %d, got %d", len(sb.String()), len(data))
	}
}
