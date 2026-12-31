package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

func scrape(t *testing.T, m *Metrics) string {
	t.Helper()
	res := httptest.NewRecorder()
	m.Handler().ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("scrape failed: %d %s", res.Code, res.Body.String())
	}
	return res.Body.String()
}

func TestRequestsAreLabelledByRoutePattern(t *testing.T) {
	m := New()
	api := chi.NewRouter()
	api.Get("/users/{id}", func(w http.ResponseWriter, r *http.Request) {})
	api.Post("/busy", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTooManyRequests) })
	api.Get("/panic", func(http.ResponseWriter, *http.Request) { panic("test") })
	r := chi.NewRouter()
	r.Use(m.Middleware, middleware.Recoverer)
	r.Mount("/api", api)
	for _, target := range []string{"GET /api/users/secret-id", "POST /api/busy", "GET /api/panic", "GET /secret-path", "MADEUP /secret-path"} {
		method, path, _ := strings.Cut(target, " ")
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(method, path, nil))
	}
	got := scrape(t, m)
	for _, want := range []string{
		`oidc_http_requests_total{method="GET",route="/api/users/{id}",status="200"} 1`,
		`oidc_http_request_duration_seconds_count{method="GET",route="/api/users/{id}"} 1`,
		`oidc_http_requests_total{method="GET",route="/api/panic",status="500"} 1`,
		`oidc_http_requests_total{method="GET",route="unmatched",status="404"} 1`,
		`oidc_http_requests_total{method="other",route="unmatched",status="405"} 1`,
		`oidc_rate_limited_requests_total{route="/api/busy"} 1`,
		"go_goroutines ",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s", want)
		}
	}
	for _, leak := range []string{"secret", "MADEUP"} {
		if strings.Contains(got, leak) {
			t.Errorf("request data %q became a label", leak)
		}
	}
}

func TestCountersStartAtZeroAndGrantTypesAreFixed(t *testing.T) {
	m := New()
	m.TokenRequest("made-up", "unsupported_grant_type")
	m.SigningKeyExpiry(func() time.Time { return time.Now().Add(-36 * time.Hour) })
	got := scrape(t, m)
	for _, want := range []string{
		`oidc_sign_ins_total{method="browser",result="failure"} 0`,
		`oidc_storage_errors_total{operation="write"} 0`,
		`oidc_token_requests_total{grant_type="unknown",result="unsupported_grant_type"} 1`,
		`oidc_signing_key_expiry_days -1.5`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s", want)
		}
	}
}

func TestNilMetricsRecordNothing(t *testing.T) {
	var m *Metrics
	m.SignIn(SignInBrowser, ResultSuccess)
	m.TokenRequest("password", ResultSuccess)
	m.LogoutDeliveries(LogoutFailed, 1)
	m.LogoutQueue(1)
	m.StorageOperation("read", time.Second, true)
	m.SigningKeyExpiry(time.Now)
	res := httptest.NewRecorder()
	m.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })).ServeHTTP(res, httptest.NewRequest("GET", "/", nil))
	if res.Code != 204 {
		t.Fatalf("middleware did not pass the request on: %d", res.Code)
	}
}
