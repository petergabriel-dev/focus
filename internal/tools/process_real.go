package tools

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// RealProcessRunner executes shell commands via the OS.
type RealProcessRunner struct{}

// NewRealProcessRunner creates a new RealProcessRunner instance.
func NewRealProcessRunner() *RealProcessRunner {
	return &RealProcessRunner{}
}

// Run executes the command in the platform shell (bash), using process group cancellation
// and redirecting stdin from /dev/null.
func (r *RealProcessRunner) Run(ctx context.Context, command string, dir string, timeout time.Duration) ProcessResult {
	var runCtx context.Context
	var cancel context.CancelFunc
	if timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, timeout)
	} else {
		runCtx, cancel = context.WithCancel(ctx)
	}
	defer cancel()

	cmd := exec.CommandContext(runCtx, "/bin/bash", "-c", command)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	// Redirect child stdin from /dev/null
	devNull, err := os.Open(os.DevNull)
	if err == nil {
		defer devNull.Close()
		cmd.Stdin = devNull
	}

	// Capture combined stdout and stderr
	var outputBuf bytes.Buffer
	cmd.Stdout = &outputBuf
	cmd.Stderr = &outputBuf

	// Set pgid kill function for cancellation/timeout
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			pgid, err := syscall.Getpgid(cmd.Process.Pid)
			if err == nil {
				// Send SIGKILL to the entire process group (negative pgid)
				_ = syscall.Kill(-pgid, syscall.SIGKILL)
			} else {
				_ = cmd.Process.Kill()
			}
		}
		return nil
	}

	err = cmd.Run()

	var exitCode int
	var timedOut bool
	var aborted bool

	if err != nil {
		if runCtx.Err() == context.DeadlineExceeded {
			timedOut = true
			exitCode = -1
		} else if ctx.Err() == context.Canceled {
			aborted = true
			exitCode = -1
		} else if exitErr, ok := err.(*exec.ExitError); ok {
			if status, ok := exitErr.Sys().(syscall.WaitStatus); ok {
				exitCode = status.ExitStatus()
			} else {
				exitCode = exitErr.ExitCode()
			}
		} else {
			exitCode = -1
		}
	} else {
		exitCode = 0
	}

	return ProcessResult{
		ExitCode: exitCode,
		Output:   outputBuf.Bytes(),
		TimedOut: timedOut,
		Aborted:  aborted,
		Err:      err,
	}
}
