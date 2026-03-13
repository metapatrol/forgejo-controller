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

	openapi "forgejo.metapatrol.local/platform/platform-operator/api"
	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
)

func newTestServer(objs ...client.Object) *httptest.Server {
	scheme := runtime.NewScheme()
	_ = platformv1alpha1.AddToScheme(scheme)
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

// --- Platform tests ---

func TestListPlatforms_Empty(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/platforms")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusOK, resp.StatusCode)

	var body openapi.PlatformList
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	assert.Empty(t, body.Items)
}

func TestListPlatforms_WithOne(t *testing.T) {
	platform := &platformv1alpha1.Platform{
		ObjectMeta: metav1.ObjectMeta{Name: "my-platform"},
	}
	srv := newTestServer(platform)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/platforms")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusOK, resp.StatusCode)

	var body openapi.PlatformList
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	assert.Len(t, body.Items, 1)
	assert.Equal(t, "my-platform", body.Items[0].Name)
}

func TestGetPlatform_Found(t *testing.T) {
	platform := &platformv1alpha1.Platform{
		ObjectMeta: metav1.ObjectMeta{Name: "my-platform"},
	}
	srv := newTestServer(platform)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/platforms/my-platform")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusOK, resp.StatusCode)

	var body openapi.Platform
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	assert.Equal(t, "my-platform", body.Name)
}

func TestGetPlatform_NotFound(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/platforms/does-not-exist")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

// --- ForgeOrganization tests ---

func TestListForgeOrganizations_Empty(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/forgeorganizations")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusOK, resp.StatusCode)

	var body openapi.ForgeOrganizationList
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	assert.Empty(t, body.Items)
}

func TestListForgeOrganizations_WithOne(t *testing.T) {
	org := &platformv1alpha1.ForgeOrganization{
		ObjectMeta: metav1.ObjectMeta{Name: "my-org"},
		Spec: platformv1alpha1.ForgeOrganizationSpec{
			DisplayName: "My Org",
			Visibility:  "public",
		},
	}
	srv := newTestServer(org)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/forgeorganizations")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusOK, resp.StatusCode)

	var body openapi.ForgeOrganizationList
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	assert.Len(t, body.Items, 1)
	assert.Equal(t, "my-org", body.Items[0].Name)
}

func TestGetForgeOrganization_Found(t *testing.T) {
	org := &platformv1alpha1.ForgeOrganization{
		ObjectMeta: metav1.ObjectMeta{Name: "my-org"},
		Spec: platformv1alpha1.ForgeOrganizationSpec{
			DisplayName: "My Org",
			Visibility:  "public",
		},
	}
	srv := newTestServer(org)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/forgeorganizations/my-org")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusOK, resp.StatusCode)

	var body openapi.ForgeOrganization
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	assert.Equal(t, "my-org", body.Name)
}

func TestGetForgeOrganization_NotFound(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/forgeorganizations/ghost")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}
