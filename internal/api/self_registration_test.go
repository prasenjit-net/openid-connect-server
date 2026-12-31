package api

import (
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/prasenjit-net/openid-connect-server/internal/config"
	"github.com/prasenjit-net/openid-connect-server/internal/version"
)

const chosenPassword = "the password I chose"

func registration(email string) map[string]string {
	return map[string]string{"name": "Newcomer", "email": email, "password": chosenPassword, "redirect": "/oidc/continue?tx=abc"}
}
func allowRegistration(cfg *config.Config) { cfg.Auth.SelfRegistration.Enabled = true }

func TestRegistrationWithVerification(t *testing.T) {
	rig, server := newMailRig(t, allowRegistration)
	fresh := rig.request(t, "POST", "/auth/accounts", registration("new@example.com"), browserSession{})
	expectStatus(t, fresh, 202)
	mail := server.Next(t)
	link := resetLinkPattern.FindStringSubmatch(mail.Body)
	if link == nil || link[1] != "https://identity.example.com/confirm-account?redirect=%2Foidc%2Fcontinue%3Ftx%3Dabc" || strings.Contains(mail.Body, "Newcomer") {
		t.Fatalf("unexpected email %q", mail.Body)
	}
	taken := rig.request(t, "POST", "/auth/accounts", registration("admin@example.com"), browserSession{})
	if taken.Code != fresh.Code || taken.Body.String() != fresh.Body.String() || len(taken.Header()) != len(fresh.Header()) {
		t.Fatal("response reveals whether the account exists")
	}
	if notice := server.Next(t); !strings.Contains(notice.Header.Get("Subject"), "already have an account") || !strings.Contains(notice.To, "admin@example.com") {
		t.Fatalf("unexpected notice %+v", notice)
	}

	confirm := func(password string) map[string]string {
		return map[string]string{"token": link[2], "password": password}
	}
	expectStatus(t, rig.request(t, "POST", "/auth/login", map[string]string{"email": "new@example.com", "password": chosenPassword}, browserSession{}), 401)
	expectStatus(t, rig.request(t, "POST", "/auth/accounts/confirm", confirm("not the right password"), browserSession{}), 400)
	res := rig.request(t, "POST", "/auth/accounts/confirm", confirm(chosenPassword), browserSession{})
	expectStatus(t, res, 201)
	profile := profileFrom(t, rig.request(t, "GET", "/user/profile", nil, browserSession{cookie: res.Result().Cookies()[0]}))
	if profile.Role != "user" || !profile.EmailVerified {
		t.Fatalf("unexpected account %+v", profile)
	}
	expectStatus(t, rig.request(t, "POST", "/auth/accounts/confirm", confirm(chosenPassword), browserSession{}), 400)
	rig.login(t, "admin@example.com", testPassword)
}

func TestRegistrationWithoutVerification(t *testing.T) {
	rig := newAuthRig(t)
	cfg := config.Default()
	cfg.Auth.SelfRegistration = config.SelfRegistrationConfig{Enabled: true, AllowUnverifiedEmail: true}
	rig.handler = NewRouter(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), version.Current(), rig.service, nil, nil, nil)

	res := rig.request(t, "POST", "/auth/accounts", registration("new@example.com"), browserSession{})
	expectStatus(t, res, 201)
	session := browserSession{cookie: res.Result().Cookies()[0]}
	if profile := profileFrom(t, rig.request(t, "GET", "/user/profile", nil, session)); profile.Role != "user" || profile.EmailVerified {
		t.Fatalf("unexpected account %+v", profile)
	}
	expectStatus(t, rig.request(t, "GET", "/admin/users", nil, session), 403)
	expectStatus(t, rig.request(t, "POST", "/auth/accounts", registration("admin@example.com"), browserSession{}), 409)
	rig.login(t, "admin@example.com", testPassword)

	for _, field := range []string{"role", "active", "email_verified"} {
		body := registration("sneaky@example.com")
		body[field] = "admin"
		expectStatus(t, rig.request(t, "POST", "/auth/accounts", body, browserSession{}), 400)
	}
	weak := registration("weak@example.com")
	weak["password"] = "short"
	expectStatus(t, rig.request(t, "POST", "/auth/accounts", weak, browserSession{}), 400)
	for range 3 {
		expectStatus(t, rig.request(t, "POST", "/auth/accounts", registration("admin@example.com"), browserSession{}), 409)
	}
	for range 2 {
		res = rig.request(t, "POST", "/auth/accounts", registration("admin@example.com"), browserSession{})
	}
	expectStatus(t, res, 429)
}

func TestRegistrationUnavailable(t *testing.T) {
	expect := func(rig authRig) {
		t.Helper()
		expectStatus(t, rig.request(t, "POST", "/auth/accounts", registration("new@example.com"), browserSession{}), 404)
	}
	expect(newAuthRig(t)) // off by default
	mailed, _ := newMailRig(t)
	expect(mailed)
	rig := newAuthRig(t) // enabled, but verification is impossible without email
	cfg := config.Default()
	allowRegistration(&cfg)
	rig.handler = NewRouter(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), version.Current(), rig.service, nil, nil, nil)
	expect(rig)
}
