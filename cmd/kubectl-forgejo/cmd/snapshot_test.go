package cmd

import (
	"context"
	"errors"
	"strings"
	"testing"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

// deniedClient refuses to list the kinds named, with the error given.
func deniedClient(denied map[string]error, objs ...client.Object) client.Client {
	return fake.NewClientBuilder().
		WithScheme(newScheme()).
		WithObjects(objs...).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				kind := list.GetObjectKind().GroupVersionKind().Kind
				if kind == "" {
					if gvks, _, err := newScheme().ObjectKinds(list); err == nil && len(gvks) > 0 {
						kind = gvks[0].Kind
					}
				}
				if err, ok := denied[strings.TrimSuffix(kind, "List")]; ok {
					return err
				}
				if err, ok := denied["*"]; ok {
					return err
				}
				return c.List(ctx, list, opts...)
			},
		}).
		Build()
}

func forbidden() error {
	return apierrors.NewForbidden(schema.GroupResource{Resource: "x"}, "", nil)
}

// The eleven list calls run concurrently, so the order they finish in is
// arbitrary. Warnings have to come back in a fixed order or the output would
// differ between two runs against the same cluster. Kinds RBAC refuses share
// one line: one per kind buried the listing they came with.
func TestFetchSnapshotReportsRefusedKindsOnOneStableLine(t *testing.T) {
	c := deniedClient(map[string]error{"Team": forbidden(), "Webhook": forbidden(), "User": forbidden()},
		&forgejov1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "platform"}})

	first, err := fetchSnapshot(context.Background(), c, "")
	require.NoError(t, err)
	assert.Equal(t, []string{"not allowed to list User, Team, Webhook across all namespaces; they are left out"}, first.Warnings)
	assert.Equal(t, 3, first.Unreadable)

	// A partial read is still a useful read.
	require.Len(t, first.Orgs, 1)
	assert.Equal(t, "platform", first.Orgs[0].Name)

	for i := 0; i < 20; i++ {
		next, err := fetchSnapshot(context.Background(), c, "")
		require.NoError(t, err)
		assert.Equal(t, first.Warnings, next.Warnings, "warning order must not drift between runs")
	}
}

func TestFetchSnapshotKeepsOtherFailuresApart(t *testing.T) {
	c := deniedClient(map[string]error{"Team": errors.New("no matches for kind"), "User": forbidden()})

	snap, err := fetchSnapshot(context.Background(), c, testNamespace)
	require.NoError(t, err)
	assert.Equal(t, []string{
		"not allowed to list User in namespace " + testNamespace + "; they are left out",
		"could not list Team: no matches for kind",
	}, snap.Warnings)
}

func TestFetchSnapshotFailsWhenNothingIsReadable(t *testing.T) {
	_, err := fetchSnapshot(context.Background(), deniedClient(map[string]error{"*": forbidden()}), "")
	assert.ErrorContains(t, err, "not allowed to list forge resources across all namespaces")

	_, err = fetchSnapshot(context.Background(), deniedClient(map[string]error{"*": errors.New("connection refused")}), "")
	assert.EqualError(t, err, "cannot list forge resources: connection refused")
}

// A caller whose RBAC ends at a namespace still gets that namespace, with a
// warning, rather than nothing at all.
func TestReadSnapshotFallsBackToTheCurrentNamespace(t *testing.T) {
	inner := fake.NewClientBuilder().WithScheme(newScheme()).WithObjects(
		&forgejov1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "platform"}},
	).Build()
	c := interceptor.NewClient(inner, interceptor.Funcs{
		List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			lo := &client.ListOptions{}
			lo.ApplyOptions(opts)
			if lo.Namespace == "" {
				return forbidden()
			}
			return c.List(ctx, list, opts...)
		},
	})

	o := &options{resolvedNS: testNamespace}
	snap, err := o.readSnapshot(context.Background(), c, "")
	require.NoError(t, err)
	require.Len(t, snap.Orgs, 1)
	assert.Equal(t, testNamespace, snap.Scope)
	assert.Contains(t, snap.Warnings[0], "showing namespace "+testNamespace+" only")

	o.allNamespaces = true
	_, err = o.readSnapshot(context.Background(), c, "")
	assert.ErrorContains(t, err, "name a namespace you may read with -n")
}
