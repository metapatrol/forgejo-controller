package cmd

import (
	"os"

	"github.com/spf13/cobra"
)

// apiURL is the platform-operator API base URL, populated from --api-url flag or PLATFORM_API_URL env.
var apiURL string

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

	rootCmd.AddCommand(completionCmd)
	rootCmd.AddCommand(getCmd)
}
