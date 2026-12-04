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
	Kind      string `json:"kind" yaml:"kind"`
	Namespace string `json:"namespace" yaml:"namespace"`
	Name      string `json:"name" yaml:"name"`
	// Forgejo is the instance the resource is bound to, as namespace/name.
	// Empty for a Forgejo itself, and for a resource no instance can be named for.
	Forgejo string `json:"forgejo,omitempty" yaml:"forgejo,omitempty"`
	Phase   string `json:"phase" yaml:"phase"`
	Age     string `json:"age" yaml:"age"`
	Message string `json:"message,omitempty" yaml:"message,omitempty"`
}

// statusReport is what -o json and -o yaml emit.
type statusReport struct {
	Resources []statusEntry `json:"resources" yaml:"resources"`
	// Namespaces and Instances count what the listing spans; the table names a
	// resource's namespace and instance only when there is more than one.
	Namespaces int           `json:"-" yaml:"-"`
	Instances  int           `json:"-" yaml:"-"`
	Summary    statusSummary `json:"summary" yaml:"summary"`
	Warnings   []string      `json:"warnings,omitempty" yaml:"warnings,omitempty"`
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
with the controller's last error inline. Without -n it spans every namespace.
With more than one namespace or Forgejo in the listing, the table names each
resource's namespace and the instance it is bound to.

A kind the caller may not read, or whose CRD is not installed, is reported as a
warning instead of failing the command.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return o.withClient(cmd.Context(), func(ctx context.Context, c client.Client) error {
				snap, err := o.readSnapshot(ctx, c, o.spanNamespaces())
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
	completeFormats(cmd, "table", "json", "yaml")
	return cmd
}

// buildStatusReport flattens a snapshot into rows. The summary always counts
// every resource, even when the listing is filtered to problems.
func buildStatusReport(snap *snapshot, problemsOnly bool) statusReport {
	report := statusReport{Warnings: snap.Warnings, Namespaces: snap.namespaces()}
	seenKinds := map[string]bool{}
	instances := map[instanceKey]bool{}
	phases := map[instanceKey]string{}
	for i := range snap.Forgejos {
		instances[keyOf(&snap.Forgejos[i])] = true
		phases[keyOf(&snap.Forgejos[i])] = snap.Forgejos[i].Status.Phase
	}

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
			forgejo, message := "", st.Message
			if b, ok := obj.(boundObject); ok {
				inst := snap.instanceOf(b)
				if inst.Name != "" {
					instances[inst] = true
				}
				forgejo = inst.String()
				// A resource the controller has not reconciled says nothing of its
				// own. When its instance is the reason, that is the message.
				if st.Phase == "" && message == "" && inst.Name != "" {
					message = waitingOn(inst, phases)
				}
			}
			report.Resources = append(report.Resources, statusEntry{
				Kind:      st.Kind,
				Namespace: st.Namespace,
				Name:      st.Name,
				Forgejo:   forgejo,
				Phase:     st.Phase,
				Age:       humanAge(st.Created),
				Message:   message,
			})
		}
	}

	report.Instances = len(instances)
	report.Summary.Kinds = len(seenKinds)
	report.Summary.Skipped = snap.Unreadable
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
		showNS, showInstance := report.Namespaces > 1, report.Instances > 1
		headers := []string{"KIND"}
		if showNS {
			headers = append(headers, "NAMESPACE")
		}
		headers = append(headers, "NAME")
		if showInstance {
			headers = append(headers, "FORGEJO")
		}
		headers = append(headers, "PHASE", "AGE", "MESSAGE")

		rows := make([][]string, len(report.Resources))
		for i, e := range report.Resources {
			row := []string{e.Kind}
			if showNS {
				row = append(row, e.Namespace)
			}
			row = append(row, e.Name)
			if showInstance {
				row = append(row, dash(e.Forgejo))
			}
			rows[i] = append(row, dash(e.Phase), e.Age, truncate(e.Message, 60))
		}
		formatter.PrintTable(out, headers, rows)
		_, _ = fmt.Fprintf(out, "\n%s across %s — %d Ready, %d not Ready.\n",
			plural(report.Summary.Total, "resource"), plural(report.Summary.Kinds, "kind"),
			report.Summary.Ready, report.Summary.NotYet)
	}

	for _, w := range report.Warnings {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", w)
	}
}

// waitingOn explains an unreconciled resource by its instance, if the instance
// is the likely cause.
func waitingOn(inst instanceKey, phases map[instanceKey]string) string {
	phase, known := phases[inst]
	switch {
	case !known:
		return fmt.Sprintf("Forgejo %s not found", inst)
	case phase != "Ready":
		return fmt.Sprintf("Forgejo %s is %s", inst, dash(phase))
	default:
		return ""
	}
}
