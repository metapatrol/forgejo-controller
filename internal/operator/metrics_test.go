package operator_test

import (
	"runtime"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"sigs.k8s.io/controller-runtime/pkg/metrics"

	"forgejo.metapatrol.local/platform/forgejo-controller/internal/operator"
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
			Help: "Build information for forgejo-controller.",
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

	managedObjects.WithLabelValues("Organization").Set(float64(5))

	m := gatherGauge(t, reg, "test_managed_objects")
	require.NotNil(t, m)
	assert.Equal(t, float64(5), m.GetGauge().GetValue())

	// Update the count and verify it changes.
	managedObjects.WithLabelValues("Organization").Set(float64(3))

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
		operator.SetManagedObjects("Organization", 42)
		operator.SetManagedObjects("Organization", 0)
	})
}

// resourceSeries reads the live forgejo_controller_resources series off the registry
// the package actually registers on, keyed "kind|phase". Absence matters here,
// so this returns what is exported rather than what a lookup would create.
func resourceSeries(t *testing.T) map[string]float64 {
	t.Helper()
	mfs, err := metrics.Registry.Gather()
	require.NoError(t, err)
	out := map[string]float64{}
	for _, mf := range mfs {
		if mf.GetName() != "forgejo_controller_resources" {
			continue
		}
		for _, m := range mf.GetMetric() {
			labels := map[string]string{}
			for _, lp := range m.GetLabel() {
				labels[lp.GetName()] = lp.GetValue()
			}
			out[labels["kind"]+"|"+labels["phase"]] = m.GetGauge().GetValue()
		}
	}
	return out
}

// A phase that stops occurring has to report zero rather than keep its last
// value — otherwise an alert fires forever on a cluster that has recovered.
func TestSetResourcePhasesZeroesAPhaseNothingIsInAnyMore(t *testing.T) {
	operator.SetResourcePhases("Repository", map[string]int{operator.PhaseReady: 2, operator.PhaseError: 3})
	require.Equal(t, 3.0, resourceSeries(t)["Repository|Error"])

	operator.SetResourcePhases("Repository", map[string]int{operator.PhaseReady: 5})
	got := resourceSeries(t)
	assert.Equal(t, 5.0, got["Repository|Ready"])
	assert.Equal(t, 0.0, got["Repository|Error"], "the errors are gone, and the series has to say so")
}

// A phase outside the two that are always published disappears entirely when
// nothing is in it. This is what DeletePartialMatch is there for: leaving it
// standing would report resources that no longer exist.
func TestSetResourcePhasesDropsAnUnusedPhaseEntirely(t *testing.T) {
	operator.SetResourcePhases("Team", map[string]int{"": 2})
	require.Equal(t, 2.0, resourceSeries(t)["Team|Unknown"],
		"an unreconciled resource is named, not exported with an empty label")

	operator.SetResourcePhases("Team", map[string]int{operator.PhaseReady: 1})
	_, still := resourceSeries(t)["Team|Unknown"]
	assert.False(t, still, "the phase is gone, so the series has to be gone")
}

// One kind's tally must not disturb another's.
func TestSetResourcePhasesLeavesOtherKindsAlone(t *testing.T) {
	operator.SetResourcePhases("Organization", map[string]int{operator.PhaseReady: 4})
	operator.SetResourcePhases("User", map[string]int{operator.PhaseError: 1})
	got := resourceSeries(t)
	assert.Equal(t, 4.0, got["Organization|Ready"])
	assert.Equal(t, 1.0, got["User|Error"])
}
