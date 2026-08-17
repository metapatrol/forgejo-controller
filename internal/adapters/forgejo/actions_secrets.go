// Forgejo Actions secret management.
//
// Secret values are write-only: Forgejo returns names, never values, so a caller
// cannot diff — it can only overwrite. PUT both creates (201) and updates (204).
package forgejo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// createOrUpdateSecretRequest is the body for PUT .../actions/secrets/{name}.
type createOrUpdateSecretRequest struct {
	Data string `json:"data"`
}

// EnsureActionSecret creates or updates an Actions secret. See the Client
// interface for the contract.
func (g *GiteaClient) EnsureActionSecret(ctx context.Context, scope ActionScope, name, value string) error {
	base, sudo, err := scope.endpoint(actionSecretsPath)
	if err != nil {
		return err
	}
	body, err := json.Marshal(createOrUpdateSecretRequest{Data: value})
	if err != nil {
		return fmt.Errorf("forgejo: marshal action secret body: %w", err)
	}
	resp, err := g.doAdminRequest(ctx, http.MethodPut, base+"/"+url.PathEscape(name), sudo, bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusCreated, http.StatusNoContent, http.StatusOK:
		return nil
	case http.StatusNotFound:
		// Forgejo answers 404 both for a missing scope and for a repository whose
		// Actions unit is disabled — the latter is by far the more common cause and
		// invisible from the outside, so name it.
		return fmt.Errorf("forgejo: scope %s not found or has Actions disabled (secret %q)", scopeOf(scope), name)
	default:
		return fmt.Errorf("forgejo: PUT action secret %q in %s returned %d: %s",
			name, scopeOf(scope), resp.StatusCode, readError(resp.Body))
	}
}

// DeleteActionSecret removes an Actions secret. See the Client interface for the
// contract.
func (g *GiteaClient) DeleteActionSecret(ctx context.Context, scope ActionScope, name string) error {
	base, sudo, err := scope.endpoint(actionSecretsPath)
	if err != nil {
		return err
	}
	resp, err := g.doAdminRequest(ctx, http.MethodDelete, base+"/"+url.PathEscape(name), sudo, nil)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusNoContent, http.StatusOK, http.StatusNotFound:
		return nil
	default:
		return fmt.Errorf("forgejo: DELETE action secret %q in %s returned %d: %s",
			name, scopeOf(scope), resp.StatusCode, readError(resp.Body))
	}
}
