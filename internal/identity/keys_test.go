package identity

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// checkClientSecretKeys rotates the key of a store, and checks one client
// that has a secret. It works on every backend.
func checkClientSecretKeys(t *testing.T, store Store, clientID, secret string) {
	t.Helper()
	ctx := t.Context()
	files, err := secretKeysOf(store)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	before := clientOf(t, store, clientID)
	if before.Secret != secret {
		t.Fatalf("secret changed in storage")
	}
	next, err := files.create(ctx, "Next", true, now)
	if err != nil {
		t.Fatal(err)
	}
	old := secretKeyCounts(t, store)
	total := 0
	for _, n := range old {
		total += n
	}
	if old[next.ID] != 0 {
		t.Fatalf("encrypted with the new key too early: %v", old)
	}
	rewrite := func() (count int) {
		if err := store.Write(ctx, func(tx Tx) error { count = tx.ReencryptClientSecrets(next.ID); return nil }); err != nil {
			t.Fatal(err)
		}
		return count
	}
	if count := rewrite(); count != total {
		t.Fatalf("encrypted %d secrets again, want %d", count, total)
	}
	if count := rewrite(); count != 0 {
		t.Fatalf("encrypted %d secrets twice", count)
	}
	if counts := secretKeyCounts(t, store); len(counts) != 1 || counts[next.ID] != total {
		t.Fatalf("unexpected keys in use: %v", counts)
	}
	after := clientOf(t, store, clientID)
	if after.Secret != secret || !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatal("rotation changed the client")
	}
}

func clientOf(t *testing.T, store Store, id string) (c ClientRecord) {
	t.Helper()
	if err := store.Read(t.Context(), func(tx ReadTx) (err error) { c, err = tx.Client(id); return err }); err != nil {
		t.Fatal(err)
	}
	return c
}
func secretKeyCounts(t *testing.T, store Store) (counts map[string]int) {
	t.Helper()
	if err := store.Read(t.Context(), func(tx ReadTx) error { counts = tx.ClientSecretKeys(); return nil }); err != nil {
		t.Fatal(err)
	}
	return counts
}

func fileStoreWithSecret(t *testing.T) (*FileStore, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Write(t.Context(), func(tx Tx) error {
		tx.SaveClient(ClientRecord{ID: "app", Secret: "the-secret", UpdatedAt: time.Now()})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return store, dir
}

func TestFileStoreClientSecretKeys(t *testing.T) {
	store, dir := fileStoreWithSecret(t)
	checkClientSecretKeys(t, store, "app", "the-secret")
	if _, err := os.Stat(filepath.Join(dir, "client-secrets.key")); !os.IsNotExist(err) {
		t.Fatalf("the first key was left behind: %v", err)
	}
	info, err := os.Stat(filepath.Join(dir, "client-secret-keys.json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("unexpected key file %v, %v", info, err)
	}
}

func TestSecretsOfEarlierReleasesStayReadable(t *testing.T) {
	store, dir := fileStoreWithSecret(t)
	// Earlier releases did not name the key.
	path := filepath.Join(dir, "identity.json")
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ring, err := store.secrets.load()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(content), sealedPrefix+ring.Active+":", "", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if clientOf(t, store, "app").Secret != "the-secret" {
		t.Fatal("unreadable")
	}
	if counts := secretKeyCounts(t, store); counts[ring.Active] != 1 {
		t.Fatalf("unexpected %v", counts)
	}

	// In databases, they did not encrypt at all.
	box := secretBox{ctx: t.Context(), keys: store.secrets}
	if secret, id, err := box.open("app", "plain"); err != nil || secret != "plain" || id != "" {
		t.Fatalf("got %q, %q, %v", secret, id, err)
	}
	sealed, changed, err := box.reseal("app", "plain")
	if err != nil || !changed || strings.Contains(sealed, "plain") {
		t.Fatalf("got %q, %v, %v", sealed, changed, err)
	}
	if _, _, err := box.open("other", sealed); err == nil {
		t.Fatal("a secret was opened for another client")
	}
}

func TestDeleteSecretKey(t *testing.T) {
	store, _ := fileStoreWithSecret(t)
	ctx, now := t.Context(), time.Now()
	service, err := NewService(store, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	service.now = func() time.Time { return now }
	if _, err := service.Bootstrap(ctx, "Admin", "admin@example.com", "a private admin password"); err != nil {
		t.Fatal(err)
	}
	login, err := service.Login(ctx, "admin@example.com", "a private admin password", "")
	if err != nil {
		t.Fatal(err)
	}
	session := login.Session.Hash
	list, err := service.SecretKeys(ctx, session)
	if err != nil || len(list.Keys) != 1 {
		t.Fatalf("got %+v, %v", list, err)
	}
	first := list.Keys[0].ID
	if err := service.DeleteSecretKey(ctx, session, first); !errors.Is(err, ErrKeyInUse) {
		t.Fatalf("deleted the key in use: %v", err)
	}
	if _, err := service.CreateSecretKey(ctx, session, "New", true); err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteSecretKey(ctx, session, first); !errors.Is(err, ErrKeyBusy) {
		t.Fatalf("deleted too early: %v", err)
	}
	now = now.Add(2 * time.Minute)
	if err := service.DeleteSecretKey(ctx, session, first); err != nil {
		t.Fatal(err)
	}
	if clientOf(t, store, "app").Secret != "the-secret" {
		t.Fatal("secret lost")
	}
	// A key that still encrypts something must stay, even if it is not in use.
	counts := secretKeyCounts(t, store)
	for id := range counts {
		if _, err := store.secrets.create(ctx, "", true, now); err != nil {
			t.Fatal(err)
		}
		now = now.Add(2 * time.Minute)
		if err := service.DeleteSecretKey(context.Background(), session, id); !errors.Is(err, ErrKeyInUse) {
			t.Fatalf("deleted a key that is needed: %v", err)
		}
	}
}
