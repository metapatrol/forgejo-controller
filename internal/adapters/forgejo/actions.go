// Forgejo Actions: shared scope addressing and admin-authenticated transport.
//
// Actions secrets and variables both exist once per scope:
//
//	/api/v1/orgs/{org}/actions/{secrets,variables}/{name}
//	/api/v1/repos/{owner}/{repo}/actions/{secrets,variables}/{name}
//	/api/v1/user/actions/{secrets,variables}/{name}          (+ Sudo header)
//
// The gitea SDK covers only part of this surface (no delete for org secrets, no
// user scope, no runner endpoints), so these calls are hand-rolled HTTP carrying
// the same admin authentication the SDK client uses.
//
// One behaviour applies to both resources: Forgejo normalises names to upper
// case server-side ("my_token" is stored as "MY_TOKEN"), so callers must compare
// names case-insensitively.
package forgejo

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Resource paths under a scope.
const (
	actionSecretsPath   = "secrets"
	actionVariablesPath = "variables"
)

// ActionScope identifies the Forgejo scope that owns Actions secrets and
// variables. Exactly one scope must be set.
type ActionScope struct {
	// Organization is a Forgejo organization name.
	Organization string
	// Owner and Repository together identify a repository.
	Owner      string
	Repository string
	// User is a Forgejo username. Requests are made as the admin with a Sudo
	// header, since Forgejo's user-scoped endpoints always act on the caller.
	User string
}

// OrgScope returns an organization scope.
func OrgScope(org string) ActionScope {
	return ActionScope{Organization: org}
}

// RepoScope returns a repository scope.
func RepoScope(owner, repo string) ActionScope {
	return ActionScope{Owner: owner, Repository: repo}
}

// UserScope returns a user scope.
func UserScope(username string) ActionScope {
	return ActionScope{User: username}
}

// ScopePath returns the stable identifier of the scope ("orgs/bots",
// "repos/bots/build", "user/automation"). It is written to CR status so a later
// reconcile can tell that the scope moved and clean up the old one.
func (s ActionScope) ScopePath() (string, error) {
	switch {
	case s.Organization != "":
		if s.Owner != "" || s.Repository != "" || s.User != "" {
			return "", fmt.Errorf("forgejo: action scope has more than one scope set")
		}
		return "orgs/" + s.Organization, nil
	case s.Owner != "" || s.Repository != "":
		if s.User != "" {
			return "", fmt.Errorf("forgejo: action scope has more than one scope set")
		}
		if s.Owner == "" || s.Repository == "" {
			return "", fmt.Errorf("forgejo: action scope needs both owner and repository")
		}
		return "repos/" + s.Owner + "/" + s.Repository, nil
	case s.User != "":
		return "user/" + s.User, nil
	default:
		return "", fmt.Errorf("forgejo: action scope has no scope set")
	}
}

// ParseActionScope turns a ScopePath back into a scope. It is the inverse of
// ScopePath and lets a controller address a scope recorded in status even after
// the spec has moved on.
func ParseActionScope(scope string) (ActionScope, error) {
	parts := strings.Split(scope, "/")
	switch {
	case len(parts) == 2 && parts[0] == "orgs" && parts[1] != "":
		return OrgScope(parts[1]), nil
	case len(parts) == 3 && parts[0] == "repos" && parts[1] != "" && parts[2] != "":
		return RepoScope(parts[1], parts[2]), nil
	case len(parts) == 2 && parts[0] == "user" && parts[1] != "":
		return UserScope(parts[1]), nil
	default:
		return ActionScope{}, fmt.Errorf("forgejo: unrecognised action scope %q", scope)
	}
}

// endpoint returns the API path prefix for the given resource ("secrets" or
// "variables") and the user to sudo as (empty for org and repo scopes).
func (s ActionScope) endpoint(resource string) (path, sudo string, err error) {
	scope, err := s.ScopePath()
	if err != nil {
		return "", "", err
	}
	if s.User != "" {
		// The user endpoint has no username in the path — it always acts on the
		// authenticated user, so the target user is carried in the Sudo header.
		return "/api/v1/user/actions/" + resource, s.User, nil
	}
	return "/api/v1/" + scope + "/actions/" + resource, "", nil
}

// doAdminRequest builds an HTTP request carrying the adapter's admin
// authentication. When sudo is non-empty the request is executed as that user,
// which is how the user-scoped endpoints are reached with admin credentials.
func (g *GiteaClient) doAdminRequest(ctx context.Context, method, path, sudo string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, g.baseURL+path, body)
	if err != nil {
		return nil, fmt.Errorf("forgejo: build %s %s: %w", method, path, err)
	}
	switch {
	case g.adminToken != "":
		req.Header.Set("Authorization", "token "+g.adminToken)
	case g.adminUsername != "":
		req.SetBasicAuth(g.adminUsername, g.adminPassword)
	default:
		return nil, fmt.Errorf("forgejo: no admin credentials configured for %s %s", method, path)
	}
	if sudo != "" {
		req.Header.Set("Sudo", sudo)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	return g.rawHTTPClient().Do(req)
}

// scopeOf renders a scope for error messages without failing on an invalid one.
func scopeOf(scope ActionScope) string {
	path, err := scope.ScopePath()
	if err != nil {
		return "<invalid scope>"
	}
	return path
}

// readError returns a trimmed response body for inclusion in an error message.
func readError(body io.Reader) string {
	raw, _ := io.ReadAll(body)
	return strings.TrimSpace(string(raw))
}
