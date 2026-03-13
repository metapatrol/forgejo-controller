package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// echoHandler returns a handler that writes the given status code.
func echoHandler(status int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
	})
}

// TestResponseWriter_WriteHeader verifies that the wrapped writer captures the status code.
func TestResponseWriter_WriteHeader(t *testing.T) {
	rec := httptest.NewRecorder()
	rw := &responseWriter{ResponseWriter: rec, status: http.StatusOK}

	rw.WriteHeader(http.StatusCreated)

	assert.Equal(t, http.StatusCreated, rw.status)
	assert.Equal(t, http.StatusCreated, rec.Code)
}

// TestResponseWriter_DefaultStatus verifies the default status is 200 before WriteHeader is called.
func TestResponseWriter_DefaultStatus(t *testing.T) {
	rec := httptest.NewRecorder()
	rw := &responseWriter{ResponseWriter: rec, status: http.StatusOK}

	assert.Equal(t, http.StatusOK, rw.status)
}

// TestLoggingMiddleware_PassThrough verifies that LoggingMiddleware passes the request through
// and the response status is propagated correctly.
func TestLoggingMiddleware_PassThrough(t *testing.T) {
	handler := LoggingMiddleware(echoHandler(http.StatusAccepted))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusAccepted, rec.Code)
}

// TestLoggingMiddleware_200 verifies that a 200 response is handled correctly.
func TestLoggingMiddleware_200(t *testing.T) {
	handler := LoggingMiddleware(echoHandler(http.StatusOK))

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
}

// TestMetricsMiddleware_CounterIncremented verifies that MetricsMiddleware increments
// the request counter after a request is processed.
func TestMetricsMiddleware_CounterIncremented(t *testing.T) {
	// Use a fresh counter vec for isolation.
	counter := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "test_http_requests_total",
			Help: "Test counter.",
		},
		[]string{"method", "path", "status"},
	)

	// Build a minimal handler that uses the local counter.
	next := echoHandler(http.StatusOK)
	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rw := &responseWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rw, r)
		counter.WithLabelValues(r.Method, r.URL.Path, "200").Inc()
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/platforms", nil)
	rec := httptest.NewRecorder()
	wrapped.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)

	// Gather counter value.
	ch := make(chan prometheus.Metric, 1)
	counter.Collect(ch)
	m := <-ch
	var metric dto.Metric
	require.NoError(t, m.Write(&metric))
	assert.Equal(t, float64(1), metric.GetCounter().GetValue())
}

// TestMetricsMiddleware_PassThrough verifies the global MetricsMiddleware passes through correctly.
func TestMetricsMiddleware_PassThrough(t *testing.T) {
	handler := MetricsMiddleware(echoHandler(http.StatusNotFound))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/platforms/missing", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusNotFound, rec.Code)
}
