package controller

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"
)

// crdManifest is a minimal representation of a CRD YAML for scope checking.
type crdManifest struct {
	Metadata struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Spec struct {
		Scope string `yaml:"scope"`
	} `yaml:"spec"`
}

// TestCRDScopes verifies that every CRD in the Helm chart has the expected scope.
//
// Scope is immutable on a CRD — the API server rejects a change, and so does the
// replace that Helm's CreateReplace policy performs. A scope regression is
// therefore not a thing that gets fixed by the next release; it needs the CRDs
// deleted by hand on every cluster that has them.
func TestCRDScopes(t *testing.T) {
	// Expected scope for each CRD (keyed by CRD filename prefix).
	expected := map[string]string{
		"forgejo.metapatrol.com_forgejos":          "Namespaced",
		"forgejo.metapatrol.com_users":             "Namespaced",
		"forgejo.metapatrol.com_memberships":       "Namespaced",
		"forgejo.metapatrol.com_organizations":     "Namespaced",
		"forgejo.metapatrol.com_teams":             "Namespaced",
		"forgejo.metapatrol.com_repositories":      "Namespaced",
		"forgejo.metapatrol.com_webhooks":          "Namespaced",
		"forgejo.metapatrol.com_actionsecrets":     "Namespaced",
		"forgejo.metapatrol.com_actionvariables":   "Namespaced",
		"forgejo.metapatrol.com_oauthapplications": "Namespaced",
		"forgejo.metapatrol.com_branchprotections": "Namespaced",
	}

	crdDir := filepath.Join("..", "..", "charts", "forgejo-controller", "crds")
	entries, err := os.ReadDir(crdDir)
	require.NoError(t, err, "CRD directory must exist: %s", crdDir)

	found := map[string]bool{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yaml") {
			continue
		}

		data, err := os.ReadFile(filepath.Join(crdDir, entry.Name()))
		require.NoError(t, err)

		var manifest crdManifest
		require.NoError(t, yaml.Unmarshal(data, &manifest), "failed to parse %s", entry.Name())

		// Match by filename without .yaml extension.
		key := strings.TrimSuffix(entry.Name(), ".yaml")
		expectedScope, known := expected[key]
		if !known {
			t.Errorf("unexpected CRD file %q — add it to the expected map in TestCRDScopes", entry.Name())
			continue
		}

		assert.Equal(t, expectedScope, manifest.Spec.Scope,
			"CRD %q has wrong scope (want %q, got %q)", entry.Name(), expectedScope, manifest.Spec.Scope)
		found[key] = true
	}

	// Ensure no expected CRD is missing from the chart.
	for key := range expected {
		assert.True(t, found[key], "expected CRD file %q.yaml not found in %s", key, crdDir)
	}
}
