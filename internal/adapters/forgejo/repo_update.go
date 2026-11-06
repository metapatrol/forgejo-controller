package forgejo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// updateSettings is how a pull request's branch is brought up to date with
// its base. Forgejo reads and edits both on the repository, but the SDK's
// edit option carries neither, so they travel in a request of their own.
type updateSettings struct {
	AllowRebaseUpdate  *bool   `json:"allow_rebase_update,omitempty"`
	DefaultUpdateStyle *string `json:"default_update_style,omitempty"`
}

// ensureUpdateSettings sets what the spec declares and differs, and leaves the
// rest alone. Nothing declared costs no request.
func (g *GiteaClient) ensureUpdateSettings(ctx context.Context, spec RepoSpec) error {
	if spec.AllowRebaseUpdate == nil && spec.DefaultUpdateStyle == "" {
		return nil
	}
	path := "/api/v1/repos/" + url.PathEscape(spec.Owner) + "/" + url.PathEscape(spec.Name)

	resp, err := g.doAdminRequest(ctx, http.MethodGet, path, "", nil)
	if err != nil {
		return fmt.Errorf("reading update settings of %s/%s: %w", spec.Owner, spec.Name, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("reading update settings of %s/%s: %s: %s", spec.Owner, spec.Name, resp.Status, readError(resp.Body))
	}
	var have struct {
		AllowRebaseUpdate  bool   `json:"allow_rebase_update"`
		DefaultUpdateStyle string `json:"default_update_style"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&have); err != nil {
		return fmt.Errorf("decoding update settings of %s/%s: %w", spec.Owner, spec.Name, err)
	}

	var edit updateSettings
	if spec.AllowRebaseUpdate != nil && have.AllowRebaseUpdate != *spec.AllowRebaseUpdate {
		edit.AllowRebaseUpdate = spec.AllowRebaseUpdate
	}
	if spec.DefaultUpdateStyle != "" && have.DefaultUpdateStyle != spec.DefaultUpdateStyle {
		edit.DefaultUpdateStyle = &spec.DefaultUpdateStyle
	}
	if edit == (updateSettings{}) {
		return nil
	}

	body, err := json.Marshal(edit)
	if err != nil {
		return err
	}
	resp, err = g.doAdminRequest(ctx, http.MethodPatch, path, "", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("setting update settings of %s/%s: %w", spec.Owner, spec.Name, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("setting update settings of %s/%s: %s: %s", spec.Owner, spec.Name, resp.Status, readError(resp.Body))
	}
	return nil
}
