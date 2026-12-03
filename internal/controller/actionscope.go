package controller

import (
	"context"
	"fmt"
	"sort"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	fjAdapter "forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/forgejo"
)

// Shared scope handling for the Forgejo Actions controllers. Secrets and
// variables address the same three scopes (user, organization, repository) and
// differ only in what they write there.

// resolvedEntry is one spec entry with its value resolved. Hash is only used by
// secrets, whose values Forgejo never returns.
type resolvedEntry struct {
	name  string
	value string
	hash  string
}

// resolveActionScopes turns a CR's scopes into adapter scopes, keyed by their
// scope path, rejecting duplicates.
func resolveActionScopes(
	ctx context.Context,
	c client.Client,
	ns string,
	scopes []forgejov1alpha1.ActionScope,
) (map[string]fjAdapter.ActionScope, error) {
	resolved := make(map[string]fjAdapter.ActionScope, len(scopes))
	for _, scope := range scopes {
		target, err := resolveActionScope(ctx, c, ns, scope)
		if err != nil {
			return nil, err
		}
		path, err := target.ScopePath()
		if err != nil {
			return nil, err
		}
		if _, duplicate := resolved[path]; duplicate {
			return nil, fmt.Errorf("scope %s is listed more than once", path)
		}
		resolved[path] = target
	}
	return resolved, nil
}

// resolveActionScope turns one scope entry into an adapter scope.
func resolveActionScope(
	ctx context.Context,
	c client.Client,
	ns string,
	scope forgejov1alpha1.ActionScope,
) (fjAdapter.ActionScope, error) {
	switch {
	case scope.OrganizationRef != "":
		// A Organization's metadata.name is the Forgejo org name, so the
		// reference is usable as-is and also works for unmanaged organizations.
		return fjAdapter.OrgScope(scope.OrganizationRef), nil

	case scope.RepositoryRef != "":
		owner, repo, ok := strings.Cut(scope.RepositoryRef, "/")
		if !ok || owner == "" || repo == "" {
			return fjAdapter.ActionScope{}, fmt.Errorf("repositoryRef %q must be in owner/name form", scope.RepositoryRef)
		}
		return fjAdapter.RepoScope(owner, repo), nil

	case scope.UserRef != "":
		var pu forgejov1alpha1.User
		err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: scope.UserRef}, &pu)
		switch {
		case err == nil:
			return fjAdapter.UserScope(pu.Spec.Username), nil
		case apierrors.IsNotFound(err):
			// Not every user is controller-managed; fall back to the literal name.
			return fjAdapter.UserScope(scope.UserRef), nil
		default:
			return fjAdapter.ActionScope{}, fmt.Errorf("getting User %q: %w", scope.UserRef, err)
		}

	default:
		return fjAdapter.ActionScope{}, fmt.Errorf("no scope set: one of organizationRef, repositoryRef or userRef is required")
	}
}

// sortedKeys returns scope paths in a stable order, so reconciles write scopes
// in the same sequence and status does not churn between runs.
func sortedKeys(targets map[string]fjAdapter.ActionScope) []string {
	keys := make([]string, 0, len(targets))
	for k := range targets {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// summarizeScopes renders scope paths for the kubectl print column, keeping the
// column narrow when a CR fans out across many scopes.
func summarizeScopes(scopes []string) string {
	const shown = 3
	if len(scopes) <= shown {
		return strings.Join(scopes, ",")
	}
	return fmt.Sprintf("%s,+%d more", strings.Join(scopes[:shown], ","), len(scopes)-shown)
}

// normalizeActionName mirrors Forgejo's server-side normalisation so that status
// names match what the API actually stores.
func normalizeActionName(name string) string {
	return strings.ToUpper(name)
}

// containsEntryName reports whether the resolved set still declares a name.
func containsEntryName(values []resolvedEntry, name string) bool {
	for _, v := range values {
		if v.name == name {
			return true
		}
	}
	return false
}
