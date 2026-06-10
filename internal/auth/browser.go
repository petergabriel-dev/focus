package auth

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"runtime"
)

type callbackResult struct {
	code string
	err  error
}

// makeCallbackHandler returns the http.HandlerFunc to handle the local server callback.
func makeCallbackHandler(state string, resultChan chan callbackResult) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		reqState := r.URL.Query().Get("state")
		reqCode := r.URL.Query().Get("code")

		if reqState == "" || reqState != state {
			http.Error(w, "State mismatch or missing state parameter. Authentication failed.", http.StatusBadRequest)
			select {
			case resultChan <- callbackResult{err: errors.New("state mismatch or missing state parameter")}:
			default:
			}
			return
		}

		if reqCode == "" {
			http.Error(w, "Missing code parameter. Authentication failed.", http.StatusBadRequest)
			select {
			case resultChan <- callbackResult{err: errors.New("missing code parameter")}:
			default:
			}
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`
			<!DOCTYPE html>
			<html>
			<head>
				<title>Focus Login Successful</title>
				<style>
					body {
						font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Helvetica, Arial, sans-serif;
						background-color: #0f172a;
						color: #f1f5f9;
						display: flex;
						flex-direction: column;
						align-items: center;
						justify-content: center;
						height: 100vh;
						margin: 0;
					}
					.container {
						text-align: center;
						padding: 2rem;
						background-color: #1e293b;
						border-radius: 8px;
						box-shadow: 0 4px 6px -1px rgba(0, 0, 0, 0.1), 0 2px 4px -1px rgba(0, 0, 0, 0.06);
					}
					h1 { color: #10b981; margin-top: 0; }
					p { color: #94a3b8; }
				</style>
			</head>
			<body>
				<div class="container">
					<h1>Login Successful!</h1>
					<p>You have successfully authenticated with OpenAI Codex. You can now close this tab and return to your terminal.</p>
				</div>
			</body>
			</html>
		`))

		select {
		case resultChan <- callbackResult{code: reqCode}:
		default:
		}
	}
}

// openBrowser opens the specified URL in the default system browser.
func openBrowser(urlStr string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", urlStr)
	case "linux":
		cmd = exec.Command("xdg-open", urlStr)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", urlStr)
	default:
		return errors.New("unsupported platform")
	}
	return cmd.Start()
}

// Login runs the browser-based PKCE OAuth flow, launches a temporary local server,
// exchanges the auth code, and persists the retrieved credentials.
func Login(ctx context.Context) error {
	state, err := GenerateState()
	if err != nil {
		return fmt.Errorf("generate state: %w", err)
	}

	pkce, err := GeneratePKCE()
	if err != nil {
		return fmt.Errorf("generate PKCE: %w", err)
	}

	authURL := BuildAuthorizeURL(state, pkce.Challenge)

	// Bind to 127.0.0.1:1455 to fail fast if port is in use
	listener, err := net.Listen("tcp", "127.0.0.1:1455")
	if err != nil {
		return fmt.Errorf("cannot start callback server: port 1455 is in use. Please ensure no other instance of Focus is running. Error: %w", err)
	}
	defer listener.Close()

	resultChan := make(chan callbackResult, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/auth/callback", makeCallbackHandler(state, resultChan))

	server := &http.Server{
		Handler: mux,
	}

	serverErrChan := make(chan error, 1)
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrChan <- err
		}
	}()

	fmt.Printf("Opening your browser to authenticate...\n")
	fmt.Printf("If the browser does not open automatically, please open the following URL in your browser:\n\n%s\n\n", authURL)

	// Open the system browser. Launch failures are treated as non-fatal.
	_ = openBrowser(authURL)

	var code string
	select {
	case res := <-resultChan:
		if res.err != nil {
			_ = server.Shutdown(context.Background())
			return fmt.Errorf("callback validation: %w", res.err)
		}
		code = res.code
	case err := <-serverErrChan:
		_ = server.Shutdown(context.Background())
		return fmt.Errorf("callback server error: %w", err)
	case <-ctx.Done():
		_ = server.Shutdown(context.Background())
		return ctx.Err()
	}

	// Shut down the server deterministically
	_ = server.Shutdown(context.Background())

	// Exchange authorization code for credentials
	creds, err := ExchangeCode(ctx, code, pkce.Verifier)
	if err != nil {
		return fmt.Errorf("exchange authorization code: %w", err)
	}

	// Save credentials to filesystem
	if err := Save(creds); err != nil {
		return fmt.Errorf("save credentials: %w", err)
	}

	return nil
}
