package oidc

import (
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/prasenjit-net/openid-connect-server/internal/identity"
)

// auditSince returns the entries added after the first seen ones, oldest first.
func auditSince(t *testing.T, f *testFixture, seen int) []string {
	t.Helper()
	var entries []identity.AuditEntry
	if err := f.store.Read(t.Context(), func(tx identity.ReadTx) error {
		var err error
		entries, err = tx.AuditEntries(identity.AuditFilter{}, 0, 1000)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	slices.Reverse(entries)
	out := []string{}
	for _, e := range entries[seen:] {
		out = append(out, string(e.Action)+" "+e.Result+" "+e.Actor.Kind+" "+e.Actor.Name+" > "+e.Target.Kind+" | "+e.Detail)
	}
	return out
}

func expectAudit(t *testing.T, f *testFixture, seen int, want ...string) int {
	t.Helper()
	if got := auditSince(t, f, seen); !slices.Equal(got, want) {
		t.Fatalf("\n got %q\nwant %q", got, want)
	}
	return seen + len(want)
}

func TestPasswordGrantIsAudited(t *testing.T) {
	f := newTestFixture(t, "https://rp.example/cb")
	f.svc.Config.PasswordGrantEnabled = true
	f.svc.Config.Resources = []identity.Resource{{Audience: testAudience, Scopes: []string{"read"}, Enabled: true}}
	id, secret := oauthClient(t, f, []string{"password"})
	permitOAuth(t, f, id, identity.OAuthPolicy{Grants: []string{"password"}, PasswordEnabled: true, DefaultResource: testAudience, Resources: map[string]identity.ResourceScopes{testAudience: {Allowed: []string{"read"}, Default: []string{"read"}}}})
	form := url.Values{"client_id": {id}, "client_secret": {secret}, "grant_type": {"password"}, "username": {"admin@example.com"}, "password": {"wrong"}}
	seen := len(auditSince(t, f, 0))
	expectOAuth(t, oauthCall(f, "/token", form), 400, "invalid_grant")
	seen = expectAudit(t, f, seen, "user.sign_in failure user admin@example.com > user | password grant for client "+id)
	form.Set("password", testPassword)
	expectOAuth(t, oauthCall(f, "/token", form), 400, "invalid_grant") // no access to the resource yet
	seen = expectAudit(t, f, seen, "user.sign_in failure user admin@example.com > user | correct password, but the grant was refused for client "+id)
	if err := f.idsvc.SetOAuthAccess(t.Context(), f.adminHash, f.adminID, identity.OAuthAccess{testAudience: {"read"}}, f.svc.Config.Resources); err != nil {
		t.Fatal(err)
	}
	seen++
	token := responseToken(t, oauthCall(f, "/token", form))
	seen = expectAudit(t, f, seen, "user.sign_in success user admin@example.com > user | password grant for client "+id)
	revoke := url.Values{"client_id": {id}, "client_secret": {secret}, "token": {token.AccessToken}}
	for range 2 {
		if w := oauthCall(f, "/revoke", revoke); w.Code != 200 {
			t.Fatal(w.Body.String())
		}
	}
	revoke.Set("token", "unknown")
	oauthCall(f, "/revoke", revoke)
	expectAudit(t, f, seen, "token.revoke success client "+id+" > client | access token of admin@example.com")
}

func TestCredentialReuseIsAuditedOnce(t *testing.T) {
	f := newTestFixture(t, "https://rp.example/cb")
	enableRefresh(t, f)
	form := tokenForm(f.clientID, offlineCode(t, f), f.redirectURI, testPKCEVerifier)
	first := responseToken(t, doToken(f, form))
	refresh := url.Values{"client_id": {f.clientID}, "grant_type": {"refresh_token"}, "refresh_token": {first.RefreshToken}}
	responseToken(t, doToken(f, refresh))
	seen := len(auditSince(t, f, 0))
	for range 2 {
		expectOAuth(t, doToken(f, refresh), 400, "invalid_grant")
	}
	seen = expectAudit(t, f, seen, "token.reuse success system Server > client | refresh token reuse detected; tokens of admin@example.com")

	form = tokenForm(f.clientID, offlineCode(t, f), f.redirectURI, testPKCEVerifier)
	responseToken(t, doToken(f, form))
	for range 2 {
		expectOAuth(t, doToken(f, form), 400, "invalid_grant")
	}
	seen = expectAudit(t, f, seen, "token.reuse success system Server > client | authorization code reuse detected; tokens of admin@example.com")

	// Offline access remains when the access tokens have expired and are gone.
	form = tokenForm(f.clientID, offlineCode(t, f), f.redirectURI, testPKCEVerifier)
	responseToken(t, doToken(f, form))
	if err := f.store.Write(t.Context(), func(tx identity.Tx) error {
		tx.PruneOIDCState(f.svc.Now().Add(2 * f.svc.Config.AccessTokenTTL))
		if tokens := tx.ListAccessTokens(); len(tokens) != 0 {
			t.Errorf("%d access tokens left", len(tokens))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		expectOAuth(t, doToken(f, form), 400, "invalid_grant")
	}
	expectAudit(t, f, seen, "token.reuse success system Server > client | authorization code reuse detected; tokens of admin@example.com")

	overview, err := f.idsvc.ActivityOverview(t.Context(), f.adminHash)
	if err != nil || overview.TokenReuse != 3 {
		t.Fatalf("the overview counts %d (%v), want 3", overview.TokenReuse, err)
	}
	if active := overview.Counts["refresh"].Active; active != 0 {
		t.Fatalf("%d refresh tokens still give access", active)
	}
}

func TestBrowserLogoutIsAudited(t *testing.T) {
	f := newTestFixture(t, "https://rp.example/cb")
	seen := len(auditSince(t, f, 0))
	session := func(r *testRequest) { r.cookie(identity.SessionCookieName, f.adminToken) }
	start := newTestRequest("GET", "/logout", nil)
	session(start)
	w := httptest.NewRecorder()
	f.svc.LogoutHandler(w, start.Request)
	path := w.Header().Get("Location")
	id := path[strings.LastIndex(path, "/")+1:]
	binding := w.Result().Cookies()[0].Value
	var csrf string
	if err := f.store.Read(t.Context(), func(tx identity.ReadTx) error {
		v, err := tx.LogoutInteraction(id)
		csrf = v.CSRF
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		confirm := newTestRequest("POST", path, url.Values{"csrf": {csrf}, "decision": {"logout"}})
		session(confirm)
		confirm.cookie(logoutBindingCookie, binding)
		confirm.param("id", id)
		f.svc.LogoutInteractionHandler(httptest.NewRecorder(), confirm.Request)
	}
	expectAudit(t, f, seen, "user.sign_out success user admin@example.com > user | ")
}
