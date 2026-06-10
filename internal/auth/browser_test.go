package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCallbackHandler(t *testing.T) {
	tests := []struct {
		name         string
		setupURL     string
		state        string
		expectStatus int
		expectCode   string
		expectErr    bool
	}{
		{
			name:         "successful callback",
			setupURL:     "http://localhost:1455/auth/callback?state=my-state&code=my-code",
			state:        "my-state",
			expectStatus: http.StatusOK,
			expectCode:   "my-code",
			expectErr:    false,
		},
		{
			name:         "state mismatch",
			setupURL:     "http://localhost:1455/auth/callback?state=wrong-state&code=my-code",
			state:        "my-state",
			expectStatus: http.StatusBadRequest,
			expectErr:    true,
		},
		{
			name:         "missing state",
			setupURL:     "http://localhost:1455/auth/callback?code=my-code",
			state:        "my-state",
			expectStatus: http.StatusBadRequest,
			expectErr:    true,
		},
		{
			name:         "missing code",
			setupURL:     "http://localhost:1455/auth/callback?state=my-state",
			state:        "my-state",
			expectStatus: http.StatusBadRequest,
			expectErr:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resultChan := make(chan callbackResult, 1)
			handler := makeCallbackHandler(tt.state, resultChan)

			req := httptest.NewRequest("GET", tt.setupURL, nil)
			w := httptest.NewRecorder()

			handler.ServeHTTP(w, req)

			if w.Code != tt.expectStatus {
				t.Errorf("expected HTTP status %d, got %d", tt.expectStatus, w.Code)
			}

			select {
			case res := <-resultChan:
				if tt.expectErr && res.err == nil {
					t.Error("expected error from handler, got nil")
				}
				if !tt.expectErr && res.err != nil {
					t.Errorf("unexpected error from handler: %v", res.err)
				}
				if res.code != tt.expectCode {
					t.Errorf("expected code %q, got %q", tt.expectCode, res.code)
				}
			default:
				t.Fatal("expected result to be sent on channel, but channel was empty")
			}
		})
	}
}
