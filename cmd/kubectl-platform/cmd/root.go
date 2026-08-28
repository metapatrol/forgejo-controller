// Package cmd implements the kubectl-platform plugin.
//
// Every command here talks to the Kubernetes API, never to platformd's REST
// API: the kubeconfig already carries the caller's identity, and the operator's
// CRDs already carry the answer. That keeps authentication, authorization and
// audit exactly where the cluster puts them, and means a command can never show
// more than the caller is allowed to see.
package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"github.com/spf13/cobra"
	appsv1 "k8s.io/api/apps/v1"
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
	kubeconfig string
	context    string
	namespace  string

	// clientFn builds the API client. Tests replace it with a fake.
	clientFn func() (client.Client, error)

	// fetchFn performs raw API reads for "get", which asks the API server to
	// render the CRDs' printer columns itself. Tests replace it.
	fetchFn resourceFetcher

	// resolvedNS caches the discovered operator namespace for the invocation.
	resolvedNS string
}

// defaultOperatorNamespace is the chart's default install namespace, used when
// the operator's Deployment cannot be found.
const defaultOperatorNamespace = "platform-system"

// operatorNamespaceLabel selects the operator's own Deployment. The chart is
// named platformd, so its workload carries this regardless of release name.
const operatorNamespaceLabel = "platformd"

// Execute builds the command tree and runs it.
func Execute() error {
	return NewRootCommand().Execute()
}

// NewRootCommand assembles the plugin's command tree.
func NewRootCommand() *cobra.Command {
	o := &options{}
	o.clientFn = o.newClient

	name, viaKubectl := invocation()
	root := &cobra.Command{
		Use:   name,
		Short: "Inspect platform-operator resources through the Kubernetes API",
		Long: `Inspect the platform-operator's resources through the Kubernetes API.

Authentication comes from the kubeconfig, exactly as for kubectl, so this plugin
holds no credentials of its own and can never read more than its caller may.

The commands answer questions that span resources — plain "kubectl get" already
covers a single kind:

  get        list platform resources, with short names and an "all"
  status     health of every platform resource in one table
  tree       the reference graph, from the Platform down to its leaves
  describe   one resource with its conditions, relatives and referenced Secrets
  oidc       a ForgeOAuthApplication's client configuration, ready to paste
  rotate     force a credential rotation the way the operator supports it`,
		SilenceUsage:  true,
		SilenceErrors: false,
	}

	root.PersistentFlags().StringVar(&o.kubeconfig, "kubeconfig", "",
		"Path to the kubeconfig file (env: KUBECONFIG)")
	root.PersistentFlags().StringVar(&o.context, "context", "",
		"Name of the kubeconfig context to use")
	root.PersistentFlags().StringVarP(&o.namespace, "namespace", "n", "",
		"Namespace to resolve Secrets in when a resource does not name one")

	if viaKubectl {
		// cobra builds a subcommand's path from the root's name, so naming the
		// root "kubectl platform" would render "kubectl get" three levels down.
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
// kubectl runs the binary as "kubectl-platform" but users type
// "kubectl platform"; a binary renamed and invoked directly stands alone.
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

// newScheme returns a scheme with the core types and the operator's CRDs.
func newScheme() *runtime.Scheme {
	s := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(s))
	utilruntime.Must(platformv1alpha1.AddToScheme(s))
	return s
}

// restConfig resolves the kubeconfig the same way kubectl does: the --kubeconfig
// flag, then KUBECONFIG, then ~/.kube/config, then the in-cluster service
// account when the plugin runs inside a Pod.
func (o *options) restConfig() (*rest.Config, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	if o.kubeconfig != "" {
		rules.ExplicitPath = o.kubeconfig
	}
	overrides := &clientcmd.ConfigOverrides{}
	if o.context != "" {
		overrides.CurrentContext = o.context
	}
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, overrides).ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("loading kubeconfig: %w", err)
	}

	// Note: the client-go rate limiter is deliberately left at its default.
	// controller-runtime builds one REST client per GroupVersionKind, so the
	// fourteen concurrent list calls draw on fourteen separate token buckets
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

// operatorNamespace is where the operator writes the Secrets that carry no
// namespace of their own. It is deliberately not the kubeconfig's current
// namespace: every CRD here is cluster-scoped, so the namespace a user happens
// to be pointed at says nothing about where the operator runs. --namespace
// wins; otherwise the operator's own Deployment is located, and failing that
// the chart's default install namespace stands in.
func (o *options) operatorNamespace(ctx context.Context, c client.Client) string {
	if o.namespace != "" {
		return o.namespace
	}
	if o.resolvedNS != "" {
		return o.resolvedNS
	}

	o.resolvedNS = defaultOperatorNamespace
	var deployments appsv1.DeploymentList
	if err := c.List(ctx, &deployments, client.MatchingLabels{"app.kubernetes.io/name": operatorNamespaceLabel}); err == nil {
		if len(deployments.Items) > 0 {
			o.resolvedNS = deployments.Items[0].Namespace
		}
	}
	return o.resolvedNS
}

// withClient runs fn with a ready API client.
func (o *options) withClient(ctx context.Context, fn func(context.Context, client.Client) error) error {
	c, err := o.clientFn()
	if err != nil {
		return err
	}
	return fn(ctx, c)
}
