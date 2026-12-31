package identity

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestEndingsFileStore(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	checkEndings(t, store)
}

func TestConsentEndsNowByDefault(t *testing.T) {
	now := time.Now()
	if got := (Consent{UserID: "amara"}).ending(now); got != (Ending{now, "amara", "access_revoked"}) {
		t.Fatalf("got %+v", got)
	}
}

// checkEndings gives a person all that an app can have for them, ends it in one
// of many ways, and reads back what each record says about that.
func checkEndings(t *testing.T, store Store) {
	t.Helper()
	ctx := context.Background()
	service, err := NewService(store, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	const password = "endings password"
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	const admin = "endings-admin-hash"
	write := func(change func(Tx) error) {
		t.Helper()
		if err := store.Write(ctx, change); err != nil {
			t.Fatal(err)
		}
	}
	write(func(tx Tx) error {
		if err := tx.SaveUser(User{Profile: Profile{ID: "endings-admin", Name: "Ines", Email: "endings-admin@example.test", Active: true, Role: RoleAdmin}, PasswordHash: hash}); err != nil {
			return err
		}
		tx.SaveSession(Session{ID: "endings-admin", Hash: admin, UserID: "endings-admin", CreatedAt: now, ExpiresAt: now.Add(time.Hour), AuthTime: now})
		return nil
	})

	const request, code, token, renewed, refresh, consent = "request", "code", "token", "renewed token", "refresh token", "consent"
	online, offline := []string{request, code, token}, []string{refresh, renewed}
	all := append(append([]string{consent}, online...), offline...)
	session := func(id string) string { return id + "-browser" }
	revoke := func(kind string, key func(id string) string) func(string) error {
		return func(id string) error { return service.RevokeActivity(ctx, admin, kind, activityID(kind, key(id))) }
	}
	same := func(id string) string { return id }
	used := func(id string) string { return id + "-used" }
	access := func(id string) string { return "user|" + consentID(id, id) }
	accessID := func(id string) string { return activityID("access", access(id)) }
	stored := func(change func(tx Tx, id string)) func(string) error {
		return func(id string) error { return store.Write(ctx, func(tx Tx) error { change(tx, id); return nil }) }
	}
	for name, test := range map[string]struct {
		end func(id string) error
		how string
		// ends lists the records that ended. The others still work, or are gone.
		ends []string
	}{
		"sign-out": {func(id string) error { return service.Logout(ctx, session(id)) }, "sign_out by self", online},
		"one-app": {func(id string) error {
			return service.EndSessions(ctx, session(id), "app-sessions", id+"-app", false, SessionLogoutRequest{})
		}, "user_logout by self", online},
		"by-admin": {func(id string) error {
			return service.EndSessions(ctx, admin, "op-sessions", session(id), true, SessionLogoutRequest{Password: password, RevokeOffline: true})
		}, "admin_logout by Ines", append(online, offline...)},
		"everywhere": {func(id string) error {
			return service.EndSessions(ctx, admin, "user-sessions", id, true, SessionLogoutRequest{Password: password, RevokeOffline: true})
		}, "admin_logout by Ines", append(online, offline...)},
		"own-access": {func(id string) error {
			return service.EndSessions(ctx, session(id), "client-access", id, false, SessionLogoutRequest{Password: password})
		}, "access_revoked by self", all},
		"all-access": {func(id string) error { return service.RevokeActivity(ctx, admin, "access", accessID(id)) }, "access_revoked by Ines", all},
		"offline":    {func(id string) error { return service.RevokeActivity(ctx, admin, "offline", accessID(id)) }, "access_revoked by Ines", offline},
		"consent":    {revoke("consents", func(id string) string { return consentID(id, id) }), "access_revoked by Ines", all},
		"request":    {revoke("transactions", same), "revoked by Ines", []string{request, code}},
		"token":      {revoke("tokens", same), "revoked by Ines", []string{token}},
		"refresh":    {revoke("refresh", same), "revoked by Ines", offline},
		"reuse": {stored(func(tx Tx, id string) {
			tx.RevokeAccessTokensForCode(used(id), Ending{now, "system", "reuse"})
		}), "reuse by server", append([]string{token}, offline...)},
		"given-back": {stored(func(tx Tx, id string) {
			tx.RevokeAccessToken(id, Ending{now, "client", "client_revoked"})
		}), "client_revoked by client", []string{token}},
		"time-limit": {stored(func(tx Tx, id string) { tx.EndSession(session(id), "system", "expired", now) }), "expired by server", online},
		"password": {func(id string) error { return service.ChangePassword(ctx, session(id), password, password+" two") },
			"account_security_change by server", append([]string{token}, offline...)},
		"permissions": {stored(func(tx Tx, id string) { tx.SaveOAuthAccess(id, OAuthAccess{}) }), "access_policy_changed by server", append(online, offline...)},
		"approval": {stored(func(tx Tx, id string) {
			tx.SaveConsent(Consent{UserID: id, ClientID: id, Revoked: true, Ended: Ending{now, "endings-admin", "access_revoked"}})
		}), "access_revoked by Ines", all},
		"earlier": {stored(func(tx Tx, id string) { // when versions did not store how
			record, err := tx.AccessToken(id)
			if err != nil {
				t.Error(err)
			}
			record.Revoked = true
			tx.SaveAccessToken(record)
		}), "revoked", []string{token}},
		"client": {stored(func(tx Tx, id string) { tx.SaveOAuthPolicy(id, OAuthPolicy{}) }), "client_changed by server", append([]string{token}, offline...)},
	} {
		id := "endings-" + name
		write(func(tx Tx) error {
			client := ClientRecord{ID: id, UpdatedAt: now}
			if err := json.Unmarshal([]byte(`{"client_name":"App","grant_types":["authorization_code","refresh_token"],"token_endpoint_auth_method":"none"}`), &client.Metadata); err != nil {
				return err
			}
			tx.SaveClient(client)
			tx.SaveOAuthPolicy(id, OAuthPolicy{Grants: []string{"refresh_token"}, RefreshEnabled: true})
			if err := tx.SaveUser(User{Profile: Profile{ID: id, Name: "Amara", Email: id + "@example.test", Active: true, Role: RoleUser}, PasswordHash: hash}); err != nil {
				return err
			}
			later := now.Add(time.Hour)
			tx.SaveSession(Session{ID: session(id), Hash: session(id), UserID: id, CreatedAt: now, ExpiresAt: later, AuthTime: now})
			tx.SaveAppSession(AppSession{ID: id + "-app", OPSessionID: session(id), ClientID: id, UserID: id, CreatedAt: now})
			tx.SaveConsent(Consent{UserID: id, ClientID: id, Scopes: []string{"openid", "offline_access"}, PolicyRevision: now.UnixNano(), GrantedAt: now})
			// One sign-in that the app finished, and one that it did not yet.
			for _, key := range []string{used(id), id} {
				tx.SaveAuthzTransaction(AuthzTransaction{ID: key, ClientID: id, UserID: id, OPSessionID: session(id), Consumed: key != id, ConsentGranted: key != id, ClientUpdatedAt: now, CreatedAt: now, ExpiresAt: later})
				tx.SaveAuthorizationCode(AuthorizationCode{Hash: key, TransactionID: key, ClientID: id, UserID: id, OPSessionID: session(id), Consumed: key != id, ClientUpdatedAt: now, CreatedAt: now, ExpiresAt: later, RetainUntil: later})
			}
			for key, expires := range map[string]time.Time{id: later, id + "-old": now.Add(-time.Second)} {
				tx.SaveAccessToken(AccessToken{Hash: key, CodeHash: used(id), ClientID: id, UserID: id, OPSessionID: session(id), AppSessionID: id + "-app", SubjectKind: "user", GrantType: "authorization_code", Audience: "userinfo", IssuedAt: expires.Add(-time.Hour), ExpiresAt: expires})
			}
			tx.SaveRefreshFamily(RefreshFamily{ID: id, CodeHash: used(id), ClientID: id, UserID: id, OPSessionID: session(id), AppSessionID: id + "-app", Audience: "userinfo", ClientRevision: now.UnixNano(), CreatedAt: now, AbsoluteExpiry: later, IdleExpiry: later, RetainUntil: later})
			tx.SaveRefreshToken(RefreshToken{Hash: id, FamilyID: id, IssuedAt: now})
			tx.SaveAccessToken(AccessToken{Hash: id + "-renewed", FamilyID: id, CodeHash: used(id), ClientID: id, UserID: id, OPSessionID: session(id), AppSessionID: id + "-app", SubjectKind: "user", GrantType: "refresh_token", OriginalGrant: "authorization_code", Audience: "userinfo", IssuedAt: now, ExpiresAt: later})
			return nil
		})
		names := map[string]string{
			activityID("transactions", id): request, activityID("codes", id): code, activityID("tokens", id): token,
			activityID("tokens", id+"-renewed"): renewed, activityID("refresh", id): refresh, activityID("consents", consentID(id, id)): consent,
		}
		// What was used up or had expired before does not end once more.
		past := map[string]string{activityID("transactions", used(id)): "completed", activityID("codes", used(id)): "consumed", activityID("tokens", id+"-old"): "expired"}
		seen := 0
		endings := func() map[string]string {
			t.Helper()
			list, err := service.Activity(ctx, admin, "", ActivityOptions{Query: id + "@example.test"})
			if err != nil {
				t.Fatal(err)
			}
			seen = list.Total
			out := map[string]string{}
			for _, r := range list.Records {
				if status, ok := past[r.ID]; ok {
					if r.Status != status || r.EndedAt != nil || r.EndedBy != nil || r.Reason != "" {
						t.Errorf("%s: a record that was %s before: %+v", name, status, r)
					}
					continue
				}
				if r.Status == "active" && r.EndedAt == nil {
					continue
				}
				if (r.Status == "expired") != (r.Reason == "expired") {
					t.Errorf("%s: the %s ended as %+v", name, names[r.ID], r)
				}
				how := r.Status
				if r.EndedAt != nil && r.EndedBy != nil {
					how = r.Reason + " by " + r.EndedBy.Kind
					if r.EndedBy.Kind == "user" {
						how = r.Reason + " by " + r.EndedBy.Name
					}
				}
				out[names[r.ID]] = how
			}
			return out
		}
		if early := endings(); len(early) != 0 || seen != len(names)+len(past) {
			t.Fatalf("%s: %d records, of which these ended too early: %v", name, seen, early)
		}
		if err := test.end(id); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want := map[string]string{}
		for _, what := range test.ends {
			want[what] = test.how
		}
		if got := endings(); !maps.Equal(got, want) {
			t.Errorf("%s:\n got %v\nwant %v", name, got, want)
		}
		list, err := service.AccessList(ctx, admin, AccessOptions{Query: id + "@example.test", Show: "all"})
		if err != nil || list.Total != 1 {
			t.Fatalf("%s: %+v, %v", name, list, err)
		}
		if ended := list.Access[0].EndedRefresh; (ended != nil) != slices.Contains(test.ends, refresh) || ended != nil && !strings.HasPrefix(test.how, ended.Reason+" by ") {
			t.Errorf("%s: access says about its refresh token: %+v", name, ended)
		}

		// Whatever happens later, the first ending counts.
		if err := store.Write(ctx, func(tx Tx) error { return endClientAccess(tx, id, id, Ending{now, "endings-admin", "access_revoked"}) }); err != nil {
			t.Fatal(err)
		}
		got := endings()
		for what, how := range want {
			if got[what] != how {
				t.Errorf("%s, and then all access: the %s says %q, want %q", name, what, got[what], how)
			}
		}
	}
}
