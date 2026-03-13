package cmd

import (
	"fmt"
	"io"
	"time"

	api "forgejo.metapatrol.local/platform/platform-operator/api"
	"forgejo.metapatrol.local/platform/platform-operator/cmd/platformctl/client"
	"github.com/spf13/cobra"
)

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show platform-operator status",
	Long:  "Connect to platform-operator and display operator health and adapter connection status.",
	RunE:  runStatus,
}

func init() {
	rootCmd.AddCommand(statusCmd)
}

func runStatus(cmd *cobra.Command, _ []string) error {
	c := client.NewClient(apiURL)
	platforms, err := c.ListPlatforms(cmd.Context())
	if err != nil {
		return fmt.Errorf("listing platforms: %w", err)
	}

	out := cmd.OutOrStdout()

	if len(platforms) == 0 {
		_, _ = fmt.Fprintln(out, "No Platform resource found. Is platform-operator deployed?")
		return nil
	}

	for i, p := range platforms {
		if i > 0 {
			_, _ = fmt.Fprintln(out)
		}
		printPlatformStatus(out, &p)
	}
	return nil
}

// printPlatformStatus writes a human-readable status block for a Platform.
func printPlatformStatus(w io.Writer, p *api.Platform) {
	phase := "<unknown>"
	lastSynced := ""

	if p.Status != nil {
		if p.Status.Phase != nil {
			phase = string(*p.Status.Phase)
		}
		if p.Status.LastSyncedAt != nil && !p.Status.LastSyncedAt.IsZero() {
			lastSynced = p.Status.LastSyncedAt.Format(time.RFC3339)
		}
	}

	_, _ = fmt.Fprintf(w, "Platform:    %s\n", p.Name)
	_, _ = fmt.Fprintf(w, "Phase:       %s\n", phase)
	if lastSynced != "" {
		_, _ = fmt.Fprintf(w, "Last Synced: %s\n", lastSynced)
	}

	_, _ = fmt.Fprintln(w, "Adapters:")
	printAdapterLine(w, "Forgejo", p.Spec.Forgejo)
	printAdapterLine(w, "Woodpecker", p.Spec.Woodpecker)
	printAdapterLine(w, "Mattermost", p.Spec.Mattermost)
}

// printAdapterLine writes a single adapter status line.
// Since the API exposes only the overall Platform phase (no per-adapter health),
// we report configured/not configured based on whether a URL is present.
func printAdapterLine(w io.Writer, name string, cfg api.ServiceConfig) {
	if cfg.Url == "" {
		_, _ = fmt.Fprintf(w, "  %-12s ✗ not configured\n", name)
		return
	}
	_, _ = fmt.Fprintf(w, "  %-12s ✓ configured  (%s)\n", name, cfg.Url)
}
