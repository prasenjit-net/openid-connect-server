package identity

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"
)

func TestSessionHistoryFileStore(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	checkSessionHistory(t, store)
}

// checkSessionHistory signs two people in and out, and reads back what the
// audit log has about each browser session and from where it was used.
func checkSessionHistory(t *testing.T, store Store) {
	t.Helper()
	ctx := context.Background()
	service, err := NewService(store, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := HashPassword("history password")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	service.now = func() time.Time { now = now.Add(time.Millisecond); return now }
	const admin = "history-admin-hash"
	if err := store.Write(ctx, func(tx Tx) error {
		for id, role := range map[string]Role{"history-admin": RoleAdmin, "history-amara": RoleUser, "history-yuki": RoleUser} {
			if err := tx.SaveUser(User{Profile: Profile{ID: id, Name: "Name of " + id, Email: id + "@example.test", Active: true, Role: role}, PasswordHash: hash}); err != nil {
				return err
			}
		}
		app := ClientRecord{ID: "history-app", UpdatedAt: now}
		if err := json.Unmarshal([]byte(`{"client_name":"History app","grant_types":["authorization_code"],"token_endpoint_auth_method":"none"}`), &app.Metadata); err != nil {
			return err
		}
		tx.SaveClient(app)
		tx.SaveSession(Session{ID: "history-admin-session", Hash: admin, UserID: "history-admin", CreatedAt: now, ExpiresAt: now.Add(time.Hour), AuthTime: now})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	signIn := func(user, address, oldHash string) Session {
		t.Helper()
		from := WithAuditRequest(ctx, address, "")
		result, err := service.Login(from, "history-"+user+"@example.test", "history password", oldHash)
		if err != nil {
			t.Fatal(err)
		}
		if err := service.ObserveSession(from, result.Session.Hash, "Firefox"); err != nil {
			t.Fatal(err)
		}
		return result.Session
	}
	// history lists what the audit log has about a session, the oldest first.
	history := func(session string) []string {
		t.Helper()
		log, err := service.AuditLog(ctx, admin, AuditFilter{Query: session}, 1)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, e := range log.Entries {
			out = append(out, string(e.Action)+" by "+e.Actor.Name)
		}
		slices.Reverse(out)
		return out
	}
	expect := func(session string, want ...string) {
		t.Helper()
		if got := history(session); !slices.Equal(got, want) {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	const amara, yuki = "history-amara@example.test", "history-yuki@example.test"

	first := signIn("amara", "192.0.2.1", "")
	again := signIn("amara", "192.0.2.2", first.Hash) // in the same browser
	if again.ID != first.ID {
		t.Fatal("signing in again began another session")
	}
	expect(first.ID, "user.sign_in by "+amara, "user.sign_in by "+amara)
	list, err := service.SessionActivity(ctx, admin, "op-sessions", true, ActivityOptions{Query: "history-amara 192.0.2.2"})
	if err != nil || len(list.Records) != 1 || list.Records[0].ID != first.ID || list.Records[0].Address != "192.0.2.2" {
		t.Fatalf("the session by its last address: %+v %v", list.Records, err)
	}

	second := signIn("yuki", "192.0.2.3", again.Hash) // someone else in that browser
	expect(first.ID, "user.sign_in by "+amara, "user.sign_in by "+amara, "user.sign_out by "+yuki)
	third := signIn("yuki", "192.0.2.4", "")
	if err := service.Logout(ctx, third.Hash); err != nil {
		t.Fatal(err)
	}
	expect(third.ID, "user.sign_in by "+yuki, "user.sign_out by "+yuki)

	// What an administrator ends counts for the session that it belongs to, and
	// for their own if it belongs to none.
	if err := store.Write(ctx, func(tx Tx) error {
		tx.SaveAppSession(AppSession{ID: "history-app-session", OPSessionID: second.ID, ClientID: "history-app", UserID: "history-yuki", CreatedAt: now})
		token := AccessToken{Hash: "history-token", OPSessionID: second.ID, AppSessionID: "history-app-session", ClientID: "history-app", UserID: "history-yuki", SubjectKind: "user", GrantType: "authorization_code", Audience: "userinfo", IssuedAt: now, ExpiresAt: now.Add(time.Hour)}
		tx.SaveAccessToken(token)
		token.Hash, token.OPSessionID, token.AppSessionID = "history-loose-token", "", ""
		tx.SaveAccessToken(token)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	const byAdmin = " by history-admin@example.test"
	asAdmin := WithAuditSession(ctx, "history-admin-session")
	for _, token := range []string{"history-token", "history-loose-token"} {
		if err := service.RevokeActivity(asAdmin, admin, "tokens", activityID("tokens", token)); err != nil {
			t.Fatal(err)
		}
	}
	expect("history-admin-session", "token.revoke"+byAdmin)
	for _, end := range [][2]string{{"app-sessions", "history-app-session"}, {"op-sessions", second.ID}} {
		if err := service.EndSessions(asAdmin, admin, end[0], end[1], true, SessionLogoutRequest{}); err != nil {
			t.Fatal(err)
		}
	}
	expect(second.ID, "user.sign_in by "+yuki, "token.revoke"+byAdmin, "session.end"+byAdmin, "session.end"+byAdmin)
}
