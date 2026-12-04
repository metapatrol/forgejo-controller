package cmd

import (
	"context"
	"fmt"
	"sort"
	"strings"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"github.com/spf13/cobra"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func newCompletionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "completion [bash|zsh|fish|powershell]",
		Short: "Generate a shell completion script",
		Long: `Generate a shell completion script for kubectl-forgejo.

Behind kubectl (1.26 and later), completion needs no script from here: kubectl
runs an executable named kubectl_complete-forgejo from PATH and passes it the
words to complete. Make it forward them to the plugin:

  cat > ~/.local/bin/kubectl_complete-forgejo <<'SH'
  #!/bin/sh
  exec kubectl forgejo __complete "$@"
  SH
  chmod +x ~/.local/bin/kubectl_complete-forgejo

For the binary invoked on its own, source a script instead:

  source <(kubectl-forgejo completion bash)
  kubectl-forgejo completion fish | source
`,
		ValidArgs:             []string{"bash", "zsh", "fish", "powershell"},
		Args:                  cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
		DisableFlagsInUseLine: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			switch args[0] {
			case "bash":
				return cmd.Root().GenBashCompletion(out)
			case "zsh":
				return cmd.Root().GenZshCompletion(out)
			case "fish":
				return cmd.Root().GenFishCompletion(out, true)
			case "powershell":
				return cmd.Root().GenPowerShellCompletionWithDesc(out)
			default:
				return fmt.Errorf("unsupported shell %q", args[0])
			}
		},
	}
}

// ─── argument and flag completion ─────────────────────────────────────────────
//
// Completion runs the plugin itself ("kubectl forgejo __complete ..."), so it
// reads names from the cluster exactly as a command would, with the same
// kubeconfig, context and namespace flags. A failed read completes nothing
// rather than printing an error into the shell.

const noFiles = cobra.ShellCompDirectiveNoFileComp

// completeFormats offers the values -o accepts.
func completeFormats(cmd *cobra.Command, formats ...string) {
	_ = cmd.RegisterFlagCompletionFunc("output", cobra.FixedCompletions(formats, noFiles))
}

// registerNamespaceCompletion completes -n from the namespaces the caller may list.
func (o *options) registerNamespaceCompletion(root *cobra.Command) {
	_ = root.RegisterFlagCompletionFunc("namespace", func(cmd *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		c, err := o.clientFn()
		if err != nil {
			return nil, noFiles
		}
		var list corev1.NamespaceList
		if err := c.List(completionContext(cmd), &list); err != nil {
			return nil, noFiles
		}
		var out []string
		for _, ns := range list.Items {
			if strings.HasPrefix(ns.Name, toComplete) {
				out = append(out, ns.Name)
			}
		}
		return out, noFiles
	})
}

// completeGetArgs completes "get": resource names first, then the names of
// that kind.
func (o *options) completeGetArgs(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	switch len(args) {
	case 0:
		if kind, prefix, ok := strings.Cut(toComplete, "/"); ok {
			return o.completeRefs(cmd, kind, prefix)
		}
		out := []string{"all"}
		for _, k := range kinds {
			out = append(out, k.Plural)
			out = append(out, k.Aliases...)
		}
		return withPrefix(out, toComplete), noFiles
	case 1:
		if strings.Contains(args[0], "/") || strings.Contains(args[0], ",") {
			return nil, noFiles
		}
		kind, ok := resolveKind(args[0])
		if !ok {
			return nil, noFiles
		}
		return withPrefix(o.namesOf(cmd, kind), toComplete), noFiles
	default:
		return nil, noFiles
	}
}

// completeResourceRef completes the "kind/name" argument of describe and tree.
func (o *options) completeResourceRef(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, noFiles
	}
	if kind, prefix, ok := strings.Cut(toComplete, "/"); ok {
		return o.completeRefs(cmd, kind, prefix)
	}
	out := make([]string, 0, len(kinds))
	for _, k := range kinds {
		out = append(out, strings.ToLower(k.Kind)+"/")
	}
	return withPrefix(out, toComplete), noFiles | cobra.ShellCompDirectiveNoSpace
}

func (o *options) completeRefs(cmd *cobra.Command, rawKind, prefix string) ([]string, cobra.ShellCompDirective) {
	kind, ok := resolveKind(rawKind)
	if !ok {
		return nil, noFiles
	}
	var out []string
	for _, name := range withPrefix(o.namesOf(cmd, kind), prefix) {
		out = append(out, rawKind+"/"+name)
	}
	return out, noFiles
}

// completeNamesOf completes a single argument naming a resource of one kind.
func (o *options) completeNamesOf(kind string) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, noFiles
		}
		return withPrefix(o.namesOf(cmd, kind), toComplete), noFiles
	}
}

// namesOf lists the names of one kind: in the namespace -n names, otherwise in
// every namespace, falling back to the kubeconfig's namespace when the caller
// may not list cluster-wide. Names that occur in several namespaces appear once.
func (o *options) namesOf(cmd *cobra.Command, kind string) []string {
	c, err := o.clientFn()
	if err != nil {
		return nil
	}
	ctx := completionContext(cmd)
	list := &metav1.PartialObjectMetadataList{}
	list.SetGroupVersionKind(forgejov1alpha1.GroupVersion.WithKind(kind + "List"))

	ns := o.namespace
	err = c.List(ctx, list, client.InNamespace(ns))
	if err != nil && ns == "" && !o.allNamespaces {
		err = c.List(ctx, list, client.InNamespace(o.namespaceOrDefault()))
	}
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, item := range list.Items {
		if !seen[item.Name] {
			seen[item.Name] = true
			out = append(out, item.Name)
		}
	}
	sort.Strings(out)
	return out
}

func withPrefix(candidates []string, prefix string) []string {
	var out []string
	for _, c := range candidates {
		if strings.HasPrefix(c, prefix) {
			out = append(out, c)
		}
	}
	return out
}

func completionContext(cmd *cobra.Command) context.Context {
	if ctx := cmd.Context(); ctx != nil {
		return ctx
	}
	return context.Background()
}
