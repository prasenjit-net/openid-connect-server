package identity

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAccessFileStore(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	checkAccess(t, store)
}

// checkAccess stores a person with access to two apps, people who are signed
// in, signed out, or have only approved an app, and a service. It then compares
// each revocation preview with what the revocation really does.
func checkAccess(t *testing.T, store Store) {
	t.Helper()
	ctx := context.Background()
	service, err := NewService(store, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	service.ConfigureOAuthResources([]Resource{{Audience: "https://api.example.test", Enabled: true}, {Audience: "https://other.example.test"}})
	now := time.Now().UTC().Truncate(time.Millisecond)
	later := now.Add(time.Hour)
	const admin = "access-admin-session"
	var metadata ClientMetadata
	if err := json.Unmarshal([]byte(`{"client_name":"Access App","grant_types":["authorization_code","refresh_token","client_credentials"],"token_endpoint_auth_method":"client_secret_basic"}`), &metadata); err != nil {
		t.Fatal(err)
	}
	if err := store.Write(ctx, func(tx Tx) error {
		if err := tx.SaveUser(User{Profile: Profile{ID: "access-admin", Email: "access-admin@example.test", Active: true, Role: RoleAdmin}}); err != nil {
			return err
		}
		if err := tx.SaveUser(User{Profile: Profile{ID: "access-user", Name: "Ada", Email: "access-user@example.test", Active: true, Role: RoleUser}}); err != nil {
			return err
		}
		tx.SaveSession(Session{ID: "access-admin", Hash: admin, UserID: "access-admin", CreatedAt: now, ExpiresAt: later, AuthTime: now})
		for _, name := range []string{"quiet", "approved", "gone"} {
			if err := tx.SaveUser(User{Profile: Profile{ID: "access-" + name, Name: name, Email: "access-" + name + "@people.example.test", Active: true, Role: RoleUser}}); err != nil {
				return err
			}
			tx.SaveSession(Session{ID: name + "-session", Hash: "access-" + name + "-hash", UserID: "access-" + name, CreatedAt: now, ExpiresAt: later, AuthTime: now})
		}
		tx.SaveSession(Session{ID: "access-session", Hash: "access-user-session", UserID: "access-user", Device: "Firefox on Windows", CreatedAt: now, ExpiresAt: later, AuthTime: now})
		for _, id := range []string{"access-app", "access-other"} {
			tx.SaveClient(ClientRecord{ID: id, Metadata: metadata, UpdatedAt: now.Add(-time.Minute)})
			tx.SaveOAuthPolicy(id, OAuthPolicy{Grants: []string{"refresh_token", "client_credentials"}, RefreshEnabled: true, Resources: map[string]ResourceScopes{"https://api.example.test": {}}})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Write(ctx, func(tx Tx) error {
		scopes := []string{"openid", "offline_access"}
		revisions := map[string]int64{}
		for _, id := range []string{"access-app", "access-other"} {
			client, err := tx.Client(id)
			if err != nil {
				return err
			}
			revisions[id] = client.UpdatedAt.UnixNano()
			tx.SaveConsent(Consent{UserID: "access-user", ClientID: id, Scopes: scopes, PolicyRevision: revisions[id], GrantedAt: now})
			tx.SaveAppSession(AppSession{ID: "app-session-" + id, OPSessionID: "access-session", ClientID: id, UserID: "access-user", CreatedAt: now})
		}
		// One is signed in without a live token, one is not signed in anymore.
		for _, name := range []string{"quiet", "gone"} {
			tx.SaveAppSession(AppSession{ID: "app-session-" + name, OPSessionID: name + "-session", ClientID: "access-app", UserID: "access-" + name, CreatedAt: now})
		}
		tx.EndSession("gone-session", "access-admin", "admin_logout", now.Add(time.Second))
		// The app gave back two refresh tokens of theirs, the first one last.
		for id, after := range map[string]time.Duration{"access-gone-1": 2 * time.Second, "access-gone-2": time.Second} {
			family := RefreshFamily{ID: id, ClientID: "access-app", UserID: "access-gone", CreatedAt: now.Add(-after), AbsoluteExpiry: later, IdleExpiry: later, RetainUntil: later}
			tx.SaveRefreshFamily(family)
			family.Revoked, family.Ended = true, Ending{now.Add(after), "client", "client_revoked"}
			tx.SaveRefreshFamily(family)
			tx.SaveRefreshToken(RefreshToken{Hash: id, FamilyID: id, IssuedAt: now.Add(-after)})
		}
		// The first one was also signed in with a phone, more recently.
		tx.SaveSession(Session{ID: "phone-session", Hash: "access-phone-hash", UserID: "access-quiet", CreatedAt: now.Add(time.Second), ExpiresAt: later, AuthTime: now})
		tx.SaveAppSession(AppSession{ID: "app-session-phone", OPSessionID: "phone-session", ClientID: "access-app", UserID: "access-quiet", CreatedAt: now.Add(time.Second)})
		tx.EndSession("phone-session", "access-quiet", "browser_logout", now.Add(2*time.Second))
		tx.SaveConsent(Consent{UserID: "access-approved", ClientID: "access-app", Scopes: scopes, PolicyRevision: revisions["access-app"], GrantedAt: now})
		signIn := func(name, client string, at time.Time, offline bool) {
			tx.SaveAuthzTransaction(AuthzTransaction{ID: name + "-request", ClientID: client, UserID: "access-user", OPSessionID: "access-session", Scopes: scopes, Consumed: true, CreatedAt: at, ExpiresAt: later})
			tx.SaveAuthorizationCode(AuthorizationCode{Hash: name + "-code", TransactionID: name + "-request", ClientID: client, UserID: "access-user", OPSessionID: "access-session", Scopes: scopes, Consumed: true, CreatedAt: at.Add(time.Second), ExpiresAt: later, RetainUntil: later})
			token := AccessToken{Hash: name + "-token", ClientID: client, UserID: "access-user", GrantType: "authorization_code", SubjectKind: "user", Audience: "userinfo", Scopes: scopes, CodeHash: name + "-code", OPSessionID: "access-session", AppSessionID: "app-session-" + client, IDTokenExpiresAt: later, IssuedAt: at.Add(2 * time.Second), ExpiresAt: later}
			if offline {
				token.FamilyID = name + "-family"
				tx.SaveRefreshFamily(RefreshFamily{ID: name + "-family", ClientID: client, UserID: "access-user", OPSessionID: "access-session", CodeHash: name + "-code", Audience: "userinfo", Scopes: scopes, ClientRevision: revisions[client], CreatedAt: at, AbsoluteExpiry: later, IdleExpiry: later, RetainUntil: later})
				tx.SaveRefreshToken(RefreshToken{Hash: name + "-refresh-1", FamilyID: name + "-family", Scopes: scopes, IssuedAt: at.Add(2 * time.Second), Consumed: true})
				tx.SaveRefreshToken(RefreshToken{Hash: name + "-refresh-2", FamilyID: name + "-family", Scopes: scopes, IssuedAt: at.Add(3 * time.Second)})
			}
			tx.SaveAccessToken(token)
		}
		signIn("access-a", "access-app", now.Add(time.Second), true)
		signIn("access-b", "access-app", now.Add(20*time.Second), false)
		signIn("access-c", "access-other", now.Add(10*time.Second), true)
		// A renewed token, which has expired, is not a sign-in.
		tx.SaveAccessToken(AccessToken{Hash: "access-c-renewed", FamilyID: "access-c-family", ClientID: "access-other", UserID: "access-user", GrantType: "refresh_token", SubjectKind: "user", Audience: "userinfo", Scopes: scopes, IssuedAt: now.Add(30 * time.Second), ExpiresAt: now})
		for name, audience := range map[string]string{"1": "https://api.example.test", "2": "https://api.example.test", "3": "https://other.example.test"} {
			at := now.Add(time.Duration(name[0]-'0') * time.Second)
			tx.SaveAccessToken(AccessToken{Hash: "access-service-" + name, ClientID: "access-app", GrantType: "client_credentials", SubjectKind: "client", Audience: audience, IssuedAt: at, ExpiresAt: later})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	list := func(opts AccessOptions) []Access {
		t.Helper()
		result, err := service.AccessList(ctx, admin, opts)
		if err != nil {
			t.Fatal(err)
		}
		if result.Total != len(result.Access) {
			t.Fatalf("total %d for %d entries", result.Total, len(result.Access))
		}
		return result.Access
	}
	const ada, people = " ACCESS-USER@ ", "@people.example.test"
	own := list(AccessOptions{Query: ada})
	if len(own) != 2 || own[0].ClientID != "access-app" || own[1].ClientID != "access-other" {
		t.Fatalf("want one entry for each app, the latest sign-in first: %+v", own)
	}
	app, other := own[0], own[1]
	if !app.Active || app.UserName != "Ada" || app.ClientName != "Access App" || app.Audience != "" || !app.LastAt.Equal(now.Add(22*time.Second)) ||
		app.Approval.Status != "active" || !slices.Equal(app.Approval.Scopes, []string{"openid", "offline_access"}) ||
		app.EndedRefresh != nil || app.Sessions != 1 || app.Session.ID != "access-session" || app.Session.Device != "Firefox on Windows" || app.Session.EndedAt != nil || !app.Session.ExpiresAt.Equal(later) ||
		len(app.Refresh) != 1 || app.Refresh[0].Renewed != 1 || app.Tokens != 2 || app.Token.ID != activityID("tokens", "access-b-token") {
		t.Fatalf("access of a person with two sign-ins: %+v", app)
	}
	if !other.LastAt.Equal(now.Add(12*time.Second)) || other.Tokens != 1 {
		t.Fatalf("access with a renewed token: %+v", other)
	}
	if quiet := list(AccessOptions{Query: "quiet"})[0]; quiet.Sessions != 1 || quiet.Session.ID != "quiet-session" || quiet.Session.EndedAt != nil || !quiet.LastAt.Equal(now.Add(time.Second)) {
		t.Fatalf("want the session that is still open: %+v", quiet)
	}
	names := func(opts AccessOptions) string {
		out := []string{}
		for _, a := range list(opts) {
			out = append(out, a.UserName+a.Audience)
		}
		slices.Sort(out)
		return strings.Join(out, ", ")
	}
	for _, test := range []struct {
		opts AccessOptions
		want string
	}{
		{AccessOptions{Query: people}, "quiet"}, // signed in, though without a token
		{AccessOptions{Query: people, Show: "approved"}, "approved"},
		{AccessOptions{Query: people, Show: "all"}, "approved, gone, quiet"},
		{AccessOptions{Query: "access app", Subject: "user"}, "Ada, Ada, quiet"}, // both apps have this name
		{AccessOptions{Query: "access app", Subject: "client"}, "https://api.example.test"},
		{AccessOptions{Query: "access app", Subject: "client", Show: "all"}, "https://api.example.test, https://other.example.test"},
		{AccessOptions{Query: "access app"}, "Ada, Ada, https://api.example.test, quiet"},
		{AccessOptions{Query: "access-other ada"}, "Ada"}, // words from different fields
	} {
		if got := names(test.opts); got != test.want {
			t.Errorf("%+v: got %q, want %q", test.opts, got, test.want)
		}
	}
	if gone := list(AccessOptions{Query: "gone" + people, Show: "all"})[0]; gone.Active || gone.Sessions != 0 || gone.Session.EndedAt == nil || gone.Session.Reason != "admin_logout" || gone.Session.EndedBy.ID != "access-admin" ||
		gone.EndedRefresh.ID != activityID("refresh", "access-gone-1") || gone.EndedRefresh.EndedBy.Kind != "client" {
		t.Errorf("signed out: %+v", gone)
	}
	robot := list(AccessOptions{Subject: "client", Query: "access app"})[0]
	if robot.Tokens != 2 || !robot.LastAt.Equal(now.Add(2*time.Second)) || robot.UserID != "" || robot.Approval != nil || robot.Session != nil {
		t.Errorf("a service with two tokens for one API: %+v", robot)
	}
	var invalid ValidationError
	for _, opts := range []AccessOptions{{Subject: "robot"}, {Show: "none"}} {
		if _, err := service.AccessList(ctx, admin, opts); !errors.As(err, &invalid) {
			t.Errorf("accepted %+v: %v", opts, err)
		}
	}

	// A refresh token that was renewed is still one record.
	refresh, err := service.Activity(ctx, admin, "refresh", ActivityOptions{Query: "access-user@"})
	if err != nil || refresh.Total != 2 {
		t.Fatalf("refresh tokens: %+v %v", refresh, err)
	}
	if r := refresh.Records[1]; r.ID != app.Refresh[0].ID || r.Status != "active" || r.Renewed != 1 || !r.CreatedAt.Equal(now.Add(time.Second)) || !r.RenewedAt.Equal(now.Add(4*time.Second)) {
		t.Fatalf("renewed refresh token: %+v", r)
	}

	uses, err := service.ClientsInUse(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	for _, use := range uses {
		if use.ClientID == "access-other" && (use.Tokens != 1 || use.People != 1) {
			t.Fatalf("client use: %+v", use)
		}
	}

	if _, err := service.PreviewRevocation(ctx, admin, "transactions", activityID("transactions", "access-a-request")); !errors.Is(err, ErrActivityNotActive) {
		t.Fatalf("previewed a completed request: %v", err)
	}

	active := func() []string {
		t.Helper()
		ids := []string{}
		if err := store.Read(ctx, func(tx ReadTx) error {
			records, err := activityRecords(tx, time.Now(), service.configuredResources)
			for _, r := range records {
				if r.Status == "active" {
					ids = append(ids, r.ID)
				}
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		slices.Sort(ids)
		return ids
	}
	for _, test := range []struct {
		kind, id    string
		ends        string
		appSessions int
		renewedBy   string
	}{
		{"tokens", other.Token.ID, "tokens", 0, other.Refresh[0].ID}, // a token, which its refresh token can replace
		{"offline", app.ID, "refresh, tokens", 0, ""},                // the refresh token with its token
		{"access", app.ID, "consents, tokens", 1, ""},                // the rest, from the other sign-in to this app
		{"consents", other.Approval.ID, "consents, refresh", 1, ""},  // the approval after its token has gone
		{"access", robot.ID, "tokens, tokens", 0, ""},
	} {
		before := active()
		preview, err := service.PreviewRevocation(ctx, admin, test.kind, test.id)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(active(), before) {
			t.Fatalf("previewing %s changed something", test.kind)
		}
		kinds, expected := []string{}, slices.Clone(before)
		for _, r := range preview.Ends {
			kinds = append(kinds, r.Kind)
			expected = slices.DeleteFunc(expected, func(id string) bool { return id == r.ID })
		}
		slices.Sort(kinds)
		if got := strings.Join(kinds, ", "); got != test.ends || preview.AppSessions != test.appSessions {
			t.Errorf("preview of %s: got %s and %d app sessions, want %s and %d", test.kind, got, preview.AppSessions, test.ends, test.appSessions)
		}
		renewedBy := ""
		if preview.RenewedBy != nil {
			renewedBy = preview.RenewedBy.ID
		}
		if renewedBy != test.renewedBy {
			t.Errorf("preview of %s: refresh token that stays is %q, want %q", test.kind, renewedBy, test.renewedBy)
		}
		if err := service.RevokeActivity(ctx, admin, test.kind, test.id); err != nil {
			t.Fatal(err)
		}
		if after := active(); !slices.Equal(after, expected) {
			t.Errorf("preview of %s differs from its revocation", test.kind)
		}
	}
	entries := 0
	if err := store.Read(ctx, func(tx ReadTx) error {
		for _, d := range tx.ListLogoutDeliveries() {
			if d.UserID == "access-user" && d.Actor != "access-admin" {
				t.Errorf("app session %s ended by %q, but the administrator did it", d.AppSessionID, d.Actor)
			}
		}
		var err error
		entries, err = tx.CountAuditEntries(AuditFilter{Query: "access-admin"})
		return err
	}); err != nil || entries != 5 {
		t.Fatalf("want one audit entry for each revocation and none for previews, got %d (%v)", entries, err)
	}
	if _, err := service.PreviewRevocation(ctx, "access-user-session", "access", app.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("previewed without being an administrator: %v", err)
	}

	if err := service.RevokeActivity(ctx, admin, "access", app.ID); !errors.Is(err, ErrActivityNotActive) {
		t.Fatalf("ended the same access twice: %v", err)
	}
	left, err := service.AccessList(ctx, admin, AccessOptions{Query: ada, ID: app.ID})
	if err != nil || left.Total != 0 || left.Selected == nil || left.Selected.Active || left.Selected.Session.EndedBy.ID != "access-admin" || left.Selected.EndedRefresh.EndedBy.ID != "access-admin" {
		t.Fatalf("want an empty list, and the ended access that was asked for: %+v, %v", left, err)
	}
	if ended := list(AccessOptions{Query: ada, Show: "all"}); len(ended) != 2 || ended[0].Approval.Status != "revoked" || ended[0].Session.EndedBy.ID != "access-admin" {
		t.Fatalf("ended access: %+v", ended)
	}
	if err := service.RevokeActivity(ctx, admin, "access", list(AccessOptions{Query: people, Show: "approved"})[0].ID); err != nil {
		t.Fatalf("an approval alone can be taken back too: %v", err)
	}
	if got := names(AccessOptions{Query: people, Show: "approved"}); got != "" {
		t.Fatalf("still approved: %s", got)
	}

	// Signing out ends what is left, without rewriting what was already used or
	// had expired.
	if err := store.Write(ctx, func(tx Tx) error {
		tx.SaveAuthzTransaction(AuthzTransaction{ID: "access-open-request", ClientID: "access-app", UserID: "access-user", OPSessionID: "access-session", CreatedAt: now.Add(time.Minute), ExpiresAt: later})
		tx.EndSession("access-session", "access-user", "user_logout", now)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[string]string{"transactions": "revoked, completed, completed, completed", "codes": "consumed, consumed, consumed", "tokens": "expired, revoked, revoked, revoked"} {
		records, err := service.Activity(ctx, admin, kind, ActivityOptions{Query: ada})
		if err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for _, r := range records.Records {
			got = append(got, r.Status)
		}
		if strings.Join(got, ", ") != want {
			t.Errorf("%s after sign-out: got %v, want %s", kind, got, want)
		}
	}

	// With another refresh token, it does not matter how the last one ended.
	if err := store.Write(ctx, func(tx Tx) error {
		client, err := tx.Client("access-app")
		if err != nil {
			return err
		}
		revision := client.UpdatedAt.UnixNano()
		tx.SaveConsent(Consent{UserID: "access-gone", ClientID: "access-app", Scopes: []string{"offline_access"}, PolicyRevision: revision, GrantedAt: now})
		tx.SaveRefreshFamily(RefreshFamily{ID: "access-gone-3", ClientID: "access-app", UserID: "access-gone", ClientRevision: revision, CreatedAt: now, AbsoluteExpiry: later, IdleExpiry: later, RetainUntil: later})
		tx.SaveRefreshToken(RefreshToken{Hash: "access-gone-3", FamilyID: "access-gone-3", IssuedAt: now})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if back := list(AccessOptions{Query: "gone" + people})[0]; len(back.Refresh) != 1 || back.EndedRefresh != nil {
		t.Fatalf("offline access again: %+v", back)
	}
}

func TestSignInHistory(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(store, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 4, 15, 20, 0, 0, time.UTC)
	service.now = func() time.Time { return now }
	if err := store.Write(t.Context(), func(tx Tx) error {
		for at, result := range map[time.Time]string{
			now:                                     AuditSuccess,
			now.Add(-10 * time.Minute):              AuditSuccess,
			now.Add(-time.Hour):                     AuditFailure,
			now.Add(-23*time.Hour - 19*time.Minute): AuditSuccess,
			now.Add(-23*time.Hour - 21*time.Minute): AuditSuccess, // before the first hour
		} {
			Audit(t.Context(), tx, at, AuditEntry{Action: AuditSignIn, Result: result})
		}
		Audit(t.Context(), tx, now, AuditEntry{Action: AuditSignOut})
		tx.SaveSession(Session{ID: "s", Hash: "h", UserID: "u", ExpiresAt: now.Add(time.Hour)})
		return tx.SaveUser(User{Profile: Profile{ID: "u", Email: "u@example.test", Active: true, Role: RoleAdmin}})
	}); err != nil {
		t.Fatal(err)
	}
	history, err := service.SignInHistory(t.Context(), "h")
	if err != nil {
		t.Fatal(err)
	}
	succeeded, failed := make([]int, 24), make([]int, 24)
	succeeded[23], succeeded[0], failed[22] = 2, 1, 1
	if !history.From.Equal(time.Date(2026, 3, 3, 16, 0, 0, 0, time.UTC)) || !slices.Equal(history.Succeeded, succeeded) || !slices.Equal(history.Failed, failed) {
		t.Fatalf("unexpected history: %+v", history)
	}
}
