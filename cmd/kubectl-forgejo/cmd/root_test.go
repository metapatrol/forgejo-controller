package cmd

import (
	"bytes"
	"os"
	"testing"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
)

func TestNewRootCommandWiresEverySubcommand(t *testing.T) {
	root := NewRootCommand()

	names := map[string]bool{}
	for _, c := range root.Commands() {
		names[c.Name()] = true
	}
	for _, want := range []string{"status", "tree", "describe", "oidc", "rotate", "version", "completion"} {
		assert.True(t, names[want], "missing subcommand %q", want)
	}

	for _, flag := range []string{"kubeconfig", "context", "namespace"} {
		assert.NotNil(t, root.PersistentFlags().Lookup(flag), "missing persistent flag %q", flag)
	}
}

// kubectl invokes the binary as "kubectl-forgejo" but users type
// "kubectl forgejo", so the help has to read the way it is used — including
// for subcommands, whose path cobra builds from the root's name.
func TestHelpRendersThePluginInvocation(t *testing.T) {
	original := os.Args[0]
	t.Cleanup(func() { os.Args[0] = original })

	os.Args[0] = "/usr/local/bin/kubectl-forgejo"
	name, viaKubectl := invocation()
	assert.Equal(t, "forgejo", name)
	assert.True(t, viaKubectl)

	root := NewRootCommand()
	get, _, err := root.Find([]string{"get"})
	require.NoError(t, err)

	var buf bytes.Buffer
	get.SetOut(&buf)
	require.NoError(t, get.Usage())
	assert.Contains(t, buf.String(), "kubectl forgejo get")
	assert.NotContains(t, buf.String(), "\n  kubectl get ")

	os.Args[0] = "/tmp/forge-inspect"
	name, viaKubectl = invocation()
	assert.Equal(t, "forge-inspect", name)
	assert.False(t, viaKubectl)

	buf.Reset()
	standalone := NewRootCommand()
	standalone.SetOut(&buf)
	require.NoError(t, standalone.Usage())
	assert.Contains(t, buf.String(), "forge-inspect")
	assert.NotContains(t, buf.String(), "kubectl")
}

func TestNewSchemeKnowsTheOperatorsCRDsAndCoreTypes(t *testing.T) {
	s := newScheme()

	require.True(t, s.Recognizes(schemeGV.WithKind("OAuthApplication")))
	require.True(t, s.Recognizes(schemeGV.WithKind("User")))
	assert.True(t, s.Recognizes(corev1GV.WithKind("Secret")))
}

var (
	schemeGV = forgejov1alpha1.GroupVersion
	corev1GV = corev1.SchemeGroupVersion
)

// --all-namespaces beats --namespace, and --namespace beats the kubeconfig.
// The controller's own namespace no longer enters into it: every Secret is looked
// up beside the resource that names it.
func TestNamespaceSelection(t *testing.T) {
	o, _ := newTestOptions()

	o.namespace = "games"
	assert.Equal(t, "games", o.namespaceOrDefault())

	o.allNamespaces = true
	assert.Equal(t, "", o.namespaceOrDefault(), "all-namespaces lists across every namespace")
}
