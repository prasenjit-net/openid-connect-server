package identity

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSessionAppsFileStore(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	checkSessionApps(t, store)
}

// checkSessionApps signs one person in to three apps with one browser, ends it
// all, and reads back what each app was told and what it keeps.
func checkSessionApps(t *testing.T, store Store) {
	t.Helper()
	ctx := context.Background()
	service, err := NewService(store, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	later := now.Add(time.Hour)
	const admin, person = "apps-admin-hash", "apps-laptop-hash"
	if err := store.Write(ctx, func(tx Tx) error {
		for id, role := range map[string]Role{"apps-admin": RoleAdmin, "apps-person": RoleUser, "apps-other": RoleUser} {
			if err := tx.SaveUser(User{Profile: Profile{ID: id, Name: "Name of " + id, Email: id + "@example.test", Active: true, Role: role}}); err != nil {
				return err
			}
		}
		for id, metadata := range map[string]string{
			"apps-ledger": `{"client_name":"Ledger","grant_types":["authorization_code","refresh_token"],"token_endpoint_auth_method":"none","backchannel_logout_uri":"https://ledger.example.test/out","frontchannel_logout_uri":"https://ledger.example.test/front"}`,
			"apps-wiki":   `{"client_name":"wiki","grant_types":["authorization_code"],"token_endpoint_auth_method":"none","backchannel_logout_uri":"https://wiki.example.test/out"}`,
			"apps-till":   `{"client_name":"Till","grant_types":["authorization_code"],"token_endpoint_auth_method":"none"}`,
		} {
			client := ClientRecord{ID: id, UpdatedAt: now.Add(-time.Minute)}
			if err := json.Unmarshal([]byte(metadata), &client.Metadata); err != nil {
				return err
			}
			tx.SaveClient(client)
		}
		tx.SaveOAuthPolicy("apps-ledger", OAuthPolicy{Grants: []string{"refresh_token"}, RefreshEnabled: true})
		tx.SaveSession(Session{ID: "apps-admin", Hash: admin, UserID: "apps-admin", CreatedAt: now, ExpiresAt: now.Add(48 * time.Hour), AuthTime: now})
		tx.SaveSession(Session{ID: "apps-laptop", Hash: person, UserID: "apps-person", Device: "Firefox on Windows", CreatedAt: now, ExpiresAt: later, AuthTime: now})
		tx.SaveSession(Session{ID: "apps-phone", Hash: "apps-phone-hash", UserID: "apps-person", CreatedAt: now.Add(time.Second), ExpiresAt: later, AuthTime: now})
		tx.SaveSession(Session{ID: "apps-foreign", Hash: "apps-foreign-hash", UserID: "apps-other", CreatedAt: now, ExpiresAt: later, AuthTime: now})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Write(ctx, func(tx Tx) error {
		client, err := tx.Client("apps-ledger")
		if err != nil {
			return err
		}
		scopes := []string{"openid", "offline_access"}
		revision := client.UpdatedAt.UnixNano()
		tx.SaveConsent(Consent{UserID: "apps-person", ClientID: "apps-ledger", Scopes: scopes, PolicyRevision: revision, GrantedAt: now})
		for _, id := range []string{"ledger", "wiki", "till"} {
			tx.SaveAppSession(AppSession{ID: "apps-session-" + id, OPSessionID: "apps-laptop", ClientID: "apps-" + id, UserID: "apps-person", CreatedAt: now})
		}
		tx.SaveAppSession(AppSession{ID: "apps-session-foreign", OPSessionID: "apps-foreign", ClientID: "apps-wiki", UserID: "apps-other", CreatedAt: now})
		tx.SaveRefreshFamily(RefreshFamily{ID: "apps-family", ClientID: "apps-ledger", UserID: "apps-person", OPSessionID: "apps-laptop", AppSessionID: "apps-session-ledger", Audience: "userinfo", Scopes: scopes, ClientRevision: revision, CreatedAt: now, AbsoluteExpiry: later, IdleExpiry: later, RetainUntil: later})
		tx.SaveRefreshToken(RefreshToken{Hash: "apps-refresh", FamilyID: "apps-family", Scopes: scopes, IssuedAt: now})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	list := func(hash string, opts ActivityOptions) []SessionActivity {
		t.Helper()
		result, err := service.SessionActivity(ctx, hash, "op-sessions", hash == admin, opts)
		if err != nil {
			t.Fatal(err)
		}
		return result.Records
	}
	ids := func(records []SessionActivity) string {
		out := []string{}
		for _, r := range records {
			out = append(out, r.ID)
		}
		return strings.Join(out, " ")
	}
	const byPerson = "name of apps-person"
	// Your own browser comes first, though the other one signed in later.
	if got := ids(list(person, ActivityOptions{})); got != "apps-laptop apps-phone" {
		t.Fatalf("own sessions: %s", got)
	}
	if got := ids(list(admin, ActivityOptions{Query: byPerson})); got != "apps-phone apps-laptop" {
		t.Fatalf("sessions of a person, for an administrator: %s", got)
	}
	open := list(person, ActivityOptions{Query: "LEDGER firefox"})
	if len(open) != 1 || open[0].AppCount != 3 || len(open[0].Apps) != 3 {
		t.Fatalf("want the session, found by an app and the browser, with all its apps: %+v", open)
	}
	if app := open[0].Apps[0]; app.ClientName != "Ledger" || app.Status != "active" || len(app.Notices) != 0 || app.OfflineUntil == nil || !app.OfflineUntil.Equal(later) || app.AccessID != "" {
		t.Fatalf("an app that someone is signed in to: %+v", app)
	}
	if app := list(admin, ActivityOptions{Query: "ledger", RefreshDisabled: true})[0].Apps[0]; app.OfflineUntil != nil || app.AccessID != activityID("access", "user|"+consentID("apps-person", "apps-ledger")) {
		t.Fatalf("an app while refresh tokens are turned off, for an administrator: %+v", app)
	}

	// The person leaves one app, and then an administrator signs them out.
	if err := service.EndSessions(ctx, person, "app-sessions", "apps-session-till", false, SessionLogoutRequest{}); err != nil {
		t.Fatal(err)
	}
	if err := service.EndSessions(ctx, admin, "op-sessions", "apps-laptop", true, SessionLogoutRequest{}); err != nil {
		t.Fatal(err)
	}
	deliver := func(app, status string, change func(*LogoutDelivery)) {
		t.Helper()
		if err := store.Write(ctx, func(tx Tx) error {
			for _, d := range tx.ListLogoutDeliveries() {
				if d.AppSessionID == "apps-session-"+app && d.Channel == "backchannel" {
					d.Status = status
					change(&d)
					tx.SaveLogoutDelivery(d)
					return nil
				}
			}
			t.Fatalf("%s is not told from this server", app)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if got := ids(list(admin, ActivityOptions{Status: "pending", Query: byPerson})); got != "apps-laptop" {
		t.Fatalf("sessions with an app that is not told yet: %q", got)
	}
	deliver("wiki", "acknowledged", func(*LogoutDelivery) {})
	deliver("ledger", "failed", func(d *LogoutDelivery) {
		d.Attempts, d.HTTPStatus, d.ErrorCode, d.UpdatedAt = 1, 404, "http_error", now
		d.History = []LogoutAttempt{{At: now, HTTPStatus: 404, ErrorCode: "http_error"}}
	})
	for status, want := range map[string]string{"failed": "apps-laptop", "ended": "apps-laptop", "pending": "", "active": "apps-phone"} {
		if got := ids(list(admin, ActivityOptions{Status: status, Query: byPerson})); got != want {
			t.Errorf("sessions with status %s: %q, want %q", status, got, want)
		}
	}
	ended := list(admin, ActivityOptions{Query: "apps-laptop"})[0]
	ledger, till, wiki := ended.Apps[0], ended.Apps[1], ended.Apps[2] // by name, in any case
	if ended.EndedBy.ID != "apps-admin" || ledger.Status != "ended" || !ledger.EndedAt.Equal(ended.EndedAt) || ledger.EndedBy.ID != "apps-admin" || ledger.OfflineUntil == nil {
		t.Errorf("an app that keeps offline access: %+v in %+v", ledger, ended)
	}
	if len(ledger.Notices) != 2 || ledger.Notices[0].HTTPStatus != 404 || !ledger.Notices[0].CanRetry || len(ledger.Notices[0].History) != 1 || ledger.Notices[1].Status != "browser_unavailable" || ledger.Notices[1].CanRetry {
		t.Errorf("an app that could not be told: %+v", ledger.Notices)
	}
	if till.EndedBy.Kind != "self" || till.Reason != "user_logout" || till.Notices[0].Status != "unsupported" {
		t.Errorf("an app that the person left before: %+v", till)
	}
	if wiki.ClientName != "wiki" || wiki.Notices[0].Status != "acknowledged" {
		t.Errorf("an app that confirmed: %+v", wiki)
	}

	// The person sees the same, without the reasons and without who it was.
	own := list("apps-phone-hash", ActivityOptions{Status: "failed"})
	if len(own) != 1 || own[0].Apps[0].Notices[0].Status != "failed" || own[0].Apps[0].EndedBy.Kind != "administrator" {
		t.Fatalf("own session with an app that could not be told: %+v", own)
	}
	if raw, _ := json.Marshal(own); slices.ContainsFunc([]string{"http_error", "httpStatus", "history", "canRetry", "accessId", "apps-admin", "https://"}, func(private string) bool { return strings.Contains(string(raw), private) }) {
		t.Errorf("a user sees what is for administrators: %s", raw)
	}

	// After a day, the server does not try again.
	retry := func() error {
		return service.EndSessions(ctx, admin, "logout-events", ledger.Notices[0].ID, true, SessionLogoutRequest{})
	}
	today := service.now
	service.now = func() time.Time { return now.Add(25 * time.Hour) }
	if late := list(admin, ActivityOptions{Query: "apps-laptop"})[0].Apps[0].Notices[0]; late.CanRetry || retry() == nil {
		t.Errorf("offered or allowed to tell an app after a day: %+v", late)
	}
	service.now = today
	if err := retry(); err != nil {
		t.Fatal(err)
	}
	if again := list(admin, ActivityOptions{Query: "apps-laptop"})[0].Apps[0].Notices[0]; again.Status != "pending" || again.NextAttempt == nil {
		t.Errorf("tried again: %+v", again)
	}
}
