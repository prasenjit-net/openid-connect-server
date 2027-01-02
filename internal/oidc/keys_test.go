package oidc

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/prasenjit-net/openid-connect-server/internal/identity"
)

func loadedKeyStore(t *testing.T, dir string) *KeyStore {
	t.Helper()
	ks, err := NewFileKeyStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ks.Provision(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := ks.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	return ks
}

func publishedKey(ks *KeyStore, kid string) []jose.JSONWebKey {
	set := ks.PublicJWKS()
	return set.Key(kid)
}

// signers returns the keys that sign ID tokens and logout tokens now.
func signers(t *testing.T, ks *KeyStore) (id, logout string) {
	t.Helper()
	kid := func(raw string, err error) string {
		if err != nil {
			t.Fatal(err)
		}
		token, err := jwt.ParseSigned(raw, []jose.SignatureAlgorithm{jose.RS256})
		if err != nil {
			t.Fatal(err)
		}
		published := publishedKey(ks, token.Headers[0].KeyID)
		if len(published) != 1 || token.Claims(published[0].Key, &jwt.Claims{}) != nil {
			t.Fatal("the signature does not match a published key")
		}
		return token.Headers[0].KeyID
	}
	return kid(ks.Sign(jwt.Claims{Subject: "user"})), kid(ks.signLogoutTokenAt(time.Now(), jwt.Claims{Subject: "user"}))
}

func TestPurposesAreIndependent(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	ks := loadedKeyStore(t, dir)
	first := ks.ActiveKID()
	spare, err := ks.Create(ctx, "Spare")
	if err != nil {
		t.Fatal(err)
	}
	if id, logout := signers(t, ks); id != first || logout != first {
		t.Fatal("a new key was used without being assigned")
	}
	if len(publishedKey(ks, spare.KID)) != 1 {
		t.Fatal("a new key is not published")
	}
	if _, err := ks.Assign(ctx, spare.KID, PurposeIDToken); err != nil {
		t.Fatal(err)
	}
	if id, logout := signers(t, ks); id != spare.KID || logout != first {
		t.Fatalf("got %s and %s", id, logout)
	}
	if _, err := ks.Delete(ctx, first); !errors.Is(err, identity.ErrKeyInUse) {
		t.Fatalf("deleted the key for logout tokens: %v", err)
	}
	// It survives a restart, and the command line replaces both.
	if id, logout := signers(t, loadedKeyStore(t, dir)); id != spare.KID || logout != first {
		t.Fatalf("after a restart: %s and %s", id, logout)
	}
	rotated, err := ks.Rotate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if id, logout := signers(t, ks); id != rotated.KID || logout != rotated.KID {
		t.Fatalf("got %s and %s", id, logout)
	}
	if _, err := ks.Delete(ctx, first); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, first)); !os.IsNotExist(err) {
		t.Fatalf("the private key is still there: %v", err)
	}
	if len(publishedKey(ks, first)) != 0 {
		t.Fatal("a deleted key is still published")
	}
	// Going back to a retired key is possible.
	if _, err := ks.Assign(ctx, spare.KID, Purposes...); err != nil {
		t.Fatal(err)
	}
	list, err := ks.List()
	if err != nil || len(list) != 2 {
		t.Fatalf("got %+v, %v", list, err)
	}
	for _, key := range list {
		if inUse := key.KID == spare.KID; key.Retired == inUse || (key.RetiredAt == nil) != inUse || (len(key.Purposes) == 2) != inUse {
			t.Fatalf("unexpected state: %+v", key.KeyRecord)
		}
	}
}

func TestRunningServerPicksUpChanges(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	server := loadedKeyStore(t, dir)
	other := loadedKeyStore(t, dir)
	var failures int
	server.OnReloadError = func(error) { failures++ }
	record, err := other.Rotate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if id, logout := signers(t, server); id != record.KID || logout != record.KID {
		t.Fatal("the running server still uses the old key")
	}

	// A broken change must not stop it, nor be retried for every token.
	path := filepath.Join(dir, "manifest.json")
	if err := os.Rename(path, path+".good"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, err := server.Sign(jwt.Claims{Subject: "user"}); err != nil {
			t.Fatal(err)
		}
	}
	if failures != 1 {
		t.Fatalf("reported %d failures, want 1", failures)
	}
}

func TestExpiredKeyCannotBeAssigned(t *testing.T) {
	ks := loadedKeyStore(t, t.TempDir())
	old, err := generateSigningKey(time.Now().Add(-400 * 24 * time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := ks.stageAndCommitKey(old); err != nil {
		t.Fatal(err)
	}
	m, err := ks.readManifest()
	if err != nil {
		t.Fatal(err)
	}
	m.Keys = append(m.Keys, old.record)
	if err := ks.writeManifest(m); err != nil {
		t.Fatal(err)
	}
	var invalid identity.ValidationError
	if _, err := ks.Assign(t.Context(), old.record.KID, PurposeIDToken); !errors.As(err, &invalid) {
		t.Fatalf("got %v", err)
	}
}
