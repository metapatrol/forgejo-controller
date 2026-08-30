package cmd

import (
	"fmt"
	"io"
	"time"

	api "forgejo.metapatrol.local/platform/forge-operator/api"
	"forgejo.metapatrol.local/platform/forge-operator/cmd/forgectl/client"
	"github.com/spf13/cobra"
)

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show forge-operator status",
	Long:  "Connect to forge-operator and display operator health and adapter connection status.",
	RunE:  runStatus,
}

func init() {
	rootCmd.AddCommand(statusCmd)
}

func runStatus(cmd *cobra.Command, _ []string) error {
	c := client.NewClient(apiURL)
	forgejos, err := c.ListForgejos(cmd.Context())
	if err != nil {
		return fmt.Errorf("listing forgejos: %w", err)
	}

	out := cmd.OutOrStdout()

	if len(forgejos) == 0 {
		_, _ = fmt.Fprintln(out, "No Forgejo resource found. Is forge-operator deployed?")
		return nil
	}

	for i, p := range forgejos {
		if i > 0 {
			_, _ = fmt.Fprintln(out)
		}
		printForgejoStatus(out, &p)
	}
	return nil
}

// printForgejoStatus writes a human-readable status block for a Forgejo.
func printForgejoStatus(w io.Writer, p *api.Forgejo) {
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

	_, _ = fmt.Fprintf(w, "Forgejo:    %s\n", p.Name)
	_, _ = fmt.Fprintf(w, "Phase:       %s\n", phase)
	if lastSynced != "" {
		_, _ = fmt.Fprintf(w, "Last Synced: %s\n", lastSynced)
	}

	_, _ = fmt.Fprintln(w, "Adapters:")
	printAdapterLine(w, "Forgejo", p.Spec.Forgejo)
}

// printAdapterLine writes a single adapter status line.
// Since the API exposes only the overall Forgejo phase (no per-adapter health),
// we report configured/not configured based on whether a URL is present.
func printAdapterLine(w io.Writer, name string, cfg api.ServiceConfig) {
	if cfg.Url == "" {
		_, _ = fmt.Fprintf(w, "  %-12s ✗ not configured\n", name)
		return
	}
	_, _ = fmt.Fprintf(w, "  %-12s ✓ configured  (%s)\n", name, cfg.Url)
}
