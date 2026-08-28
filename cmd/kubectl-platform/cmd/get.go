package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"github.com/spf13/cobra"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/serializer"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/yaml"
)

// The API server renders the CRDs' additionalPrinterColumns itself when asked
// for a Table, which is how kubectl produces its output. Asking for the same
// thing means these columns are the columns kubectl shows — no second copy of
// the printer definitions to drift out of step.
const (
	tableAccept = "application/json;as=Table;v=v1;g=meta.k8s.io,application/json"
	jsonAccept  = "application/json"
)

// resourceFetcher performs one raw API read. Tests replace it.
type resourceFetcher func(ctx context.Context, plural, name, accept, selector string) ([]byte, error)

func newGetCommand(o *options) *cobra.Command {
	var (
		format    string
		noHeaders bool
		selector  string
	)

	cmd := &cobra.Command{
		Use:     "get (<resource> [name] | <resource>/<name> | all)",
		Aliases: []string{"list"},
		Short:   "Display platform resources",
		Long: `Display one or more platform resources, the way kubectl does.

The columns come from the API server: it renders the CRDs' printer columns into
a Table, which is the same request kubectl makes, so the output matches
` + "`kubectl get`" + ` exactly.

What this adds over plain kubectl is the resource names. The CRDs declare no
shortNames, so kubectl needs "forgeoauthapplications" spelled out; here "oauthapp"
or "orgs" works, several kinds can be asked for at once, and "all" means all
fourteen platform kinds — which kubectl's own "all" never includes.

  kubectl platform get orgs
  kubectl platform get oauthapp envoy-gateway
  kubectl platform get forgerepository/platform-operator -o yaml
  kubectl platform get orgs,repos,teams
  kubectl platform get all
  kubectl platform get users -l app.kubernetes.io/part-of=platform`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			targets, name, err := parseGetArgs(args)
			if err != nil {
				return err
			}
			fetch, err := o.fetcher()
			if err != nil {
				return err
			}
			return runGet(cmd, fetch, targets, name, format, selector, noHeaders)
		},
		ValidArgsFunction: completeKinds,
	}

	cmd.Flags().StringVarP(&format, "output", "o", "table",
		"Output format: table, wide, json, yaml, name")
	cmd.Flags().BoolVar(&noHeaders, "no-headers", false, "Omit the column headers")
	cmd.Flags().StringVarP(&selector, "selector", "l", "", "Label selector to filter by")
	return cmd
}

// parseGetArgs accepts the three shapes kubectl accepts — "kind", "kind name"
// and "kind/name" — plus a comma-separated kind list and the "all" pseudo-kind.
func parseGetArgs(args []string) ([]kindInfo, string, error) {
	spec, name := args[0], ""
	if len(args) == 2 {
		name = args[1]
	}

	if slash := strings.Index(spec, "/"); slash >= 0 {
		if name != "" {
			return nil, "", fmt.Errorf("give the name either as %q or as a separate argument, not both", spec)
		}
		spec, name = spec[:slash], spec[slash+1:]
		if name == "" {
			return nil, "", fmt.Errorf("missing resource name after %q", spec+"/")
		}
	}

	if strings.EqualFold(spec, "all") {
		if name != "" {
			return nil, "", fmt.Errorf("cannot name a single resource when asking for all kinds")
		}
		return kinds, "", nil
	}

	var targets []kindInfo
	for _, raw := range strings.Split(spec, ",") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		kind, ok := resolveKind(raw)
		if !ok {
			return nil, "", fmt.Errorf("unknown resource %q; one of: %s, or all", raw, strings.Join(kindOrder, ", "))
		}
		targets = append(targets, kindByName(kind))
	}
	if len(targets) == 0 {
		return nil, "", fmt.Errorf("no resource given")
	}
	if len(targets) > 1 && name != "" {
		return nil, "", fmt.Errorf("cannot name a single resource across several kinds")
	}
	return targets, name, nil
}

func kindByName(kind string) kindInfo {
	for _, k := range kinds {
		if k.Kind == kind {
			return k
		}
	}
	return kindInfo{Kind: kind, Plural: kindPlurals[kind]}
}

func runGet(
	cmd *cobra.Command,
	fetch resourceFetcher,
	targets []kindInfo,
	name, format, selector string,
	noHeaders bool,
) error {
	ctx := cmd.Context()

	switch format {
	case "table", "wide", "":
		return getAsTable(ctx, cmd, fetch, targets, name, selector, format == "wide", noHeaders)
	case "json", "yaml", "name":
		return getAsObjects(ctx, cmd, fetch, targets, name, selector, format)
	default:
		return fmt.Errorf("unknown output format %q; supported: table, wide, json, yaml, name", format)
	}
}

func getAsTable(
	ctx context.Context,
	cmd *cobra.Command,
	fetch resourceFetcher,
	targets []kindInfo,
	name, selector string,
	wide, noHeaders bool,
) error {
	printed := 0
	for _, target := range targets {
		raw, err := fetch(ctx, target.Plural, name, tableAccept, selector)
		if err != nil {
			// Asking for "all" should not fail because one kind is off limits.
			if len(targets) > 1 {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not list %s: %v\n", target.Kind, err)
				continue
			}
			return err
		}

		var table metav1.Table
		if err := json.Unmarshal(raw, &table); err != nil {
			return fmt.Errorf("decoding %s table: %w", target.Kind, err)
		}
		if len(table.Rows) == 0 {
			continue
		}
		if printed > 0 {
			_, _ = fmt.Fprintln(cmd.OutOrStdout())
		}
		if len(targets) > 1 {
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s:\n", target.Kind)
		}
		printTable(cmd.OutOrStdout(), table, wide, noHeaders)
		printed++
	}

	if printed == 0 {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "No resources found.")
	}
	return nil
}

// printTable renders a server-side Table. Columns carrying a priority above
// zero are the ones kubectl hides unless -o wide is given.
func printTable(w io.Writer, table metav1.Table, wide, noHeaders bool) {
	keep := make([]int, 0, len(table.ColumnDefinitions))
	headers := make([]string, 0, len(table.ColumnDefinitions))
	for i, col := range table.ColumnDefinitions {
		if col.Priority != 0 && !wide {
			continue
		}
		keep = append(keep, i)
		headers = append(headers, strings.ToUpper(col.Name))
	}

	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	defer func() { _ = tw.Flush() }()

	if !noHeaders {
		_, _ = fmt.Fprintln(tw, strings.Join(headers, "\t"))
	}
	for _, row := range table.Rows {
		cells := make([]string, 0, len(keep))
		for _, i := range keep {
			if i >= len(row.Cells) {
				cells = append(cells, "<none>")
				continue
			}
			cells = append(cells, renderCell(row.Cells[i]))
		}
		_, _ = fmt.Fprintln(tw, strings.Join(cells, "\t"))
	}
}

func renderCell(v any) string {
	if v == nil {
		return "<none>"
	}
	s := fmt.Sprint(v)
	if s == "" {
		return "<none>"
	}
	return s
}

func getAsObjects(
	ctx context.Context,
	cmd *cobra.Command,
	fetch resourceFetcher,
	targets []kindInfo,
	name, selector, format string,
) error {
	var items []json.RawMessage
	var single json.RawMessage

	for _, target := range targets {
		raw, err := fetch(ctx, target.Plural, name, jsonAccept, selector)
		if err != nil {
			if len(targets) > 1 {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not list %s: %v\n", target.Kind, err)
				continue
			}
			return err
		}
		if name != "" {
			single = raw
			break
		}
		var list struct {
			Items []json.RawMessage `json:"items"`
		}
		if err := json.Unmarshal(raw, &list); err != nil {
			return fmt.Errorf("decoding %s list: %w", target.Kind, err)
		}
		items = append(items, list.Items...)
	}

	if format == "name" {
		return printResourceNames(cmd.OutOrStdout(), targets, name, single, items)
	}

	var doc any
	if single != nil {
		var obj any
		if err := json.Unmarshal(single, &obj); err != nil {
			return err
		}
		doc = obj
	} else {
		// Match kubectl: several objects come back wrapped in a v1 List.
		parsed := make([]any, 0, len(items))
		for _, item := range items {
			var obj any
			if err := json.Unmarshal(item, &obj); err != nil {
				return err
			}
			parsed = append(parsed, obj)
		}
		doc = map[string]any{"apiVersion": "v1", "kind": "List", "items": parsed}
	}

	return writeObjectDoc(cmd.OutOrStdout(), format, doc)
}

func writeObjectDoc(w io.Writer, format string, doc any) error {
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	if format == "json" {
		_, err = fmt.Fprintln(w, string(raw))
		return err
	}
	// Round-trip through JSON so the field names match the API, not Go's.
	out, err := yaml.JSONToYAML(raw)
	if err != nil {
		return err
	}
	_, err = w.Write(out)
	return err
}

// printResourceNames emits "<resource>.<group>/<name>", the form kubectl's
// -o name produces and the form its other commands accept back.
func printResourceNames(w io.Writer, targets []kindInfo, name string, single json.RawMessage, items []json.RawMessage) error {
	group := platformv1alpha1.GroupVersion.Group

	if single != nil {
		return writeName(w, targets[0].Plural, group, name)
	}
	for _, item := range items {
		var meta struct {
			Kind     string `json:"kind"`
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
		}
		if err := json.Unmarshal(item, &meta); err != nil {
			return err
		}
		plural := kindPlurals[meta.Kind]
		if plural == "" && len(targets) == 1 {
			plural = targets[0].Plural
		}
		if err := writeName(w, plural, group, meta.Metadata.Name); err != nil {
			return err
		}
	}
	return nil
}

func writeName(w io.Writer, plural, group, name string) error {
	_, err := fmt.Fprintf(w, "%s.%s/%s\n", plural, group, name)
	return err
}

// fetcher returns the raw API reader, building it from the kubeconfig unless a
// test has substituted one.
func (o *options) fetcher() (resourceFetcher, error) {
	if o.fetchFn != nil {
		return o.fetchFn, nil
	}

	cfg, err := o.restConfig()
	if err != nil {
		return nil, err
	}
	cfg = rest.CopyConfig(cfg)
	gv := platformv1alpha1.GroupVersion
	cfg.GroupVersion = &gv
	cfg.APIPath = "/apis"
	cfg.NegotiatedSerializer = serializer.NewCodecFactory(newScheme()).WithoutConversion()

	rc, err := rest.RESTClientFor(cfg)
	if err != nil {
		return nil, fmt.Errorf("connecting to the cluster: %w", err)
	}

	return func(ctx context.Context, plural, name, accept, selector string) ([]byte, error) {
		req := rc.Get().Resource(plural).SetHeader("Accept", accept)
		if name != "" {
			req = req.Name(name)
		}
		if selector != "" {
			req = req.Param("labelSelector", selector)
		}
		return req.DoRaw(ctx)
	}, nil
}

// completeKinds offers the resource names for shell completion.
func completeKinds(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	out := []string{"all"}
	for _, k := range kinds {
		out = append(out, k.Plural)
		out = append(out, k.Aliases...)
	}
	filtered := out[:0]
	for _, candidate := range out {
		if strings.HasPrefix(candidate, toComplete) {
			filtered = append(filtered, candidate)
		}
	}
	return filtered, cobra.ShellCompDirectiveNoFileComp
}
