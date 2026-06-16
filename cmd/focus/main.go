package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/petergabriel-dev/focus/internal/agent"
	"github.com/petergabriel-dev/focus/internal/app"
	"github.com/petergabriel-dev/focus/internal/auth"
	"github.com/petergabriel-dev/focus/internal/config"
	"github.com/petergabriel-dev/focus/internal/provider"
	"github.com/petergabriel-dev/focus/internal/session"
	"github.com/petergabriel-dev/focus/internal/tools"
	"github.com/petergabriel-dev/focus/internal/tui"
)

type cliEventSink struct{}

func (cliEventSink) Emit(ev agent.AgentEvent) {
	switch ev.Type {
	case "text_delta":
		if delta, ok := ev.Payload.(string); ok {
			fmt.Print(delta)
			os.Stdout.Sync()
		}
	case "tool_call_start":
		if tc, ok := ev.Payload.(*provider.ToolCall); ok {
			fmt.Printf("\n[Calling Tool: %s (ID: %s) with arguments: ", tc.Name, tc.ID)
			os.Stdout.Sync()
		}
	case "tool_call_delta":
		if delta, ok := ev.Payload.(string); ok {
			fmt.Print(delta)
			os.Stdout.Sync()
		}
	case "tool_call_end":
		fmt.Println("]")
		os.Stdout.Sync()
	case "tool_exec_start":
		if count, ok := ev.Payload.(int); ok {
			fmt.Printf("[Executing %d tool(s) in parallel...]\n", count)
			os.Stdout.Sync()
		}
	case "tool_exec_done":
		fmt.Println("[Tool execution finished.]")
		os.Stdout.Sync()
	case "error":
		if errMsg, ok := ev.Payload.(string); ok {
			fmt.Fprintf(os.Stderr, "\n[Error: %s]\n", errMsg)
		}
	case "aborted":
		fmt.Println("\n[Execution Aborted]")
	}
}

func main() {
	hasPrint, opts, parseExitCode := parsePrintFlags(os.Args[1:])
	if hasPrint {
		if parseExitCode != 0 {
			printPrintUsage(os.Stderr)
			os.Exit(parseExitCode)
		}

		cwd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error getting current working directory: %v\n", err)
			os.Exit(1)
		}

		sessionsDir, err := config.SessionsDir()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error getting sessions directory: %v\n", err)
			os.Exit(1)
		}
		mgr := session.NewManager(sessionsDir, nil, nil)
		appBoundary := app.NewApp(mgr, cwd)

		opts.Stdout = os.Stdout
		opts.Stderr = os.Stderr
		opts.Stdin = os.Stdin

		exitCode := app.RunPrint(context.Background(), appBoundary, *opts)
		os.Exit(exitCode)
	}

	if len(os.Args) < 2 || os.Args[1] == "tui" {
		runTUI()
		os.Exit(0)
	}

	cmd := os.Args[1]
	switch cmd {
	case "login":
		loginCmd := flag.NewFlagSet("login", flag.ExitOnError)
		_ = loginCmd.Parse(os.Args[2:])

		ctx := context.Background()
		if err := auth.Login(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "Error logging in: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Login successful.")

	case "whoami":
		whoamiCmd := flag.NewFlagSet("whoami", flag.ExitOnError)
		_ = whoamiCmd.Parse(os.Args[2:])

		ctx := context.Background()
		creds, err := auth.EnsureValid(ctx)
		if err != nil {
			if errors.Is(err, auth.ErrNoCredentials) {
				fmt.Fprintln(os.Stderr, "Not logged in. Please run 'focus login' to authenticate.")
				os.Exit(1)
			}
			if errors.Is(err, auth.ErrNeedsReLogin) {
				fmt.Fprintln(os.Stderr, "Session expired or invalid. Please run 'focus login' to re-authenticate.")
				os.Exit(1)
			}
			fmt.Fprintf(os.Stderr, "Error checking authentication status: %v\n", err)
			os.Exit(1)
		}

		expiryTime := time.Unix(creds.Expires/1000, (creds.Expires%1000)*int64(time.Millisecond))
		fmt.Printf("Account ID: %s\n", creds.AccountID)
		fmt.Printf("Token Valid Until: %s\n", expiryTime.Format(time.RFC3339))
		if creds.IsExpired(time.Now()) {
			fmt.Println("Status: Expired (will refresh on next API call)")
		} else {
			fmt.Println("Status: Authenticated and valid")
		}

	case "chat":
		chatCmd := flag.NewFlagSet("chat", flag.ExitOnError)
		_ = chatCmd.Parse(os.Args[2:])

		args := chatCmd.Args()
		if len(args) < 1 {
			fmt.Fprintln(os.Stderr, "Usage: focus chat <prompt>")
			os.Exit(1)
		}
		prompt := args[0]

		ctx := context.Background()
		creds, err := auth.EnsureValid(ctx)
		if err != nil {
			if errors.Is(err, auth.ErrNoCredentials) {
				fmt.Fprintln(os.Stderr, "Not logged in. Please run 'focus login' to authenticate.")
				os.Exit(1)
			}
			if errors.Is(err, auth.ErrNeedsReLogin) {
				fmt.Fprintln(os.Stderr, "Session expired or invalid. Please run 'focus login' to re-authenticate.")
				os.Exit(1)
			}
			fmt.Fprintf(os.Stderr, "Error checking authentication status: %v\n", err)
			os.Exit(1)
		}

		client := provider.NewCodexClient(creds, nil)
		req := &provider.Request{
			Model: provider.DefaultModel(),
			Messages: []provider.UserMessage{
				{Content: prompt},
			},
		}

		stream, err := client.Stream(ctx, req)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}

		var hasError bool
		for ev := range stream.Events {
			switch ev.Type {
			case provider.EventTextDelta:
				fmt.Print(ev.Delta)
				os.Stdout.Sync()
			case provider.EventError:
				fmt.Fprintf(os.Stderr, "\nError during stream: %v\n", ev.Error)
				hasError = true
			}
		}

		fmt.Println()

		if _, streamErr := stream.Result(); streamErr != nil || hasError {
			os.Exit(1)
		}

	case "agent":
		agentCmd := flag.NewFlagSet("agent", flag.ExitOnError)
		continueFlag := agentCmd.Bool("continue", false, "Continue the most recent session in the current directory")
		resumeID := agentCmd.String("resume", "", "Resume a specific session by ID")
		sessionName := agentCmd.String("session", "", "Open or create a session by name")
		_ = agentCmd.Parse(os.Args[2:])

		args := agentCmd.Args()
		if len(args) < 1 {
			fmt.Fprintln(os.Stderr, "Usage: focus agent [--continue] [--resume <id>] [--session <name>] <prompt>")
			os.Exit(1)
		}
		prompt := args[0]

		ctx := context.Background()
		creds, err := auth.EnsureValid(ctx)
		if err != nil {
			if errors.Is(err, auth.ErrNoCredentials) {
				fmt.Fprintln(os.Stderr, "Not logged in. Please run 'focus login' to authenticate.")
				os.Exit(1)
			}
			if errors.Is(err, auth.ErrNeedsReLogin) {
				fmt.Fprintln(os.Stderr, "Session expired or invalid. Please run 'focus login' to re-authenticate.")
				os.Exit(1)
			}
			fmt.Fprintf(os.Stderr, "Error checking authentication status: %v\n", err)
			os.Exit(1)
		}

		// Initialize active working directory and real OS components
		fs := tools.RealFileSystem{}
		runner := tools.NewRealProcessRunner()
		cwd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error getting current working directory: %v\n", err)
			os.Exit(1)
		}

		// Setup session manager & resolve sessionID
		sessionsDir, err := config.SessionsDir()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error getting sessions directory: %v\n", err)
			os.Exit(1)
		}
		mgr := session.NewManager(sessionsDir, nil, nil)

		var sessionID string
		if *resumeID != "" {
			sessionID = *resumeID
		} else if *continueFlag {
			list, err := mgr.List()
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error listing sessions for continue: %v\n", err)
				os.Exit(1)
			}
			var latest session.IndexSession
			for _, s := range list {
				if s.WorkingDir == cwd {
					if latest.ID == "" || s.UpdatedAt.After(latest.UpdatedAt) {
						latest = s
					}
				}
			}
			if latest.ID == "" {
				fmt.Fprintln(os.Stderr, "Error: no existing session found for the current directory to continue.")
				os.Exit(1)
			}
			sessionID = latest.ID
		} else if *sessionName != "" {
			list, err := mgr.List()
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error listing sessions: %v\n", err)
				os.Exit(1)
			}
			var foundID string
			for _, s := range list {
				if s.Name == *sessionName && s.WorkingDir == cwd {
					foundID = s.ID
					break
				}
			}
			if foundID != "" {
				sessionID = foundID
			} else {
				sessionID, err = mgr.Create(cwd, *sessionName)
				if err != nil {
					fmt.Fprintf(os.Stderr, "Error creating session: %v\n", err)
					os.Exit(1)
				}
			}
		} else {
			sessionID, err = mgr.Create(cwd, "")
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error creating default session: %v\n", err)
				os.Exit(1)
			}
		}

		// Open session store
		store, err := mgr.Open(sessionID)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error opening session store: %v\n", err)
			os.Exit(1)
		}

		pm := tools.NewPathMutex()
		readTool := tools.NewReadTool(fs, cwd)
		writeTool := tools.NewWriteTool(fs, cwd, pm)
		editTool := tools.NewEditTool(fs, cwd, pm)
		bashTool := tools.NewBashTool(fs, runner, cwd)

		registry := tools.NewRegistry(readTool, writeTool, editTool, bashTool)
		promptSource := agent.NewDefaultSystemPromptSource()
		sink := cliEventSink{}

		client := provider.NewCodexClient(creds, nil)
		loopAgent := agent.NewAgent(client, registry, store, promptSource, sink, nil, nil)

		activeBranch := store.ActiveBranchID()
		if activeBranch == "" {
			activeBranch = "main"
		}

		err = loopAgent.Run(ctx, activeBranch, prompt, 25)
		if err != nil {
			fmt.Fprintf(os.Stderr, "\nAgent loop execution error: %v\n", err)
			os.Exit(1)
		}
		fmt.Println()

	case "session":
		sessionCmd := flag.NewFlagSet("session", flag.ExitOnError)
		_ = sessionCmd.Parse(os.Args[2:])
		args := sessionCmd.Args()
		if len(args) < 1 || args[0] != "list" {
			fmt.Fprintln(os.Stderr, "Usage: focus session list")
			os.Exit(1)
		}

		sessionsDir, err := config.SessionsDir()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		mgr := session.NewManager(sessionsDir, nil, nil)
		list, err := mgr.List()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error listing sessions: %v\n", err)
			os.Exit(1)
		}

		for _, s := range list {
			fmt.Printf("%s\t%s\t%s\t%s\n", s.ID, s.Name, s.WorkingDir, s.UpdatedAt.Format(time.RFC3339))
		}

	case "compact":
		compactCmd := flag.NewFlagSet("compact", flag.ExitOnError)
		resumeID := compactCmd.String("resume", "", "Session ID to compact")
		_ = compactCmd.Parse(os.Args[2:])

		args := compactCmd.Args()
		instructions := ""
		if len(args) > 0 {
			instructions = strings.Join(args, " ")
		}

		ctx := context.Background()
		_, err := auth.EnsureValid(ctx)
		if err != nil {
			if errors.Is(err, auth.ErrNoCredentials) {
				fmt.Fprintln(os.Stderr, "Not logged in. Please run 'focus login' to authenticate.")
				os.Exit(1)
			}
			if errors.Is(err, auth.ErrNeedsReLogin) {
				fmt.Fprintln(os.Stderr, "Session expired or invalid. Please run 'focus login' to re-authenticate.")
				os.Exit(1)
			}
			fmt.Fprintf(os.Stderr, "Error checking authentication status: %v\n", err)
			os.Exit(1)
		}

		sessionsDir, err := config.SessionsDir()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error getting sessions directory: %v\n", err)
			os.Exit(1)
		}
		mgr := session.NewManager(sessionsDir, nil, nil)

		cwd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error getting current working directory: %v\n", err)
			os.Exit(1)
		}

		var sessionID string
		if *resumeID != "" {
			sessionID = *resumeID
		} else {
			list, err := mgr.List()
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error listing sessions: %v\n", err)
				os.Exit(1)
			}
			var latest session.IndexSession
			for _, s := range list {
				if s.WorkingDir == cwd {
					if latest.ID == "" || s.UpdatedAt.After(latest.UpdatedAt) {
						latest = s
					}
				}
			}
			if latest.ID == "" {
				fmt.Fprintln(os.Stderr, "Error: no existing session found for the current directory to compact.")
				os.Exit(1)
			}
			sessionID = latest.ID
		}

		appBoundary := app.NewApp(mgr, cwd)
		if err := appBoundary.ResumeSession(sessionID); err != nil {
			fmt.Fprintf(os.Stderr, "Error resuming session %q: %v\n", sessionID, err)
			os.Exit(1)
		}

		if err := appBoundary.Compact(instructions); err != nil {
			fmt.Fprintf(os.Stderr, "Compaction failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Session compaction succeeded.")

	case "auth":
		authCmd := flag.NewFlagSet("auth", flag.ExitOnError)
		_ = authCmd.Parse(os.Args[2:])
		args := authCmd.Args()
		if len(args) < 1 {
			printAuthUsage()
			os.Exit(1)
		}

		subcmd := args[0]
		switch subcmd {
		case "add-key":
			addKeyCmd := flag.NewFlagSet("add-key", flag.ExitOnError)
			providerFlag := addKeyCmd.String("provider", "openai", "API key provider")
			nameFlag := addKeyCmd.String("name", "", "API key label/name (required)")
			modelFlag := addKeyCmd.String("model", "", "Default model ID for fallback")
			_ = addKeyCmd.Parse(args[1:])

			if *nameFlag == "" {
				fmt.Fprintln(os.Stderr, "Error: --name is required")
				fmt.Fprintln(os.Stderr, "Usage: focus auth add-key --provider <p> --name <label> [--model <id>] [key-value]")
				os.Exit(1)
			}

			keyVal := ""
			if addKeyCmd.NArg() > 0 {
				keyVal = addKeyCmd.Arg(0)
			} else {
				stat, _ := os.Stdin.Stat()
				if (stat.Mode() & os.ModeCharDevice) == 0 {
					data, err := io.ReadAll(os.Stdin)
					if err == nil {
						keyVal = strings.TrimSpace(string(data))
					}
				} else {
					fmt.Print("Enter API key: ")
					fmt.Scanln(&keyVal)
					keyVal = strings.TrimSpace(keyVal)
				}
			}

			if keyVal == "" {
				fmt.Fprintln(os.Stderr, "Error: API key value cannot be empty")
				os.Exit(1)
			}

			newKey := &auth.APIKey{
				Label:        *nameFlag,
				Key:          keyVal,
				Provider:     *providerFlag,
				DefaultModel: *modelFlag,
			}

			if err := auth.AddKey(newKey); err != nil {
				fmt.Fprintf(os.Stderr, "Error adding key: %v\n", err)
				os.Exit(1)
			}
			fmt.Printf("API key %q added successfully.\n", *nameFlag)

		case "list":
			listCmd := flag.NewFlagSet("list", flag.ExitOnError)
			_ = listCmd.Parse(args[1:])

			fmt.Println("OAuth Status:")
			creds, err := auth.Load()
			if err != nil {
				if errors.Is(err, auth.ErrNoCredentials) {
					fmt.Println("  Status: Not authenticated")
				} else {
					fmt.Printf("  Status: Error checking status: %v\n", err)
				}
			} else {
				statusStr := "Valid"
				if creds.IsExpired(time.Now()) {
					statusStr = "Expired (will refresh on next API call)"
				}
				fmt.Printf("  Status: Authenticated (Account: %s, Status: %s)\n", creds.AccountID, statusStr)
			}
			fmt.Println()

			fmt.Println("API Keys:")
			keys, err := auth.ListKeys()
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error listing keys: %v\n", err)
				os.Exit(1)
			}

			if len(keys) == 0 {
				fmt.Println("  No API keys registered.")
			} else {
				for _, k := range keys {
					masked := "****"
					if len(k.Key) > 8 {
						masked = k.Key[:4] + "..." + k.Key[len(k.Key)-4:]
					}
					defaultModel := k.DefaultModel
					if defaultModel == "" {
						defaultModel = "(none)"
					}
					fmt.Printf("  Label: %s\n", k.Label)
					fmt.Printf("    Provider:      %s\n", k.Provider)
					fmt.Printf("    Default Model: %s\n", defaultModel)
					fmt.Printf("    Key:           %s\n", masked)
					fmt.Println()
				}
			}

		case "remove-key":
			removeCmd := flag.NewFlagSet("remove-key", flag.ExitOnError)
			_ = removeCmd.Parse(args[1:])
			removeArgs := removeCmd.Args()
			if len(removeArgs) < 1 {
				fmt.Fprintln(os.Stderr, "Error: label is required")
				fmt.Fprintln(os.Stderr, "Usage: focus auth remove-key <label>")
				os.Exit(1)
			}
			label := removeArgs[0]
			if err := auth.RemoveKey(label); err != nil {
				fmt.Fprintf(os.Stderr, "Error removing key: %v\n", err)
				os.Exit(1)
			}
			fmt.Printf("API key %q removed successfully.\n", label)

		default:
			printAuthUsage()
			os.Exit(1)
		}

	case "version", "-version", "--version":
		fmt.Println("focus v0.1.0")

	case "help", "-h", "--help":
		printUsage()

	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", cmd)
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println("focus v0.1.0")
	fmt.Println()
	fmt.Println("Usage:")
	fmt.Println("  focus <command> [arguments]")
	fmt.Println("  focus -p/--print [options] [prompt]")
	fmt.Println()
	fmt.Println("Commands:")
	fmt.Println("  chat      Stream response for a user prompt")
	fmt.Println("  agent     Run a multi-turn agent loop for a user prompt")
	fmt.Println("  session   Manage focus agent sessions")
	fmt.Println("  compact   Compact the history of the active session")
	fmt.Println("  login     Authenticate with OpenAI Codex (browser flow)")
	fmt.Println("  whoami    Report the authenticated account ID and token status")
	fmt.Println("  auth      Manage API keys for fallback authentication")
	fmt.Println("  version   Show version information")
	fmt.Println("  help      Show this help message")
	fmt.Println()
	fmt.Println("Print Options:")
	fmt.Println("  -p, --print           Run in non-interactive print mode")
	fmt.Println("  --output-format       Output format ('text' or 'json', default 'text')")
	fmt.Println("  --resume <id>         Resume a specific session by ID")
	fmt.Println("  --model <name>        Model override")
	fmt.Println("  --effort <level>      Reasoning effort level override")
	fmt.Println("  --max-turns <int>     Maximum number of turn steps (default 25)")
	fmt.Println("  --timeout <duration>  Execution timeout limit (e.g. 5s, 2m)")
	fmt.Println("  --on-exhausted <key>  Fallback API key to use on ChatGPT usage exhaustion")
}

func printAuthUsage() {
	fmt.Println("Usage: focus auth <command> [arguments]")
	fmt.Println()
	fmt.Println("Commands:")
	fmt.Println("  add-key      Add a labeled API key")
	fmt.Println("               Usage: focus auth add-key --provider <p> --name <label> [--model <id>] [key-value]")
	fmt.Println("  list         List all registered and ephemeral API keys, along with OAuth status")
	fmt.Println("  remove-key   Remove a registered API key by label")
	fmt.Println("               Usage: focus auth remove-key <label>")
}

func printPrintUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: focus -p/--print [options] [prompt]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Options:")
	fmt.Fprintln(w, "  -p, --print           Run in non-interactive print mode")
	fmt.Fprintln(w, "  --output-format       Output format ('text' or 'json', default 'text')")
	fmt.Fprintln(w, "  --resume <id>         Resume a specific session by ID")
	fmt.Fprintln(w, "  --model <name>        Model override")
	fmt.Fprintln(w, "  --effort <level>      Reasoning effort level override")
	fmt.Fprintln(w, "  --max-turns <int>     Maximum number of turn steps (default 25)")
	fmt.Fprintln(w, "  --timeout <duration>  Execution timeout limit (e.g. 5s, 2m)")
	fmt.Fprintln(w, "  --on-exhausted <key>  Fallback API key to use on ChatGPT usage exhaustion")
}

func parsePrintFlags(args []string) (bool, *app.RunPrintOptions, int) {
	var hasPrint bool
	for _, arg := range args {
		if arg == "-p" || arg == "--print" || strings.HasPrefix(arg, "-p=") || strings.HasPrefix(arg, "--print=") {
			hasPrint = true
			break
		}
	}
	if !hasPrint {
		return false, nil, 0
	}

	printFlags := flag.NewFlagSet("print", flag.ContinueOnError)
	pBool := printFlags.Bool("p", false, "")
	printBool := printFlags.Bool("print", false, "")
	outputFormat := printFlags.String("output-format", "text", "")
	resume := printFlags.String("resume", "", "")
	model := printFlags.String("model", "", "")
	effort := printFlags.String("effort", "", "")
	maxTurns := printFlags.Int("max-turns", 25, "")
	timeout := printFlags.Duration("timeout", 0, "")
	onExhausted := printFlags.String("on-exhausted", "", "")

	err := printFlags.Parse(args)
	if err != nil {
		return true, nil, 2
	}

	prompt := ""
	if printFlags.NArg() > 0 {
		prompt = printFlags.Arg(0)
	}

	opts := &app.RunPrintOptions{
		Prompt:         prompt,
		OutputFormat:   *outputFormat,
		ResumeID:       *resume,
		Model:          *model,
		Effort:         *effort,
		MaxTurns:       *maxTurns,
		Timeout:        *timeout,
		OnExhaustedKey: *onExhausted,
	}
	_ = pBool
	_ = printBool

	return true, opts, 0
}

func runTUI() {
	ctx := context.Background()
	_, err := auth.EnsureValid(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Not authenticated. Run focus login, then restart.")
		os.Exit(1)
	}

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error getting current working directory: %v\n", err)
		os.Exit(1)
	}

	sessionsDir, err := config.SessionsDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error getting sessions directory: %v\n", err)
		os.Exit(1)
	}
	mgr := session.NewManager(sessionsDir, nil, nil)

	list, err := mgr.List()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error listing sessions: %v\n", err)
		os.Exit(1)
	}
	var latest session.IndexSession
	for _, s := range list {
		if s.WorkingDir == cwd {
			if latest.ID == "" || s.UpdatedAt.After(latest.UpdatedAt) {
				latest = s
			}
		}
	}

	var sessionID string
	if latest.ID != "" {
		sessionID = latest.ID
	} else {
		sessionID, err = mgr.Create(cwd, "")
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error creating default session: %v\n", err)
			os.Exit(1)
		}
	}

	appBoundary := app.NewApp(mgr, cwd)
	if err := appBoundary.ResumeSession(sessionID); err != nil {
		fmt.Fprintf(os.Stderr, "Error resuming session: %v\n", err)
		os.Exit(1)
	}

	tuiModel := tui.NewModel(appBoundary)
	p := tea.NewProgram(tuiModel, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error running TUI: %v\n", err)
		os.Exit(1)
	}
}
