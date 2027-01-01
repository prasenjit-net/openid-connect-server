package identity

import (
	"context"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFileStoreAuditContract(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	checkAuditLog(t, store)
}

// checkAuditLog is the contract every storage backend must satisfy.
func checkAuditLog(t *testing.T, store Store) {
	t.Helper()
	ctx := WithAuditRequest(context.Background(), "192.0.2.7", "request-1")
	base := time.Now().UTC().Truncate(time.Millisecond).Add(-time.Hour)
	write := func(fn func(Tx) error) error { return store.Write(ctx, fn) }
	read := func(filter AuditFilter, offset, limit int) ([]AuditEntry, int) {
		t.Helper()
		var entries []AuditEntry
		total := 0
		if err := store.Read(ctx, func(tx ReadTx) error {
			var err error
			if total, err = tx.CountAuditEntries(filter); err != nil {
				return err
			}
			entries, err = tx.AuditEntries(filter, offset, limit)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return entries, total
	}
	details := func(entries []AuditEntry) string {
		out := []string{}
		for _, e := range entries {
			out = append(out, e.Detail)
		}
		return strings.Join(out, ",")
	}
	actor := AuditParty{Kind: "user", ID: "actor-id", Name: "Actor@example.test"}
	// The last one is stored first: order must come from the time.
	if err := write(func(tx Tx) error {
		Audit(ctx, tx, base.Add(3*time.Minute), AuditEntry{Action: AuditUserDelete, Actor: actor, Target: AuditParty{Kind: "user", ID: "t3", Name: "100%_sure (.*)"}, Detail: "three"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := write(func(tx Tx) error {
		Audit(ctx, tx, base.Add(time.Minute), AuditEntry{Action: AuditSignIn, Result: AuditFailure, Actor: actor, Target: actor, Detail: "one"})
		Audit(WithAuditSession(ctx, "session-1"), tx, base.Add(2*time.Minute), AuditEntry{Action: AuditSignIn, Actor: actor, Target: actor, Detail: "two"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := write(func(tx Tx) error {
		Audit(ctx, tx, base, AuditEntry{Action: AuditSignIn, Actor: actor, Target: actor, Detail: "rolled back"})
		return errors.New("rollback")
	}); err == nil {
		t.Fatal("rollback succeeded")
	}
	entries, total := read(AuditFilter{}, 0, 10)
	if total != 3 || details(entries) != "three,two,one" {
		t.Fatalf("want newest first without the rolled back entry, got %d: %s", total, details(entries))
	}
	e := entries[2]
	if e.ID == "" || !e.At.Equal(base.Add(time.Minute)) || e.Action != AuditSignIn || e.Result != AuditFailure || e.Actor != actor || e.Target != actor || e.Address != "192.0.2.7" || e.RequestID != "request-1" || e.SessionID != "" {
		t.Fatalf("entry was not returned intact: %+v", e)
	}
	if e = entries[1]; e.SessionID != "session-1" || e.Address != "192.0.2.7" || e.RequestID != "request-1" {
		t.Fatalf("entry about a session: %+v", e)
	}
	if entries, total = read(AuditFilter{}, 1, 1); total != 3 || details(entries) != "two" {
		t.Fatalf("paging: %d %s", total, details(entries))
	}
	if entries, _ = read(AuditFilter{}, 50, 10); len(entries) != 0 {
		t.Fatal("offset past the end returned entries")
	}
	for name, test := range map[string]struct {
		filter AuditFilter
		want   string
	}{
		"action":           {AuditFilter{Action: AuditSignIn}, "two,one"},
		"result":           {AuditFilter{Result: AuditFailure}, "one"},
		"from inclusive":   {AuditFilter{From: base.Add(2 * time.Minute)}, "three,two"},
		"to exclusive":     {AuditFilter{To: base.Add(2 * time.Minute)}, "one"},
		"ignores case":     {AuditFilter{Query: "aCTOR@"}, "three,two,one"},
		"address":          {AuditFilter{Query: "192.0.2.7"}, "three,two,one"},
		"detail":           {AuditFilter{Query: "TWO"}, "two"},
		"session":          {AuditFilter{Query: "Session-1"}, "two"},
		"every word":       {AuditFilter{Query: "two  192.0.2.7 actor@"}, "two"},
		"a missing word":   {AuditFilter{Query: "two nobody"}, ""},
		"literal wildcard": {AuditFilter{Query: "100%_SURE (.*)"}, "three"},
		"no pattern":       {AuditFilter{Query: "t.3"}, ""},
		"combined":         {AuditFilter{Query: "actor", Action: AuditSignIn, Result: AuditSuccess}, "two"},
	} {
		if entries, total = read(test.filter, 0, 10); details(entries) != test.want || total != len(entries) {
			t.Errorf("%s: want %q, got %q (total %d)", name, test.want, details(entries), total)
		}
	}
	if err := store.Read(ctx, func(tx ReadTx) error {
		for name, test := range map[string]struct {
			filter AuditFilter
			want   map[int]int
		}{
			"one hour":     {AuditFilter{From: base}, map[int]int{0: 3}},
			"hour borders": {AuditFilter{From: base.Add(2*time.Minute - 5*time.Hour)}, map[int]int{4: 1, 5: 2}},
			"filtered":     {AuditFilter{From: base, Action: AuditSignIn, Result: AuditFailure}, map[int]int{0: 1}},
			"none":         {AuditFilter{From: base.Add(time.Hour)}, map[int]int{}},
		} {
			if got, err := tx.CountAuditByHour(test.filter); err != nil || !maps.Equal(got, test.want) {
				t.Errorf("%s: want %v, got %v (%v)", name, test.want, got, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Ordinary cleanup must leave the log alone.
	if err := write(func(tx Tx) error {
		later := time.Now().Add(1000 * time.Hour)
		tx.PruneLogoutState(later)
		tx.PruneOIDCState(later)
		tx.PrunePasswordResets(later)
		tx.PrunePendingRegistrations(later)
		tx.PruneEmailVerifications(later)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, total = read(AuditFilter{}, 0, 10); total != 3 {
		t.Fatal("expiry cleanup deleted audit entries")
	}
	deleted := 0
	if err := write(func(tx Tx) error { var err error; deleted, err = tx.PruneAudit(base.Add(2 * time.Minute)); return err }); err != nil {
		t.Fatal(err)
	}
	if entries, _ = read(AuditFilter{}, 0, 10); deleted != 1 || details(entries) != "three,two" {
		t.Fatalf("retention deleted %d, leaving %s", deleted, details(entries))
	}
}

// An interrupted transaction can leave the log without its newest entries, or
// with only part of one. The outbox must repair both, without duplicates.
func TestAuditLogRecoversFromInterruptedAppend(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	add := func(details ...string) {
		t.Helper()
		if err := store.Write(ctx, func(tx Tx) error {
			for i, detail := range details {
				Audit(ctx, tx, time.Now().Add(time.Duration(i)), AuditEntry{Action: AuditSignIn, Detail: detail})
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	log := func() string {
		t.Helper()
		out := []string{}
		if err := store.Read(ctx, func(tx ReadTx) error {
			entries, err := tx.AuditEntries(AuditFilter{}, 0, 100)
			for _, e := range entries {
				out = append(out, e.Detail)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return strings.Join(out, ",")
	}
	path := store.auditFile().path
	add("old")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	add("first", "second")
	complete, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0600 {
		t.Fatalf("audit log mode %v", info.Mode())
	}
	state, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	for cut := len(before); cut <= len(complete); cut++ {
		if err := os.WriteFile(store.path, state, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, complete[:cut], 0600); err != nil {
			t.Fatal(err)
		}
		if got := log(); got != "second,first,old" {
			t.Fatalf("read after losing %d bytes: %s", len(complete)-cut, got)
		}
		add("next")
		if got := log(); got != "next,second,first,old" {
			t.Fatalf("write after losing %d bytes: %s", len(complete)-cut, got)
		}
	}
	// With nothing left in the log, everything still in the outbox returns.
	if err := os.WriteFile(store.path, state, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	add("next")
	if got := log(); got != "next,second,first" {
		t.Fatalf("missing log: %s", got)
	}
}

func auditEntries(t *testing.T, store Store) []AuditEntry {
	t.Helper()
	var entries []AuditEntry
	if err := store.Read(context.Background(), func(tx ReadTx) error {
		var err error
		entries, err = tx.AuditEntries(AuditFilter{}, 0, 1000)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	slices.Reverse(entries)
	return entries
}

func TestSecurityEventsAreRecordedOnceWithoutSecrets(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(store, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	const adminPassword, userPassword, newPassword = "admin password one", "user password two", "user password three"
	secrets := []string{adminPassword, userPassword, newPassword, "typed-password-as-email"}
	seen := 0
	// expect compares the entries added since the last call.
	expect := func(step string, want ...string) {
		t.Helper()
		entries := auditEntries(t, store)
		got := []string{}
		for _, e := range entries[seen:] {
			line := string(e.Action) + " " + e.Actor.Name + " > " + e.Target.Name
			if e.Result == AuditFailure {
				line += " FAILED"
			}
			if e.Detail != "" {
				line += " | " + e.Detail
			}
			got = append(got, line)
		}
		seen = len(entries)
		if !slices.Equal(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", step, got, want)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const admin, user = "admin@example.com", "user@example.com"
	_, err = service.Bootstrap(ctx, "Admin", admin, adminPassword)
	must(err)
	expect("init", "user.create Command line > "+admin+" | first administrator")

	login := func(email, password string) string {
		t.Helper()
		result, err := service.Login(ctx, email, password, "")
		must(err)
		secrets = append(secrets, result.Token, result.Session.Hash, result.Session.CSRF)
		return result.Session.Hash
	}
	a := login(admin, adminPassword)
	expect("sign in", "user.sign_in "+admin+" > "+admin)
	for _, attempt := range [][2]string{{admin, "wrong password"}, {"typed-password-as-email", "x"}} {
		if _, err := service.Login(ctx, attempt[0], attempt[1], ""); !errors.Is(err, ErrCredentials) {
			t.Fatal(err)
		}
	}
	expect("failed sign-ins", "user.sign_in "+admin+" > "+admin+" FAILED", "user.sign_in Unknown account > Unknown account FAILED")

	created, err := service.CreateUser(ctx, a, UserInput{Name: "User", Email: user}, userPassword)
	must(err)
	expect("create user", "user.create "+admin+" > "+user+" | role: user")
	input := UserInput{Name: "User", Email: user, Role: RoleUser, Active: true}
	update := func(change func(*UserInput)) {
		t.Helper()
		change(&input)
		_, err := service.UpdateUser(ctx, a, created.ID, input)
		must(err)
	}
	update(func(*UserInput) {})
	expect("unchanged user")
	update(func(in *UserInput) { in.Role, in.Name = RoleAdmin, "Renamed" })
	expect("role and name", "user.role_change "+admin+" > "+user+" | user → admin", "user.update "+admin+" > "+user+" | changed: name")
	update(func(in *UserInput) { in.Role, in.Active = RoleUser, false })
	expect("role and disable", "user.role_change "+admin+" > "+user+" | admin → user", "user.disable "+admin+" > "+user)
	update(func(in *UserInput) { in.Active = true })
	expect("enable", "user.enable "+admin+" > "+user)
	if err := service.DeleteUser(ctx, a, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	expect("a change that fails")

	u := login(user, userPassword)
	expect("user sign in", "user.sign_in "+user+" > "+user)
	_, err = service.UpdateProfile(ctx, u, ProfileInput{Name: "Self"})
	must(err)
	expect("own profile", "user.update "+user+" > "+user+" | changed: name")
	if err := service.ChangePassword(ctx, u, "wrong", newPassword); err == nil {
		t.Fatal("wrong password accepted")
	}
	must(service.ChangePassword(ctx, u, userPassword, newPassword))
	expect("change password", "password.change "+user+" > "+user+" FAILED | current password was incorrect", "password.change "+user+" > "+user)
	u = login(user, newPassword)
	must(service.EndSessions(ctx, u, "op-sessions", "", false, SessionLogoutRequest{Scope: "other", Password: newPassword}))
	must(service.Logout(ctx, u))
	must(service.Logout(ctx, u))
	expect("own sessions", "user.sign_in "+user+" > "+user, "session.end "+user+" > "+user+" | other sessions", "user.sign_out "+user+" > "+user)
	must(service.EndSessions(ctx, a, "user-sessions", created.ID, true, SessionLogoutRequest{Password: adminPassword, RevokeOffline: true}))
	expect("admin ends sessions", "session.end "+admin+" > "+user+" | all sessions; offline access revoked")
	token, _, err := service.AdminCreatePasswordReset(ctx, a, created.ID, time.Hour)
	must(err)
	_, err = service.ResetPassword(ctx, token, userPassword)
	must(err)
	secrets = append(secrets, token, SessionHash(token))
	expect("reset", "password.reset_send "+admin+" > "+user+" | all sessions ended and app access revoked", "password.reset "+user+" > "+user+" | used an emailed link")
	verify := func(token string) {
		t.Helper()
		_, err := service.VerifyEmail(ctx, login(user, userPassword), token)
		must(err)
		secrets = append(secrets, token, SessionHash(token))
	}
	token, _, err = service.CreateEmailVerification(ctx, login(user, userPassword), time.Hour)
	must(err)
	verify(token)
	token, _, err = service.AdminCreateEmailVerification(ctx, a, created.ID, time.Hour)
	must(err)
	verify(token)
	signIn := "user.sign_in " + user + " > " + user
	verified := "email.verify " + user + " > " + user + " | used an emailed link"
	expect("email verification", signIn, "email.verification_send "+user+" > "+user, signIn, verified,
		"email.verification_send "+admin+" > "+user+" | email is unverified until the link is used", signIn, verified)

	service.ConfigureOAuthResources([]Resource{{Audience: "https://api.test", Enabled: true, Scopes: []string{"read", "write"}}})
	must(service.SetOAuthAccess(ctx, a, created.ID, OAuthAccess{"https://api.test": {"read"}}))
	must(service.SetOAuthAccess(ctx, a, created.ID, OAuthAccess{"https://api.test": {"write"}}))
	expect("user permissions", "user.permissions "+admin+" > "+user+" | https://api.test: +read", "user.permissions "+admin+" > "+user+" | https://api.test: +write -read")

	view, err := service.SaveClient(ctx, a, "", metadata(t, `{"client_name":"Shop","grant_types":["client_credentials"],"token_endpoint_auth_method":"client_secret_basic"}`))
	must(err)
	clientID := view["client_id"].(string)
	secrets = append(secrets, view["client_secret"].(string))
	view, err = service.RotateClientSecret(ctx, a, clientID)
	must(err)
	secrets = append(secrets, view["client_secret"].(string))
	expect("client", "client.create "+admin+" > Shop", "client.secret_rotate "+admin+" > Shop")
	must(service.SetOAuthPolicy(ctx, a, clientID, OAuthPolicy{Grants: []string{"client_credentials"}, Resources: map[string]ResourceScopes{"https://api.test": {Allowed: []string{"read"}}}}))
	expect("client permissions", "client.permissions "+admin+" > Shop | changed: grants, resources; https://api.test: +read")
	_, err = service.SaveClient(ctx, a, clientID, metadata(t, `{"client_name":"Store","redirect_uris":["https://app.test/cb"],"token_endpoint_auth_method":"none"}`))
	must(err)
	if last := auditEntries(t, store)[seen:]; len(last) != 1 || last[0].Action != AuditClientUpdate || !strings.Contains(last[0].Detail, "client_name") || !strings.HasSuffix(last[0].Detail, "; secret removed") {
		t.Errorf("client change: %+v", last)
	}
	seen++
	rat, err := service.ManageRegistrationToken(ctx, a, clientID, true)
	must(err)
	_, err = service.ManageRegistrationToken(ctx, a, clientID, false)
	must(err)
	must(service.DeleteClient(ctx, a, clientID))
	expect("client end", "registration_token.issue "+admin+" > Store | client registration access token", "registration_token.revoke "+admin+" > Store | client registration access token", "client.delete "+admin+" > Store")
	first, iat, err := service.IssueInitialToken(ctx, a, InitialTokenInput{Label: "Partner"})
	must(err)
	view, err = service.RegisterClient(ctx, iat, metadata(t, `{"client_name":"Dynamic","redirect_uris":["https://dyn.test/cb"]}`), false)
	must(err)
	secrets = append(secrets, rat, SessionHash(rat), iat, SessionHash(iat), view["registration_access_token"].(string), view["client_secret"].(string))
	second, _, err := service.IssueInitialToken(ctx, a, InitialTokenInput{Label: "Unused"})
	must(err)
	must(service.RevokeInitialToken(ctx, a, second.ID))
	expect("registration", "registration_token.issue "+admin+" > Partner", "client.create Partner > Dynamic | dynamic registration", "registration_token.issue "+admin+" > Unused", "registration_token.revoke "+admin+" > Unused")
	if first.ID == "" {
		t.Fatal("token has no ID")
	}

	// Revoking from the Activity pages.
	now := time.Now()
	dynamicID := view["client_id"].(string)
	must(store.Write(ctx, func(tx Tx) error {
		c, err := tx.Client(dynamicID)
		if err != nil {
			return err
		}
		tx.SaveAccessToken(AccessToken{Hash: SessionHash("access"), ClientID: dynamicID, UserID: created.ID, SubjectKind: "user", GrantType: "authorization_code", Audience: "userinfo", IssuedAt: now, ExpiresAt: now.Add(time.Hour)})
		tx.SaveConsent(Consent{UserID: created.ID, ClientID: dynamicID, Scopes: []string{"openid"}, GrantedAt: now, PolicyRevision: c.UpdatedAt.UnixNano()})
		return nil
	}))
	secrets = append(secrets, SessionHash("access"), activityID("tokens", SessionHash("access")))
	for _, kind := range []string{"tokens", "consents"} {
		list, err := service.Activity(ctx, a, kind, ActivityOptions{})
		must(err)
		if len(list.Records) != 1 {
			t.Fatalf("%s: %+v", kind, list)
		}
		must(service.RevokeActivity(ctx, a, kind, list.Records[0].ID))
		must(service.RevokeActivity(ctx, a, kind, list.Records[0].ID)) // a repeat changes nothing
	}
	expect("revoke", "token.revoke "+admin+" > Dynamic | access token of "+user, "consent.revoke "+admin+" > Dynamic | consent of "+user)

	must(service.DeleteUser(ctx, a, created.ID))
	expect("delete", "user.delete "+admin+" > "+user)
	_, err = service.RegisterUnverified(ctx, "New", "new@example.com", userPassword)
	must(err)
	expect("self-registration", "user.create new@example.com > new@example.com | self-registration, email not verified")

	raw, err := os.ReadFile(store.auditFile().path)
	must(err)
	for _, secret := range secrets {
		if len(secret) < 8 {
			t.Fatalf("%q is too short to look for", secret)
		}
		if strings.Contains(string(raw), secret) {
			t.Errorf("audit log contains secret %q", secret)
		}
	}
	if strings.Contains(string(raw), "$argon2") || strings.Contains(string(raw), "passwordHash") {
		t.Error("audit log contains a password hash")
	}
}

func TestAuditTextIsBounded(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithAuditRequest(context.Background(), "192.0.2.1", strings.Repeat("é", 5000)+"\n\x00")
	if err := store.Write(ctx, func(tx Tx) error {
		Audit(ctx, tx, time.Now(), AuditEntry{Action: AuditSignIn, Detail: "a\nb\x00\xff"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	e := auditEntries(t, store)[0]
	if e.Detail != "ab" || len([]rune(e.RequestID)) != 128 {
		t.Fatalf("unbounded entry: %q, %d", e.Detail, len(e.RequestID))
	}
}
