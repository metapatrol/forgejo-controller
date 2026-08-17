// Forgejo Actions variable management.
//
// Variables differ from secrets in every operational detail, verified against
// Forgejo 15.0.6:
//
//	GET    .../actions/variables/{name}  → 200 {name, data} | 404
//	POST   .../actions/variables/{name}  → 204 created      | 409 already exists
//	PUT    .../actions/variables/{name}  → 204 updated      | 404 does not exist
//	DELETE .../actions/variables/{name}  → 204              | 404
//
// So POST does not update and PUT does not create, and — unlike secrets — the
// stored value is readable. That makes exact drift detection possible: read
// first, then create, update, or do nothing.
package forgejo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// createOrUpdateVariableRequest is the body for POST/PUT .../actions/variables/{name}.
type createOrUpdateVariableRequest struct {
	Value string `json:"value"`
}

// actionVariable is the body returned by GET .../actions/variables/{name}.
type actionVariable struct {
	Name string `json:"name"`
	Data string `json:"data"`
}

// EnsureActionVariable creates or updates an Actions variable. See the Client
// interface for the contract.
func (g *GiteaClient) EnsureActionVariable(ctx context.Context, scope ActionScope, name, value string) (bool, error) {
	base, sudo, err := scope.endpoint(actionVariablesPath)
	if err != nil {
		return false, err
	}
	path := base + "/" + url.PathEscape(name)

	current, exists, err := g.getActionVariable(ctx, scope, path, sudo, name)
	if err != nil {
		return false, err
	}
	if exists && current == value {
		return false, nil
	}

	method := http.MethodPut
	if !exists {
		method = http.MethodPost
	}
	body, err := json.Marshal(createOrUpdateVariableRequest{Value: value})
	if err != nil {
		return false, fmt.Errorf("forgejo: marshal action variable body: %w", err)
	}
	resp, err := g.doAdminRequest(ctx, method, path, sudo, bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusNoContent, http.StatusOK, http.StatusCreated:
		return true, nil
	case http.StatusConflict:
		// Someone created the variable between our read and our write. The next
		// reconcile updates it; reporting an error here would only add noise.
		return false, fmt.Errorf("forgejo: action variable %q in %s was created concurrently, retrying next reconcile",
			name, scopeOf(scope))
	case http.StatusNotFound:
		return false, fmt.Errorf("forgejo: scope %s not found or has Actions disabled (variable %q)", scopeOf(scope), name)
	default:
		return false, fmt.Errorf("forgejo: %s action variable %q in %s returned %d: %s",
			method, name, scopeOf(scope), resp.StatusCode, readError(resp.Body))
	}
}

// DeleteActionVariable removes an Actions variable. See the Client interface for
// the contract.
func (g *GiteaClient) DeleteActionVariable(ctx context.Context, scope ActionScope, name string) error {
	base, sudo, err := scope.endpoint(actionVariablesPath)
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
		return fmt.Errorf("forgejo: DELETE action variable %q in %s returned %d: %s",
			name, scopeOf(scope), resp.StatusCode, readError(resp.Body))
	}
}

// getActionVariable reads the currently stored value. A 404 means "not there",
// which is a normal state, not an error.
func (g *GiteaClient) getActionVariable(ctx context.Context, scope ActionScope, path, sudo, name string) (string, bool, error) {
	resp, err := g.doAdminRequest(ctx, http.MethodGet, path, sudo, nil)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
		var out actionVariable
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			return "", false, fmt.Errorf("forgejo: decode action variable %q: %w", name, err)
		}
		return out.Data, true, nil
	case http.StatusNotFound:
		return "", false, nil
	default:
		return "", false, fmt.Errorf("forgejo: GET action variable %q in %s returned %d: %s",
			name, scopeOf(scope), resp.StatusCode, readError(resp.Body))
	}
}
