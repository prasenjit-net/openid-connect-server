package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/prasenjit-net/openid-connect-server/internal/config"
	"github.com/prasenjit-net/openid-connect-server/internal/identity"
	"github.com/prasenjit-net/openid-connect-server/internal/oidc"
	"github.com/prasenjit-net/openid-connect-server/internal/version"
)

const setupPassword = "a private admin password"

type fakeSettings struct {
	writable bool
	saved    *config.InitProjectOptions
	undone   bool
}

func (f *fakeSettings) Writable() bool { return f.writable }
func (f *fakeSettings) Save(cfg config.Config, options config.InitProjectOptions) (config.Config, func(), error) {
	f.saved = &options
	cfg.OIDC.Enabled = options.EnablesOIDC()
	cfg.OIDC.Issuer = cfg.App.URL
	cfg.OAuth.RefreshTokensEnabled = *options.RefreshTokensEnabled
	return cfg, func() { f.undone = true }, nil
}

type setupRig struct {
	*Setup
	store    identity.Store
	settings *fakeSettings
	started  []*App
}

func newSetupRig(t *testing.T, oidcEnabled bool) *setupRig {
	t.Helper()
	cfg := config.Default()
	cfg.Storage.DataDir = t.TempDir()
	cfg.OIDC.Enabled = oidcEnabled
	cfg.OIDC.Issuer = cfg.App.URL
	store, err := identity.NewFileStore(cfg.Storage.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	rig := &setupRig{store: store, settings: &fakeSettings{}}
	options := Options{Store: store, UIFS: fstest.MapFS{"ui/dist/index.html": {Data: []byte("SPA")}}}
	rig.Setup, err = NewSetup(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), version.Current(), options, rig.settings, func(app *App) { rig.started = append(rig.started, app) })
	if err != nil {
		t.Fatal(err)
	}
	return rig
}
func (rig *setupRig) send(method, path string, body any) *httptest.ResponseRecorder {
	data, _ := json.Marshal(body)
	r := httptest.NewRequest(method, path, bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	rig.ServeHTTP(w, r)
	return w
}
func (rig *setupRig) input(changes map[string]any) map[string]any {
	in := map[string]any{"code": rig.code, "name": "Admin", "email": "admin@example.com", "password": setupPassword}
	for key, value := range changes {
		in[key] = value
	}
	return in
}
func (rig *setupRig) expect(t *testing.T, method, path string, body any, want int) *httptest.ResponseRecorder {
	t.Helper()
	w := rig.send(method, path, body)
	if w.Code != want {
		t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, want, w.Body)
	}
	return w
}

func TestSetupFromTheBrowser(t *testing.T) {
	for _, oidcEnabled := range []bool{false, true} {
		rig := newSetupRig(t, oidcEnabled)
		for _, path := range []string{"/api/auth/session", "/api/unknown", "/api/public/health", "/jwks", "/.well-known/openid-configuration", "/authorize", "/token/x"} {
			rig.expect(t, "GET", path, nil, 503)
		}
		rig.expect(t, "POST", "/api/auth/login", nil, 503)
		rig.expect(t, "GET", "/livez", nil, 200)
		if body := rig.expect(t, "GET", "/users", nil, 200).Body.String(); body != "SPA" {
			t.Fatalf("no setup page: %q", body)
		}
		if body := rig.expect(t, "GET", "/api/public/config", nil, 200).Body.String(); !strings.Contains(body, `"setup"`) || strings.Contains(body, rig.code) {
			t.Fatalf("unexpected config: %s", body)
		}

		rig.expect(t, "POST", "/api/setup", rig.input(nil), 204)
		if len(rig.started) != 1 {
			t.Fatalf("started %d times", len(rig.started))
		}
		rig.expect(t, "POST", "/api/auth/login", map[string]string{"email": "admin@example.com", "password": setupPassword}, 200)
		want := 404
		if oidcEnabled {
			want = 200
		}
		rig.expect(t, "GET", "/jwks", nil, want)
		if body := rig.expect(t, "GET", "/api/public/config", nil, 200).Body.String(); strings.Contains(body, `"setup"`) {
			t.Fatalf("still in setup: %s", body)
		}
		rig.expect(t, "POST", "/api/setup", rig.input(map[string]any{"email": "second@example.com"}), 404)
		if err := rig.store.Read(t.Context(), func(tx identity.ReadTx) error {
			entries, err := tx.AuditEntries(identity.AuditFilter{}, 0, 10)
			for _, entry := range entries {
				if entry.Action == identity.AuditUserCreate && entry.Actor.Name != "Browser setup" {
					t.Errorf("unexpected actor %+v", entry.Actor)
				}
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSetupNeedsTheCode(t *testing.T) {
	rig := newSetupRig(t, false)
	for _, code := range []string{"", "wrong", rig.code[:19], rig.code + "A", rig.code[1:]} {
		rig.expect(t, "POST", "/api/setup", rig.input(map[string]any{"code": code}), 403)
	}
	if rig.expect(t, "POST", "/api/setup", rig.input(nil), 429).Header().Get("Retry-After") == "" {
		t.Fatal("missing Retry-After")
	}
	if needed, err := NeedsSetup(t.Context(), rig.store); err != nil || !needed {
		t.Fatal("a user was created", err)
	}
	rig = newSetupRig(t, false)
	rig.expect(t, "POST", "/api/setup", rig.input(map[string]any{"code": " " + strings.ToLower(strings.ReplaceAll(rig.code, "-", " "))}), 204)
}

func TestSetupRefusesOtherOrigins(t *testing.T) {
	rig := newSetupRig(t, false)
	data, _ := json.Marshal(rig.input(nil))
	r := httptest.NewRequest("POST", "/api/setup", bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	rig.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("unexpected %d", w.Code)
	}
}

func TestSetupHappensOnce(t *testing.T) {
	rig := newSetupRig(t, true)
	codes := make([]int, 4)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = rig.send("POST", "/api/setup", rig.input(map[string]any{"email": string(rune('a'+i)) + "@example.com"})).Code
		}()
	}
	wg.Wait()
	succeeded := 0
	for _, code := range codes {
		if code == 204 {
			succeeded++
		} else if code != 409 && code != 404 {
			t.Errorf("unexpected %d", code)
		}
	}
	if succeeded != 1 || len(rig.started) != 1 {
		t.Fatalf("%d succeeded, started %d times", succeeded, len(rig.started))
	}
}

func TestSetupCanBeRetried(t *testing.T) {
	rig := newSetupRig(t, true)
	rig.settings.writable = true
	settings := map[string]any{"settings": map[string]any{"oidc": true, "refreshTokens": true}}
	rig.expect(t, "POST", "/api/setup", rig.input(map[string]any{"password": "short"}), 400)
	rig.expect(t, "POST", "/api/setup", rig.input(map[string]any{"email": "not an address"}), 400)

	// A file where the key directory belongs makes creating the key fail.
	keys := filepath.Join(rig.cfg.Storage.DataDir, "signing-keys")
	if err := os.WriteFile(keys, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	rig.expect(t, "POST", "/api/setup", rig.input(settings), 500)
	if needed, err := NeedsSetup(t.Context(), rig.store); err != nil || !needed || !rig.settings.undone || len(rig.started) != 0 {
		t.Fatalf("a failure left changes behind: %v, %+v", err, rig.settings)
	}
	if err := os.Remove(keys); err != nil {
		t.Fatal(err)
	}
	rig.settings.undone = false
	rig.expect(t, "POST", "/api/setup", rig.input(settings), 204)
	if rig.settings.undone || !*rig.settings.saved.RefreshTokensEnabled {
		t.Fatalf("settings were not kept: %+v", rig.settings)
	}
	rig.expect(t, "GET", "/jwks", nil, 200)
}

func TestSetupSettings(t *testing.T) {
	rig := newSetupRig(t, false)
	with := func(settings map[string]any) map[string]any {
		return rig.input(map[string]any{"settings": settings})
	}
	rig.expect(t, "POST", "/api/setup", with(map[string]any{"oidc": true}), 400) // cannot be saved
	rig.settings.writable = true
	for _, bad := range []map[string]any{
		{"registration": true},
		{"oidc": true, "audience": "https://api.example.com"},
		{"oidc": true, "scopes": []string{"read"}},
		{"oidc": true, "audience": "http://api.example.com", "scopes": []string{"read"}},
		{"oidc": true, "audience": "https://api.example.com", "scopes": []string{"openid"}},
	} {
		rig.expect(t, "POST", "/api/setup", with(bad), 400)
	}
	rig.expect(t, "POST", "/api/setup", with(map[string]any{"oidc": true, "audience": "https://api.example.com", "scopes": []string{"read"}}), 204)
	rig.expect(t, "GET", "/jwks", nil, 200)
	if err := rig.store.Read(t.Context(), func(tx identity.ReadTx) error {
		if got := tx.OAuthResources(); len(got) != 1 || !got[0].Enabled || got[0].Audience != "https://api.example.com" {
			t.Errorf("unexpected resources %+v", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSetupFinishedElsewhere(t *testing.T) {
	rig := newSetupRig(t, true)
	if done, err := rig.startIfSetUp(t.Context()); done || err != nil {
		t.Fatalf("started without users: %v", err)
	}
	service, err := identity.NewService(rig.store, rig.cfg.Auth.SessionTTL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Bootstrap(t.Context(), "Admin", "admin@example.com", setupPassword); err != nil {
		t.Fatal(err)
	}
	// The administrator exists, but not yet the signing key.
	rig.expect(t, "POST", "/api/setup", rig.input(map[string]any{"email": "second@example.com"}), 409)
	if done, err := rig.startIfSetUp(t.Context()); done || err == nil {
		t.Fatal("started without a signing key")
	}
	if _, err := oidc.EnsureSigningKey(t.Context(), service, rig.cfg.Storage.DataDir, identity.AuditCommandLine()); err != nil {
		t.Fatal(err)
	}
	if done, err := rig.startIfSetUp(t.Context()); !done || err != nil {
		t.Fatalf("did not start: %v", err)
	}
	rig.expect(t, "GET", "/jwks", nil, http.StatusOK)
	if done, err := rig.startIfSetUp(t.Context()); !done || err != nil || len(rig.started) != 1 {
		t.Fatal("started twice")
	}
}

func TestSetupCodeIsLoggedAtEveryLevel(t *testing.T) {
	for _, level := range []slog.Level{slog.LevelDebug, slog.LevelError} {
		rig := newSetupRig(t, false)
		var log bytes.Buffer
		rig.logger = slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: level}))
		rig.LogCode()
		if !strings.Contains(log.String(), "setup_code="+rig.code) {
			t.Errorf("%s: code not logged: %s", level, log.String())
		}
	}
}
