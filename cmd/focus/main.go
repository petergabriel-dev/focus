package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/petergabriel-dev/focus/internal/auth"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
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
	fmt.Println()
	fmt.Println("Commands:")
	fmt.Println("  login     Authenticate with OpenAI Codex (browser flow)")
	fmt.Println("  whoami    Report the authenticated account ID and token status")
	fmt.Println("  version   Show version information")
	fmt.Println("  help      Show this help message")
}
