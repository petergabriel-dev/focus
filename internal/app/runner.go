package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/petergabriel-dev/focus/internal/auth"
	"github.com/petergabriel-dev/focus/internal/provider"
)

// RunPrintOptions contains flag configurations for a print/JSON headless execution.
type RunPrintOptions struct {
	Prompt         string
	OutputFormat   string // "text" or "json"
	ResumeID       string
	Model          string
	Effort         string
	MaxTurns       int
	Timeout        time.Duration
	Stdout         io.Writer
	Stderr         io.Writer
	Stdin          io.Reader
	OnExhaustedKey string
}

// RunPrint orchestrates a headless print run and returns a mapped exit code (0, 1, 2, 3, or 4).
func RunPrint(ctx context.Context, app *App, opts RunPrintOptions) int {
	if opts.Stdout == nil {
		opts.Stdout = io.Discard
	}
	if opts.Stderr == nil {
		opts.Stderr = io.Discard
	}

	prompt := strings.TrimSpace(opts.Prompt)
	if prompt == "" {
		stdinPrompt, err := readStdin(opts.Stdin)
		if err != nil {
			fmt.Fprintf(opts.Stderr, "Error reading prompt from stdin: %v\n", err)
			return 2
		}
		prompt = stdinPrompt
	}
	if prompt == "" {
		fmt.Fprintln(opts.Stderr, "Error: prompt is required (via argument or stdin)")
		return 2
	}

	var sessionID string
	var err error
	if opts.ResumeID != "" {
		sessionID = opts.ResumeID
		err = app.ResumeSession(sessionID)
		if err != nil {
			fmt.Fprintf(opts.Stderr, "Error resuming session %q: %v\n", sessionID, err)
			return 1
		}
	} else {
		// Create a new session with a generated name
		sessionID, err = app.NewSession("headless-run")
		if err != nil {
			fmt.Fprintf(opts.Stderr, "Error creating session: %v\n", err)
			return 1
		}
		err = app.ResumeSession(sessionID)
		if err != nil {
			fmt.Fprintf(opts.Stderr, "Error loading session %q: %v\n", sessionID, err)
			return 1
		}
	}

	// Apply overrides if specified
	if opts.Model != "" {
		model, found := provider.ModelByID(opts.Model)
		if !found {
			fmt.Fprintf(opts.Stderr, "Error: invalid model %q\n", opts.Model)
			return 2
		}
		app.SetActiveModel(model)
	}

	if opts.Effort != "" {
		if !isValidThinkingLevel(opts.Effort) {
			fmt.Fprintf(opts.Stderr, "Error: invalid reasoning effort level %q\n", opts.Effort)
			return 2
		}
		app.SetActiveEffort(provider.ThinkingLevel(opts.Effort))
	}

	if opts.MaxTurns > 0 {
		app.SetMaxTurns(opts.MaxTurns)
	} else {
		app.SetMaxTurns(25) // default 25
	}

	// Bounded unattended execution timeouts
	var runCtx context.Context
	var cancel context.CancelFunc
	if opts.Timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, opts.Timeout)
	} else {
		runCtx, cancel = context.WithCancel(ctx)
	}
	defer cancel()

	// Renderer setup
	var renderer interface {
		Render(ev UIEvent) error
	}
	if opts.OutputFormat == "json" {
		renderer = NewJSONLRenderer(opts.Stdout, sessionID)
	} else {
		renderer = NewTextRenderer(opts.Stdout, opts.Stderr)
	}

	if strings.HasPrefix(prompt, "/compact") {
		instructions := ""
		parts := strings.Fields(prompt)
		if len(parts) > 1 {
			instructions = strings.Join(parts[1:], " ")
		}
		_ = renderer.Render(CompactionMsg{Status: "start", Message: "Manual compaction started"})
		err := app.Compact(instructions)
		if err != nil {
			_ = renderer.Render(CompactionMsg{Status: "error", Message: err.Error()})
			fmt.Fprintf(opts.Stderr, "Compaction failed: %v\n", err)
			return 1
		}
		_ = renderer.Render(CompactionMsg{Status: "success", Message: "Manual compaction succeeded"})
		if opts.OutputFormat != "json" {
			fmt.Fprintln(opts.Stdout, "Session compaction succeeded.")
		}
		return 0
	}

	ch, err := app.StartTurn(runCtx, prompt)
	if err != nil {
		if errors.Is(err, auth.ErrNoCredentials) || errors.Is(err, auth.ErrNeedsReLogin) ||
			strings.Contains(err.Error(), "credentials") || strings.Contains(err.Error(), "auth") {
			fmt.Fprintln(opts.Stderr, "Error: authentication required")
			return 3
		}
		fmt.Fprintf(opts.Stderr, "Error starting turn: %v\n", err)
		return 1
	}

	var finalEvent UIEvent
	var exhaustedOccurred bool
	for ev := range ch {
		finalEvent = ev
		if _, ok := ev.(ExhaustedMsg); ok && opts.OnExhaustedKey != "" {
			exhaustedOccurred = true
			continue
		}
		if renderErr := renderer.Render(ev); renderErr != nil {
			fmt.Fprintf(opts.Stderr, "Error rendering event: %v\n", renderErr)
		}
	}

	if exhaustedOccurred && opts.OnExhaustedKey != "" {
		keys, err := auth.ListKeys()
		if err != nil {
			if finalEvent != nil {
				_ = renderer.Render(finalEvent)
			}
			fmt.Fprintf(opts.Stderr, "Error listing API keys: %v\n", err)
			return 1
		}
		var fallbackKey *auth.APIKey
		for _, k := range keys {
			if k.Label == opts.OnExhaustedKey {
				fallbackKey = k
				break
			}
		}
		if fallbackKey == nil {
			if finalEvent != nil {
				_ = renderer.Render(finalEvent)
			}
			fmt.Fprintf(opts.Stderr, "Error: fallback API key %q not found\n", opts.OnExhaustedKey)
			return 1
		}

		app.SetFallbackAuth(fallbackKey)
		defer app.SetFallbackAuth(nil)

		ch2, err := app.StartTurn(runCtx, prompt)
		if err != nil {
			if errors.Is(err, auth.ErrNoCredentials) || errors.Is(err, auth.ErrNeedsReLogin) ||
				strings.Contains(err.Error(), "credentials") || strings.Contains(err.Error(), "auth") {
				fmt.Fprintln(opts.Stderr, "Error: authentication required")
				return 3
			}
			fmt.Fprintf(opts.Stderr, "Error starting turn on fallback: %v\n", err)
			return 1
		}

		finalEvent = nil
		for ev := range ch2 {
			finalEvent = ev
			if renderErr := renderer.Render(ev); renderErr != nil {
				fmt.Fprintf(opts.Stderr, "Error rendering event: %v\n", renderErr)
			}
		}
	}

	return determineExitCode(runCtx, finalEvent)
}

func readStdin(r io.Reader) (string, error) {
	// Avoid blocking if nil
	if r == nil {
		return "", nil
	}
	buf := new(strings.Builder)
	_, err := io.Copy(buf, r)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(buf.String()), nil
}

func isValidThinkingLevel(levelStr string) bool {
	for _, l := range provider.ExtendedThinkingLevels {
		if string(l) == levelStr {
			return true
		}
	}
	return false
}

func determineExitCode(runCtx context.Context, finalEvent UIEvent) int {
	if finalEvent == nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return 4
		}
		return 1
	}

	switch m := finalEvent.(type) {
	case RunFinishedMsg:
		return 0

	case ExhaustedMsg:
		return 5

	case AbortedMsg:
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) ||
			strings.Contains(m.Reason, "max turns exceeded") ||
			strings.Contains(m.Reason, "deadline exceeded") ||
			strings.Contains(m.Reason, "context deadline exceeded") {
			return 4
		}
		return 1

	case RunErrorMsg:
		if m.Error != nil {
			if errors.Is(m.Error, auth.ErrNoCredentials) ||
				errors.Is(m.Error, auth.ErrNeedsReLogin) ||
				strings.Contains(m.Error.Error(), "credentials") ||
				strings.Contains(m.Error.Error(), "auth") {
				return 3
			}
		}
		return 1
	}

	return 0
}
