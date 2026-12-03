// Package metrics provides Prometheus metrics for the forgejo-controller process.
package metrics

import (
	"runtime"

	"github.com/prometheus/client_golang/prometheus"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
)

var (
	// BuildInfo is a gauge that is always set to 1.
	// Labels carry the static build-time metadata.
	BuildInfo = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "forgejo_controller_build_info",
			Help: "Build information for forgejo-controller.",
		},
		[]string{"version", "commit", "built_at", "go_version"},
	)

	// ManagedObjects tracks the number of managed Kubernetes objects per CRD kind.
	ManagedObjects = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "forgejo_controller_managed_objects",
			Help: "Number of managed Kubernetes objects by CRD kind.",
		},
		[]string{"kind"},
	)

	// Resources tracks managed objects by kind *and* phase. ManagedObjects says
	// how many there are; this says how many of them work, which is the one an
	// alert rule can be written against.
	Resources = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "forgejo_controller_resources",
			Help: "Managed Kubernetes objects by CRD kind and phase.",
		},
		[]string{"kind", "phase"},
	)

	// ForgejoRequests counts every call the controller makes to a Forgejo API.
	//
	// controller-runtime measures reconciles and rest_client_* measures the
	// Kubernetes API; neither sees the one dependency this controller actually
	// has. Without it a slow or failing Forgejo shows up only as reconcile
	// errors with no cause attached.
	ForgejoRequests = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "forgejo_controller_forgejo_requests_total",
			Help: "Total number of Forgejo API requests by host, method, operation and status code.",
		},
		[]string{"host", "method", "operation", "code"},
	)

	// ForgejoRequestDuration measures how long Forgejo takes to answer.
	ForgejoRequestDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name: "forgejo_controller_forgejo_request_duration_seconds",
			Help: "Duration of Forgejo API requests by host, method and operation.",
			// Reaches to 30s on purpose: the adapter's own timeout is what
			// bounds these, and a bucket set that tops out at one second would
			// report every slow call as simply "over a second".
			Buckets: []float64{0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30},
		},
		[]string{"host", "method", "operation"},
	)

	// AuthErrors counts authentication errors by reason.
	AuthErrors = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "forgejo_controller_auth_errors_total",
			Help: "Total number of authentication errors.",
		},
		[]string{"reason"},
	)
)

func init() {
	metrics.Registry.MustRegister(
		BuildInfo, ManagedObjects, Resources, ForgejoRequests, ForgejoRequestDuration, AuthErrors,
	)
}

// SetBuildInfo sets the static build info gauge (call once at startup).
func SetBuildInfo(version, commit, builtAt string) {
	BuildInfo.WithLabelValues(version, commit, builtAt, runtime.Version()).Set(1)
}

// SetManagedObjects updates the managed objects gauge for a CRD kind.
func SetManagedObjects(kind string, count int) {
	ManagedObjects.WithLabelValues(kind).Set(float64(count))
}

// Phases that every kind can be in, and that are therefore always published.
//
// A phase that stops occurring has to report zero rather than disappear: an
// absent series and "no errors" look identical to an alert rule, and the last
// value of a vanished series is what a naive gauge would leave standing
// forever.
const (
	PhaseReady = "Ready"
	PhaseError = "Error"
)

// SetResourcePhases republishes the phase tally for one kind.
//
// The kind's existing series are dropped first, so a phase nothing is in any
// more stops being reported at its last value. Ready and Error are then always
// written, zero included.
func SetResourcePhases(kind string, byPhase map[string]int) {
	Resources.DeletePartialMatch(prometheus.Labels{"kind": kind})
	for phase, count := range byPhase {
		if phase == "" {
			// A resource the controller has not reached yet. Naming it beats an
			// empty label, which reads as a bug in the exporter.
			phase = "Unknown"
		}
		Resources.WithLabelValues(kind, phase).Set(float64(count))
	}
	for _, phase := range []string{PhaseReady, PhaseError} {
		if _, seen := byPhase[phase]; !seen {
			Resources.WithLabelValues(kind, phase).Set(0)
		}
	}
}

// RecordForgejoRequest records one call to a Forgejo API.
func RecordForgejoRequest(host, method, operation, code string, seconds float64) {
	ForgejoRequests.WithLabelValues(host, method, operation, code).Inc()
	ForgejoRequestDuration.WithLabelValues(host, method, operation).Observe(seconds)
}

// RecordAuthError counts one authentication or authorisation failure.
func RecordAuthError(reason string) {
	AuthErrors.WithLabelValues(reason).Inc()
}
