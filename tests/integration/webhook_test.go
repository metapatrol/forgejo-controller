package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/forgejo"
)

// adminHooks reads GET /admin/hooks directly: Forgejo lists system hooks
// there and nothing else, so being in it is what makes a hook a system hook.
func adminHooks(t *testing.T) []struct {
	ID     int64             `json:"id"`
	Config map[string]string `json:"config"`
	Events []string          `json:"events"`
} {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, strings.TrimRight(os.Getenv("FORGEJO_URL"), "/")+"/api/v1/admin/hooks?limit=50", nil)
	require.NoError(t, err)
	if tok := os.Getenv("FORGEJO_TOKEN"); tok != "" {
		req.Header.Set("Authorization", "token "+tok)
	} else {
		req.SetBasicAuth(os.Getenv("FORGEJO_USERNAME"), os.Getenv("FORGEJO_PASSWORD"))
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var out []struct {
		ID     int64             `json:"id"`
		Config map[string]string `json:"config"`
		Events []string          `json:"events"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&out))
	return out
}

// A system hook — not a default hook, which the same endpoint makes without
// is_system_webhook — created once, updated in place, every event Forgejo
// accepts, and gone after deletion.
func TestForgejoSystemWebhook(t *testing.T) {
	skipUnlessIntegration(t)
	ctx := context.Background()
	client := forgejoClient(t)

	url := fmt.Sprintf("http://integration-test.invalid/hooks/%d", time.Now().UnixNano())
	spec := forgejo.WebhookSpec{
		URL: url, ContentType: "json", Events: forgejo.AllWebhookEvents, Active: true, Type: "forgejo", Secret: "s",
	}

	id, err := client.EnsureSystemWebhook(ctx, spec)
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.DeleteSystemWebhook(ctx, id) })

	again, err := client.EnsureSystemWebhook(ctx, spec)
	require.NoError(t, err)
	assert.Equal(t, id, again, "matched by URL, not created twice")

	var found bool
	for _, h := range adminHooks(t) {
		if h.ID == id {
			found = true
			assert.Equal(t, url, h.Config["url"])
			assert.ElementsMatch(t, forgejo.AllWebhookEvents, h.Events, "every listed event is one Forgejo accepts")
		}
	}
	require.True(t, found, "listed among the system hooks")

	require.NoError(t, client.DeleteSystemWebhook(ctx, id))
	for _, h := range adminHooks(t) {
		assert.NotEqual(t, id, h.ID, "deleted")
	}
}
