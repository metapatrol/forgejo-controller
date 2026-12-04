package cmd

import (
	"context"
	"io"
	"testing"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func appIn(namespace, name string) *forgejov1alpha1.OAuthApplication {
	return &forgejov1alpha1.OAuthApplication{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name}}
}

func TestGetOneFindsAUniqueNameFromAnyNamespace(t *testing.T) {
	o, c := newTestOptions(appIn("apps", "grafana"))
	o.namespace = "" // no -n
	o.resolvedNS = "default"

	var app forgejov1alpha1.OAuthApplication
	require.NoError(t, o.getOne(context.Background(), c, "OAuthApplication", "grafana", &app))
	assert.Equal(t, "apps", app.Namespace)
}

func TestGetOneAsksForANamespaceWhenTheNameIsAmbiguous(t *testing.T) {
	o, c := newTestOptions(appIn("apps", "grafana"), appIn("ops", "grafana"))
	o.namespace = ""
	o.resolvedNS = "default"

	var app forgejov1alpha1.OAuthApplication
	err := o.getOne(context.Background(), c, "OAuthApplication", "grafana", &app)
	assert.EqualError(t, err, "OAuthApplication/grafana exists in several namespaces (apps, ops); pick one with -n")

	// -A asks the same question rather than failing on an empty namespace.
	o.allNamespaces = true
	err = o.getOne(context.Background(), c, "OAuthApplication", "grafana", &app)
	assert.ErrorContains(t, err, "pick one with -n")
}

func TestGetOneHonoursAnExplicitNamespace(t *testing.T) {
	o, c := newTestOptions(appIn("apps", "grafana"))
	o.namespace = "ops"

	var app forgejov1alpha1.OAuthApplication
	err := o.getOne(context.Background(), c, "OAuthApplication", "grafana", &app)
	assert.EqualError(t, err, "OAuthApplication/grafana not found in namespace ops")
}

func TestGetOneAcceptsKindSlashName(t *testing.T) {
	o, c := newTestOptions(appIn(testNamespace, "grafana"))

	var app forgejov1alpha1.OAuthApplication
	require.NoError(t, o.getOne(context.Background(), c, "OAuthApplication", "oauthapp/grafana", &app))

	err := o.getOne(context.Background(), c, "OAuthApplication", "user/grafana", &app)
	assert.EqualError(t, err, `expected the name of an OAuthApplication, got "user/grafana"`)
}

// A caller who may not list across namespaces gets the answer for the
// namespace that was tried, not a "forbidden" for a search they did not ask for.
func TestGetOneStaysInItsNamespaceWhenItMayNotLookFurther(t *testing.T) {
	_, c := newTestOptions()
	o := &options{resolvedNS: "default"}
	denying := &listDenier{Client: c}

	var app forgejov1alpha1.OAuthApplication
	err := o.getOne(context.Background(), denying, "OAuthApplication", "grafana", &app)
	assert.EqualError(t, err, "OAuthApplication/grafana not found in namespace default")
}

type listDenier struct{ client.Client }

func (l *listDenier) List(context.Context, client.ObjectList, ...client.ListOption) error {
	return apierrors.NewForbidden(schema.GroupResource{Resource: "oauthapplications"}, "", nil)
}

func TestRotateRejectsAnUnknownSubcommand(t *testing.T) {
	o, _ := newTestOptions()
	_, _, err := run(t, newRotateCommand(o), "token", "automation")
	assert.ErrorContains(t, err, `unknown command "token"`)
}

func TestRotateWithoutATerminalSaysToPassYes(t *testing.T) {
	ok, err := confirm(emptyReader{}, &discard{}, "Rotate now?")
	assert.False(t, ok)
	assert.ErrorContains(t, err, "pass --yes")
}

type emptyReader struct{}

func (emptyReader) Read([]byte) (int, error) { return 0, io.EOF }

type discard struct{}

func (*discard) Write(p []byte) (int, error) { return len(p), nil }

func TestAllNamespacesAndNamespaceCannotBeCombined(t *testing.T) {
	root := NewRootCommand()
	_, _, err := run(t, root, "status", "-A", "-n", "forge")
	assert.EqualError(t, err, "--all-namespaces and --namespace cannot be combined")
}
