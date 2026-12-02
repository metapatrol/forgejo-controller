package forgejo

import (
	"net/http"
	"net/http/httptest"
	"testing"

	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
)

// The operation label has to stay bounded. Labelling by raw path would mint a
// series per repository, and Prometheus keeps paying for those long after the
// repository is gone.
func TestOperationOfKeepsTheShapeAndDropsTheNames(t *testing.T) {
	cases := map[string]string{
		"/api/v1/repos/acme/payload/teams/reviewers": "/repos/*/*/teams/*",
		"/api/v1/repos/acme/payload":                 "/repos/*/*",
		"/api/v1/orgs/acme/teams":                    "/orgs/*/teams",
		"/api/v1/admin/users/labs-bot":               "/admin/users/*",
		"/api/v1/users/labs-bot/tokens":              "/users/*/tokens",
		"/api/v1/repos/acme/payload/push_mirrors":    "/repos/*/*/push_mirrors",
		"/api/v1/version":                            "/version",
		"/api/v1":                                    "/",
	}
	for path, want := range cases {
		assert.Equal(t, want, operationOf(path), "path %q", path)
	}
}

// Two repositories must not produce two operations. This is the property that
// keeps the metric affordable, so it is asserted directly.
func TestOperationOfIsTheSameForDifferentRepositories(t *testing.T) {
	a := operationOf("/api/v1/repos/one/alpha/hooks")
	b := operationOf("/api/v1/repos/two/beta/hooks")
	assert.Equal(t, a, b)
	assert.Equal(t, "/repos/*/*/hooks", a)
}

func TestHostOfReducesToTheHost(t *testing.T) {
	assert.Equal(t, "forgejo.example.test:3000", hostOf("https://forgejo.example.test:3000"))
	assert.Equal(t, "forgejo.example.test", hostOf("https://forgejo.example.test/"))
	assert.Equal(t, "::not a url", hostOf("::not a url"), "an odd label beats losing the instance")
}

// A 401 is what a wrong stored password looks like from here, and it is the
// reason forgejo_controller_auth_errors_total exists.
func TestMeteredTransportCountsAnAuthFailure(t *testing.T) {
	before := counterValue(t, "forgejo_controller_auth_errors_total", "reason", "unauthorized")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	c := &http.Client{Transport: &meteredTransport{host: "test-host"}}
	resp, err := c.Get(srv.URL + "/api/v1/user")
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	assert.Equal(t, before+1, counterValue(t, "forgejo_controller_auth_errors_total", "reason", "unauthorized"))
	assert.Equal(t, 1.0, counterValue(t, "forgejo_controller_forgejo_requests_total", "code", "401"),
		"and the call itself is counted under the status it got")
}

// counterValue sums the samples of a counter family whose label matches.
func counterValue(t *testing.T, name, label, value string) float64 {
	t.Helper()
	mfs, err := metrics.Registry.Gather()
	require.NoError(t, err)
	var total float64
	for _, mf := range mfs {
		if mf.GetName() != name {
			continue
		}
		for _, m := range mf.GetMetric() {
			if matchesLabel(m, label, value) {
				total += m.GetCounter().GetValue()
			}
		}
	}
	return total
}

func matchesLabel(m *dto.Metric, label, value string) bool {
	for _, lp := range m.GetLabel() {
		if lp.GetName() == label && lp.GetValue() == value {
			return true
		}
	}
	return false
}
