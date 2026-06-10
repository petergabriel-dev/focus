package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	OAuthBaseURL = "https://auth.openai.com"
	AuthorizeURL = "https://auth.openai.com/oauth/authorize"
	ClientID     = "app_EMoamEEZ73f0CkXaXp7hrann"
	RedirectURI  = "http://localhost:1455/auth/callback"
	Scope        = "openid profile email offline_access"
	JWTClaimPath = "https://api.openai.com/auth"
	// ChatGPTAccountID is the claim key for ChatGPT account ID.
	ChatGPTAccountID = "chatgpt_account_id"
)

// TokenURL is the endpoint used to exchange or refresh OAuth tokens.
// It is a variable to support mocking in unit tests.
var TokenURL = "https://auth.openai.com/oauth/token"

// BuildAuthorizeURL constructs the OAuth authorize redirect URL with all required query parameters.
func BuildAuthorizeURL(state, challenge string) string {
	u, err := url.Parse(AuthorizeURL)
	if err != nil {
		panic(err) // AuthorizeURL is a constant, this won't fail
	}

	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", ClientID)
	q.Set("redirect_uri", RedirectURI)
	q.Set("scope", Scope)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	q.Set("state", state)
	q.Set("id_token_add_organizations", "true")
	q.Set("codex_cli_simplified_flow", "true")
	q.Set("originator", "pi")

	u.RawQuery = q.Encode()
	return u.String()
}

// ExchangeCode exchanges an authorization code for credentials.
func ExchangeCode(ctx context.Context, code, verifier string) (*Credentials, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("client_id", ClientID)
	form.Set("code", code)
	form.Set("code_verifier", verifier)
	form.Set("redirect_uri", RedirectURI)

	return postToken(ctx, form)
}

// RefreshCredentials refreshes credentials using a refresh token.
func RefreshCredentials(ctx context.Context, refreshToken string) (*Credentials, error) {
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	form.Set("client_id", ClientID)

	creds, err := postToken(ctx, form)
	if err != nil {
		return nil, err
	}

	// Retain the old refresh token if a new one was not returned
	if creds.Refresh == "" {
		creds.Refresh = refreshToken
	}

	return creds, nil
}

func postToken(ctx context.Context, form url.Values) (*Credentials, error) {
	// Ensure context timeout
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(ctx, "POST", TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("create token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("token request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		// Read error response without leaking the request body
		var oauthErr struct {
			Error            string `json:"error"`
			ErrorDescription string `json:"error_description"`
		}

		bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if readErr == nil {
			_ = json.Unmarshal(bodyBytes, &oauthErr)
		}

		if oauthErr.Error != "" {
			return nil, fmt.Errorf("oauth error: %s (description: %s, HTTP %d)", oauthErr.Error, oauthErr.ErrorDescription, resp.StatusCode)
		}
		return nil, fmt.Errorf("token request failed with status code %d", resp.StatusCode)
	}

	var tokenResp struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		return nil, fmt.Errorf("decode token response: %w", err)
	}

	if tokenResp.AccessToken == "" {
		return nil, errors.New("empty access token in response")
	}

	// Extract account ID from access token JWT
	accountID, err := ExtractAccountID(tokenResp.AccessToken)
	if err != nil {
		return nil, fmt.Errorf("extract account ID: %w", err)
	}

	nowMs := time.Now().UnixNano() / int64(time.Millisecond)
	expiresMs := nowMs + tokenResp.ExpiresIn*1000

	return &Credentials{
		Access:    tokenResp.AccessToken,
		Refresh:   tokenResp.RefreshToken,
		Expires:   expiresMs,
		AccountID: accountID,
	}, nil
}

// ExtractAccountID extracts the chatgpt_account_id from the access-token JWT.
// It returns an error if the claim is missing or malformed.
func ExtractAccountID(accessToken string) (string, error) {
	parts := strings.Split(accessToken, ".")
	if len(parts) < 2 {
		return "", errors.New("invalid token format: expected at least 2 segments")
	}

	payloadSegment := parts[1]
	decodedBytes, err := base64.RawURLEncoding.DecodeString(payloadSegment)
	if err != nil {
		return "", fmt.Errorf("decode token payload: %w", err)
	}

	var payload map[string]interface{}
	if err := json.Unmarshal(decodedBytes, &payload); err != nil {
		return "", fmt.Errorf("unmarshal token payload: %w", err)
	}

	claimObj, ok := payload[JWTClaimPath]
	if !ok {
		return "", fmt.Errorf("missing claim %q", JWTClaimPath)
	}

	claimMap, ok := claimObj.(map[string]interface{})
	if !ok {
		return "", fmt.Errorf("claim %q is not a JSON object", JWTClaimPath)
	}

	accountIDObj, ok := claimMap[ChatGPTAccountID]
	if !ok {
		return "", fmt.Errorf("missing %q in auth claim", ChatGPTAccountID)
	}

	accountID, ok := accountIDObj.(string)
	if !ok || accountID == "" {
		return "", fmt.Errorf("invalid %q value", ChatGPTAccountID)
	}

	return accountID, nil
}
