package api

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/prasenjit-net/openid-connect-server/internal/identity"
)

type auditResponse struct {
	identity.AuditList
	RetentionHours int `json:"retentionHours"`
}

func (rig authRig) auditLog(t *testing.T, query string, session browserSession) auditResponse {
	t.Helper()
	res := rig.request(t, "GET", "/admin/audit"+query, nil, session)
	expectStatus(t, res, 200)
	var out auditResponse
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAuditLogAPI(t *testing.T) {
	rig := newAuthRig(t)
	admin := rig.login(t, "admin@example.com", testPassword)
	// A name that a spreadsheet would run as a formula.
	expectStatus(t, rig.request(t, "POST", "/admin/clients", map[string]any{"client_name": `=HYPERLINK("https://evil.test")`, "redirect_uris": []string{"https://app.test/cb"}}, admin), 201)
	expectStatus(t, rig.request(t, "POST", "/admin/users", map[string]any{"name": "User", "email": "user@example.com", "password": testPassword}, admin), 201)
	expectStatus(t, rig.request(t, "POST", "/auth/login", map[string]string{"email": "admin@example.com", "password": "wrong"}, browserSession{}), 401)

	all := rig.auditLog(t, "", admin)
	if all.Total != 5 || len(all.Entries) != 5 || all.Page != 1 || all.RetentionHours != 365*24 {
		t.Fatalf("unexpected log: %+v", all)
	}
	if failed := rig.auditLog(t, "?action=user.sign_in&result=failure", admin); failed.Total != 1 || failed.Entries[0].Actor.Name != "admin@example.com" {
		t.Fatalf("filtered: %+v", failed)
	}
	if got := rig.auditLog(t, "?q=USER@example&page=99", admin); got.Total != 1 || got.Page != 1 || got.Entries[0].Action != identity.AuditUserCreate {
		t.Fatalf("search: %+v", got)
	}
	session := rig.auditLog(t, "?action=user.create", admin).Entries[0].SessionID
	if got := rig.auditLog(t, "?q="+session, admin); session == "" || got.Total != 3 || got.Entries[2].Action != identity.AuditSignIn {
		t.Fatalf("want the sign-in of the administrator and what they created in that session %q: %+v", session, got)
	}
	tomorrow := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	if got := rig.auditLog(t, "?from="+tomorrow, admin); got.Total != 0 || got.Entries == nil {
		t.Fatalf("future: %+v", got)
	}
	for _, query := range []string{"?page=0", "?page=x", "?action=nope", "?result=nope", "?from=yesterday", "?q=" + strings.Repeat("a", 255), "/export", "/export?format=xml"} {
		expectStatus(t, rig.request(t, "GET", "/admin/audit"+query, nil, admin), 400)
	}

	res := rig.request(t, "GET", "/admin/audit/export?format=csv", nil, admin)
	expectStatus(t, res, 200)
	if !strings.HasPrefix(res.Header().Get("Content-Type"), "text/csv") || !strings.Contains(res.Header().Get("Content-Disposition"), ".csv") {
		t.Fatalf("headers: %v", res.Header())
	}
	rows, err := csv.NewReader(res.Body).ReadAll()
	if err != nil || len(rows) != 6 || rows[0][13] != "session_id" || rows[2][13] != session {
		t.Fatalf("csv: %v %q", err, rows)
	}
	found := false
	for _, row := range rows {
		for _, cell := range row {
			if strings.HasPrefix(cell, "=") {
				t.Fatalf("formula in %q", cell)
			}
			found = found || strings.HasPrefix(cell, "'=HYPERLINK")
		}
	}
	if !found {
		t.Fatal("client name missing from the export")
	}
	res = rig.request(t, "GET", "/admin/audit/export?format=json&action=client.create", nil, admin)
	expectStatus(t, res, 200)
	var exported []identity.AuditEntry
	if err := json.Unmarshal(res.Body.Bytes(), &exported); err != nil || len(exported) != 1 || !strings.HasPrefix(exported[0].Target.Name, "=HYPERLINK") {
		t.Fatalf("json: %v %+v", err, exported)
	}

	// Reading needs an administrator, and nothing can change or delete entries.
	user := rig.login(t, "user@example.com", testPassword)
	for _, path := range []string{"/admin/audit", "/admin/audit/export?format=csv"} {
		expectStatus(t, rig.request(t, "GET", path, nil, user), 403)
		expectStatus(t, rig.request(t, "GET", path, nil, browserSession{}), 401)
	}
	id := "/" + all.Entries[0].ID
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		expectStatus(t, rig.request(t, method, "/admin/audit", map[string]any{}, admin), 405)
		expectStatus(t, rig.request(t, method, "/admin/audit"+id, map[string]any{}, admin), 404)
	}
}
