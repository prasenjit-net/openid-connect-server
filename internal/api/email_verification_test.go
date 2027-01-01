package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/prasenjit-net/openid-connect-server/internal/accountmail/mailtest"
)

const ownVerificationPath = "/user/profile/email-verification"

func nextVerificationToken(t *testing.T, server *mailtest.Server, to string) string {
	t.Helper()
	mail := server.Next(t)
	link := resetLinkPattern.FindStringSubmatch(mail.Body)
	if link == nil || link[1] != "https://identity.example.com/verify-email" || !strings.Contains(mail.To, to) || strings.Contains(mail.Body, "Chosen name") {
		t.Fatalf("unexpected email %+v", mail)
	}
	return link[2]
}

func TestEmailVerificationByEmail(t *testing.T) {
	rig, server := newMailRig(t)
	admin := rig.login(t, "admin@example.com", testPassword)
	user := profileFrom(t, rig.request(t, "POST", "/admin/users", map[string]any{"name": "Chosen name", "email": "user@example.com", "password": testPassword}, admin))
	session := rig.login(t, "user@example.com", testPassword)
	adminPath := "/admin/users/" + user.ID + "/email-verification"
	verified := func() bool {
		t.Helper()
		return profileFrom(t, rig.request(t, "GET", "/user/profile", nil, session)).EmailVerified
	}
	confirm := func(token string, as browserSession, want int) {
		t.Helper()
		expectStatus(t, rig.request(t, "POST", ownVerificationPath+"/confirm", map[string]string{"token": token}, as), want)
	}

	for _, path := range []string{ownVerificationPath, adminPath} {
		expectStatus(t, rig.request(t, "POST", path, map[string]any{}, browserSession{}), 401)
		expectStatus(t, rig.request(t, "POST", path, map[string]any{}, browserSession{cookie: admin.cookie}), 403)
	}
	expectStatus(t, rig.request(t, "POST", adminPath, map[string]any{}, session), 403)
	expectStatus(t, rig.request(t, "POST", "/admin/users/missing/email-verification", map[string]any{}, admin), 404)

	res := rig.request(t, "POST", ownVerificationPath, map[string]any{}, session)
	expectStatus(t, res, http.StatusAccepted)
	token := nextVerificationToken(t, server, "user@example.com")
	if strings.Contains(res.Body.String(), token) {
		t.Fatal("the response contains the link")
	}
	confirm(token, browserSession{}, 401)
	confirm(token, browserSession{cookie: session.cookie}, 403)
	if res := rig.request(t, "POST", ownVerificationPath+"/confirm", map[string]string{"token": token}, admin); res.Code != 403 || !strings.Contains(res.Body.String(), "WRONG_ACCOUNT") {
		t.Fatalf("another account: %d %s", res.Code, res.Body)
	}
	if verified() {
		t.Fatal("verified without using the link")
	}
	confirm(token, session, 204)
	if !verified() {
		t.Fatal("the link did not verify the address")
	}
	confirm(token, session, 400)
	expectStatus(t, rig.request(t, "POST", ownVerificationPath, map[string]any{}, session), 409)

	res = rig.request(t, "POST", adminPath, map[string]any{}, admin)
	expectStatus(t, res, http.StatusAccepted)
	token = nextVerificationToken(t, server, "user@example.com")
	if verified() || strings.Contains(res.Body.String(), token) {
		t.Fatal("the address is still verified, or the administrator received the link")
	}
	confirm(token, session, 204)
	if !verified() {
		t.Fatal("the link did not verify the address again")
	}

	// Two emails were sent to this address; users and administrators share its limit.
	expectStatus(t, rig.request(t, "POST", adminPath, map[string]any{}, admin), 202)
	confirm(nextVerificationToken(t, server, "user@example.com"), session, 204)
	expectStatus(t, rig.request(t, "POST", adminPath, map[string]any{}, admin), 429)
	if !verified() {
		t.Fatal("a rate-limited request changed the address")
	}
}

func TestEmailVerificationNeedsEmail(t *testing.T) {
	rig := newAuthRig(t)
	admin := rig.login(t, "admin@example.com", testPassword)
	user := profileFrom(t, rig.request(t, "POST", "/admin/users", map[string]any{"name": "User", "email": "user@example.com", "password": testPassword, "email_verified": true}, admin))
	expectStatus(t, rig.request(t, "POST", ownVerificationPath, map[string]any{}, admin), 409)
	expectStatus(t, rig.request(t, "POST", "/admin/users/"+user.ID+"/email-verification", map[string]any{}, admin), 409)
	if !profileFrom(t, rig.request(t, "GET", "/admin/users/"+user.ID, nil, admin)).EmailVerified {
		t.Fatal("a refused request changed the address")
	}
}
