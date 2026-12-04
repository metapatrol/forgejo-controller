package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"github.com/spf13/cobra"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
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

// resourceFetcher performs one raw API read. An empty namespace reads across
// all of them. Tests replace it.
type resourceFetcher func(ctx context.Context, plural, namespace, name, accept, selector string) ([]byte, error)

// getRequest is what one "get" asks for.
type getRequest struct {
	targets   []kindInfo
	namespace string // "" with --all-namespaces
	name      string
	selector  string
}

func newGetCommand(o *options) *cobra.Command {
	var (
		format    string
		noHeaders bool
		selector  string
	)

	cmd := &cobra.Command{
		Use:     "get (<resource> [name] | <resource>/<name> | all)",
		Aliases: []string{"list"},
		Short:   "Display forge resources",
		Long: `Display one or more forge resources, the way kubectl does.

The columns come from the API server: it renders the CRDs' printer columns into
a Table, which is the same request kubectl makes, so the output matches
` + "`kubectl get`" + ` exactly.

What this adds over plain kubectl is the resource names. The CRDs declare no
shortNames, so kubectl needs "oauthapplications" spelled out; here "oauthapp"
or "orgs" works, several kinds can be asked for at once, and "all" means all
eleven forge kinds — which kubectl's own "all" never includes.

Like kubectl it reads the namespace -n names, or the kubeconfig's current one;
-A reads every namespace and adds a NAMESPACE column.

  kubectl forgejo get orgs
  kubectl forgejo get oauthapp envoy-gateway
  kubectl forgejo get repository/forgejo-controller -o yaml
  kubectl forgejo get orgs,repos,teams
  kubectl forgejo get all
  kubectl forgejo get users -l app.kubernetes.io/part-of=forgejo
  kubectl forgejo get repos -A`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			targets, name, err := parseGetArgs(args)
			if err != nil {
				return err
			}
			if name != "" && o.allNamespaces {
				return fmt.Errorf("a resource cannot be retrieved by name across all namespaces; name its namespace with -n")
			}
			fetch, err := o.fetcher()
			if err != nil {
				return err
			}
			req := getRequest{targets: targets, namespace: o.namespaceOrDefault(), name: name, selector: selector}
			return runGet(cmd, fetch, req, format, noHeaders)
		},
		ValidArgsFunction: o.completeGetArgs,
	}

	cmd.Flags().StringVarP(&format, "output", "o", "table",
		"Output format: table, wide, json, yaml, name")
	cmd.Flags().BoolVar(&noHeaders, "no-headers", false, "Omit the column headers")
	cmd.Flags().StringVarP(&selector, "selector", "l", "", "Label selector to filter by")
	completeFormats(cmd, "table", "wide", "json", "yaml", "name")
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
		if spec == "" {
			return nil, "", fmt.Errorf("missing resource type before %q", "/"+name)
		}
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

func runGet(cmd *cobra.Command, fetch resourceFetcher, req getRequest, format string, noHeaders bool) error {
	ctx := cmd.Context()

	switch format {
	case "table", "wide", "":
		return getAsTable(ctx, cmd, fetch, req, format == "wide", noHeaders)
	case "json", "yaml", "name":
		return getAsObjects(ctx, cmd, fetch, req, format)
	default:
		return fmt.Errorf("unknown output format %q; supported: table, wide, json, yaml, name", format)
	}
}

func getAsTable(
	ctx context.Context,
	cmd *cobra.Command,
	fetch resourceFetcher,
	req getRequest,
	wide, noHeaders bool,
) error {
	targets := req.targets
	fails := kindFailures{}
	defer fails.print(cmd.ErrOrStderr(), req.namespace)
	printed := 0
	for _, target := range targets {
		raw, err := fetch(ctx, target.Plural, req.namespace, req.name, tableAccept, req.selector)
		if err != nil {
			// Asking for "all" should not fail because one kind is off limits.
			if len(targets) > 1 {
				fails.add(target.Kind, err)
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
		printTable(cmd.OutOrStdout(), table, wide, noHeaders, req.namespace == "")
		printed++
	}

	if printed == 0 {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), noResources(req.namespace))
	}
	return nil
}

// kindFailures collects the kinds "get all" could not list, so that RBAC ending
// short of them costs one warning line rather than one per kind.
type kindFailures struct {
	forbidden []string
	other     []string
}

func (f *kindFailures) add(kind string, err error) {
	if apierrors.IsForbidden(err) {
		f.forbidden = append(f.forbidden, kind)
		return
	}
	f.other = append(f.other, fmt.Sprintf("could not list %s: %v", kind, err))
}

func (f *kindFailures) print(w io.Writer, namespace string) {
	if len(f.forbidden) > 0 {
		where := "across all namespaces"
		if namespace != "" {
			where = "in namespace " + namespace
		}
		_, _ = fmt.Fprintf(w, "warning: not allowed to list %s %s\n", strings.Join(f.forbidden, ", "), where)
	}
	for _, msg := range f.other {
		_, _ = fmt.Fprintf(w, "warning: %s\n", msg)
	}
}

// noResources is kubectl's wording, which names the namespace it looked in.
func noResources(namespace string) string {
	if namespace == "" {
		return "No resources found."
	}
	return fmt.Sprintf("No resources found in %s namespace.", namespace)
}

// printTable renders a server-side Table. Columns carrying a priority above
// zero are the ones kubectl hides unless -o wide is given. Across namespaces a
// NAMESPACE column leads, taken from the object metadata each row carries, as
// kubectl does: the CRDs' printer columns do not include it.
func printTable(w io.Writer, table metav1.Table, wide, noHeaders, withNamespace bool) {
	keep := make([]int, 0, len(table.ColumnDefinitions))
	headers := make([]string, 0, len(table.ColumnDefinitions)+1)
	if withNamespace {
		headers = append(headers, "NAMESPACE")
	}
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
		cells := make([]string, 0, len(keep)+1)
		if withNamespace {
			cells = append(cells, renderCell(rowNamespace(row)))
		}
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

// rowNamespace reads the namespace from the partial object metadata the API
// server attaches to every Table row by default.
func rowNamespace(row metav1.TableRow) string {
	if len(row.Object.Raw) == 0 {
		return ""
	}
	var meta struct {
		Metadata struct {
			Namespace string `json:"namespace"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(row.Object.Raw, &meta); err != nil {
		return ""
	}
	return meta.Metadata.Namespace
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
	req getRequest,
	format string,
) error {
	targets, name := req.targets, req.name
	fails := kindFailures{}
	defer fails.print(cmd.ErrOrStderr(), req.namespace)
	var items []json.RawMessage
	var single json.RawMessage

	for _, target := range targets {
		raw, err := fetch(ctx, target.Plural, req.namespace, name, jsonAccept, req.selector)
		if err != nil {
			if len(targets) > 1 {
				fails.add(target.Kind, err)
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
	group := forgejov1alpha1.GroupVersion.Group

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
	gv := forgejov1alpha1.GroupVersion
	cfg.GroupVersion = &gv
	cfg.APIPath = "/apis"
	cfg.NegotiatedSerializer = serializer.NewCodecFactory(newScheme()).WithoutConversion()

	rc, err := rest.RESTClientFor(cfg)
	if err != nil {
		return nil, fmt.Errorf("connecting to the cluster: %w", err)
	}

	return func(ctx context.Context, plural, namespace, name, accept, selector string) ([]byte, error) {
		req := rc.Get().Resource(plural).SetHeader("Accept", accept)
		if namespace != "" {
			req = req.Namespace(namespace)
		}
		if name != "" {
			req = req.Name(name)
		}
		if selector != "" {
			req = req.Param("labelSelector", selector)
		}
		body, err := req.DoRaw(ctx)
		if err != nil {
			return nil, apiError(body, err)
		}
		return body, nil
	}, nil
}

// apiError recovers the API server's own message. Asked for a Table, the REST
// client cannot decode the Status an error comes back as and reports only
// "unknown", which hid a plain "forbidden" or "not found" behind it.
func apiError(body []byte, err error) error {
	var status metav1.Status
	if json.Unmarshal(body, &status) == nil && status.Kind == "Status" && status.Message != "" {
		return &apierrors.StatusError{ErrStatus: status}
	}
	return err
}
