package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// oauthConfig holds OAuth Client Credentials configuration.
type oauthConfig struct {
	ClientID     string
	ClientSecret string
	TokenURL     string
	Scopes       []string // optional
}

// tokenResponse is the OAuth2 token endpoint response.
type tokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
}

const (
	oauthRetries      = 3
	oauthInitialDelay = 500 * time.Millisecond
	oauthMaxDelay     = 10 * time.Second
)

// fetchToken fetches an OAuth2 Client Credentials token.
// Retries on 5xx / network errors (up to oauthRetries times with exponential back-off).
// Hard-fails immediately on 4xx (wrong credentials — no point retrying).
func fetchToken(ctx context.Context, cfg oauthConfig) (string, error) {
	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	form.Set("client_id", cfg.ClientID)
	form.Set("client_secret", cfg.ClientSecret)
	if len(cfg.Scopes) > 0 {
		form.Set("scope", strings.Join(cfg.Scopes, " "))
	}

	delay := oauthInitialDelay

	for attempt := 0; attempt <= oauthRetries; attempt++ {
		tok, err := doTokenRequest(ctx, cfg.TokenURL, form)
		if err == nil {
			return tok, nil
		}

		// Permanent error (4xx, decode failure) — stop immediately.
		var permErr *permanentError
		if asPermanent(err, &permErr) {
			return "", fmt.Errorf("fetch oauth token: %w", permErr.cause)
		}

		// Last attempt reached — return the transient error.
		if attempt == oauthRetries {
			return "", fmt.Errorf("fetch oauth token: %w", err)
		}

		// Back off before next attempt, capped at oauthMaxDelay.
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("fetch oauth token: context cancelled: %w", ctx.Err())
		case <-time.After(delay):
		}
		delay *= 2
		if delay > oauthMaxDelay {
			delay = oauthMaxDelay
		}
	}

	// Unreachable — loop always returns inside.
	return "", fmt.Errorf("fetch oauth token: exhausted retries")
}

// doTokenRequest executes a single token-endpoint POST.
// Returns a *permanentError for 4xx responses (not retryable).
// Returns a plain error for network problems and 5xx responses (retryable).
func doTokenRequest(ctx context.Context, tokenURL string, form url.Values) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL,
		strings.NewReader(form.Encode()))
	if err != nil {
		return "", &permanentError{cause: fmt.Errorf("build token request: %w", err)}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		// Network error — retryable.
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 400 && resp.StatusCode < 500 {
		// 4xx — not retryable (bad credentials, unsupported grant, etc.).
		return "", &permanentError{
			cause: fmt.Errorf("token endpoint returned %d (client error — check credentials)", resp.StatusCode),
		}
	}
	if resp.StatusCode != http.StatusOK {
		// 5xx or unexpected — retryable.
		return "", fmt.Errorf("token endpoint returned %d", resp.StatusCode)
	}

	var tok tokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&tok); err != nil {
		return "", &permanentError{cause: fmt.Errorf("decode token response: %w", err)}
	}
	if tok.AccessToken == "" {
		return "", &permanentError{cause: fmt.Errorf("token endpoint returned empty access_token")}
	}

	return tok.AccessToken, nil
}

// permanentError wraps an error that should not be retried.
type permanentError struct {
	cause error
}

func (e *permanentError) Error() string { return e.cause.Error() }
func (e *permanentError) Unwrap() error { return e.cause }

// asPermanent sets *target to e if err is (or wraps) a *permanentError.
func asPermanent(err error, target **permanentError) bool {
	if pe, ok := err.(*permanentError); ok { //nolint:errorlint
		*target = pe
		return true
	}
	return false
}
