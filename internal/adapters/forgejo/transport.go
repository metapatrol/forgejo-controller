package forgejo

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"forgejo.metapatrol.local/platform/forgejo-controller/internal/operator"
)

// meteredTransport records every request the adapter makes to a Forgejo API.
//
// It sits at the transport rather than around each of the client's methods.
// There are some fifty of those and they grow with every feature; a wrapper per
// method is a list somebody eventually forgets to add to, and the one call that
// is missing is invisible in exactly the way a metric is meant to prevent.
type meteredTransport struct {
	base http.RoundTripper
	host string
}

func (t *meteredTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}

	start := time.Now()
	resp, err := base.RoundTrip(req)
	elapsed := time.Since(start).Seconds()

	// A request that never got an answer is counted too, under a code no
	// status line can produce. Dropping it would make a Forgejo that has gone
	// away look like a Forgejo nobody is talking to.
	code := "error"
	if resp != nil {
		code = strconv.Itoa(resp.StatusCode)
	}
	operator.RecordForgejoRequest(t.host, req.Method, operationOf(req.URL.Path), code, elapsed)

	if resp != nil {
		switch resp.StatusCode {
		case http.StatusUnauthorized:
			operator.RecordAuthError("unauthorized")
		case http.StatusForbidden:
			operator.RecordAuthError("forbidden")
		}
	}
	return resp, err
}

// hostOf reduces a base URL to the host label. A parse failure yields the raw
// string rather than nothing: an odd label beats a metric that silently drops
// the instance it belongs to.
func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	return u.Host
}

// forgejoPathWords are the fixed segments of the Forgejo API. Everything else in
// a path is an owner, a repository, a name or an id.
//
// This is what keeps the operation label bounded. Labelling by raw path would
// mint a time series per repository, and Prometheus keeps paying for those long
// after the repository is gone.
var forgejoPathWords = map[string]bool{
	"actions": true, "admin": true, "applications": true, "branch_protections": true,
	"branches": true, "collaborators": true, "hooks": true, "issues": true,
	"keys": true, "members": true, "mirror-sync": true, "oauth2": true,
	"orgs": true, "public_members": true, "push_mirrors": true, "releases": true,
	"repos": true, "secrets": true, "settings": true, "teams": true,
	"tests": true, "tokens": true, "user": true, "users": true,
	"variables": true, "version": true,
}

// operationOf turns a request path into a bounded label: known segments stay,
// everything else becomes "*".
func operationOf(path string) string {
	trimmed := strings.Trim(strings.TrimPrefix(path, "/api/v1"), "/")
	if trimmed == "" {
		return "/"
	}
	segments := strings.Split(trimmed, "/")
	for i, segment := range segments {
		if !forgejoPathWords[strings.ToLower(segment)] {
			segments[i] = "*"
		}
	}
	return "/" + strings.Join(segments, "/")
}
