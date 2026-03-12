package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

var (
	version = "dev"
	commit  = "unknown"
	builtAt = "unknown"
)

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print version information",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Printf("platformctl %s (commit: %s, built: %s)\n", version, commit, builtAt)
	},
}

func init() {
	rootCmd.AddCommand(versionCmd)
}
