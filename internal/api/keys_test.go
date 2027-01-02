package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/prasenjit-net/openid-connect-server/internal/config"
	"github.com/prasenjit-net/openid-connect-server/internal/identity"
	"github.com/prasenjit-net/openid-connect-server/internal/oidc"
	"github.com/prasenjit-net/openid-connect-server/internal/version"
)

type keysBody struct {
	Signing struct {
		Enabled bool
		Keys    []struct {
			KID, Label, Certificate string
			Purposes                []string
			Retired                 bool
		}
	}
	Encryption identity.SecretKeyList
}

func newKeysRig(t *testing.T) authRig {
	t.Helper()
	rig := newAuthRig(t)
	store, err := identity.NewFileStore(rig.dir)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := oidc.NewFileKeyStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := keys.Provision(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := keys.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Storage.DataDir = rig.dir
	service := oidc.New(rig.service, store, keys, oidc.Config{Issuer: "https://issuer.example.com", IDTokenTTL: 5 * time.Minute})
	rig.handler = NewRouter(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), version.Current(), rig.service, service, nil, nil)
	return rig
}

func (rig authRig) keys(t *testing.T, admin browserSession) keysBody {
	t.Helper()
	w := rig.request(t, "GET", "/admin/keys", nil, admin)
	expectStatus(t, w, 200)
	if strings.Contains(w.Body.String(), "PRIVATE") || strings.Contains(w.Body.String(), `"d":`) || strings.Contains(w.Body.String(), `"key":`) {
		t.Fatalf("key material exposed: %s", w.Body)
	}
	var body keysBody
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body
}

func createdID(t *testing.T, data []byte) string {
	t.Helper()
	var body struct{ ID string }
	if err := json.Unmarshal(data, &body); err != nil || body.ID == "" {
		t.Fatalf("no ID in %s", data)
	}
	return body.ID
}

func TestKeysNeedAnAdministrator(t *testing.T) {
	rig := newKeysRig(t)
	admin := rig.login(t, "admin@example.com", testPassword)
	expectStatus(t, rig.request(t, "POST", "/admin/users", map[string]any{"name": "User", "email": "user@example.com", "password": testPassword}, admin), 201)
	regular := rig.login(t, "user@example.com", testPassword)
	id := rig.keys(t, admin).Signing.Keys[0].KID
	for _, call := range [][2]string{{"GET", "/admin/keys"}, {"POST", "/admin/keys/signing"}, {"POST", "/admin/keys/signing/" + id + "/assign"}, {"POST", "/admin/keys/signing/" + id + "/rotate"}, {"DELETE", "/admin/keys/signing/" + id}, {"POST", "/admin/keys/encryption"}, {"POST", "/admin/keys/encryption/x/assign"}, {"DELETE", "/admin/keys/encryption/x"}} {
		expectStatus(t, rig.request(t, call[0], call[1], map[string]any{}, browserSession{}), 401)
		expectStatus(t, rig.request(t, call[0], call[1], map[string]any{}, regular), 403)
		if call[0] != "GET" {
			expectStatus(t, rig.request(t, call[0], call[1], map[string]any{}, browserSession{cookie: admin.cookie}), 403)
		}
	}
	if keys := rig.keys(t, admin); len(keys.Signing.Keys) != 1 || len(keys.Encryption.Keys) != 0 {
		t.Fatalf("a refused request changed the keys: %+v", keys)
	}
}

func TestSigningKeyAdministration(t *testing.T) {
	rig := newKeysRig(t)
	admin := rig.login(t, "admin@example.com", testPassword)
	const path = "/admin/keys/signing"
	first := rig.keys(t, admin).Signing.Keys[0]
	if len(first.Purposes) != 2 || !strings.Contains(first.Certificate, "BEGIN CERTIFICATE") {
		t.Fatalf("unexpected first key: %+v", first)
	}
	expectStatus(t, rig.request(t, "POST", path, map[string]any{"purposes": []string{"encryption"}}, admin), 400)
	expectStatus(t, rig.request(t, "POST", path, map[string]any{"label": strings.Repeat("x", 101)}, admin), 400)
	w := rig.request(t, "POST", path, map[string]any{"label": "Spare"}, admin)
	expectStatus(t, w, 201)
	spare := createdID(t, w.Body.Bytes())
	expectStatus(t, rig.request(t, "POST", path+"/"+spare+"/assign", map[string]any{"purposes": []string{}}, admin), 400)
	expectStatus(t, rig.request(t, "POST", path+"/missing/assign", map[string]any{"purposes": []string{"id_token"}}, admin), 404)
	expectStatus(t, rig.request(t, "POST", path+"/"+spare+"/rotate", map[string]any{}, admin), 400) // not in use
	expectStatus(t, rig.request(t, "POST", path+"/"+spare+"/assign", map[string]any{"purposes": []string{"logout_token"}}, admin), 200)
	expectStatus(t, rig.request(t, "DELETE", path+"/"+spare, map[string]any{}, admin), 409)
	w = rig.request(t, "POST", path+"/"+first.KID+"/rotate", map[string]any{"label": "2027"}, admin)
	expectStatus(t, w, 201)
	rotated := createdID(t, w.Body.Bytes())
	for _, key := range rig.keys(t, admin).Signing.Keys {
		want := map[string]string{first.KID: "", spare: "logout_token", rotated: "id_token"}[key.KID]
		if strings.Join(key.Purposes, " ") != want || key.Retired != (key.KID == first.KID) {
			t.Fatalf("unexpected use of %+v, want %q", key, want)
		}
	}
	expectStatus(t, rig.request(t, "DELETE", path+"/"+first.KID, map[string]any{}, admin), 204)
	expectStatus(t, rig.request(t, "DELETE", path+"/"+first.KID, map[string]any{}, admin), 404)
	w = rig.request(t, "GET", "/admin/audit?q="+first.KID, nil, admin)
	for _, action := range []string{"signing_key.rotate", "signing_key.delete"} {
		if !strings.Contains(w.Body.String(), action) {
			t.Fatalf("%s is not recorded: %s", action, w.Body)
		}
	}
}

func TestSigningKeysWithoutOpenIDConnect(t *testing.T) {
	rig := newAuthRig(t)
	admin := rig.login(t, "admin@example.com", testPassword)
	if rig.keys(t, admin).Signing.Enabled {
		t.Fatal("signing keys reported as enabled")
	}
	expectStatus(t, rig.request(t, "POST", "/admin/keys/signing", map[string]any{}, admin), 409)
}

func TestEncryptionKeyAdministration(t *testing.T) {
	rig := newKeysRig(t)
	admin := rig.login(t, "admin@example.com", testPassword)
	const path = "/admin/keys/encryption"
	expectStatus(t, rig.request(t, "POST", "/admin/clients", map[string]any{"client_name": "App", "redirect_uris": []string{"https://app.example/cb"}}, admin), 201)
	first := rig.keys(t, admin).Encryption.Keys[0]
	if !first.Active || first.Secrets != 1 {
		t.Fatalf("unexpected first key: %+v", first)
	}
	w := rig.request(t, "POST", path, map[string]any{"label": "Spare"}, admin)
	expectStatus(t, w, 201)
	spare := createdID(t, w.Body.Bytes())
	expectStatus(t, rig.request(t, "DELETE", path+"/"+first.ID, map[string]any{}, admin), 409)
	expectStatus(t, rig.request(t, "POST", path+"/missing/assign", map[string]any{}, admin), 404)
	expectStatus(t, rig.request(t, "POST", path+"/"+spare+"/assign", map[string]any{}, admin), 200)
	for _, key := range rig.keys(t, admin).Encryption.Keys {
		if key.Active != (key.ID == spare) || (key.Secrets == 1) != key.Active {
			t.Fatalf("unexpected %+v", key)
		}
	}
	// A request that began earlier could still be saving with it.
	if w := rig.request(t, "DELETE", path+"/"+first.ID, map[string]any{}, admin); w.Code != 409 || !strings.Contains(w.Body.String(), "KEY_BUSY") {
		t.Fatalf("unexpected %d %s", w.Code, w.Body)
	}
	expectStatus(t, rig.request(t, "POST", path, map[string]any{"use": true}, admin), 201)
}
