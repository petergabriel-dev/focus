package auth

import (
	"encoding/hex"
	"regexp"
	"testing"
)

func TestDeriveChallengeRFCVector(t *testing.T) {
	// RFC 7636 Appendix B test vector
	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	expectedChallenge := "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"

	gotChallenge := DeriveChallenge(verifier)
	if gotChallenge != expectedChallenge {
		t.Errorf("DeriveChallenge() = %q, want RFC vector challenge %q", gotChallenge, expectedChallenge)
	}
}

func TestGeneratePKCE(t *testing.T) {
	pkce, err := GeneratePKCE()
	if err != nil {
		t.Fatalf("GeneratePKCE failed: %v", err)
	}

	// 32 random bytes base64url encoded with raw encoding (no padding)
	// 32 bytes -> 32 * 8 = 256 bits. Base64 encoding takes 6 bits per char.
	// 256 / 6 = 42.66 -> ceiling is 43 characters.
	if len(pkce.Verifier) != 43 {
		t.Errorf("expected verifier length 43, got %d (value: %q)", len(pkce.Verifier), pkce.Verifier)
	}

	// Verify URL-safe base64 characters only
	base64URLRegex := regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	if !base64URLRegex.MatchString(pkce.Verifier) {
		t.Errorf("verifier %q contains invalid base64url characters", pkce.Verifier)
	}

	if !base64URLRegex.MatchString(pkce.Challenge) {
		t.Errorf("challenge %q contains invalid base64url characters", pkce.Challenge)
	}

	// Assert that deriving a challenge from the generated verifier yields the same challenge
	derived := DeriveChallenge(pkce.Verifier)
	if derived != pkce.Challenge {
		t.Errorf("derived challenge %q does not match generated challenge %q", derived, pkce.Challenge)
	}
}

func TestGenerateState(t *testing.T) {
	state, err := GenerateState()
	if err != nil {
		t.Fatalf("GenerateState failed: %v", err)
	}

	// 16 bytes hex-encoded should be 32 characters
	if len(state) != 32 {
		t.Errorf("expected state length 32, got %d (value: %q)", len(state), state)
	}

	// Verify that state is a valid hex string
	if _, err := hex.DecodeString(state); err != nil {
		t.Errorf("state %q is not a valid hex string: %v", state, err)
	}
}
