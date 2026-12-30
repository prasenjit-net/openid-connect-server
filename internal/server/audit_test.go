package server

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/prasenjit-net/openid-connect-server/internal/config"
	"github.com/prasenjit-net/openid-connect-server/internal/identity"
	"github.com/prasenjit-net/openid-connect-server/internal/version"
)

func TestAuditEntriesHoldTheRequestOriginAndExpire(t *testing.T) {
	cfg := config.Default()
	cfg.Storage.DataDir = t.TempDir()
	store, err := identity.NewFileStore(cfg.Storage.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	app, err := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), version.Current(), Options{Store: store, UIFS: fstest.MapFS{}})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(`{"email":"nobody@example.com","password":"wrong"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-Id", "from-proxy")
	req.RemoteAddr = "[2001:db8::1]:4321"
	app.Handler().ServeHTTP(httptest.NewRecorder(), req)
	entries := func() []identity.AuditEntry {
		t.Helper()
		var out []identity.AuditEntry
		if err := store.Read(t.Context(), func(tx identity.ReadTx) error {
			var err error
			out, err = tx.AuditEntries(identity.AuditFilter{}, 0, 10)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := entries(); len(got) != 1 || got[0].Address != "2001:db8::1" || got[0].RequestID != "from-proxy" || strings.Contains(got[0].Actor.Name, "nobody") {
		t.Fatalf("unexpected entry: %+v", got)
	}
	if err := store.Write(t.Context(), func(tx identity.Tx) error {
		identity.Audit(t.Context(), tx, time.Now().Add(-cfg.Audit.Retention-time.Hour), identity.AuditEntry{Action: identity.AuditSignIn, Detail: "expired"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go app.RunBackground(ctx)
	for deadline := time.Now().Add(5 * time.Second); len(entries()) != 1; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("expired entry was not deleted")
		}
	}
	if entries()[0].Detail == "expired" {
		t.Fatal("cleanup deleted the wrong entry")
	}
}
