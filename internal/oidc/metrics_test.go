package oidc

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/prasenjit-net/openid-connect-server/internal/identity"
	"github.com/prasenjit-net/openid-connect-server/internal/metrics"
)

func expectMetrics(t *testing.T, m *metrics.Metrics, want ...string) {
	t.Helper()
	res := httptest.NewRecorder()
	m.Handler().ServeHTTP(res, httptest.NewRequest("GET", "/metrics", nil))
	for _, line := range want {
		if !strings.Contains(res.Body.String(), line+"\n") {
			t.Errorf("missing %s", line)
		}
	}
	if t.Failed() {
		for _, line := range strings.Split(res.Body.String(), "\n") {
			if strings.HasPrefix(line, "oidc_") && !strings.Contains(line, "_bucket") {
				t.Log(line)
			}
		}
	}
}

func TestTokenRequestAndPasswordGrantMetrics(t *testing.T) {
	f := newTestFixture(t, "https://rp.example/cb")
	f.svc.Metrics = metrics.New()
	f.svc.Config.PasswordGrantEnabled = true
	f.svc.Config.Resources = []identity.Resource{{Audience: testAudience, Scopes: []string{"read"}, Enabled: true}}
	id, secret := oauthClient(t, f, []string{"password"})
	permitOAuth(t, f, id, identity.OAuthPolicy{Grants: []string{"password"}, PasswordEnabled: true, DefaultResource: testAudience, Resources: map[string]identity.ResourceScopes{testAudience: {Allowed: []string{"read"}, Default: []string{"read"}}}})
	form := url.Values{"client_id": {id}, "client_secret": {secret}, "grant_type": {"password"}, "username": {"admin@example.com"}, "password": {testPassword}}
	expectOAuth(t, doToken(f, form), 400, "invalid_grant") // right password, no permission
	if err := f.idsvc.SetOAuthAccess(t.Context(), f.adminHash, f.adminID, identity.OAuthAccess{testAudience: []string{"read"}}, f.svc.Config.Resources); err != nil {
		t.Fatal(err)
	}
	responseToken(t, doToken(f, form))
	form.Set("password", "wrong")
	expectOAuth(t, doToken(f, form), 400, "invalid_grant")
	form.Set("client_secret", "wrong")
	expectOAuth(t, doToken(f, form), 401, "invalid_client")
	form.Set("client_secret", secret)
	form.Set("password", testPassword)
	f.svc.Store = failedCommitStore{f.store}
	expectOAuth(t, doToken(f, form), 503, "server_error")
	f.svc.Store = f.store
	for range 30 {
		doToken(f, form)
	}
	form.Set("grant_type", id)
	expectOAuth(t, doToken(f, form), 400, "unsupported_grant_type")
	expectMetrics(t, f.svc.Metrics,
		// 30 password checks are allowed; the four before the loop count too.
		`oidc_token_requests_total{grant_type="password",result="success"} 27`,
		`oidc_token_requests_total{grant_type="password",result="rate_limited"} 4`,
		`oidc_token_requests_total{grant_type="password",result="invalid_grant"} 2`,
		`oidc_token_requests_total{grant_type="password",result="invalid_client"} 1`,
		`oidc_token_requests_total{grant_type="password",result="server_error"} 1`,
		`oidc_token_requests_total{grant_type="unknown",result="unsupported_grant_type"} 1`,
		`oidc_sign_ins_total{method="password_grant",result="success"} 27`,
		`oidc_sign_ins_total{method="password_grant",result="failure"} 2`,
		`oidc_sign_ins_total{method="password_grant",result="error"} 1`,
	)
}

func TestLogoutDeliveryMetrics(t *testing.T) {
	f := newTestFixture(t, "https://rp.example/cb")
	f.svc.Metrics = metrics.New()
	f.svc.Config.RegistrationAllowHTTP = true
	attempts := 0
	rp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts++; attempts == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer rp.Close()
	now := time.Now()
	if err := f.store.Write(t.Context(), func(tx identity.Tx) error {
		for id, d := range map[string]identity.LogoutDelivery{
			"due":     {Endpoint: rp.URL, CreatedAt: now, NextAttempt: now.Add(-time.Minute)},
			"later":   {Endpoint: rp.URL, CreatedAt: now, NextAttempt: now.Add(time.Hour)},
			"expired": {Endpoint: rp.URL, CreatedAt: now.Add(-25 * time.Hour), NextAttempt: now.Add(-time.Hour)},
		} {
			d.ID, d.Channel, d.Status = id, "backchannel", "pending"
			tx.SaveLogoutDelivery(d)
		}
		tx.SaveLogoutDelivery(identity.LogoutDelivery{ID: "browser", Channel: "frontchannel", Status: "browser_unavailable", CreatedAt: now})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	process := func(at time.Time) {
		t.Helper()
		f.svc.Now = func() time.Time { return at }
		if err := f.svc.ProcessLogoutDeliveries(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	process(now)
	expectMetrics(t, f.svc.Metrics, `oidc_logout_queue_size 3`,
		`oidc_logout_deliveries_total{result="retry"} 1`, `oidc_logout_deliveries_total{result="failed"} 1`, `oidc_logout_deliveries_total{result="acknowledged"} 0`)
	process(now.Add(10 * time.Second))
	process(now.Add(10 * time.Second))
	expectMetrics(t, f.svc.Metrics, `oidc_logout_queue_size 1`, `oidc_logout_deliveries_total{result="acknowledged"} 1`, `oidc_logout_deliveries_total{result="failed"} 1`)
}
