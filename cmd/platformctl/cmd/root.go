package cmd

import (
	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:   "platformctl",
	Short: "CLI for platform-operator",
	Long:  "platformctl is the command-line interface for interacting with platform-operator.",
}

func Execute() error {
	return rootCmd.Execute()
}

func init() {
	rootCmd.AddCommand(completionCmd)
}
