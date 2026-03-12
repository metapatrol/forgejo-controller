package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show platform-operator status",
	Long:  "Connect to platform-operator and display its current status.",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Println("status: not yet implemented")
	},
}

func init() {
	rootCmd.AddCommand(statusCmd)
}
