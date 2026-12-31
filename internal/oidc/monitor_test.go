package oidc

import (
	"encoding/json"
	"errors"
	"github.com/prasenjit-net/openid-connect-server/internal/identity"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"time"
)

func TestAdminRevocationBlocksProtocolUse(t *testing.T) {
	for _, kind := range []string{"tokens", "consents"} {
		t.Run(kind, func(t *testing.T) {
			f := newTestFixture(t, "https://rp.example.com/cb")
			code := obtainCode(t, f, "openid profile")
			response := doToken(f, tokenForm(f.clientID, code, f.redirectURI, testPKCEVerifier))
			if response.Code != 200 {
				t.Fatal(response.Body.String())
			}
			var tokens tokenResponse
			if err := json.Unmarshal(response.Body.Bytes(), &tokens); err != nil {
				t.Fatal(err)
			}
			records, err := f.idsvc.Activity(t.Context(), f.adminHash, kind, identity.ActivityOptions{})
			if err != nil || len(records.Records) != 1 {
				t.Fatalf("missing %s record: %+v %v", kind, records, err)
			}
			if kind == "tokens" && records.Records[0].IDTokenExpiresAt == nil {
				t.Fatal("ID token expiry not recorded")
			}
			if err := f.idsvc.RevokeActivity(t.Context(), f.adminHash, kind, records.Records[0].ID); err != nil {
				t.Fatal(err)
			}
			if got := probeUserinfo(f, tokens.AccessToken); got != 401 {
				t.Fatalf("revoked %s still permits access: %d", kind, got)
			}
			if w := doToken(f, tokenForm(f.clientID, code, f.redirectURI, testPKCEVerifier)); w.Code != 400 {
				t.Fatal("code reuse accepted")
			}
		})
	}
}
func TestConsentRevocationCancelsPendingGrantsOnlyForItsClient(t *testing.T) {
	f := newTestFixture(t, "https://rp.example.com/cb")
	code := obtainCode(t, f, "openid")
	id, r := probeTransaction(t, f, "")
	principal := principalFor(t, f, f.adminToken)
	// Another client's token must remain unaffected by this user's consent revocation.
	if err := f.store.Write(t.Context(), func(tx identity.Tx) error {
		tx.SaveAccessToken(identity.AccessToken{Hash: "other-token", ClientID: "other-client", UserID: f.adminID})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	consents, err := f.idsvc.Activity(t.Context(), f.adminHash, "consents", identity.ActivityOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.idsvc.RevokeActivity(t.Context(), f.adminHash, "consents", consents.Records[0].ID); err != nil {
		t.Fatal(err)
	}
	if w := doToken(f, tokenForm(f.clientID, code, f.redirectURI, testPKCEVerifier)); w.Code != 400 {
		t.Fatal("pending code survived consent revocation")
	}
	if result := f.svc.Decide(r, principal, id, true, []string{"openid"}); result.Status != "error" {
		t.Fatal("pending interaction survived consent revocation")
	}
	if err := f.store.Read(t.Context(), func(tx identity.ReadTx) error {
		other, err := tx.AccessToken("other-token")
		if other.Revoked {
			t.Fatal("unrelated client revoked")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	newID, newR := probeTransaction(t, f, "")
	if view := f.svc.Status(newR, principal, newID); view.Status != "consent_required" {
		t.Fatalf("revoked consent reused: %+v", view)
	}
}
func TestAdminCancelsPendingTransactionAndUnusedCode(t *testing.T) {
	f := newTestFixture(t, "https://rp.example.com/cb")
	id, r := probeTransaction(t, f, "")
	rows, err := f.idsvc.Activity(t.Context(), f.adminHash, "transactions", identity.ActivityOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.idsvc.RevokeActivity(t.Context(), f.adminHash, "transactions", rows.Records[0].ID); err != nil {
		t.Fatal(err)
	}
	if out := f.svc.Decide(r, principalFor(t, f, f.adminToken), id, true, []string{"openid"}); out.Status != "error" {
		t.Fatal("revoked transaction issued code")
	}
	code := obtainCode(t, f, "openid")
	codes, err := f.idsvc.Activity(t.Context(), f.adminHash, "codes", identity.ActivityOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.idsvc.RevokeActivity(t.Context(), f.adminHash, "codes", codes.Records[0].ID); err != nil {
		t.Fatal(err)
	}
	if w := doToken(f, tokenForm(f.clientID, code, f.redirectURI, testPKCEVerifier)); w.Code != 400 {
		t.Fatal("revoked unused code exchanged")
	}
	overview, err := f.idsvc.ActivityOverview(t.Context(), f.adminHash)
	if err != nil {
		t.Fatal(err)
	}
	if overview.Counts["codes"].Revoked != 1 || overview.Counts["transactions"].Revoked != 1 || overview.Users != 1 || overview.Clients != 1 {
		t.Fatalf("incorrect overview: %+v", overview)
	}
}

func TestAdminRevocationSerializesWithTokenIssuance(t *testing.T) {
	f := newTestFixture(t, "https://rp.example.com/cb")
	code := obtainCode(t, f, "openid")
	rows, err := f.idsvc.Activity(t.Context(), f.adminHash, "codes", identity.ActivityOptions{})
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	revoked := make(chan error, 1)
	issued := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		<-start
		revoked <- f.idsvc.RevokeActivity(t.Context(), f.adminHash, "codes", rows.Records[0].ID)
	}()
	go func() { <-start; issued <- doToken(f, tokenForm(f.clientID, code, f.redirectURI, testPKCEVerifier)) }()
	close(start)
	revokeErr := <-revoked
	response := <-issued
	if response.Code == 200 {
		var token tokenResponse
		if err := json.Unmarshal(response.Body.Bytes(), &token); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(revokeErr, identity.ErrActivityNotActive) {
			t.Fatalf("consumed code revocation should be rejected: %v", revokeErr)
		}
		if probeUserinfo(f, token.AccessToken) != 200 {
			t.Fatal("rejected code revocation modified issued token")
		}
	} else if response.Code != 400 || revokeErr != nil {
		t.Fatalf("unexpected exchange/revocation result: %d %v", response.Code, revokeErr)
	}
}

func TestRequestHistoryTellsRefusalFromApproval(t *testing.T) {
	f := newTestFixture(t, "https://rp.example.com/cb")
	principal := principalFor(t, f, f.adminToken)
	statuses := func(filter string) []string {
		t.Helper()
		list, err := f.idsvc.Activity(t.Context(), f.adminHash, "transactions", identity.ActivityOptions{Status: filter})
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, r := range list.Records {
			out = append(out, r.Status)
		}
		return out
	}
	now := time.Now()
	for i, answer := range []string{"refuse", "approve", "approved before"} {
		f.svc.Now = func() time.Time { return now.Add(time.Duration(i) * time.Second) }
		id, r := probeTransaction(t, f, "")
		view := TransactionView{}
		if answer == "approved before" {
			view = f.svc.Status(r, principal, id)
		} else {
			view = f.svc.Decide(r, principal, id, answer == "approve", []string{"openid", "profile"})
		}
		if view.Status != "complete" {
			t.Fatalf("%s: %+v", answer, view)
		}
	}
	want := []string{"completed", "completed", "refused"} // newest first
	if got := statuses(""); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := statuses("refused"); !slices.Equal(got, []string{"refused"}) {
		t.Fatalf("filtered by refused: %v", got)
	}
	overview, err := f.idsvc.ActivityOverview(t.Context(), f.adminHash)
	if err != nil {
		t.Fatal(err)
	}
	if c := overview.Counts["transactions"]; c.Total != 3 || c.Completed != 2 || c.Refused != 1 {
		t.Fatalf("overview: %+v", c)
	}
	// An earlier version removed codes that no app collected after a minute, but
	// the answer stays.
	if err := f.store.Write(t.Context(), func(tx identity.Tx) error {
		for _, c := range tx.ListAuthorizationCodes() {
			c.RetainUntil = time.Time{}
			tx.SaveAuthorizationCode(c)
		}
		tx.PruneOIDCState(now.Add(2 * time.Minute))
		if codes := tx.ListAuthorizationCodes(); len(codes) != 0 {
			t.Errorf("codes left: %d", len(codes))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := statuses(""); !slices.Equal(got, want) {
		t.Fatalf("without codes: got %v, want %v", got, want)
	}
	// Requests stored by an earlier version say nothing about the approval.
	if err := f.store.Write(t.Context(), func(tx identity.Tx) error {
		tx.SaveAuthzTransaction(identity.AuthzTransaction{ID: "old", ClientID: f.clientID, UserID: f.adminID, Consumed: true, CreatedAt: now.Add(time.Minute), ExpiresAt: now.Add(time.Hour)})
		tx.SaveAuthorizationCode(identity.AuthorizationCode{Hash: "old-code", TransactionID: "old", ClientID: f.clientID, UserID: f.adminID, Consumed: true, CreatedAt: now, ExpiresAt: now.Add(time.Hour)})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := statuses("")[0]; got != "completed" {
		t.Fatalf("an old approved request is %s", got)
	}
}

func TestRevocationPreviewNamesTheRefreshTokenThatStays(t *testing.T) {
	f := newTestFixture(t, "https://rp.example/cb")
	enableRefresh(t, f)
	tokens := responseToken(t, doToken(f, tokenForm(f.clientID, offlineCode(t, f), f.redirectURI, testPKCEVerifier)))
	list, err := f.idsvc.Activity(t.Context(), f.adminHash, "tokens", identity.ActivityOptions{})
	if err != nil || len(list.Records) != 1 {
		t.Fatalf("tokens: %+v %v", list, err)
	}
	preview, err := f.idsvc.PreviewRevocation(t.Context(), f.adminHash, "tokens", list.Records[0].ID)
	if err != nil || len(preview.Ends) != 1 || preview.RenewedBy == nil {
		t.Fatalf("preview: %+v %v", preview, err)
	}
	if err := f.idsvc.RevokeActivity(t.Context(), f.adminHash, "tokens", list.Records[0].ID); err != nil {
		t.Fatal(err)
	}
	// The warning is true: the app has working access again.
	next := responseToken(t, doToken(f, url.Values{"client_id": {f.clientID}, "grant_type": {"refresh_token"}, "refresh_token": {tokens.RefreshToken}}))
	if userInfoStatus(f, tokens.AccessToken) != 401 || userInfoStatus(f, next.AccessToken) != 200 {
		t.Fatal("a refresh token did not replace the revoked access token")
	}
	// It is still the refresh token that the warning named, now renewed once.
	refresh := preview.RenewedBy.ID
	if list, err = f.idsvc.Activity(t.Context(), f.adminHash, "refresh", identity.ActivityOptions{}); err != nil || len(list.Records) != 1 || list.Records[0].ID != refresh || list.Records[0].Renewed != 1 || list.Records[0].RenewedAt == nil {
		t.Fatalf("refresh tokens: %+v %v", list, err)
	}
	if preview, err = f.idsvc.PreviewRevocation(t.Context(), f.adminHash, "refresh", refresh); err != nil || preview.RenewedBy != nil {
		t.Fatalf("preview of the refresh token: %+v %v", preview, err)
	}
	if err := f.idsvc.RevokeActivity(t.Context(), f.adminHash, "refresh", refresh); err != nil {
		t.Fatal(err)
	}
	if userInfoStatus(f, next.AccessToken) != 401 {
		t.Fatal("the access token outlived its refresh token")
	}
	expectOAuth(t, doToken(f, url.Values{"client_id": {f.clientID}, "grant_type": {"refresh_token"}, "refresh_token": {next.RefreshToken}}), 400, "invalid_grant")
}

// Requests, codes and tokens are removed at different times. As long as there
// is a request, it must say whether the app used the answer.
func TestSignInRequestsKeepTheirOutcome(t *testing.T) {
	f := newTestFixture(t, "https://rp.example.com/cb")
	f.svc.Config.AccessTokenTTL = time.Minute // tokens end long before the request does
	exchange := func(code string) {
		t.Helper()
		if w := doToken(f, tokenForm(f.clientID, code, f.redirectURI, testPKCEVerifier)); w.Code != 200 {
			t.Fatal(w.Body.String())
		}
	}
	silent := func() string {
		t.Helper()
		params := baseAuthorizeParams(f.clientID, f.redirectURI)
		params.Set("prompt", "none")
		loc, err := url.Parse(doAuthorize(f, params, f.adminToken).Header().Get("Location"))
		if err != nil || loc.Query().Get("code") == "" {
			t.Fatalf("no silent sign-in: %v %v", loc, err)
		}
		return loc.Query().Get("code")
	}
	list := func() []string {
		t.Helper()
		page, err := f.idsvc.SignInRequests(t.Context(), f.adminHash, identity.SignInRequestOptions{KeptFor: f.svc.Config.TransactionTTL})
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, r := range page.Requests {
			if slices.Contains(r.Prompt, "none") {
				r.Status += " silently"
			}
			out = append(out, r.Status)
		}
		slices.Sort(out)
		return out
	}

	exchange(obtainCode(t, f, "openid profile"))
	exchange(silent())
	id, r := probeTransaction(t, f, "consent")
	if view := f.svc.Decide(r, principalFor(t, f, f.adminToken), id, false, nil); view.Status != "complete" {
		t.Fatalf("refusal: %+v", view)
	}
	f.svc.Config.CodeTTL = time.Nanosecond // the app is too slow for these
	obtainCode(t, f, "openid profile")
	silent()

	want := []string{"refused", "signed_in", "signed_in silently", "uncollected", "uncollected silently"}
	if got := list(); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for _, cleanup := range []struct {
		after time.Duration
		want  []string
	}{{5 * time.Minute, want}, {11 * time.Minute, []string{}}} {
		if err := f.store.Write(t.Context(), func(tx identity.Tx) error {
			tx.PruneOIDCState(time.Now().Add(cleanup.after))
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if got := list(); !slices.Equal(got, cleanup.want) {
			t.Fatalf("cleaned up after %v: got %v, want %v", cleanup.after, got, cleanup.want)
		}
	}
}
