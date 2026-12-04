// Package cmd implements the kubectl-forgejo plugin.
//
// Every command here talks to the Kubernetes API, never to forgejo-controller's REST
// API: the kubeconfig already carries the caller's identity, and the controller's
// CRDs already carry the answer. That keeps authentication, authorization and
// audit exactly where the cluster puts them, and means a command can never show
// more than the caller is allowed to see.
package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"github.com/spf13/cobra"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// options holds the kubeconfig selection shared by every subcommand. It mirrors
// the flags kubectl itself accepts, so muscle memory carries over.
type options struct {
	kubeconfig    string
	context       string
	namespace     string
	allNamespaces bool

	// clientFn builds the API client. Tests replace it with a fake.
	clientFn func() (client.Client, error)

	// fetchFn performs raw API reads for "get", which asks the API server to
	// render the CRDs' printer columns itself. Tests replace it.
	fetchFn resourceFetcher

	// resolvedNS caches the kubeconfig's namespace for the invocation.
	resolvedNS string
}

// Execute builds the command tree and runs it, printing any error itself.
//
// cobra's own error output names the root command, which is "forgejo": its
// suggestion to run "forgejo --help" sent a kubectl user to a command that does
// not exist. Printing here lets the hint carry the kubectl prefix.
func Execute() error {
	root := NewRootCommand()
	cmd, err := root.ExecuteC()
	if err == nil || errors.Is(err, errNotHealthy) {
		return err
	}
	_, _ = fmt.Fprintln(root.ErrOrStderr(), "Error: "+err.Error())
	if isUsageError(err) {
		path := cmd.CommandPath()
		if _, viaKubectl := invocation(); viaKubectl {
			path = "kubectl " + path
		}
		_, _ = fmt.Fprintf(root.ErrOrStderr(), "Run '%s --help' for usage.\n", path)
	}
	return err
}

// isUsageError tells a mistyped command line from a failure to do the work. Only
// the former earns a pointer to --help.
func isUsageError(err error) bool {
	msg := err.Error()
	for _, prefix := range []string{"unknown command", "unknown flag", "unknown shorthand flag", "flag needs an argument", "invalid argument", "accepts ", "requires "} {
		if strings.HasPrefix(msg, prefix) {
			return true
		}
	}
	return false
}

// NewRootCommand assembles the plugin's command tree.
func NewRootCommand() *cobra.Command {
	o := &options{}
	o.clientFn = o.newClient

	name, viaKubectl := invocation()
	root := &cobra.Command{
		Use:   name,
		Short: "Inspect forgejo-controller resources through the Kubernetes API",
		Long: `Inspect the forgejo-controller's resources through the Kubernetes API.

Authentication comes from the kubeconfig, exactly as for kubectl, so this plugin
holds no credentials of its own and can never read more than its caller may.

The commands answer questions that span resources — plain "kubectl get" already
covers a single kind:

  get        list forge resources, with short names and an "all"
  status     health of every forge resource in one table
  tree       the reference graph, from the Forgejo down to its leaves
  describe   one resource with its conditions, relatives and referenced Secrets
  oidc       an OAuthApplication's client configuration, ready to paste
  rotate     force a credential rotation the way the controller supports it`,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(*cobra.Command, []string) error {
			// kubectl lets -A win silently; here a listing that quietly ignores
			// the namespace it was given looks like a bug, so say it instead.
			if o.allNamespaces && o.namespace != "" {
				return errors.New("--all-namespaces and --namespace cannot be combined")
			}
			return nil
		},
	}

	root.PersistentFlags().StringVar(&o.kubeconfig, "kubeconfig", "",
		"Path to the kubeconfig file (env: KUBECONFIG)")
	root.PersistentFlags().StringVar(&o.context, "context", "",
		"Name of the kubeconfig context to use")
	root.PersistentFlags().StringVarP(&o.namespace, "namespace", "n", "",
		"Namespace to work in (default: the kubeconfig's current namespace; status and tree span all namespaces)")
	root.PersistentFlags().BoolVarP(&o.allNamespaces, "all-namespaces", "A", false,
		"Work across every namespace the caller may read")

	o.registerNamespaceCompletion(root)

	if viaKubectl {
		// cobra builds a subcommand's path from the root's name, so naming the
		// root "kubectl forgejo" would render "kubectl get" three levels down.
		// The root keeps its own one-word name and the templates carry the
		// kubectl prefix instead.
		prefixUsage(root, "kubectl ")
	}

	root.AddCommand(
		newGetCommand(o),
		newStatusCommand(o),
		newTreeCommand(o),
		newDescribeCommand(o),
		newOIDCCommand(o),
		newRotateCommand(o),
		newVersionCommand(),
		newCompletionCommand(),
	)
	return root
}

// invocation reports the command's own name and whether kubectl fronts it.
// kubectl runs the binary as "kubectl-forgejo" but users type
// "kubectl forgejo"; a binary renamed and invoked directly stands alone.
func invocation() (name string, viaKubectl bool) {
	base := filepath.Base(os.Args[0])
	if strings.HasPrefix(base, "kubectl-") {
		return strings.TrimPrefix(base, "kubectl-"), true
	}
	return base, false
}

// prefixUsage rewrites the help templates so every rendered command path is
// preceded by the driver that invokes it. Subcommands inherit the root's
// templates, so setting them once covers the whole tree.
func prefixUsage(root *cobra.Command, prefix string) {
	rewrite := func(tpl string) string {
		tpl = strings.ReplaceAll(tpl, "{{.UseLine}}", prefix+"{{.UseLine}}")
		return strings.ReplaceAll(tpl, "{{.CommandPath}}", prefix+"{{.CommandPath}}")
	}
	root.SetUsageTemplate(rewrite(root.UsageTemplate()))
	root.SetHelpTemplate(rewrite(root.HelpTemplate()))
}

// newScheme returns a scheme with the core types and the controller's CRDs.
func newScheme() *runtime.Scheme {
	s := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(s))
	utilruntime.Must(forgejov1alpha1.AddToScheme(s))
	return s
}

// restConfig resolves the kubeconfig the same way kubectl does: the --kubeconfig
// flag, then KUBECONFIG, then ~/.kube/config, then the in-cluster service
// account when the plugin runs inside a Pod.
func (o *options) clientConfig() clientcmd.ClientConfig {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	if o.kubeconfig != "" {
		rules.ExplicitPath = o.kubeconfig
	}
	overrides := &clientcmd.ConfigOverrides{}
	if o.context != "" {
		overrides.CurrentContext = o.context
	}
	return clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, overrides)
}

func (o *options) restConfig() (*rest.Config, error) {
	cfg, err := o.clientConfig().ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("loading kubeconfig: %w", err)
	}

	// Note: the client-go rate limiter is deliberately left at its default.
	// controller-runtime builds one REST client per GroupVersionKind, so the
	// ten concurrent list calls draw on ten separate token buckets
	// and the limiter never binds — measured: QPS=1, Burst=1 changes nothing.
	return cfg, nil
}

func (o *options) newClient() (client.Client, error) {
	cfg, err := o.restConfig()
	if err != nil {
		return nil, err
	}
	c, err := client.New(cfg, client.Options{Scheme: newScheme()})
	if err != nil {
		return nil, fmt.Errorf("connecting to the cluster: %w", err)
	}
	return c, nil
}

// namespaceOrDefault is the namespace commands operate in: --namespace when
// given, otherwise the kubeconfig's current one — the same rule kubectl follows.
// --all-namespaces overrides both.
func (o *options) namespaceOrDefault() string {
	if o.allNamespaces {
		return ""
	}
	if o.namespace != "" {
		return o.namespace
	}
	if o.resolvedNS == "" {
		o.resolvedNS = "default"
		if ns, _, err := o.clientConfig().Namespace(); err == nil && ns != "" {
			o.resolvedNS = ns
		}
	}
	return o.resolvedNS
}

// spanNamespaces is the namespace the views spanning resources (status, tree)
// list: the one -n names, otherwise every namespace (""). They do not fall back
// to the kubeconfig's namespace the way single-resource commands do, because
// the resources of one instance need not share a namespace, and a view of half
// of them would look complete.
func (o *options) spanNamespaces() string {
	if o.allNamespaces {
		return ""
	}
	return o.namespace
}

// withClient runs fn with a ready API client.
func (o *options) withClient(ctx context.Context, fn func(context.Context, client.Client) error) error {
	c, err := o.clientFn()
	if err != nil {
		return err
	}
	return fn(ctx, c)
}
