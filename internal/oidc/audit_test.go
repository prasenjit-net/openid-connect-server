package oidc

import (
	"maps"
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

// inSession counts the entries about an action that name a browser session.
func inSession(t *testing.T, f *testFixture, session string, action identity.AuditAction) int {
	t.Helper()
	count := 0
	if err := f.store.Read(t.Context(), func(tx identity.ReadTx) error {
		entries, err := tx.AuditEntries(identity.AuditFilter{Query: session, Action: action}, 0, 1000)
		count = len(entries)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return count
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

	const approval = "consent.grant success user admin@example.com > client | scopes: openid, profile, offline_access"
	form = tokenForm(f.clientID, offlineCode(t, f), f.redirectURI, testPKCEVerifier)
	seen = expectAudit(t, f, seen, approval)
	responseToken(t, doToken(f, form))
	for range 2 {
		expectOAuth(t, doToken(f, form), 400, "invalid_grant")
	}
	seen = expectAudit(t, f, seen, "token.reuse success system Server > client | authorization code reuse detected; tokens of admin@example.com")

	// Offline access remains when the access tokens have expired and are gone.
	form = tokenForm(f.clientID, offlineCode(t, f), f.redirectURI, testPKCEVerifier)
	seen = expectAudit(t, f, seen, approval)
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

// What an app does with its tokens counts for the browser session that they
// came from, and the records say how it ended them.
func TestAppsAreAuditedInTheBrowserSession(t *testing.T) {
	f := newTestFixture(t, "https://rp.example/cb")
	enableRefresh(t, f)
	session := principalFor(t, f, f.adminToken).Session.ID
	exchange := func() (url.Values, tokenResponse) {
		t.Helper()
		form := tokenForm(f.clientID, offlineCode(t, f), f.redirectURI, testPKCEVerifier)
		return form, responseToken(t, doToken(f, form))
	}
	_, given := exchange()
	for _, token := range []string{given.AccessToken, given.RefreshToken} {
		if w := oauthCall(f, "/revoke", url.Values{"client_id": {f.clientID}, "token": {token}}); w.Code != 200 {
			t.Fatal(w.Body.String())
		}
	}
	code, _ := exchange()
	expectOAuth(t, doToken(f, code), 400, "invalid_grant")
	_, given = exchange()
	refresh := url.Values{"client_id": {f.clientID}, "grant_type": {"refresh_token"}, "refresh_token": {given.RefreshToken}}
	responseToken(t, doToken(f, refresh))
	expectOAuth(t, doToken(f, refresh), 400, "invalid_grant")
	for action, want := range map[identity.AuditAction]int{identity.AuditConsentGrant: 3, identity.AuditTokenRevoke: 2, identity.AuditTokenReuse: 2} {
		if got := inSession(t, f, session, action); got != want {
			t.Errorf("%d entries about %s in the session, want %d", got, action, want)
		}
	}
	ended := map[string]int{}
	for _, kind := range []string{"tokens", "refresh"} {
		list, err := f.idsvc.Activity(t.Context(), f.adminHash, kind, identity.ActivityOptions{Status: "revoked"})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range list.Records {
			ended[kind+" "+r.Reason+" by "+r.EndedBy.Kind]++
		}
	}
	if want := map[string]int{"tokens client_revoked by client": 1, "refresh client_revoked by client": 1, "tokens reuse by server": 3, "refresh reuse by server": 2}; !maps.Equal(ended, want) {
		t.Errorf("records that ended: got %v, want %v", ended, want)
	}
}

func TestBrowserLogoutIsAudited(t *testing.T) {
	f := newTestFixture(t, "https://rp.example/cb")
	browser := principalFor(t, f, f.adminToken).Session.ID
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
	if got := inSession(t, f, browser, identity.AuditSignOut); got != 1 {
		t.Fatalf("%d entries about the end of the session, want 1", got)
	}
}

// queryParam reads a parameter that the redirect of a response must have.
func queryParam(t *testing.T, rec *httptest.ResponseRecorder, name string) string {
	t.Helper()
	location, err := url.Parse(rec.Header().Get("Location"))
	if err != nil || location.Query().Get(name) == "" {
		t.Fatalf("no %s in the redirect: %d %s", name, rec.Code, rec.Header().Get("Location"))
	}
	return location.Query().Get(name)
}

func TestDecisionsAreAudited(t *testing.T) {
	f := newTestFixture(t, "https://rp.example/cb")
	seen := len(auditSince(t, f, 0))
	// decide opens a sign-in request that asks the person, and answers it.
	decide := func(approve bool, scopes ...string) {
		t.Helper()
		params := baseAuthorizeParams(f.clientID, f.redirectURI)
		params.Set("scope", "openid profile email")
		params.Set("prompt", "consent")
		rec := doAuthorize(f, params, f.adminToken)
		id := queryParam(t, rec, "tx")
		if view := f.svc.Decide(statusRequest(f, f.adminToken, rec.Result().Cookies()[0].Value), principalFor(t, f, f.adminToken), id, approve, scopes); view.Status != "complete" {
			t.Fatalf("decision: %+v", view)
		}
	}
	decide(false)
	seen = expectAudit(t, f, seen, "consent.refuse success user admin@example.com > client | asked for: openid, profile, email")
	decide(true, "openid", "email")
	seen = expectAudit(t, f, seen, "consent.grant success user admin@example.com > client | scopes: openid, email; declined: profile")
	decide(true, "openid", "profile", "email")
	seen = expectAudit(t, f, seen, "consent.grant success user admin@example.com > client | scopes: openid, profile, email")

	// Nobody is asked while the approval still covers the request.
	params := baseAuthorizeParams(f.clientID, f.redirectURI)
	params.Set("scope", "openid profile")
	rec := doAuthorize(f, params, f.adminToken)
	if view := f.svc.Status(statusRequest(f, f.adminToken, rec.Result().Cookies()[0].Value), principalFor(t, f, f.adminToken), queryParam(t, rec, "tx")); view.Status != "complete" {
		t.Fatalf("a request that the approval covers: %+v", view)
	}
	params.Set("prompt", "none")
	queryParam(t, doAuthorize(f, params, f.adminToken), "code")
	expectAudit(t, f, seen)

	session := principalFor(t, f, f.adminToken).Session.ID
	if got := inSession(t, f, session, identity.AuditConsentRefuse) + inSession(t, f, session, identity.AuditConsentGrant); got != 3 {
		t.Fatalf("%d decisions in the session, want 3", got)
	}
}
