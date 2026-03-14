// Package operator provides Prometheus metrics for the platform-operator process.
package operator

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
			Name: "platform_operator_build_info",
			Help: "Build information for platform-operator.",
		},
		[]string{"version", "commit", "built_at", "go_version"},
	)

	// ManagedObjects tracks the number of managed Kubernetes objects per CRD kind.
	ManagedObjects = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "platform_operator_managed_objects",
			Help: "Number of managed Kubernetes objects by CRD kind.",
		},
		[]string{"kind"},
	)

	// AuthErrors counts authentication errors by reason.
	AuthErrors = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "platform_operator_auth_errors_total",
			Help: "Total number of authentication errors.",
		},
		[]string{"reason"},
	)
)

func init() {
	metrics.Registry.MustRegister(BuildInfo, ManagedObjects, AuthErrors)
}

// SetBuildInfo sets the static build info gauge (call once at startup).
func SetBuildInfo(version, commit, builtAt string) {
	BuildInfo.WithLabelValues(version, commit, builtAt, runtime.Version()).Set(1)
}

// SetManagedObjects updates the managed objects gauge for a CRD kind.
func SetManagedObjects(kind string, count int) {
	ManagedObjects.WithLabelValues(kind).Set(float64(count))
}
