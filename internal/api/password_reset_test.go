package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/prasenjit-net/openid-connect-server/internal/accountmail"
	"github.com/prasenjit-net/openid-connect-server/internal/accountmail/mailtest"
	"github.com/prasenjit-net/openid-connect-server/internal/config"
	"github.com/prasenjit-net/openid-connect-server/internal/version"
)

func newMailRig(t *testing.T, configure ...func(*config.Config)) (authRig, *mailtest.Server) {
	t.Helper()
	rig := newAuthRig(t)
	server := mailtest.Start(t, "none")
	cfg := config.Default()
	cfg.App.URL = "https://identity.example.com"
	cfg.Email = config.EmailConfig{Host: "127.0.0.1", Port: server.Port, From: "identity@example.com", TLS: "none"}
	for _, change := range configure {
		change(&cfg)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	mail, err := accountmail.New(cfg, rig.service, logger)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { mail.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	rig.handler = NewRouter(cfg, logger, version.Current(), rig.service, nil, mail, nil)
	return rig, server
}

var resetLinkPattern = regexp.MustCompile(`(https://\S+)#(\S+)`)

func TestPasswordResetByEmail(t *testing.T) {
	rig, server := newMailRig(t)
	session := rig.login(t, "admin@example.com", testPassword)
	known := rig.request(t, "POST", "/auth/password-reset", map[string]string{"email": "Admin@example.com", "redirect": "/oidc/continue?tx=abc"}, browserSession{})
	expectStatus(t, known, http.StatusAccepted)
	mail := server.Next(t)
	link := resetLinkPattern.FindStringSubmatch(mail.Body)
	if link == nil || link[1] != "https://identity.example.com/reset-password?redirect=%2Foidc%2Fcontinue%3Ftx%3Dabc" {
		t.Fatalf("unexpected link in %q", mail.Body)
	}

	unknown := rig.request(t, "POST", "/auth/password-reset", map[string]string{"email": "nobody@example.com"}, browserSession{})
	if unknown.Code != known.Code || unknown.Body.String() != known.Body.String() || len(unknown.Header()) != len(known.Header()) {
		t.Fatal("response reveals whether the account exists")
	}

	confirm := func(password string) int {
		return rig.request(t, "POST", "/auth/password-reset/confirm", map[string]string{"token": link[2], "password": password}, browserSession{}).Code
	}
	if code := confirm("short"); code != 400 {
		t.Fatalf("short password: %d", code)
	}
	if code := confirm("a brand new password"); code != 204 {
		t.Fatalf("reset failed: %d", code)
	}
	if code := confirm("a second new password"); code != 400 {
		t.Fatalf("link worked twice: %d", code)
	}
	expectStatus(t, rig.request(t, "GET", "/auth/session", nil, session), 401)
	rig.login(t, "admin@example.com", "a brand new password")

	// The unknown address must not have produced an email in between.
	if notice := server.Next(t); !strings.Contains(notice.Header.Get("Subject"), "was changed") {
		t.Fatalf("expected a change notice, got %q", notice.Header.Get("Subject"))
	}
}

func TestPasswordChangeSendsNotice(t *testing.T) {
	rig, server := newMailRig(t)
	session := rig.login(t, "admin@example.com", testPassword)
	expectStatus(t, rig.request(t, "POST", "/user/profile/password", map[string]string{"currentPassword": testPassword, "newPassword": "a different long password"}, session), 204)
	if notice := server.Next(t); !strings.Contains(notice.Header.Get("Subject"), "was changed") || !strings.Contains(notice.To, "admin@example.com") {
		t.Fatalf("unexpected notice %+v", notice)
	}
}

func TestPasswordResetRateLimits(t *testing.T) {
	rig, _ := newMailRig(t)
	request := func(email string) int {
		return rig.request(t, "POST", "/auth/password-reset", map[string]string{"email": email}, browserSession{}).Code
	}
	// The limit must be the same whether or not the account exists.
	for _, email := range []string{"admin@example.com", "nobody@example.com"} {
		for range 3 {
			if code := request(email); code != 202 {
				t.Fatalf("%s: unexpected %d", email, code)
			}
		}
		if code := request(strings.ToUpper(email)); code != 429 {
			t.Fatalf("%s: expected the per-account limit, got %d", email, code)
		}
	}
	for i := range 14 {
		if code := request(string(rune('a'+i)) + "@example.com"); code != 202 {
			t.Fatalf("request %d: unexpected %d", i, code)
		}
	}
	if code := request("last@example.com"); code != 429 {
		t.Fatalf("expected the per-address limit, got %d", code)
	}
}

func TestPasswordResetIsAbsentWithoutEmail(t *testing.T) {
	rig := newAuthRig(t)
	expectStatus(t, rig.request(t, "POST", "/auth/password-reset", map[string]string{"email": "admin@example.com"}, browserSession{}), 404)
	expectStatus(t, rig.request(t, "POST", "/auth/password-reset/confirm", map[string]string{"token": "x", "password": "y"}, browserSession{}), 404)
}

func TestLocalPath(t *testing.T) {
	for _, bad := range []string{"", "//evil.example", "https://evil.example", "/\\evil.example", "/a b", "/a\nb", "javascript:alert(1)", "/" + strings.Repeat("a", 600)} {
		if got := localPath(bad); got != "/" {
			t.Errorf("localPath(%q) = %q", bad, got)
		}
	}
	if got := localPath("/oidc/continue?tx=abc"); got != "/oidc/continue?tx=abc" {
		t.Errorf("safe path changed to %q", got)
	}
}

func TestExtendSignInRequestForPasswordReset(t *testing.T) {
	rig, session, txnID, binding, _, svc := newOIDCRig(t)
	start := time.Now()
	at := func(d time.Duration) { svc.Now = func() time.Time { return start.Add(d) } }
	extend := func(cookie string) bool {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.AddCookie(&http.Cookie{Name: "ocs_authz_binding", Value: cookie})
		rec := httptest.NewRecorder()
		svc.ExtendForEmail(rec, req, txnID, 15*time.Minute)
		return rec.Header().Get("Set-Cookie") != ""
	}
	at(9 * time.Minute)
	if extend("another-browser") {
		t.Fatal("extended a request started by another browser")
	}
	if !extend(binding) {
		t.Fatal("did not extend the browser's own request")
	}
	at(28 * time.Minute)
	if body := rig.request(t, "GET", "/user/authorization/"+txnID, nil, session, binding).Body.String(); !strings.Contains(body, "consent_required") {
		t.Fatalf("request expired despite the extension: %s", body)
	}
	for d := 28 * time.Minute; d < 90*time.Minute; d += 10 * time.Minute {
		at(d)
		extend(binding)
	}
	at(91 * time.Minute)
	if body := rig.request(t, "GET", "/user/authorization/"+txnID, nil, session, binding).Body.String(); !strings.Contains(body, "no longer valid") {
		t.Fatalf("request can be extended forever: %s", body)
	}
}

func TestAdminPasswordReset(t *testing.T) {
	rig, server := newMailRig(t)
	admin := rig.login(t, "admin@example.com", testPassword)
	user := profileFrom(t, rig.request(t, "POST", "/admin/users", map[string]any{"name": "User", "email": "user@example.com", "password": testPassword}, admin))
	session := rig.login(t, "user@example.com", testPassword)
	path := "/admin/users/" + user.ID + "/password-reset"

	expectStatus(t, rig.request(t, "POST", path, map[string]any{}, browserSession{}), 401)
	expectStatus(t, rig.request(t, "POST", path, map[string]any{}, session), 403)
	expectStatus(t, rig.request(t, "POST", path, map[string]any{}, browserSession{cookie: admin.cookie}), 403)
	expectStatus(t, rig.request(t, "GET", "/auth/session", nil, session), 200)

	res := rig.request(t, "POST", path, map[string]any{}, admin)
	expectStatus(t, res, http.StatusAccepted)
	expectStatus(t, rig.request(t, "GET", "/auth/session", nil, session), 401)
	mail := server.Next(t)
	link := resetLinkPattern.FindStringSubmatch(mail.Body)
	if link == nil || !strings.Contains(mail.Body, "An administrator started") || !strings.Contains(mail.To, "user@example.com") {
		t.Fatalf("unexpected email %+v", mail)
	}
	if strings.Contains(res.Body.String(), link[2]) {
		t.Fatal("the administrator received the link")
	}
	expectStatus(t, rig.request(t, "POST", "/auth/password-reset/confirm", map[string]string{"token": link[2], "password": "a brand new password"}, browserSession{}), 204)
	rig.login(t, "user@example.com", "a brand new password")

	for range 2 {
		expectStatus(t, rig.request(t, "POST", path, map[string]any{}, admin), 202)
	}
	expectStatus(t, rig.request(t, "POST", path, map[string]any{}, admin), 429)
}

func TestAdminPasswordResetNeedsEmail(t *testing.T) {
	rig := newAuthRig(t)
	admin := rig.login(t, "admin@example.com", testPassword)
	user := profileFrom(t, rig.request(t, "POST", "/admin/users", map[string]any{"name": "User", "email": "user@example.com", "password": testPassword}, admin))
	session := rig.login(t, "user@example.com", testPassword)
	expectStatus(t, rig.request(t, "POST", "/admin/users/"+user.ID+"/password-reset", map[string]any{}, admin), 409)
	expectStatus(t, rig.request(t, "GET", "/auth/session", nil, session), 200)
}
