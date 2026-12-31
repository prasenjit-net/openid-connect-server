// Package metrics collects the server's Prometheus metrics.
//
// Label values come from fixed sets or route patterns, never from request data.
// They must not hold user IDs, email addresses, client IDs, or tokens.
package metrics

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const (
	SignInBrowser       = "browser"
	SignInPasswordGrant = "password_grant"

	// ResultFailure means that the credentials or the grant were refused;
	// ResultError means that the server could not decide.
	ResultSuccess = "success"
	ResultFailure = "failure"
	ResultError   = "error"

	ResultRateLimited = "rate_limited"

	LogoutAcknowledged = "acknowledged"
	LogoutRetry        = "retry"
	LogoutFailed       = "failed"
)

// Metrics records what the server does. A nil *Metrics records nothing, which
// is how metrics are turned off.
type Metrics struct {
	registry         *prometheus.Registry
	requests         *prometheus.CounterVec
	requestDuration  *prometheus.HistogramVec
	rateLimited      *prometheus.CounterVec
	signIns          *prometheus.CounterVec
	tokenRequests    *prometheus.CounterVec
	logoutDeliveries *prometheus.CounterVec
	logoutQueue      prometheus.Gauge
	storageDuration  *prometheus.HistogramVec
	storageErrors    *prometheus.CounterVec
}

func New() *Metrics {
	counter := func(name, help string, labels ...string) *prometheus.CounterVec {
		return prometheus.NewCounterVec(prometheus.CounterOpts{Name: name, Help: help}, labels)
	}
	histogram := func(name, help string, buckets []float64, labels ...string) *prometheus.HistogramVec {
		return prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: name, Help: help, Buckets: buckets}, labels)
	}
	m := &Metrics{
		registry:         prometheus.NewRegistry(),
		requests:         counter("oidc_http_requests_total", "HTTP requests, by route pattern, method, and status.", "route", "method", "status"),
		requestDuration:  histogram("oidc_http_request_duration_seconds", "Time taken to answer HTTP requests.", prometheus.DefBuckets, "route", "method"),
		rateLimited:      counter("oidc_rate_limited_requests_total", "HTTP requests refused with status 429, by route pattern.", "route"),
		signIns:          counter("oidc_sign_ins_total", "Password checks for signing in, by method and result.", "method", "result"),
		tokenRequests:    counter("oidc_token_requests_total", "Token endpoint requests, by grant type and result.", "grant_type", "result"),
		logoutDeliveries: counter("oidc_logout_deliveries_total", "Back-channel logout delivery attempts, by result.", "result"),
		logoutQueue:      prometheus.NewGauge(prometheus.GaugeOpts{Name: "oidc_logout_queue_size", Help: "Back-channel logout notifications waiting to be delivered."}),
		storageDuration:  histogram("oidc_storage_operation_duration_seconds", "Time taken by storage transactions, including lock waits and retries.", []float64{.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10}, "operation"),
		storageErrors:    counter("oidc_storage_errors_total", "Storage transactions that failed because of the storage backend.", "operation"),
	}
	m.registry.MustRegister(
		collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.requests, m.requestDuration, m.rateLimited, m.signIns, m.tokenRequests, m.logoutDeliveries, m.logoutQueue, m.storageDuration, m.storageErrors,
	)
	// Start at zero: rate() and increase() miss a series' first event otherwise.
	for _, method := range []string{SignInBrowser, SignInPasswordGrant} {
		for _, result := range []string{ResultSuccess, ResultFailure, ResultError} {
			m.signIns.WithLabelValues(method, result)
		}
	}
	for _, result := range []string{LogoutAcknowledged, LogoutRetry, LogoutFailed} {
		m.logoutDeliveries.WithLabelValues(result)
	}
	for _, operation := range []string{"read", "write"} {
		m.storageErrors.WithLabelValues(operation)
	}
	return m
}

// Handler serves the metrics at /metrics.
func (m *Metrics) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{}))
	return mux
}

// Middleware counts and times requests. It must run on the top-level chi router.
func (m *Metrics) Middleware(next http.Handler) http.Handler {
	if m == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		// The pattern is only complete once every nested router has matched.
		route := chi.RouteContext(r.Context()).RoutePattern()
		if route == "" {
			route = "unmatched"
		}
		status := ww.Status()
		if status == 0 {
			status = http.StatusOK
		}
		method := methodLabel(r.Method)
		m.requests.WithLabelValues(route, method, strconv.Itoa(status)).Inc()
		m.requestDuration.WithLabelValues(route, method).Observe(time.Since(start).Seconds())
		if status == http.StatusTooManyRequests {
			m.rateLimited.WithLabelValues(route).Inc()
		}
	})
}

// methodLabel keeps made-up request methods from creating new series.
func methodLabel(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return method
	}
	return "other"
}

func (m *Metrics) SignIn(method, result string) {
	if m != nil {
		m.signIns.WithLabelValues(method, result).Inc()
	}
}

// TokenRequest counts a token request. grantType may be what the client sent;
// result must be ResultSuccess, ResultRateLimited, or an OAuth error code.
func (m *Metrics) TokenRequest(grantType, result string) {
	if m == nil {
		return
	}
	switch grantType {
	case "authorization_code", "client_credentials", "password", "refresh_token":
	default:
		grantType = "unknown"
	}
	m.tokenRequests.WithLabelValues(grantType, result).Inc()
}

func (m *Metrics) LogoutDeliveries(result string, count int) {
	if m != nil {
		m.logoutDeliveries.WithLabelValues(result).Add(float64(count))
	}
}

func (m *Metrics) LogoutQueue(size int) {
	if m != nil {
		m.logoutQueue.Set(float64(size))
	}
}

func (m *Metrics) StorageOperation(operation string, duration time.Duration, failed bool) {
	if m == nil {
		return
	}
	m.storageDuration.WithLabelValues(operation).Observe(duration.Seconds())
	if failed {
		m.storageErrors.WithLabelValues(operation).Inc()
	}
}

// SigningKeyExpiry reports the days left until the time expires returns, which
// is negative afterwards. Call it at most once.
func (m *Metrics) SigningKeyExpiry(expires func() time.Time) {
	if m == nil {
		return
	}
	m.registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "oidc_signing_key_expiry_days", Help: "Days until the signing key in use expires.",
	}, func() float64 { return time.Until(expires()).Hours() / 24 }))
}
