package identity

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestRecordLinksFileStore(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	checkRecordLinks(t, store)
}

// checkRecordLinks signs a person in to an app twice, the second time with a
// request that is already gone, and reads back what each record came from.
func checkRecordLinks(t *testing.T, store Store) {
	t.Helper()
	ctx := context.Background()
	service, err := NewService(store, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	later := now.Add(time.Hour)
	const admin = "links-admin-hash"
	consent := consentID("links-user", "links-app")
	if err := store.Write(ctx, func(tx Tx) error {
		for id, role := range map[string]Role{"links-admin": RoleAdmin, "links-user": RoleUser} {
			if err := tx.SaveUser(User{Profile: Profile{ID: id, Name: "Name of " + id, Email: id + "@example.test", Active: true, Role: role}}); err != nil {
				return err
			}
			tx.SaveSession(Session{ID: id + "-session", Hash: id + "-hash", UserID: id, CreatedAt: now, ExpiresAt: later, AuthTime: now})
		}
		tx.SaveSession(Session{ID: "links-phone", Hash: "links-phone-hash", UserID: "links-user", CreatedAt: now, ExpiresAt: later, AuthTime: now})
		app := ClientRecord{ID: "links-app", UpdatedAt: now.Add(-time.Hour)}
		if err := json.Unmarshal([]byte(`{"client_name":"Links App","grant_types":["authorization_code","refresh_token","client_credentials"],"token_endpoint_auth_method":"client_secret_basic"}`), &app.Metadata); err != nil {
			return err
		}
		tx.SaveClient(app)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Write(ctx, func(tx Tx) error {
		scopes := []string{"openid", "offline_access"}
		at := func(seconds int) time.Time { return now.Add(time.Duration(seconds) * time.Second) }
		code := func(name, request, session string, created time.Time) {
			tx.SaveAuthorizationCode(AuthorizationCode{Hash: name, TransactionID: request, ClientID: "links-app", UserID: "links-user", OPSessionID: session, Scopes: scopes, Consumed: true, CreatedAt: created, ExpiresAt: later, RetainUntil: later})
		}
		token := func(name, code, family, session, grant string, issued time.Time) {
			tx.SaveAccessToken(AccessToken{Hash: name, CodeHash: code, FamilyID: family, ClientID: "links-app", UserID: "links-user", OPSessionID: session, GrantType: grant, SubjectKind: "user", Audience: "userinfo", Scopes: scopes, IssuedAt: issued, ExpiresAt: later})
		}
		tx.SaveAuthzTransaction(AuthzTransaction{ID: "links-request", ClientID: "links-app", UserID: "links-user", OPSessionID: "links-user-session", Scopes: scopes, Consumed: true, ConsentGranted: true, CreatedAt: at(1), ExpiresAt: later})
		tx.SaveConsent(Consent{UserID: "links-user", ClientID: "links-app", Scopes: scopes, GrantedAt: at(2)})
		code("links-code", "links-request", "links-user-session", at(3))
		tx.SaveRefreshFamily(RefreshFamily{ID: "links-family", CodeHash: "links-code", ClientID: "links-app", UserID: "links-user", OPSessionID: "links-user-session", Audience: "userinfo", Scopes: scopes, CreatedAt: at(4), AbsoluteExpiry: later, IdleExpiry: later, RetainUntil: later})
		tx.SaveRefreshToken(RefreshToken{Hash: "links-refresh", FamilyID: "links-family", Scopes: scopes, IssuedAt: at(4)})
		token("links-token", "links-code", "links-family", "links-user-session", "authorization_code", at(5))
		token("links-renewed", "links-code", "links-family", "links-user-session", "refresh_token", at(6))
		code("links-later-code", "links-request-that-is-gone", "links-phone", at(7))
		token("links-later-token", "links-later-code", "", "links-phone", "authorization_code", at(8))
		tx.SaveAccessToken(AccessToken{Hash: "links-service", ClientID: "links-app", GrantType: "client_credentials", SubjectKind: "client", Audience: "https://api.example.test", IssuedAt: at(9), ExpiresAt: later})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	names := map[string]string{}
	for kind, keys := range map[string][]string{"transactions": {"links-request"}, "codes": {"links-code", "links-later-code"}, "refresh": {"links-family"}, "tokens": {"links-token", "links-renewed", "links-later-token", "links-service"}, "consents": {consent}} {
		for _, key := range keys {
			names[activityID(kind, key)] = strings.TrimPrefix(key, "links-")
		}
	}
	names[activityID("consents", consent)] = "consent"
	// list describes each record as "name (session) < what it came from > how many it led to".
	list := func(kind, query string) string {
		t.Helper()
		result, err := service.Activity(ctx, admin, kind, ActivityOptions{Query: query})
		if err != nil {
			t.Fatal(err)
		}
		lines := []string{}
		for _, r := range result.Records {
			line := names[r.ID] + " (" + strings.TrimPrefix(r.SessionID, "links-") + ")"
			for _, l := range r.CameFrom {
				line += " < " + names[l.ID]
			}
			if r.LedTo > 0 {
				line += " > " + string(rune('0'+r.LedTo))
			}
			lines = append(lines, line)
		}
		return strings.Join(lines, "\n")
	}
	const (
		service1 = "service ()"
		laterTok = "later-token (phone) < later-code < consent"
		laterCod = "later-code (phone) < consent > 1"
		renewed  = "renewed (user-session) < request < code < family < consent"
		token    = "token (user-session) < request < code < family < consent"
		family   = "family (user-session) < request < code < consent > 2"
		code     = "code (user-session) < request < consent > 3"
		approval = "consent () > 6"
		request  = "request (user-session) > 4"
	)
	for _, c := range []struct {
		name, kind, query string
		want              []string
	}{
		{"all kinds, the newest first", "", "links-app", []string{service1, laterTok, laterCod, renewed, token, family, code, approval, request}},
		{"one kind", "codes", "links-app", []string{laterCod, code}},
		{"what came from a request", "", activityID("transactions", "links-request"), []string{request, renewed, token, family, code}},
		{"what came from a refresh token", "", activityID("refresh", "links-family"), []string{family, renewed, token}},
		{"what an approval allowed", "tokens", activityID("consents", consent), []string{laterTok, renewed, token}},
		{"the records of a session", "", "links-phone", []string{laterTok, laterCod}},
	} {
		if got, want := list(c.kind, c.query), strings.Join(c.want, "\n"); got != want {
			t.Fatalf("%s:\n%s\nwant:\n%s", c.name, got, want)
		}
	}
	if _, err := service.Activity(ctx, admin, "links", ActivityOptions{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an unknown kind: %v", err)
	}
	if _, err := service.Activity(ctx, "links-user-hash", "", ActivityOptions{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("someone who is not an administrator: %v", err)
	}
}
