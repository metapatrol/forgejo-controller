package cmd

import (
	"bytes"
	"context"
	"os"
	"testing"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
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

// kubectl invokes the binary as "kubectl-platform" but users type
// "kubectl platform", so the help has to read the way it is used — including
// for subcommands, whose path cobra builds from the root's name.
func TestHelpRendersThePluginInvocation(t *testing.T) {
	original := os.Args[0]
	t.Cleanup(func() { os.Args[0] = original })

	os.Args[0] = "/usr/local/bin/kubectl-platform"
	name, viaKubectl := invocation()
	assert.Equal(t, "platform", name)
	assert.True(t, viaKubectl)

	root := NewRootCommand()
	get, _, err := root.Find([]string{"get"})
	require.NoError(t, err)

	var buf bytes.Buffer
	get.SetOut(&buf)
	require.NoError(t, get.Usage())
	assert.Contains(t, buf.String(), "kubectl platform get")
	assert.NotContains(t, buf.String(), "\n  kubectl get ")

	os.Args[0] = "/tmp/platform-inspect"
	name, viaKubectl = invocation()
	assert.Equal(t, "platform-inspect", name)
	assert.False(t, viaKubectl)

	buf.Reset()
	standalone := NewRootCommand()
	standalone.SetOut(&buf)
	require.NoError(t, standalone.Usage())
	assert.Contains(t, buf.String(), "platform-inspect")
	assert.NotContains(t, buf.String(), "kubectl")
}

func TestNewSchemeKnowsTheOperatorsCRDsAndCoreTypes(t *testing.T) {
	s := newScheme()

	require.True(t, s.Recognizes(schemeGV.WithKind("ForgeOAuthApplication")))
	require.True(t, s.Recognizes(schemeGV.WithKind("PlatformUser")))
	assert.True(t, s.Recognizes(corev1GV.WithKind("Secret")))
}

var (
	schemeGV = platformv1alpha1.GroupVersion
	corev1GV = corev1.SchemeGroupVersion
)

// The kubeconfig's namespace is meaningless here — every CRD is cluster-scoped —
// so the operator's own Deployment decides where its Secrets are looked up.
func TestOperatorNamespaceFollowsTheOperatorsDeployment(t *testing.T) {
	deployment := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{
		Name:      "platform-operator-platformd",
		Namespace: "platform-ops",
		Labels:    map[string]string{"app.kubernetes.io/name": operatorNamespaceLabel},
	}}

	o, c := newTestOptions(deployment)
	o.namespace = ""
	assert.Equal(t, "platform-ops", o.operatorNamespace(context.Background(), c))
}

func TestOperatorNamespaceFallsBackToTheChartDefault(t *testing.T) {
	o, c := newTestOptions()
	o.namespace = ""
	assert.Equal(t, defaultOperatorNamespace, o.operatorNamespace(context.Background(), c))
}

func TestOperatorNamespaceHonoursTheFlag(t *testing.T) {
	deployment := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{
		Name:      "platform-operator-platformd",
		Namespace: "platform-ops",
		Labels:    map[string]string{"app.kubernetes.io/name": operatorNamespaceLabel},
	}}

	o, c := newTestOptions(deployment)
	o.namespace = "explicit"
	assert.Equal(t, "explicit", o.operatorNamespace(context.Background(), c))
}
