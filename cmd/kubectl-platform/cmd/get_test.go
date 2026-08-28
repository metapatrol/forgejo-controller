package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stubFetcher answers with canned API responses, keyed by plural resource name.
// A kind with no entry answers like an API server that refuses the request.
type stubFetcher struct {
	tables  map[string]string
	objects map[string]string
	calls   []string
}

func (s *stubFetcher) fetch(_ context.Context, plural, name, accept, selector string) ([]byte, error) {
	s.calls = append(s.calls, fmt.Sprintf("%s/%s?l=%s", plural, name, selector))

	source := s.objects
	if strings.Contains(accept, "as=Table") {
		source = s.tables
	}
	body, ok := source[plural]
	if !ok {
		return nil, fmt.Errorf("%s.metapatrol.local is forbidden", plural)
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
	  "apiVersion": "metapatrol.local/v1alpha1", "kind": "ForgeOrganizationList",
	  "items": [
	    {"apiVersion": "metapatrol.local/v1alpha1", "kind": "ForgeOrganization",
	     "metadata": {"name": "bots"}, "spec": {"visibility": "public"}},
	    {"apiVersion": "metapatrol.local/v1alpha1", "kind": "ForgeOrganization",
	     "metadata": {"name": "virt"}, "spec": {"visibility": "private"}}
	  ]
	}`
}

func newGetTest(t *testing.T) (*options, *stubFetcher) {
	t.Helper()
	stub := &stubFetcher{
		tables:  map[string]string{"forgeorganizations": orgTable()},
		objects: map[string]string{"forgeorganizations": orgList()},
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
		{[]string{"orgs"}, []string{"ForgeOrganization"}, ""},
		{[]string{"forgeorganizations"}, []string{"ForgeOrganization"}, ""},
		{[]string{"oauthapp", "envoy-gateway"}, []string{"ForgeOAuthApplication"}, "envoy-gateway"},
		{[]string{"forgerepository/platform-operator"}, []string{"ForgeRepository"}, "platform-operator"},
		{[]string{"orgs,repos"}, []string{"ForgeOrganization", "ForgeRepository"}, ""},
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

	_, _, err := run(t, newGetCommand(o), "orgs", "-l", "team=platform")
	require.NoError(t, err)
	require.Len(t, stub.calls, 1)
	assert.Equal(t, "forgeorganizations/?l=team=platform", stub.calls[0])
}

// "get all" must not fail because one kind is unreadable — a partial answer is
// the useful one.
func TestGetAllWarnsAboutUnreadableKindsAndKeepsGoing(t *testing.T) {
	o, _ := newGetTest(t)

	out, errOut, err := run(t, newGetCommand(o), "all")
	require.NoError(t, err)

	assert.Contains(t, out, "ForgeOrganization:")
	assert.Contains(t, out, "bots")
	assert.Contains(t, errOut, "warning: could not list Platform")
	assert.Contains(t, errOut, "warning: could not list ForgeWebhook")
}

// A single kind the caller cannot read is an error, not a warning: there is
// nothing else to show.
func TestGetSurfacesTheErrorForASingleKind(t *testing.T) {
	o, _ := newGetTest(t)

	_, _, err := run(t, newGetCommand(o), "repos")
	assert.ErrorContains(t, err, "forgerepositories.metapatrol.local is forbidden")
}

func TestGetSaysSoWhenNothingMatches(t *testing.T) {
	o, _ := newGetTest(t)
	o.fetchFn = func(context.Context, string, string, string, string) ([]byte, error) {
		return []byte(`{"kind":"Table","apiVersion":"meta.k8s.io/v1","columnDefinitions":[],"rows":[]}`), nil
	}

	_, errOut, err := run(t, newGetCommand(o), "orgs")
	require.NoError(t, err)
	assert.Contains(t, errOut, "No resources found.")
}

func TestGetNameOutputMatchesKubectlsForm(t *testing.T) {
	o, _ := newGetTest(t)

	out, _, err := run(t, newGetCommand(o), "orgs", "-o", "name")
	require.NoError(t, err)
	assert.Equal(t,
		"forgeorganizations.metapatrol.local/bots\nforgeorganizations.metapatrol.local/virt\n", out)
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
	o2.fetchFn = func(_ context.Context, _, name, _, _ string) ([]byte, error) {
		require.Equal(t, "bots", name)
		return []byte(`{"apiVersion":"metapatrol.local/v1alpha1","kind":"ForgeOrganization","metadata":{"name":"bots"}}`), nil
	}
	out, _, err = run(t, newGetCommand(o2), "orgs/bots", "-o", "json")
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(out), &doc))
	assert.Equal(t, "ForgeOrganization", doc["kind"])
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
