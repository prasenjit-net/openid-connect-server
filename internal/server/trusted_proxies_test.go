package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/prasenjit-net/openid-connect-server/internal/identity"
	"github.com/prasenjit-net/openid-connect-server/internal/version"
)

func TestLimitsAndAuditUseTheForwardedAddress(t *testing.T) {
	const proxy, stranger = "10.0.0.1", "203.0.113.200"
	start := func(t *testing.T, proxies ...string) (*App, func(method, path, remote, client, body string) int) {
		cfg := provisionedOIDCConfig(t)
		cfg.Server.TrustedProxies = proxies
		app, err := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), version.Current(), Options{UIFS: fstest.MapFS{}})
		if err != nil {
			t.Fatal(err)
		}
		handler := app.Handler()
		return app, func(method, path, remote, client, body string) int {
			r := httptest.NewRequest(method, path, strings.NewReader(body))
			r.RemoteAddr = remote + ":1234"
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-Forwarded-For", client)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			return w.Code
		}
	}
	const wrong = `{"email":"nobody@example.com","password":"wrong"}`
	for _, test := range []struct {
		name     string
		proxies  []string
		remote   string
		separate bool
	}{
		{"trusted proxy", []string{"10.0.0.0/8"}, proxy, true},
		{"untrusted connection", []string{"10.0.0.0/8"}, stranger, false},
		{"no proxies configured", nil, proxy, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			app, send := start(t, test.proxies...)
			address := test.remote
			if test.separate {
				address = "198.51.100.1"
			}
			service, err := identity.NewService(app.oidc.Store, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			const email, password = "admin@example.com", "correct horse battery staple"
			if _, err := service.Bootstrap(t.Context(), "Admin", email, password); err != nil {
				t.Fatal(err)
			}
			if code := send("POST", "/api/auth/login", test.remote, "198.51.100.1", `{"email":"`+email+`","password":"`+password+`"}`); code != 200 {
				t.Fatalf("not signed in: %d", code)
			}
			want := http.StatusTooManyRequests
			if test.separate {
				want = http.StatusUnauthorized
			}
			for range 5 {
				if code := send("POST", "/api/auth/login", test.remote, "198.51.100.1", wrong); code != 401 {
					t.Fatalf("unexpected %d", code)
				}
			}
			if code := send("POST", "/api/auth/login", test.remote, "198.51.100.1", wrong); code != 429 {
				t.Fatalf("sign-in was not limited: %d", code)
			}
			if code := send("POST", "/api/auth/login", test.remote, "198.51.100.2", wrong); code != want {
				t.Fatalf("another client's sign-in: got %d, want %d", code, want)
			}

			for range 240 {
				send("GET", "/authorize", test.remote, "198.51.100.1", "")
			}
			if code := send("GET", "/authorize", test.remote, "198.51.100.1", ""); code != 429 {
				t.Fatalf("protocol requests were not limited: %d", code)
			}
			if code := send("GET", "/authorize", test.remote, "198.51.100.2", ""); (code != 429) != test.separate {
				t.Fatalf("another client's protocol request: %d", code)
			}

			found := false
			if err := app.oidc.Store.Read(t.Context(), func(tx identity.ReadTx) error {
				if sessions := tx.ListSessions(); len(sessions) != 1 || sessions[0].Address != address {
					t.Errorf("want a session from %s: %+v", address, sessions)
				}
				entries, err := tx.AuditEntries(identity.AuditFilter{}, 0, 100)
				for _, entry := range entries {
					found = found || entry.Address == address
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if !found {
				t.Fatalf("no audit entry from %s", address)
			}
		})
	}
}
