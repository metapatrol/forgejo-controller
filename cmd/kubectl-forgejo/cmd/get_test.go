package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

// stubFetcher answers with canned API responses, keyed by plural resource name.
// A kind with no entry answers like an API server that refuses the request.
type stubFetcher struct {
	tables  map[string]string
	objects map[string]string
	calls   []string
}

func (s *stubFetcher) fetch(_ context.Context, plural, _, name, accept, selector string) ([]byte, error) {
	s.calls = append(s.calls, fmt.Sprintf("%s/%s?l=%s", plural, name, selector))

	source := s.objects
	if strings.Contains(accept, "as=Table") {
		source = s.tables
	}
	body, ok := source[plural]
	if !ok {
		return nil, fmt.Errorf("%s.forgejo.metapatrol.com is forbidden", plural)
	}
	return []byte(body), nil
}

func orgTable() string {
	return `{
	  "kind": "Table", "apiVersion": "meta.k8s.io/v1",
	  "columnDefinitions": [
	    {"name": "Name", "priority": 0},
	    {"name": "Visibility", "priority": 0},
	    {"name": "Phase", "priority": 0},
	    {"name": "Internal", "priority": 1}
	  ],
	  "rows": [
	    {"cells": ["bots", "public", "Ready", "hidden-unless-wide"]},
	    {"cells": ["virt", "private", null, "hidden-unless-wide"]}
	  ]
	}`
}

func orgList() string {
	return `{
	  "apiVersion": "forgejo.metapatrol.com/v1alpha1", "kind": "OrganizationList",
	  "items": [
	    {"apiVersion": "forgejo.metapatrol.com/v1alpha1", "kind": "Organization",
	     "metadata": {"name": "bots"}, "spec": {"visibility": "public"}},
	    {"apiVersion": "forgejo.metapatrol.com/v1alpha1", "kind": "Organization",
	     "metadata": {"name": "virt"}, "spec": {"visibility": "private"}}
	  ]
	}`
}

func newGetTest(t *testing.T) (*options, *stubFetcher) {
	t.Helper()
	stub := &stubFetcher{
		tables:  map[string]string{"organizations": orgTable()},
		objects: map[string]string{"organizations": orgList()},
	}
	o := &options{namespace: testNamespace}
	o.fetchFn = stub.fetch
	return o, stub
}

func TestParseGetArgsAcceptsEveryKubectlShape(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		kinds []string
		name  string
	}{
		{[]string{"orgs"}, []string{"Organization"}, ""},
		{[]string{"organizations"}, []string{"Organization"}, ""},
		{[]string{"oauthapp", "envoy-gateway"}, []string{"OAuthApplication"}, "envoy-gateway"},
		{[]string{"repository/forgejo-controller"}, []string{"Repository"}, "forgejo-controller"},
		{[]string{"orgs,repos"}, []string{"Organization", "Repository"}, ""},
	} {
		targets, name, err := parseGetArgs(tc.args)
		require.NoError(t, err, tc.args)

		got := make([]string, len(targets))
		for i, target := range targets {
			got[i] = target.Kind
		}
		assert.Equal(t, tc.kinds, got, tc.args)
		assert.Equal(t, tc.name, name, tc.args)
	}

	all, name, err := parseGetArgs([]string{"all"})
	require.NoError(t, err)
	assert.Len(t, all, len(kindOrder))
	assert.Empty(t, name)
}

func TestParseGetArgsRejectsContradictions(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"widgets"}, "unknown resource"},
		{[]string{"orgs/platform", "platform"}, "not both"},
		{[]string{"orgs/"}, "missing resource name"},
		{[]string{"orgs,repos", "platform"}, "across several kinds"},
		{[]string{"all", "platform"}, "cannot name a single resource"},
	} {
		_, _, err := parseGetArgs(tc.args)
		assert.ErrorContains(t, err, tc.want, tc.args)
	}
}

// The columns come from the API server, and a column with a non-zero priority
// is one kubectl hides unless -o wide is asked for.
func TestGetHidesWideOnlyColumnsByDefault(t *testing.T) {
	o, _ := newGetTest(t)

	out, _, err := run(t, newGetCommand(o), "orgs")
	require.NoError(t, err)
	assert.Contains(t, out, "NAME")
	assert.Contains(t, out, "VISIBILITY")
	assert.NotContains(t, out, "INTERNAL")
	assert.NotContains(t, out, "hidden-unless-wide")

	out, _, err = run(t, newGetCommand(o), "orgs", "-o", "wide")
	require.NoError(t, err)
	assert.Contains(t, out, "INTERNAL")
	assert.Contains(t, out, "hidden-unless-wide")
}

func TestGetRendersEmptyCellsAsNone(t *testing.T) {
	o, _ := newGetTest(t)

	out, _, err := run(t, newGetCommand(o), "orgs")
	require.NoError(t, err)
	assert.Regexp(t, `virt\s+private\s+<none>`, out)
}

func TestGetNoHeadersOmitsTheHeaderRow(t *testing.T) {
	o, _ := newGetTest(t)

	out, _, err := run(t, newGetCommand(o), "orgs", "--no-headers")
	require.NoError(t, err)
	assert.NotContains(t, out, "VISIBILITY")
	assert.Contains(t, out, "bots")
}

func TestGetPassesTheLabelSelectorThrough(t *testing.T) {
	o, stub := newGetTest(t)

	_, _, err := run(t, newGetCommand(o), "orgs", "-l", "team=forgejo")
	require.NoError(t, err)
	require.Len(t, stub.calls, 1)
	assert.Equal(t, "organizations/?l=team=forgejo", stub.calls[0])
}

// "get all" must not fail because one kind is unreadable — a partial answer is
// the useful one.
func TestGetAllWarnsAboutUnreadableKindsAndKeepsGoing(t *testing.T) {
	o, _ := newGetTest(t)

	out, errOut, err := run(t, newGetCommand(o), "all")
	require.NoError(t, err)

	assert.Contains(t, out, "Organization:")
	assert.Contains(t, out, "bots")
	assert.Contains(t, errOut, "warning: could not list Forgejo")
	assert.Contains(t, errOut, "warning: could not list Webhook")
}

// A single kind the caller cannot read is an error, not a warning: there is
// nothing else to show.
func TestGetSurfacesTheErrorForASingleKind(t *testing.T) {
	o, _ := newGetTest(t)

	_, _, err := run(t, newGetCommand(o), "repos")
	assert.ErrorContains(t, err, "repositories.forgejo.metapatrol.com is forbidden")
}

func TestGetSaysSoWhenNothingMatches(t *testing.T) {
	o, _ := newGetTest(t)
	o.fetchFn = func(context.Context, string, string, string, string, string) ([]byte, error) {
		return []byte(`{"kind":"Table","apiVersion":"meta.k8s.io/v1","columnDefinitions":[],"rows":[]}`), nil
	}

	_, errOut, err := run(t, newGetCommand(o), "orgs")
	require.NoError(t, err)
	assert.Contains(t, errOut, "No resources found in forge-system namespace.")
}

func TestGetNameOutputMatchesKubectlsForm(t *testing.T) {
	o, _ := newGetTest(t)

	out, _, err := run(t, newGetCommand(o), "orgs", "-o", "name")
	require.NoError(t, err)
	assert.Equal(t,
		"organizations.forgejo.metapatrol.com/bots\norganizations.forgejo.metapatrol.com/virt\n", out)
}

// kubectl wraps several objects in a v1 List and returns a single object bare.
func TestGetJSONWrapsListsAndPassesSingleObjectsThrough(t *testing.T) {
	o, _ := newGetTest(t)

	out, _, err := run(t, newGetCommand(o), "orgs", "-o", "json")
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &doc))
	assert.Equal(t, "List", doc["kind"])
	assert.Len(t, doc["items"], 2)

	o2, _ := newGetTest(t)
	o2.fetchFn = func(_ context.Context, _, _, name, _, _ string) ([]byte, error) {
		require.Equal(t, "bots", name)
		return []byte(`{"apiVersion":"forgejo.metapatrol.com/v1alpha1","kind":"Organization","metadata":{"name":"bots"}}`), nil
	}
	out, _, err = run(t, newGetCommand(o2), "orgs/bots", "-o", "json")
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(out), &doc))
	assert.Equal(t, "Organization", doc["kind"])
}

func TestGetYAMLUsesAPIFieldNames(t *testing.T) {
	o, _ := newGetTest(t)

	out, _, err := run(t, newGetCommand(o), "orgs", "-o", "yaml")
	require.NoError(t, err)
	assert.Contains(t, out, "apiVersion: v1")
	assert.Contains(t, out, "kind: List")
	assert.Contains(t, out, "name: bots")
	assert.Contains(t, out, "visibility: private")
}

func TestGetRejectsAnUnknownFormat(t *testing.T) {
	o, _ := newGetTest(t)

	_, _, err := run(t, newGetCommand(o), "orgs", "-o", "toml")
	assert.ErrorContains(t, err, "unknown output format")
}

func TestGetIsReachableAsList(t *testing.T) {
	root := NewRootCommand()

	cmd, _, err := root.Find([]string{"list"})
	require.NoError(t, err)
	assert.Equal(t, "get", cmd.Name(), "muscle memory for \"list\" should land on get")
}

// get reads the namespace -n names, as kubectl does. It used to send no
// namespace at all, so it listed every namespace and could fetch no single
// resource by name.
func TestGetAsksForTheNamespace(t *testing.T) {
	var namespaces []string
	o := &options{namespace: "forge"}
	o.fetchFn = func(_ context.Context, _, namespace, _, _, _ string) ([]byte, error) {
		namespaces = append(namespaces, namespace)
		return []byte(orgTable()), nil
	}
	_, _, err := run(t, newGetCommand(o), "orgs")
	require.NoError(t, err)

	o.namespace, o.allNamespaces = "", true
	_, _, err = run(t, newGetCommand(o), "orgs")
	require.NoError(t, err)
	assert.Equal(t, []string{"forge", ""}, namespaces)

	_, _, err = run(t, newGetCommand(o), "org", "platform")
	assert.ErrorContains(t, err, "cannot be retrieved by name across all namespaces")
}

func TestGetAcrossNamespacesAddsANamespaceColumn(t *testing.T) {
	o := &options{allNamespaces: true}
	o.fetchFn = func(context.Context, string, string, string, string, string) ([]byte, error) {
		return []byte(`{
		  "kind": "Table", "apiVersion": "meta.k8s.io/v1",
		  "columnDefinitions": [{"name": "Name", "priority": 0}],
		  "rows": [
		    {"cells": ["platform"], "object": {"kind": "PartialObjectMetadata", "metadata": {"name": "platform", "namespace": "forge"}}},
		    {"cells": ["platform"], "object": {"kind": "PartialObjectMetadata", "metadata": {"name": "platform", "namespace": "other"}}}
		  ]
		}`), nil
	}
	out, _, err := run(t, newGetCommand(o), "orgs")
	require.NoError(t, err)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	require.Len(t, lines, 3)
	assert.Equal(t, []string{"NAMESPACE", "NAME"}, strings.Fields(lines[0]))
	assert.Equal(t, []string{"forge", "platform"}, strings.Fields(lines[1]))
	assert.Equal(t, []string{"other", "platform"}, strings.Fields(lines[2]))
}

// Asked for a Table, the REST client cannot decode an error Status and says
// "unknown"; the API server's own message has to come through instead.
func TestAPIErrorRecoversTheServersMessage(t *testing.T) {
	body := []byte(`{"kind":"Status","apiVersion":"v1","status":"Failure","message":"organizations.forgejo.metapatrol.com is forbidden: User \"x\" cannot list","reason":"Forbidden","code":403}`)
	err := apiError(body, fmt.Errorf("unknown"))
	assert.True(t, apierrors.IsForbidden(err))
	assert.Contains(t, err.Error(), "is forbidden")

	assert.EqualError(t, apiError([]byte("not json"), fmt.Errorf("dial tcp: refused")), "dial tcp: refused")
}
