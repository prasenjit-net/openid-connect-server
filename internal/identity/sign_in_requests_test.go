package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSignInRequestsFileStore(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	checkSignInRequests(t, store)
}

// checkSignInRequests stores a request for everything that one can wait for or
// end with, and reads back what the server says about each.
func checkSignInRequests(t *testing.T, store Store) {
	t.Helper()
	ctx := context.Background()
	service, err := NewService(store, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	const admin, keptFor = "signin-admin-hash", 10 * time.Minute
	asked := []string{"openid", "profile", "email"}
	maxAge := int64(300)
	if err := store.Write(ctx, func(tx Tx) error {
		for id, role := range map[string]Role{"signin-admin": RoleAdmin, "signin-user": RoleUser} {
			if err := tx.SaveUser(User{Profile: Profile{ID: id, Name: "Name of " + id, Email: id + "@example.test", Active: true, Role: role}}); err != nil {
				return err
			}
			tx.SaveSession(Session{ID: id + "-session", Hash: id + "-hash", UserID: id, CreatedAt: now, ExpiresAt: now.Add(time.Hour), AuthTime: now})
		}
		app := ClientRecord{ID: "signin-app", UpdatedAt: now.Add(-time.Hour)}
		if err := json.Unmarshal([]byte(`{"client_name":"Sign-in App","token_endpoint_auth_method":"none"}`), &app.Metadata); err != nil {
			return err
		}
		tx.SaveClient(app)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Write(ctx, func(tx Tx) error {
		// Each began a second before the last one.
		began := now
		request := func(name string, change func(*AuthzTransaction)) AuthzTransaction {
			began = began.Add(-time.Second)
			r := AuthzTransaction{ID: name, ClientID: "signin-app", UserID: "signin-user", OPSessionID: "signin-user-session", RedirectURI: "https://app.example.test/callback", Scopes: asked, State: "secret-state", Nonce: "secret-nonce", CreatedAt: began, ExpiresAt: began.Add(keptFor)}
			change(&r)
			tx.SaveAuthzTransaction(r)
			return r
		}
		answer := func(r AuthzTransaction, change func(*AuthorizationCode)) {
			c := AuthorizationCode{Hash: r.ID + "-code", TransactionID: r.ID, ClientID: "signin-app", UserID: "signin-user", OPSessionID: "signin-user-session", RedirectURI: "https://app.example.test/callback", Scopes: []string{"openid", "email"}, CreatedAt: r.CreatedAt.Add(500 * time.Millisecond), ExpiresAt: now.Add(time.Minute), RetainUntil: r.ExpiresAt}
			change(&c)
			tx.SaveAuthorizationCode(c)
		}
		approved := func(r *AuthzTransaction) { r.Consumed, r.ConsentGranted = true, true }
		used := func(c *AuthorizationCode) { c.Consumed = true }
		late := func(c *AuthorizationCode) { c.ExpiresAt = now }

		request("nobody", func(r *AuthzTransaction) {
			r.UserID, r.OPSessionID, r.LoginHint, r.Prompt, r.MaxAge = "", "", "expected@example.test", []string{"login"}, &maxAge
		})
		request("undecided", func(*AuthzTransaction) {})
		answer(request("approved", approved), func(*AuthorizationCode) {})
		answer(request("used", approved), used)
		// Signing out afterwards revokes both, but the sign-in did happen.
		answer(request("used-then-ended", func(r *AuthzTransaction) { approved(r); r.Revoked = true }), func(c *AuthorizationCode) { used(c); late(c); c.Revoked = true })
		request("refused", func(r *AuthzTransaction) { r.Consumed = true })
		request("refused-then-ended", func(r *AuthzTransaction) { r.Consumed, r.Revoked = true, true })
		answer(request("unused", approved), late)
		answer(request("unused-then-ended", approved), func(c *AuthorizationCode) { late(c); c.Revoked = true })
		request("unused-and-gone", approved)
		answer(request("stopped", approved), func(c *AuthorizationCode) { c.Revoked = true })
		request("stopped-early", func(r *AuthzTransaction) { r.Revoked = true })
		request("too-late", func(r *AuthzTransaction) { r.ExpiresAt = now })
		// The time at which these ended tells what came first, also later on.
		request("too-late-then-ended", func(r *AuthzTransaction) {
			r.ExpiresAt, r.Revoked, r.Ended = now.Add(-time.Minute), true, Ending{now, "signin-user", "sign_out"}
		})
		answer(request("ended-in-time", approved), func(c *AuthorizationCode) {
			late(c)
			c.Revoked, c.Ended = true, Ending{now.Add(-time.Second), "signin-admin", "revoked"}
		})
		request("ended-early", func(r *AuthzTransaction) {
			r.ExpiresAt, r.Revoked, r.Ended = now, true, Ending{now.Add(-time.Second), "signin-user", "sign_out"}
		})
		// These asked nobody anything, so they have no request.
		silent := func(name string, age time.Duration) {
			answer(AuthzTransaction{CreatedAt: now.Add(-age), ExpiresAt: now.Add(time.Hour)}, func(c *AuthorizationCode) { c.Hash, c.Consumed = name, true })
		}
		silent("silent", time.Minute)
		silent("silent-before", keptFor+time.Second)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	list := func(opts SignInRequestOptions) []SignInRequest {
		t.Helper()
		opts.KeptFor = keptFor
		opts.Query = "signin-app " + opts.Query // a database has the requests of other tests too
		all := []SignInRequest{}
		for opts.Page = 1; ; opts.Page++ {
			page, err := service.SignInRequests(ctx, admin, opts)
			if err != nil {
				t.Fatal(err)
			}
			if all = append(all, page.Requests...); len(all) == page.Total {
				return all
			}
			if page.Page != opts.Page || len(page.Requests) != page.PageSize {
				t.Fatalf("page %d of %d requests has %d", page.Page, page.Total, len(page.Requests))
			}
		}
	}
	names := map[string]string{activityID("codes", "silent"): "silent"}
	for _, name := range []string{"nobody", "undecided", "approved", "used", "used-then-ended", "refused", "refused-then-ended", "unused", "unused-then-ended", "unused-and-gone", "stopped", "stopped-early", "too-late", "too-late-then-ended", "ended-in-time", "ended-early"} {
		names[activityID("transactions", name)] = name
	}
	outcomes := func(opts SignInRequestOptions) string {
		t.Helper()
		out := []string{}
		for _, r := range list(opts) {
			out = append(out, names[r.ID]+": "+r.Status)
		}
		return strings.Join(out, "\n")
	}
	waiting := "nobody: signing_in\nundecided: approving\napproved: collecting"
	signedIn := "used: signed_in\nused-then-ended: signed_in"
	refused := "refused: refused\nrefused-then-ended: refused"
	unfinished := "unused: uncollected\nunused-then-ended: uncollected\nunused-and-gone: uncollected\nstopped: cancelled\nstopped-early: cancelled\ntoo-late: expired\ntoo-late-then-ended: expired\nended-in-time: cancelled\nended-early: cancelled"
	for _, c := range []struct {
		opts SignInRequestOptions
		want string
	}{
		{SignInRequestOptions{}, strings.Join([]string{waiting, signedIn, refused, unfinished, "silent: signed_in"}, "\n")},
		{SignInRequestOptions{Status: "waiting"}, waiting},
		{SignInRequestOptions{Status: "signed_in"}, signedIn + "\nsilent: signed_in"},
		{SignInRequestOptions{Status: "refused"}, refused},
		{SignInRequestOptions{Status: "unfinished"}, unfinished},
		{SignInRequestOptions{Query: "EXPECTED@ sign-in"}, "nobody: signing_in"},
		{SignInRequestOptions{Query: "signin-user@example.test", Status: "waiting"}, "undecided: approving\napproved: collecting"},
		{SignInRequestOptions{Query: "signin-user-session", Status: "refused"}, refused},
		{SignInRequestOptions{Query: "secret-state"}, ""},
	} {
		if got := outcomes(c.opts); got != c.want {
			t.Fatalf("%+v:\n%s\nwant:\n%s", c.opts, got, c.want)
		}
	}

	byName := map[string]SignInRequest{}
	for _, r := range list(SignInRequestOptions{}) {
		byName[names[r.ID]] = r
	}
	access := activityID("access", "user|"+consentID("signin-user", "signin-app"))
	if r := byName["nobody"]; r.UserID != "" || r.LoginHint != "expected@example.test" || r.ClientName != "Sign-in App" || !slices.Equal(r.Scopes, asked) || len(r.Declined) != 0 ||
		!slices.Equal(r.Prompt, []string{"login"}) || *r.MaxAge != 300 || r.ApprovedAt != nil || !r.WaitsUntil.Equal(r.StartedAt.Add(keptFor)) || r.CodeID != "" || r.SessionID != "" || r.AccessID != "" {
		t.Fatalf("a request that nobody answered: %+v", r)
	}
	if r := byName["approved"]; r.UserName != "Name of signin-user" || !slices.Equal(r.Declined, []string{"profile"}) || !r.ApprovedAt.Equal(r.StartedAt.Add(500*time.Millisecond)) || !r.WaitsUntil.Equal(now.Add(time.Minute)) || r.CodeID != activityID("codes", "approved-code") || r.AccessID != "" {
		t.Fatalf("a request whose code was not used yet: %+v", r)
	}
	if r := byName["used"]; r.WaitsUntil != nil || r.SessionID != "signin-user-session" || r.AccessID != access || r.RedirectURI != "https://app.example.test/callback" {
		t.Fatalf("a request that ended well: %+v", r)
	}
	if r := byName["silent"]; !slices.Equal(r.Prompt, []string{"none"}) || !slices.Equal(r.Scopes, []string{"openid", "email"}) || len(r.Declined) != 0 || r.UserEmail != "signin-user@example.test" || r.AccessID != access {
		t.Fatalf("a sign-in without a request: %+v", r)
	}
	if r := byName["ended-in-time"]; r.Reason != "revoked" || r.EndedBy.Kind != "user" || r.EndedBy.Name != "Name of signin-admin" {
		t.Fatalf("a request that an administrator cancelled: %+v", r)
	}
	if r := byName["ended-early"]; r.Reason != "sign_out" || r.EndedBy.Kind != "self" {
		t.Fatalf("a request that ended with its session: %+v", r)
	}
	for _, name := range []string{"stopped", "used-then-ended", "too-late-then-ended"} {
		if r := byName[name]; r.Reason != "" || r.EndedBy != nil {
			t.Fatalf("a request that was not cancelled, or before that was stored: %+v", r)
		}
	}
	if text := fmt.Sprintf("%+v", byName); strings.Contains(text, "secret-") || strings.Contains(text, "used-code") {
		t.Fatal("a request shows what must stay on the server")
	}

	if _, err := service.SignInRequests(ctx, "signin-user-hash", SignInRequestOptions{KeptFor: keptFor}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("someone who is not an administrator: %v", err)
	}
	var invalid ValidationError
	if _, err := service.SignInRequests(ctx, admin, SignInRequestOptions{Status: "completed", KeptFor: keptFor}); !errors.As(err, &invalid) {
		t.Fatalf("an unknown status: %v", err)
	}
}
