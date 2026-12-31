package identity

import (
	"context"
	"testing"
	"time"
)

func TestKnownBrowser(t *testing.T) {
	ctx := context.Background()
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(store, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	const email, password = "admin@example.com", "correct horse battery staple"
	if _, err := service.Bootstrap(ctx, "Admin", email, password); err != nil {
		t.Fatal(err)
	}
	result, err := service.Login(ctx, email, password, "")
	if err != nil {
		t.Fatal(err)
	}
	check := func(email, token string, want bool) {
		t.Helper()
		got, err := service.KnownBrowser(ctx, email, token)
		if err != nil || got != want {
			t.Fatalf("KnownBrowser = %v, %v; want %v", got, err, want)
		}
	}
	check(" ADMIN@example.com", result.KnownBrowser, true)
	check("nobody@example.com", result.KnownBrowser, false)
	for _, bad := range []string{"", "a.b.c", "a.9999999999.c", result.KnownBrowser + "x", "x" + result.KnownBrowser} {
		check(email, bad, false)
	}
	service.now = func() time.Time { return time.Now().Add(KnownBrowserTTL + time.Second) }
	check(email, result.KnownBrowser, false)
	service.now = time.Now
	if err := service.ChangePassword(ctx, result.Session.Hash, password, "a different long password"); err != nil {
		t.Fatal(err)
	}
	check(email, result.KnownBrowser, false)
}
