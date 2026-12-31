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

func TestSignInAccessFileStore(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	checkSignInAccess(t, store)
}

// checkSignInAccess stores two sign-ins of one person to one app, one to
// another app, and a service token. It then compares each revocation preview
// with what the revocation really does.
func checkSignInAccess(t *testing.T, store Store) {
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
		for name, audience := range map[string]string{"1": "https://api.example.test", "2": "https://api.example.test", "3": "https://other.example.test"} {
			at := now.Add(time.Duration(name[0]-'0') * time.Second)
			tx.SaveAccessToken(AccessToken{Hash: "access-service-" + name, ClientID: "access-app", GrantType: "client_credentials", SubjectKind: "client", Audience: audience, IssuedAt: at, ExpiresAt: later})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	list := func() []SignInAccess {
		t.Helper()
		result, err := service.AccessBySignIn(ctx, admin, AccessOptions{Query: " ACCESS-USER@ "})
		if err != nil {
			t.Fatal(err)
		}
		return result.SignIns
	}
	steps := func(access SignInAccess) string {
		out := []string{}
		for _, step := range access.Steps {
			out = append(out, step.Kind+" "+step.Status)
		}
		return strings.Join(out, ", ")
	}
	signIns := list()
	if len(signIns) != 3 || signIns[0].ClientID != "access-app" || signIns[1].ClientID != "access-other" {
		t.Fatalf("want three sign-ins, newest first: %+v", signIns)
	}
	first := signIns[2]
	if got, want := steps(first), "consents active, session active, transactions completed, codes consumed, id-token active, tokens active, refresh active"; got != want {
		t.Fatalf("steps of a sign-in:\n got %s\nwant %s", got, want)
	}
	if first.UserName != "Ada" || first.ClientName != "Access App" || !first.StartedAt.Equal(now.Add(time.Second)) || first.Steps[1].Device != "Firefox on Windows" || first.Steps[6].Renewed != 1 {
		t.Fatalf("incomplete sign-in: %+v", first)
	}
	if got, want := steps(signIns[0]), "consents active, session active, transactions completed, codes consumed, id-token active, tokens active"; got != want {
		t.Fatalf("second sign-in took records of another:\n got %s\nwant %s", got, want)
	}

	// A service has one entry for each API, however many tokens it asks for.
	services, err := service.AccessBySignIn(ctx, admin, AccessOptions{Query: "access app", Subject: "client"})
	if err != nil || services.Total != 2 {
		t.Fatalf("services: %+v %v", services, err)
	}
	if other, api := services.SignIns[0], services.SignIns[1]; other.Audience != "https://other.example.test" || api.Audience != "https://api.example.test" || !api.StartedAt.Equal(now.Add(2*time.Second)) || api.UserID != "" ||
		steps(api) != "tokens active" || api.Steps[0].Live != 2 || steps(other) != "tokens expired" || other.Steps[0].Live != 0 {
		t.Fatalf("services: %+v", services.SignIns)
	}
	if people, err := service.AccessBySignIn(ctx, admin, AccessOptions{Query: "access app", Subject: "user"}); err != nil || people.Total != 3 {
		t.Fatalf("people: %+v %v", people, err)
	}
	if everyone, err := service.AccessBySignIn(ctx, admin, AccessOptions{Query: "access app"}); err != nil || everyone.Total != 5 {
		t.Fatalf("everyone: %+v %v", everyone, err)
	}
	var invalid ValidationError
	if _, err := service.AccessBySignIn(ctx, admin, AccessOptions{Subject: "robot"}); !errors.As(err, &invalid) {
		t.Fatalf("accepted an unknown subject: %v", err)
	}

	// A refresh token that was renewed is still one record.
	refresh, err := service.Activity(ctx, admin, "refresh", ActivityOptions{Query: "access-user@"})
	if err != nil || refresh.Total != 2 {
		t.Fatalf("refresh tokens: %+v %v", refresh, err)
	}
	if r := refresh.Records[1]; r.ID != first.Steps[6].ID || r.Status != "active" || r.Renewed != 1 || !r.CreatedAt.Equal(now.Add(time.Second)) || !r.RenewedAt.Equal(now.Add(4*time.Second)) {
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

	if _, err := service.PreviewRevocation(ctx, admin, first.Steps[2].Kind, first.Steps[2].ID); !errors.Is(err, ErrActivityNotActive) {
		t.Fatalf("previewed a completed request: %v", err)
	}

	active := func() []string {
		t.Helper()
		ids := []string{}
		if err := store.Read(ctx, func(tx ReadTx) error {
			records, err := activityRecords(tx, time.Now(), service.oauthResources)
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
		step        AccessStep
		ends        string
		appSessions int
		renewedBy   string
	}{
		{signIns[1].Steps[5], "tokens", 0, signIns[1].Steps[6].ID}, // a token, which its refresh token can replace
		{first.Steps[6], "refresh, tokens", 0, ""},                 // a refresh token with its family
		{first.Steps[0], "consents, tokens", 1, ""},                // the approval, with the other sign-in to this app
		{signIns[1].Steps[0], "consents, refresh", 1, ""},          // the approval after its token has gone
	} {
		before := active()
		preview, err := service.PreviewRevocation(ctx, admin, test.step.Kind, test.step.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(active(), before) {
			t.Fatalf("previewing %s changed something", test.step.Kind)
		}
		kinds, expected := []string{}, slices.Clone(before)
		for _, r := range preview.Ends {
			kinds = append(kinds, r.Kind)
			expected = slices.DeleteFunc(expected, func(id string) bool { return id == r.ID })
		}
		slices.Sort(kinds)
		if got := strings.Join(kinds, ", "); got != test.ends || preview.AppSessions != test.appSessions {
			t.Errorf("preview of %s: got %s and %d app sessions, want %s and %d", test.step.Kind, got, preview.AppSessions, test.ends, test.appSessions)
		}
		renewedBy := ""
		if preview.RenewedBy != nil {
			renewedBy = preview.RenewedBy.ID
		}
		if renewedBy != test.renewedBy {
			t.Errorf("preview of %s: refresh token that stays is %q, want %q", test.step.Kind, renewedBy, test.renewedBy)
		}
		if err := service.RevokeActivity(ctx, admin, test.step.Kind, test.step.ID); err != nil {
			t.Fatal(err)
		}
		if after := active(); !slices.Equal(after, expected) {
			t.Errorf("preview of %s differs from its revocation", test.step.Kind)
		}
	}
	entries := 0
	if err := store.Read(ctx, func(tx ReadTx) error {
		for _, d := range tx.ListLogoutDeliveries() {
			if d.UserID == "access-user" && d.Actor != "access-admin" {
				t.Errorf("app session %s ended by %q, but the administrator revoked its consent", d.AppSessionID, d.Actor)
			}
		}
		var err error
		entries, err = tx.CountAuditEntries(AuditFilter{Query: "access-admin"})
		return err
	}); err != nil || entries != 4 {
		t.Fatalf("want one audit entry for each revocation and none for previews, got %d (%v)", entries, err)
	}
	if _, err := service.PreviewRevocation(ctx, "access-user-session", "tokens", first.Steps[5].ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("previewed without being an administrator: %v", err)
	}

	// Signing out ends what is left, without rewriting what was already used.
	if err := store.Write(ctx, func(tx Tx) error {
		tx.SaveAuthzTransaction(AuthzTransaction{ID: "access-open-request", ClientID: "access-app", UserID: "access-user", OPSessionID: "access-session", CreatedAt: now.Add(time.Minute), ExpiresAt: later})
		tx.EndSession("access-session", "access-user", "user_logout", now)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	signIns = list()
	if got, want := steps(signIns[0]), "consents revoked, session ended, transactions revoked"; got != want {
		t.Errorf("unanswered request after sign-out:\n got %s\nwant %s", got, want)
	}
	if got, want := steps(signIns[1]), "consents revoked, session ended, transactions completed, codes consumed, id-token active, tokens revoked"; got != want {
		t.Errorf("finished sign-in after sign-out:\n got %s\nwant %s", got, want)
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
