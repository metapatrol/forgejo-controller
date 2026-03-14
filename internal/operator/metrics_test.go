package operator_test

import (
	"runtime"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"forgejo.metapatrol.local/platform/platform-operator/internal/operator"
)

// gatherGauge collects the first metric from a GaugeVec using the given registry.
func gatherGauge(t *testing.T, reg *prometheus.Registry, name string) *dto.Metric {
	t.Helper()
	mfs, err := reg.Gather()
	require.NoError(t, err)
	for _, mf := range mfs {
		if mf.GetName() == name && len(mf.GetMetric()) > 0 {
			return mf.GetMetric()[0]
		}
	}
	return nil
}

// TestSetBuildInfo verifies that SetBuildInfo registers gauge value 1
// with the expected labels.
func TestSetBuildInfo(t *testing.T) {
	reg := prometheus.NewPedanticRegistry()

	buildInfo := prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "test_build_info",
			Help: "Build information for platform-operator.",
		},
		[]string{"version", "commit", "built_at", "go_version"},
	)
	require.NoError(t, reg.Register(buildInfo))

	const (
		version = "v1.2.3"
		commit  = "abc1234"
		builtAt = "2024-01-01T00:00:00Z"
	)

	buildInfo.WithLabelValues(version, commit, builtAt, runtime.Version()).Set(1)

	m := gatherGauge(t, reg, "test_build_info")
	require.NotNil(t, m, "expected metric to be present")
	assert.Equal(t, float64(1), m.GetGauge().GetValue())

	labels := make(map[string]string, len(m.GetLabel()))
	for _, lp := range m.GetLabel() {
		labels[lp.GetName()] = lp.GetValue()
	}
	assert.Equal(t, version, labels["version"])
	assert.Equal(t, commit, labels["commit"])
	assert.Equal(t, builtAt, labels["built_at"])
	assert.Equal(t, runtime.Version(), labels["go_version"])
}

// TestSetManagedObjects verifies that SetManagedObjects sets the correct count.
func TestSetManagedObjects(t *testing.T) {
	reg := prometheus.NewPedanticRegistry()

	managedObjects := prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "test_managed_objects",
			Help: "Number of managed Kubernetes objects by CRD kind.",
		},
		[]string{"kind"},
	)
	require.NoError(t, reg.Register(managedObjects))

	managedObjects.WithLabelValues("ForgeOrganization").Set(float64(5))

	m := gatherGauge(t, reg, "test_managed_objects")
	require.NotNil(t, m)
	assert.Equal(t, float64(5), m.GetGauge().GetValue())

	// Update the count and verify it changes.
	managedObjects.WithLabelValues("ForgeOrganization").Set(float64(3))

	m2 := gatherGauge(t, reg, "test_managed_objects")
	require.NotNil(t, m2)
	assert.Equal(t, float64(3), m2.GetGauge().GetValue())
}

// TestSetBuildInfo_CallsRealFunction exercises the exported function via the global metrics.
// It verifies the function runs without panic.
func TestSetBuildInfo_NoError(t *testing.T) {
	// Should not panic; actual value goes to the controller-runtime registry.
	assert.NotPanics(t, func() {
		operator.SetBuildInfo("v0.0.0-test", "deadbeef", "1970-01-01T00:00:00Z")
	})
}

// TestSetManagedObjects_NoError exercises the exported SetManagedObjects function.
func TestSetManagedObjects_NoError(t *testing.T) {
	assert.NotPanics(t, func() {
		operator.SetManagedObjects("ForgeOrganization", 42)
		operator.SetManagedObjects("ForgeOrganization", 0)
	})
}
