package cmd

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func newDescribeCommand(o *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "describe (<kind>/<name> | <kind> <name>)",
		Short: "One resource with its conditions, relatives and referenced Secrets",
		Long: `Describe a single forge resource.

Beyond what "kubectl describe" shows, this resolves the resource's place in the
reference graph and looks up every Kubernetes Secret its spec or status names —
reporting whether the Secret exists and which keys it holds. Values are never
read or printed.

  kubectl forgejo describe oauthapplication/envoy-gateway
  kubectl forgejo describe user automation`,
		Args:              cobra.RangeArgs(1, 2),
		ValidArgsFunction: o.completeResourceRef,
		RunE: func(cmd *cobra.Command, args []string) error {
			kind, name, err := parseResourceArg(args)
			if err != nil {
				return err
			}
			return o.withClient(cmd.Context(), func(ctx context.Context, c client.Client) error {
				// The whole cluster, not one namespace: the relatives of a
				// resource, its Forgejo above all, may live elsewhere.
				snap, err := o.readSnapshot(ctx, c, "")
				if err != nil {
					return err
				}
				found, err := o.pick(snap, kind, name)
				if err != nil {
					return err
				}
				return o.describe(ctx, c, cmd.OutOrStdout(), snap, kind, found)
			})
		},
	}
	return cmd
}

// pick finds the one resource describe means. An explicit -n is binding. Without
// it the current namespace is tried first, then the whole cluster, so that
// "describe user automation" works from any namespace as long as the name is
// unique; a name in several namespaces asks for -n instead of guessing.
func (o *options) pick(snap *snapshot, kind, name string) (client.Object, error) {
	var candidates []client.Object
	for _, obj := range snap.byKind(kind) {
		if obj.GetName() == name {
			candidates = append(candidates, obj)
		}
	}
	if !o.allNamespaces {
		ns := o.namespaceOrDefault()
		for _, obj := range candidates {
			if obj.GetNamespace() == ns {
				return obj, nil
			}
		}
		if o.namespace != "" {
			return nil, notFound(kind, name, ns)
		}
	}
	switch len(candidates) {
	case 0:
		return nil, notFound(kind, name, snap.Scope)
	case 1:
		return candidates[0], nil
	default:
		nodes := make([]*treeNode, len(candidates))
		for i, obj := range candidates {
			nodes[i] = &treeNode{Namespace: obj.GetNamespace()}
		}
		return nil, ambiguous(kind, name, nodes)
	}
}

func (o *options) describe(
	ctx context.Context,
	c client.Client,
	w io.Writer,
	snap *snapshot,
	kind string,
	obj client.Object,
) error {
	st := stateOf(kind, obj)
	u, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return fmt.Errorf("reading %s/%s: %w", kind, obj.GetName(), err)
	}

	_, _ = fmt.Fprintf(w, "Kind:      %s\n", kind)
	_, _ = fmt.Fprintf(w, "Name:      %s\n", st.Name)
	_, _ = fmt.Fprintf(w, "Namespace: %s\n", st.Namespace)
	if b, ok := obj.(boundObject); ok {
		_, _ = fmt.Fprintf(w, "Forgejo:   %s\n", dash(snap.instanceOf(b).String()))
	}
	_, _ = fmt.Fprintf(w, "Phase:     %s\n", dash(st.Phase))
	_, _ = fmt.Fprintf(w, "Age:       %s\n", humanAge(st.Created))
	if st.Message != "" {
		_, _ = fmt.Fprintf(w, "Error:     %s\n", st.Message)
	}

	writeSection(w, "Spec", u["spec"])
	writeSection(w, "Status", withoutConditions(u["status"]))
	writeConditions(w, st.Conditions)

	if err := o.writeSecretRefs(ctx, c, w, u, obj); err != nil {
		return err
	}
	writeRelatives(w, snap, kind, st.Namespace, st.Name)
	return nil
}

// writeSection renders a spec or status block as indented YAML, which keeps
// nested lists readable without a bespoke printer per kind.
func writeSection(w io.Writer, title string, v any) {
	m, ok := v.(map[string]any)
	if !ok || len(m) == 0 {
		return
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(m); err != nil {
		return
	}
	if err := enc.Close(); err != nil {
		return
	}
	_, _ = fmt.Fprintf(w, "\n%s:\n", title)
	for _, line := range strings.Split(strings.TrimRight(buf.String(), "\n"), "\n") {
		_, _ = fmt.Fprintf(w, "  %s\n", line)
	}
}

// withoutConditions drops the conditions array, which gets its own table.
func withoutConditions(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := make(map[string]any, len(m))
	for k, val := range m {
		if k == "conditions" {
			continue
		}
		out[k] = val
	}
	return out
}

func writeConditions(w io.Writer, conds []metav1.Condition) {
	if len(conds) == 0 {
		return
	}
	_, _ = fmt.Fprintln(w, "\nConditions:")
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	_, _ = fmt.Fprintln(tw, "  TYPE\tSTATUS\tREASON\tAGE\tMESSAGE")
	for _, c := range conds {
		_, _ = fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\n",
			c.Type, c.Status, dash(c.Reason), humanAge(c.LastTransitionTime.Time), truncate(c.Message, 60))
	}
	_ = tw.Flush()
}

// secretReference is a Secret named somewhere in a resource's spec or status.
type secretReference struct {
	Namespace string
	Name      string
	Key       string
}

func (o *options) writeSecretRefs(ctx context.Context, c client.Client, w io.Writer, u map[string]any, obj client.Object) error {
	refs := collectSecretRefs(u, obj.GetNamespace())
	if len(refs) == 0 {
		return nil
	}

	_, _ = fmt.Fprintln(w, "\nSecrets:")
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	_, _ = fmt.Fprintln(tw, "  SECRET\tKEY\tSTATE\tKEYS PRESENT")
	for _, ref := range refs {
		state, keys := "found", ""
		var secret corev1.Secret
		err := c.Get(ctx, types.NamespacedName{Namespace: ref.Namespace, Name: ref.Name}, &secret)
		switch {
		case apierrors.IsNotFound(err):
			state = "MISSING"
		case apierrors.IsForbidden(err):
			state = "forbidden"
		case err != nil:
			state = "error"
			keys = err.Error()
		default:
			names := make([]string, 0, len(secret.Data))
			for k := range secret.Data {
				names = append(names, k)
			}
			sort.Strings(names)
			keys = strings.Join(names, ", ")
			if ref.Key != "" && secret.Data[ref.Key] == nil {
				state = "key missing"
			}
		}
		_, _ = fmt.Fprintf(tw, "  %s/%s\t%s\t%s\t%s\n", ref.Namespace, ref.Name, dash(ref.Key), state, dash(truncate(keys, 60)))
	}
	_ = tw.Flush()
	_, _ = fmt.Fprintln(w, "  (key names only — this plugin never prints Secret values)")
	return nil
}

// collectSecretRefs walks a resource looking for Secret references. The CRDs
// name them consistently — a "secretRef" object, a "*SecretRef" object, or the
// "secretName"/"secretNamespace" pair a controller writes into status — so one
// walk covers every kind instead of a switch that rots as CRDs are added.
func collectSecretRefs(node any, defaultNS string) []secretReference {
	var out []secretReference
	seen := map[secretReference]bool{}

	var walk func(any)
	walk = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			for key, val := range t {
				if isSecretRefKey(key) {
					if ref, ok := secretRefFrom(val, defaultNS); ok {
						if !seen[ref] {
							seen[ref] = true
							out = append(out, ref)
						}
						continue
					}
				}
				walk(val)
			}
			// A controller that generates a Secret records its name in status,
			// as "secretName" or "<credential>SecretName", with the namespace
			// alongside it only when the Secret can leave the controller's own.
			ns, _ := t["secretNamespace"].(string)
			if ns == "" {
				ns = defaultNS
			}
			for key, val := range t {
				if !isSecretNameKey(key) {
					continue
				}
				name, ok := val.(string)
				if !ok || name == "" {
					continue
				}
				ref := secretReference{Namespace: ns, Name: name}
				if !seen[ref] {
					seen[ref] = true
					out = append(out, ref)
				}
			}
		case []any:
			for _, item := range t {
				walk(item)
			}
		}
	}
	walk(node)

	sort.Slice(out, func(i, j int) bool {
		if out[i].Namespace != out[j].Namespace {
			return out[i].Namespace < out[j].Namespace
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func isSecretRefKey(key string) bool {
	return key == "secretRef" || strings.HasSuffix(key, "SecretRef")
}

func isSecretNameKey(key string) bool {
	return key == "secretName" || strings.HasSuffix(key, "SecretName")
}

// secretRefFrom reads either shape the CRDs use: a bare name, or an object with
// name plus an optional key and namespace.
func secretRefFrom(v any, defaultNS string) (secretReference, bool) {
	switch t := v.(type) {
	case string:
		if t == "" {
			return secretReference{}, false
		}
		return secretReference{Namespace: defaultNS, Name: t}, true
	case map[string]any:
		name, _ := t["name"].(string)
		if name == "" {
			return secretReference{}, false
		}
		ns, _ := t["namespace"].(string)
		if ns == "" {
			ns = defaultNS
		}
		key, _ := t["key"].(string)
		return secretReference{Namespace: ns, Name: name, Key: key}, true
	default:
		return secretReference{}, false
	}
}

// writeRelatives shows where the resource sits in the reference graph, which is
// the question "why is this here?" that a bare kubectl describe cannot answer.
func writeRelatives(w io.Writer, snap *snapshot, kind, namespace, name string) {
	forest := buildTree(snap)
	nodes := findNodes(forest, kind, namespace, name)
	if len(nodes) == 0 {
		return
	}
	node := nodes[0]
	parent := findParent(forest, node)

	if parent == nil && len(node.Children) == 0 {
		return
	}
	_, _ = fmt.Fprintln(w, "\nRelated:")
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	if parent != nil {
		_, _ = fmt.Fprintf(tw, "  belongs to\t%s\t%s\n", parent.ref(), dash(parent.Phase))
	}
	for _, c := range node.Children {
		_, _ = fmt.Fprintf(tw, "  owns\t%s\t%s\n", c.ref(), dash(c.Phase))
	}
	_ = tw.Flush()
}

func findParent(forest []*treeNode, target *treeNode) *treeNode {
	for _, n := range forest {
		for _, c := range n.Children {
			if c == target {
				return n
			}
		}
		if p := findParent(n.Children, target); p != nil {
			return p
		}
	}
	return nil
}
