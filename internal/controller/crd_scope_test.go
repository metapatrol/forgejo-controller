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
// This prevents accidental scope regressions (e.g. cluster-scoped CRD changed to Namespaced).
func TestCRDScopes(t *testing.T) {
	// Expected scope for each CRD (keyed by CRD filename prefix).
	expected := map[string]string{
		"metapatrol.local_platforms":              "Cluster",
		"metapatrol.local_platformusers":          "Cluster",
		"metapatrol.local_teammembers":            "Cluster",
		"metapatrol.local_forgeorganizations":     "Cluster",
		"metapatrol.local_forgeteams":             "Cluster",
		"metapatrol.local_forgerepositories":      "Cluster",
		"metapatrol.local_ciorganizationsecrets":  "Cluster",
		"metapatrol.local_cirepositorysecrets":    "Cluster",
		"metapatrol.local_cicronjobs":             "Cluster",
		"metapatrol.local_forgewebhooks":          "Cluster",
		"metapatrol.local_ciglobalsecrets":        "Cluster",
		"metapatrol.local_forgeactionsecrets":     "Cluster",
		"metapatrol.local_forgeactionvariables":   "Cluster",
		"metapatrol.local_forgeoauthapplications": "Cluster",
	}

	crdDir := filepath.Join("..", "..", "charts", "platformd", "crds")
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
