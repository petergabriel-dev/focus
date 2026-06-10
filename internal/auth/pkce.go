package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
)

// PKCE holds a generated code verifier and its corresponding challenge.
type PKCE struct {
	Verifier  string
	Challenge string
}

// GeneratePKCE generates a cryptographically secure PKCE verifier (from 32 random bytes)
// and its derived SHA-256 S256 challenge (raw URL-safe base64 encoded).
func GeneratePKCE() (*PKCE, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return nil, fmt.Errorf("generate random bytes for PKCE verifier: %w", err)
	}

	verifier := base64.RawURLEncoding.EncodeToString(bytes)

	// Compute S256 challenge: SHA-256 hash of the verifier string, then raw URL-safe base64 encoded.
	challenge := DeriveChallenge(verifier)

	return &PKCE{
		Verifier:  verifier,
		Challenge: challenge,
	}, nil
}

// DeriveChallenge computes the S256 challenge for a given code verifier.
func DeriveChallenge(verifier string) string {
	hash := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(hash[:])
}

// GenerateState generates 16 cryptographically secure random bytes encoded as a hex string.
func GenerateState() (string, error) {
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		return "", fmt.Errorf("generate random bytes for state: %w", err)
	}
	return hex.EncodeToString(bytes), nil
}
