package cmd

import (
	"context"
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

// The eleven list calls run concurrently, so the order they finish in is
// arbitrary. Warnings have to come back sorted or the output would differ
// between two runs against the same cluster.
func TestFetchSnapshotReturnsWarningsInAStableOrder(t *testing.T) {
	denied := map[string]bool{
		"TeamList": true, "WebhookList": true, "UserList": true,
	}
	c := fake.NewClientBuilder().
		WithScheme(newScheme()).
		WithObjects(&forgejov1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "platform"}}).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				kind := list.GetObjectKind().GroupVersionKind().Kind
				if kind == "" {
					if gvks, _, err := newScheme().ObjectKinds(list); err == nil && len(gvks) > 0 {
						kind = gvks[0].Kind
					}
				}
				if denied[kind] {
					return apierrors.NewForbidden(schema.GroupResource{Resource: kind}, "", nil)
				}
				return c.List(ctx, list, opts...)
			},
		}).
		Build()

	first, err := fetchSnapshot(context.Background(), c)
	require.NoError(t, err)
	require.Len(t, first.Warnings, 3)
	assert.Equal(t, []string{"Team", "User", "Webhook"},
		[]string{kindOf(first.Warnings[0]), kindOf(first.Warnings[1]), kindOf(first.Warnings[2])})

	// A partial read is still a useful read.
	require.Len(t, first.Orgs, 1)
	assert.Equal(t, "platform", first.Orgs[0].Name)

	for i := 0; i < 20; i++ {
		next, err := fetchSnapshot(context.Background(), c)
		require.NoError(t, err)
		assert.Equal(t, first.Warnings, next.Warnings, "warning order must not drift between runs")
	}
}

func TestFetchSnapshotFailsWhenNothingIsReadable(t *testing.T) {
	c := fake.NewClientBuilder().
		WithScheme(newScheme()).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(context.Context, client.WithWatch, client.ObjectList, ...client.ListOption) error {
				return apierrors.NewForbidden(schema.GroupResource{Resource: "everything"}, "", nil)
			},
		}).
		Build()

	_, err := fetchSnapshot(context.Background(), c)
	assert.ErrorContains(t, err, "no forge resources are readable")
}

// kindOf pulls the leading kind name out of a "Kind: message" warning.
func kindOf(warning string) string {
	for i, r := range warning {
		if r == ':' {
			return warning[:i]
		}
	}
	return warning
}
