package cmd

import (
	"context"
	"errors"
	"fmt"

	"forgejo.metapatrol.local/platform/forgejo-controller/cmd/kubectl-forgejo/formatter"
	"github.com/spf13/cobra"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// errNotHealthy is returned by "status --exit-code" so the process exits 1
// without cobra printing anything on top of the table.
var errNotHealthy = errors.New("forge resources are not Ready")

// statusEntry is one row of the health table, and the JSON/YAML shape too.
type statusEntry struct {
	Kind    string `json:"kind" yaml:"kind"`
	Name    string `json:"name" yaml:"name"`
	Phase   string `json:"phase" yaml:"phase"`
	Age     string `json:"age" yaml:"age"`
	Message string `json:"message,omitempty" yaml:"message,omitempty"`
}

// statusReport is what -o json and -o yaml emit.
type statusReport struct {
	Resources []statusEntry `json:"resources" yaml:"resources"`
	Summary   statusSummary `json:"summary" yaml:"summary"`
	Warnings  []string      `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}

type statusSummary struct {
	Total   int `json:"total" yaml:"total"`
	Ready   int `json:"ready" yaml:"ready"`
	NotYet  int `json:"notReady" yaml:"notReady"`
	Kinds   int `json:"kinds" yaml:"kinds"`
	Skipped int `json:"unreadableKinds" yaml:"unreadableKinds"`
}

func newStatusCommand(o *options) *cobra.Command {
	var (
		format   string
		problems bool
		exitCode bool
	)

	cmd := &cobra.Command{
		Use:   "status",
		Short: "Health of every forge resource in one table",
		Long: `Show the reconcile state of every forgejo-controller resource.

Eleven CRDs mean eleven "kubectl get" invocations to answer "is the forge
healthy?". This answers it once, in the order the resources depend on each other,
with the controller's last error inline.

A kind the caller may not read, or whose CRD is not installed, is reported as a
warning instead of failing the command.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return o.withClient(cmd.Context(), func(ctx context.Context, c client.Client) error {
				snap, err := fetchSnapshot(ctx, c, o.inNamespace())
				if err != nil {
					return err
				}
				report := buildStatusReport(snap, problems)

				handled, err := writeStructured(cmd.OutOrStdout(), format, report)
				if err != nil {
					return err
				}
				if !handled {
					printStatusTable(cmd, report, problems)
				}
				if exitCode && report.Summary.NotYet > 0 {
					// The table above already said what is wrong; exit non-zero
					// for scripts without printing a second complaint.
					cmd.SilenceErrors = true
					return errNotHealthy
				}
				return nil
			})
		},
	}

	cmd.Flags().StringVarP(&format, "output", "o", "table", "Output format: table, json, yaml")
	cmd.Flags().BoolVar(&problems, "problems", false, "List only resources that are not Ready")
	cmd.Flags().BoolVar(&exitCode, "exit-code", false, "Exit 1 when any resource is not Ready")
	return cmd
}

// buildStatusReport flattens a snapshot into rows. The summary always counts
// every resource, even when the listing is filtered to problems.
func buildStatusReport(snap *snapshot, problemsOnly bool) statusReport {
	report := statusReport{Warnings: snap.Warnings}
	seenKinds := map[string]bool{}

	for _, kind := range kindOrder {
		for _, obj := range snap.byKind(kind) {
			st := stateOf(kind, obj)
			seenKinds[kind] = true
			report.Summary.Total++
			if st.ready() {
				report.Summary.Ready++
			} else {
				report.Summary.NotYet++
			}
			if problemsOnly && st.ready() {
				continue
			}
			report.Resources = append(report.Resources, statusEntry{
				Kind:    st.Kind,
				Name:    st.Name,
				Phase:   st.Phase,
				Age:     humanAge(st.Created),
				Message: st.Message,
			})
		}
	}

	report.Summary.Kinds = len(seenKinds)
	report.Summary.Skipped = len(snap.Warnings)
	return report
}

func printStatusTable(cmd *cobra.Command, report statusReport, problemsOnly bool) {
	out := cmd.OutOrStdout()

	if len(report.Resources) == 0 {
		if problemsOnly && report.Summary.Total > 0 {
			_, _ = fmt.Fprintf(out, "All %d resources are Ready.\n", report.Summary.Total)
		} else {
			_, _ = fmt.Fprintln(out, "No forge resources found.")
		}
	} else {
		rows := make([][]string, len(report.Resources))
		for i, e := range report.Resources {
			rows[i] = []string{e.Kind, e.Name, dash(e.Phase), e.Age, truncate(e.Message, 60)}
		}
		formatter.PrintTable(out, []string{"KIND", "NAME", "PHASE", "AGE", "MESSAGE"}, rows)
		_, _ = fmt.Fprintf(out, "\n%d resources across %d kinds — %d Ready, %d not Ready.\n",
			report.Summary.Total, report.Summary.Kinds, report.Summary.Ready, report.Summary.NotYet)
	}

	for _, w := range report.Warnings {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not list %s\n", w)
	}
}
