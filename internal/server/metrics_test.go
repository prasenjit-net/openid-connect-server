package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/prasenjit-net/openid-connect-server/internal/version"
)

func TestMetricsCoverTheServerWithoutIdentifyingAnyone(t *testing.T) {
	cfg := provisionedOIDCConfig(t)
	cfg.Metrics.Enabled = true
	app, err := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), version.Current(), Options{UIFS: fstest.MapFS{"ui/dist/index.html": {Data: []byte("SPA")}}})
	if err != nil {
		t.Fatal(err)
	}
	const email, password = "admin@example.com", "secure test password"
	admin, err := app.identity.Bootstrap(t.Context(), "Admin", email, password)
	if err != nil {
		t.Fatal(err)
	}
	handler := app.Handler()
	var cookies []*http.Cookie
	send := func(method, target, contentType, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	login := func(password string) *httptest.ResponseRecorder {
		return send("POST", "/api/auth/login", "application/json", `{"email":"`+email+`","password":"`+password+`"}`)
	}
	signedIn := login(password)
	if signedIn.Code != http.StatusOK {
		t.Fatalf("sign-in failed: %d", signedIn.Code)
	}
	for range 10 {
		login("wrong")
	}
	send("GET", "/api/admin/users/"+admin.ID, "", "")
	cookies = signedIn.Result().Cookies()
	send("GET", "/api/admin/users/"+admin.ID, "", "")
	send("GET", "/register/secret-client", "", "")
	send("GET", "/some/secret-page", "", "")
	send("GET", "/livez", "", "")
	send("POST", "/token", "application/x-www-form-urlencoded", "grant_type=secret-grant&client_id=secret-client&client_secret=secret-value")
	if body := send("GET", "/metrics", "", "").Body.String(); body != "SPA" {
		t.Fatalf("the public server answered /metrics: %q", body)
	}

	res := httptest.NewRecorder()
	app.MetricsHandler().ServeHTTP(res, httptest.NewRequest("GET", "/metrics", nil))
	got := res.Body.String()
	for _, want := range []string{
		`oidc_sign_ins_total{method="browser",result="success"} 1`,
		`oidc_sign_ins_total{method="browser",result="failure"} 9`,
		`oidc_rate_limited_requests_total{route="/api/auth/login"} 1`,
		`oidc_http_requests_total{method="GET",route="/api/admin/users/{id}",status="200"} 1`,
		`oidc_http_requests_total{method="GET",route="/api/admin/*",status="401"} 1`, // refused before the rest matched
		`oidc_http_requests_total{method="GET",route="/*",status="200"} 2`,
		`oidc_token_requests_total{grant_type="unknown",result="invalid_client"} 1`,
		`oidc_storage_operation_duration_seconds_count{operation="write"}`,
		`oidc_storage_errors_total{operation="read"} 0`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s", want)
		}
	}
	if !regexp.MustCompile(`(?m)^oidc_signing_key_expiry_days [1-9]`).MatchString(got) {
		t.Error("missing signing key expiry")
	}
	for _, leak := range []string{"secret", email, admin.ID, "livez"} {
		if strings.Contains(got, leak) {
			t.Errorf("metrics contain %q", leak)
		}
	}
}

func TestMetricsAreOffByDefault(t *testing.T) {
	app, err := New(provisionedOIDCConfig(t), slog.New(slog.NewTextHandler(io.Discard, nil)), version.Current(), Options{UIFS: fstest.MapFS{}})
	if err != nil {
		t.Fatal(err)
	}
	if app.MetricsHandler() != nil || app.oidc.Metrics != nil {
		t.Fatal("metrics are on without being configured")
	}
}
