package auth

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrNeedsReLogin is returned when credentials could not be refreshed and the user must log in again.
var ErrNeedsReLogin = errors.New("authentication credentials expired or invalid; please log in again using 'focus login'")

// EnsureValid loads the saved credentials, checks if they are expired,
// refreshes them if necessary, persists the refreshed credentials,
// and returns them.
//
// If no credentials exist, it returns ErrNoCredentials.
// If the refresh fails, it returns a wrapped ErrNeedsReLogin error.
func EnsureValid(ctx context.Context) (*Credentials, error) {
	creds, err := Load()
	if err != nil {
		return nil, err // Returns ErrNoCredentials if not found
	}

	if !creds.IsExpired(time.Now()) {
		return creds, nil
	}

	// Credentials are expired, attempt refresh
	refreshed, err := RefreshCredentials(ctx, creds.Refresh)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNeedsReLogin, err)
	}

	// Save the refreshed credentials back to disk
	if err := Save(refreshed); err != nil {
		return nil, fmt.Errorf("failed to save refreshed credentials: %w", err)
	}

	return refreshed, nil
}
