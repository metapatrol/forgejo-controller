package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	openapi "forgejo.metapatrol.local/platform/forge-operator/api"
	forgev1alpha1 "forgejo.metapatrol.local/platform/forge-operator/api/v1alpha1"
)

func newTestServer(objs ...client.Object) *httptest.Server {
	scheme := runtime.NewScheme()
	_ = forgev1alpha1.AddToScheme(scheme)
	_ = clientgoscheme.AddToScheme(scheme)
	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(objs...).
		Build()
	h := NewHandler(fakeClient)
	router := chi.NewRouter()
	openapi.HandlerFromMux(h, router)
	return httptest.NewServer(router)
}

// --- Forgejo tests ---

func TestListForgejos_Empty(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/forgejos")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusOK, resp.StatusCode)

	var body openapi.ForgejoList
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	assert.Empty(t, body.Items)
}

func TestListForgejos_WithOne(t *testing.T) {
	instance := &forgev1alpha1.Forgejo{
		ObjectMeta: metav1.ObjectMeta{Name: "my-instance"},
	}
	srv := newTestServer(instance)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/forgejos")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusOK, resp.StatusCode)

	var body openapi.ForgejoList
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	assert.Len(t, body.Items, 1)
	assert.Equal(t, "my-instance", body.Items[0].Name)
}

func TestGetForgejo_Found(t *testing.T) {
	instance := &forgev1alpha1.Forgejo{
		ObjectMeta: metav1.ObjectMeta{Name: "my-instance"},
	}
	srv := newTestServer(instance)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/forgejos/my-instance")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusOK, resp.StatusCode)

	var body openapi.Forgejo
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	assert.Equal(t, "my-instance", body.Name)
}

func TestGetForgejo_NotFound(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/forgejos/does-not-exist")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

// --- Organization tests ---

func TestListOrganizations_Empty(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/organizations")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusOK, resp.StatusCode)

	var body openapi.OrganizationList
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	assert.Empty(t, body.Items)
}

func TestListOrganizations_WithOne(t *testing.T) {
	org := &forgev1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Name: "my-org"},
		Spec: forgev1alpha1.OrganizationSpec{
			DisplayName: "My Org",
			Visibility:  "public",
		},
	}
	srv := newTestServer(org)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/organizations")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusOK, resp.StatusCode)

	var body openapi.OrganizationList
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	assert.Len(t, body.Items, 1)
	assert.Equal(t, "my-org", body.Items[0].Name)
}

func TestGetOrganization_Found(t *testing.T) {
	org := &forgev1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Name: "my-org"},
		Spec: forgev1alpha1.OrganizationSpec{
			DisplayName: "My Org",
			Visibility:  "public",
		},
	}
	srv := newTestServer(org)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/organizations/my-org")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusOK, resp.StatusCode)

	var body openapi.Organization
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	assert.Equal(t, "my-org", body.Name)
}

func TestGetOrganization_NotFound(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/organizations/ghost")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}
