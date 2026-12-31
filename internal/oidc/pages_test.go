package oidc

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/prasenjit-net/openid-connect-server/internal/identity"
)

func TestAuthorizeErrorPageNeverRepeatsTheRequest(t *testing.T) {
	f := newTestFixture(t, "https://rp.example.com/cb")
	f.svc.Config.AppName, f.svc.Config.Theme = "Acme <ID>", "cobalt"
	body := doAuthorize(f, baseAuthorizeParams("untrusted-client-name", f.redirectURI), "").Body.String()
	for _, want := range []string{"<title>This sign-in request cannot be completed</title>", "This client is not registered.", "Acme &lt;ID&gt;", `class="cover broken"`, `data-palette="cobalt"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in %s", want, body)
		}
	}
	if strings.Contains(body, "untrusted-client-name") {
		t.Error("the page repeats an unverified client ID")
	}
}

func TestAuthorizeErrorPageHidesTheHostname(t *testing.T) {
	f := newTestFixture(t, "https://rp.example.com/cb")
	req := httptest.NewRequest("GET", "/authorize?client_id=unknown", nil)
	req = req.WithContext(context.WithValue(req.Context(), middleware.RequestIDKey, "internal-host.local/abc-000001"))
	rec := httptest.NewRecorder()
	f.svc.AuthorizeHandler(rec, req)
	if body := rec.Body.String(); !strings.Contains(body, "<code>abc-000001</code>") || strings.Contains(body, "internal-host") {
		t.Fatal(body)
	}
}

func TestSignOutPageListsConnectedApps(t *testing.T) {
	f := newTestFixture(t, "https://rp.example/callback")
	p := principalFor(t, f, f.adminToken)
	client := func(id, name, key string) identity.ClientRecord {
		metadata := identity.ClientMetadata{}
		metadata["client_name"], _ = json.Marshal(name)
		if key != "" {
			metadata[key], _ = json.Marshal("https://" + id + ".example/logout")
		}
		return identity.ClientRecord{ID: id, Metadata: metadata, UpdatedAt: time.Now()}
	}
	err := f.store.Write(t.Context(), func(tx identity.Tx) error {
		tx.SaveClient(client("wiki", "Wiki <b>", "backchannel_logout_uri"))
		tx.SaveClient(client("notes", "Notes", "frontchannel_logout_uri"))
		tx.SaveClient(client("legacy", "Legacy", ""))
		tx.SaveClient(client("elsewhere", "Elsewhere", ""))
		for _, id := range []string{"wiki", "notes", "legacy"} {
			tx.SaveAppSession(identity.AppSession{ID: "s-" + id, OPSessionID: p.Session.ID, ClientID: id, UserID: f.adminID})
		}
		tx.SaveAppSession(identity.AppSession{ID: "s-elsewhere", OPSessionID: "another-session", ClientID: "elsewhere", UserID: f.adminID})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	prepare := httptest.NewRecorder()
	path, err := f.svc.PrepareLogout(prepare, httptest.NewRequest("POST", "/api/auth/logout/prepare", nil), p, false)
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	router.Get("/logout/interaction/{id}", f.svc.LogoutInteractionHandler)
	show := func() string {
		t.Helper()
		req := httptest.NewRequest("GET", path, nil)
		for _, c := range prepare.Result().Cookies() {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatal(rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	check := func(body string, want ...string) {
		t.Helper()
		for _, text := range want {
			if !strings.Contains(body, text) {
				t.Errorf("missing %q in %s", text, body)
			}
		}
		if strings.Contains(body, "Elsewhere") {
			t.Error("lists an app of another session")
		}
	}
	check(show(), "<b>Wiki &lt;b&gt;</b><span>This server tells it directly.",
		"<b>Notes</b><span>Asked through this browser.", `<b>Legacy</b><span class="warn">Has no way to be told.`)

	err = f.store.Write(t.Context(), func(tx identity.Tx) error {
		tx.EndSession(p.Session.ID, f.adminID, "test", time.Now())
		for _, d := range tx.ListLogoutDeliveries() {
			if d.ClientID == "wiki" {
				d.Status = "acknowledged"
				tx.SaveLogoutDelivery(d)
			}
		}
		v, e := tx.LogoutInteraction(strings.TrimPrefix(path, "/logout/interaction/"))
		if e != nil {
			return e
		}
		v.Completed = true
		tx.SaveLogoutInteraction(v)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	check(show(), `<b>Wiki &lt;b&gt;</b><span class="ok">Confirmed`, "<b>Notes</b><span>Asked through this browser. It cannot confirm.", `<b>Legacy</b><span class="warn">Has no way to be told. Sign out`)
}

func TestExpiredSignOutShowsAPage(t *testing.T) {
	f := newTestFixture(t, "https://rp.example/callback")
	router := chi.NewRouter()
	router.Get("/logout/interaction/{id}", f.svc.LogoutInteractionHandler)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("GET", "/logout/interaction/gone", nil))
	if rec.Code != 400 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") || !strings.Contains(rec.Body.String(), "has expired") {
		t.Fatal(rec.Code, rec.Header(), rec.Body.String())
	}
}

func TestConsentNamesTheClientAndHowItWasAdded(t *testing.T) {
	f := newTestFixture(t, "https://rp.example.com/cb")
	p := principalFor(t, f, f.adminToken)
	for _, origin := range []string{"", "dynamic"} {
		if err := f.store.Write(t.Context(), func(tx identity.Tx) error {
			c, e := tx.Client(f.clientID)
			c.Origin = origin
			tx.SaveClient(c)
			return e
		}); err != nil {
			t.Fatal(err)
		}
		txn, binding := startTransaction(t, f, f.adminToken)
		view := f.svc.Status(statusRequest(f, f.adminToken, binding), p, txn)
		if view.Status != "consent_required" || view.ClientID != f.clientID || view.SelfRegistered != (origin == "dynamic") {
			t.Fatalf("origin %q: %+v", origin, view)
		}
	}
}
