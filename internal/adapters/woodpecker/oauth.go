// Package woodpecker provides an adapter for managing Woodpecker CI repository registration.
package woodpecker

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
)

// ObtainUserToken performs a headless Woodpecker OAuth flow using the user's
// Forgejo credentials (username + password). It returns the Woodpecker API token.
//
// Flow:
//  1. GET <woodpecker>/authorize?forge_id=<id>  → redirects to Forgejo OAuth URL
//  2. Follow redirect to Forgejo, authenticate via application/x-www-form-urlencoded login
//  3. Forgejo redirects back to Woodpecker with ?code=&state=
//  4. Follow redirect to Woodpecker callback → sets session cookie
//  5. POST <woodpecker>/api/user/token → returns Woodpecker JWT token
func ObtainUserToken(_ context.Context, woodpeckerServer, forgejoUsername, forgejoPassword string, skipTLS bool) (string, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return "", fmt.Errorf("creating cookie jar: %w", err)
	}

	transport := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: skipTLS}, //nolint:gosec
	}
	client := &http.Client{
		Jar:       jar,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			// Allow up to 10 redirects.
			if len(via) >= 10 {
				return fmt.Errorf("too many redirects")
			}
			return nil
		},
	}

	// Step 1: initiate OAuth flow — follow redirects through Forgejo login.
	authURL := fmt.Sprintf("%s/authorize?forge_id=1", woodpeckerServer)
	resp, err := client.Get(authURL)
	if err != nil {
		return "", fmt.Errorf("initiating woodpecker oauth: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	finalURL := resp.Request.URL.String()

	// If we ended up on a Forgejo page (not back at Woodpecker), we need to log in.
	if strings.Contains(finalURL, "/login/oauth/authorize") || strings.Contains(finalURL, "forgejo") {
		// Extract the authorize URL so we can post credentials.
		// Forgejo's OAuth authorize endpoint: POST with user_login + password + _csrf.
		body, _ := io.ReadAll(resp.Body)
		csrfToken := extractCSRF(string(body))

		// POST login form to Forgejo.
		forgejoBase := resp.Request.URL.Scheme + "://" + resp.Request.URL.Host
		loginURL := forgejoBase + "/user/login"

		form := url.Values{
			"_csrf":      {csrfToken},
			"user_name":  {forgejoUsername},
			"password":   {forgejoPassword},
		}

		loginResp, err := client.PostForm(loginURL, form)
		if err != nil {
			return "", fmt.Errorf("forgejo login post: %w", err)
		}
		defer func() { _ = loginResp.Body.Close() }()

		// Now we should be logged into Forgejo. Re-visit the OAuth authorize endpoint.
		oauthResp, err := client.Get(finalURL)
		if err != nil {
			return "", fmt.Errorf("re-visiting oauth authorize: %w", err)
		}
		defer func() { _ = oauthResp.Body.Close() }()

		// Check if we need to approve the OAuth app.
		oauthBody, _ := io.ReadAll(oauthResp.Body)
		if strings.Contains(string(oauthBody), "authorize") && strings.Contains(string(oauthBody), "grant") {
			// Submit the approval form.
			approveCSRF := extractCSRF(string(oauthBody))
			approveURL := oauthResp.Request.URL.String()
			approveForm := url.Values{
				"_csrf":  {approveCSRF},
				"nonce":  {extractNonce(string(oauthBody))},
			}
			approveResp, err := client.PostForm(approveURL, approveForm)
			if err != nil {
				return "", fmt.Errorf("approving oauth app: %w", err)
			}
			defer func() { _ = approveResp.Body.Close() }()
		}
	}

	// At this point the cookie jar should have the Woodpecker session cookie.
	// Step 5: request a Woodpecker API token.
	tokenURL := fmt.Sprintf("%s/api/user/token", woodpeckerServer)
	tokenResp, err := client.Post(tokenURL, "application/json", nil)
	if err != nil {
		return "", fmt.Errorf("requesting woodpecker token: %w", err)
	}
	defer func() { _ = tokenResp.Body.Close() }()

	if tokenResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(tokenResp.Body)
		return "", fmt.Errorf("woodpecker token endpoint returned %d: %s", tokenResp.StatusCode, string(body))
	}

	tokenBytes, err := io.ReadAll(tokenResp.Body)
	if err != nil {
		return "", fmt.Errorf("reading woodpecker token: %w", err)
	}

	token := strings.TrimSpace(string(tokenBytes))
	if token == "" {
		return "", fmt.Errorf("woodpecker returned empty token")
	}
	return token, nil
}

// extractCSRF extracts the _csrf hidden field value from an HTML body.
func extractCSRF(body string) string {
	const needle = `name="_csrf" value="`
	idx := strings.Index(body, needle)
	if idx < 0 {
		return ""
	}
	start := idx + len(needle)
	end := strings.Index(body[start:], `"`)
	if end < 0 {
		return ""
	}
	return body[start : start+end]
}

// extractNonce extracts a nonce field from an HTML body (Forgejo OAuth approval).
func extractNonce(body string) string {
	const needle = `name="nonce" value="`
	idx := strings.Index(body, needle)
	if idx < 0 {
		return ""
	}
	start := idx + len(needle)
	end := strings.Index(body[start:], `"`)
	if end < 0 {
		return ""
	}
	return body[start : start+end]
}
