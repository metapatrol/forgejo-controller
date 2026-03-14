package cmd

import (
	"fmt"
	"os"
	"strings"

	"forgejo.metapatrol.local/platform/platform-operator/cmd/platformctl/client"
	"github.com/spf13/cobra"
)

// apiURL is the platform-operator API base URL, populated from --api-url flag or PLATFORM_API_URL env.
var apiURL string

// currentAuthToken holds the resolved Bearer token for the current session.
// It is set by PersistentPreRunE and used by newPlatformClient.
// Static API key takes priority over OAuth client credentials.
var currentAuthToken string

// globalOAuthCfg is set when OAuth Client Credentials are configured.
// It is used by newPlatformClient to wire a token-refresh callback into the HTTP client.
var globalOAuthCfg *oauthConfig

var rootCmd = &cobra.Command{
	Use:   "platformctl",
	Short: "CLI for platform-operator",
	Long:  "platformctl is the command-line interface for interacting with platform-operator.",
}

// Execute runs the root command.
func Execute() error {
	return rootCmd.Execute()
}

func init() {
	defaultURL := "http://localhost:8090"
	if envURL := os.Getenv("PLATFORM_API_URL"); envURL != "" {
		defaultURL = envURL
	}

	rootCmd.PersistentFlags().StringVar(&apiURL, "api-url", defaultURL,
		"Base URL of the platform-operator API (env: PLATFORM_API_URL)")

	// Auth flags — all optional; backward compatible (no auth = no header).
	rootCmd.PersistentFlags().String("api-key", "",
		"API key for Bearer auth (env: PLATFORM_API_KEY)")
	rootCmd.PersistentFlags().String("client-id", "",
		"OAuth client ID (env: PLATFORM_OAUTH_CLIENT_ID)")
	rootCmd.PersistentFlags().String("client-secret", "",
		"OAuth client secret (env: PLATFORM_OAUTH_CLIENT_SECRET)")
	rootCmd.PersistentFlags().String("token-url", "",
		"OAuth token endpoint URL (env: PLATFORM_OAUTH_TOKEN_URL)")
	rootCmd.PersistentFlags().String("oauth-scopes", "",
		"Comma-separated OAuth scopes (env: PLATFORM_OAUTH_SCOPES)")

	// PersistentPreRunE resolves auth credentials before any subcommand runs.
	rootCmd.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		// Static API key has highest priority.
		if key := flagOrEnv(cmd, "api-key", "PLATFORM_API_KEY"); key != "" {
			currentAuthToken = key
			return nil
		}

		// OAuth Client Credentials — require all three mandatory fields.
		clientID := flagOrEnv(cmd, "client-id", "PLATFORM_OAUTH_CLIENT_ID")
		clientSecret := flagOrEnv(cmd, "client-secret", "PLATFORM_OAUTH_CLIENT_SECRET")
		tokenURL := flagOrEnv(cmd, "token-url", "PLATFORM_OAUTH_TOKEN_URL")
		scopesStr := flagOrEnv(cmd, "oauth-scopes", "PLATFORM_OAUTH_SCOPES")

		if clientID == "" || clientSecret == "" || tokenURL == "" {
			// OAuth not configured — proceed without auth (backward compatible).
			return nil
		}

		var scopes []string
		if scopesStr != "" {
			scopes = strings.Split(scopesStr, ",")
			for i := range scopes {
				scopes[i] = strings.TrimSpace(scopes[i])
			}
		}

		cfg := oauthConfig{
			ClientID:     clientID,
			ClientSecret: clientSecret,
			TokenURL:     tokenURL,
			Scopes:       scopes,
		}

		token, err := fetchToken(cmd.Context(), cfg)
		if err != nil {
			return fmt.Errorf("oauth: %w", err)
		}
		currentAuthToken = token
		globalOAuthCfg = &cfg
		return nil
	}

	rootCmd.AddCommand(completionCmd)
	rootCmd.AddCommand(getCmd)
	rootCmd.AddCommand(updateCmd())
}

// newPlatformClient creates a Client pre-configured with the current auth token.
// When OAuth is configured, OnUnauthorized is wired to refresh the token on 401.
func newPlatformClient() *client.Client {
	c := client.NewClient(apiURL)
	c.SetAuthToken(currentAuthToken)

	if globalOAuthCfg != nil {
		cfg := *globalOAuthCfg // capture by value for the closure
		c.OnUnauthorized = func() (string, error) {
			// rootCmd context is gone here in tests; use Background as fallback.
			token, err := fetchToken(rootCmd.Context(), cfg)
			if err != nil {
				return "", err
			}
			currentAuthToken = token
			return token, nil
		}
	}
	return c
}

// flagOrEnv returns the value of the named persistent flag (if explicitly set),
// otherwise falls back to the given environment variable.
func flagOrEnv(cmd *cobra.Command, flagName, envName string) string {
	// Check the flag on the current command first.
	if f := cmd.Flags().Lookup(flagName); f != nil && f.Changed {
		return f.Value.String()
	}
	// Then check persistent flags on the root command.
	if f := cmd.Root().PersistentFlags().Lookup(flagName); f != nil && f.Changed {
		return f.Value.String()
	}
	return os.Getenv(envName)
}
