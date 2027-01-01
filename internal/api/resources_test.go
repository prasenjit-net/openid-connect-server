package api

import (
	"encoding/json"
	"net/url"
	"testing"

	"github.com/prasenjit-net/openid-connect-server/internal/identity"
)

func TestResourceAdministration(t *testing.T) {
	rig := newAuthRig(t)
	admin := rig.login(t, "admin@example.com", testPassword)
	expectStatus(t, rig.request(t, "POST", "/admin/users", map[string]any{"name": "User", "email": "user@example.com", "password": testPassword}, admin), 201)
	regular := rig.login(t, "user@example.com", testPassword)
	const path = "/admin/oauth-resources"
	input := map[string]any{"audience": "https://api.example", "scopes": []string{"read"}}
	w := rig.request(t, "POST", path, input, admin)
	expectStatus(t, w, 201)
	var created identity.ResourceDetail
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil || !created.Enabled || created.Clients == nil || created.Users == nil {
		t.Fatalf("unexpected %s, %v", w.Body, err)
	}
	item := path + "/" + url.PathEscape(created.ID)

	noCSRF := browserSession{cookie: admin.cookie}
	for _, call := range []struct {
		method, path string
		body         any
	}{{"GET", path, nil}, {"GET", item, nil}, {"POST", path, input}, {"PUT", item, map[string]any{"enabled": false}}, {"DELETE", item, map[string]any{}}} {
		expectStatus(t, rig.request(t, call.method, call.path, call.body, browserSession{}), 401)
		expectStatus(t, rig.request(t, call.method, call.path, call.body, regular), 403)
		if call.method != "GET" {
			expectStatus(t, rig.request(t, call.method, call.path, call.body, noCSRF), 403)
		}
	}

	expectStatus(t, rig.request(t, "POST", path, input, admin), 409)
	expectStatus(t, rig.request(t, "POST", path, map[string]any{"audience": "http://api.example", "scopes": []string{"read"}}, admin), 400)
	expectStatus(t, rig.request(t, "PUT", item, map[string]any{"audience": "https://moved.example"}, admin), 400)
	expectStatus(t, rig.request(t, "PUT", item, map[string]any{"scopes": []string{}}, admin), 400)
	expectStatus(t, rig.request(t, "PUT", item, map[string]any{"scopes": []string{"read", "write"}}, admin), 200)
	expectStatus(t, rig.request(t, "PUT", path+"/missing", map[string]any{"enabled": true}, admin), 404)
	w = rig.request(t, "GET", "/admin/oauth", nil, admin)
	var settings struct{ Resources []identity.Resource }
	if err := json.Unmarshal(w.Body.Bytes(), &settings); err != nil || len(settings.Resources) != 1 || len(settings.Resources[0].Scopes) != 2 {
		t.Fatalf("permissions do not offer the resource: %s, %v", w.Body, err)
	}
	expectStatus(t, rig.request(t, "DELETE", item, map[string]any{}, admin), 204)
	expectStatus(t, rig.request(t, "GET", item, nil, admin), 404)
}
