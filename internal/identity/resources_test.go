package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestResourcesFileStore(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	checkResources(t, store)
}

// checkResources follows two stored resources and one from the configuration
// file through every change, with clients, people and tokens that use them.
func checkResources(t *testing.T, store Store) {
	t.Helper()
	ctx := context.Background()
	service, err := NewService(store, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	const admin, orders, other, file = "resources-admin-session", "https://orders.example.test/v1", "https://other-api.example.test", "https://file.example.test"
	service.ConfigureOAuthResources([]Resource{{Audience: file, Enabled: true, Scopes: []string{"read"}}})
	now := time.Now().UTC().Truncate(time.Millisecond)
	later := now.Add(time.Hour)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	refused := func(err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Fatalf("got error %v, want %v", err, want)
		}
	}
	invalid := func(err error) {
		t.Helper()
		var validation ValidationError
		if !errors.As(err, &validation) {
			t.Fatalf("got error %v, want a validation error", err)
		}
	}
	var metadata ClientMetadata
	must(json.Unmarshal([]byte(`{"client_name":"Resource App","grant_types":["authorization_code","client_credentials","password"],"token_endpoint_auth_method":"client_secret_basic"}`), &metadata))
	must(store.Write(ctx, func(tx Tx) error {
		for id, role := range map[string]Role{"resources-admin": RoleAdmin, "resources-user": RoleUser} {
			if err := tx.SaveUser(User{Profile: Profile{ID: id, Name: id, Email: id + "@example.test", Active: true, Role: role}}); err != nil {
				return err
			}
		}
		tx.SaveSession(Session{ID: "resources-admin", Hash: admin, UserID: "resources-admin", CreatedAt: now, ExpiresAt: later})
		tx.SaveSession(Session{ID: "resources-user", Hash: "resources-user-session", UserID: "resources-user", CreatedAt: now, ExpiresAt: later})
		for _, id := range []string{"resources-app", "resources-unrelated"} {
			tx.SaveClient(ClientRecord{ID: id, Metadata: metadata, UpdatedAt: now.Add(-time.Minute)})
		}
		return nil
	}))

	created, err := service.CreateResource(ctx, admin, ResourceInput{Audience: orders, Scopes: []string{"read", "write"}})
	must(err)
	if !created.Enabled || created.Managed || created.ID == "" || created.CreatedAt == nil {
		t.Fatalf("unexpected resource %+v", created)
	}
	off := false
	second, err := service.CreateResource(ctx, admin, ResourceInput{Audience: other, Scopes: []string{"read"}, Enabled: &off})
	must(err)
	if second.Enabled {
		t.Fatal("created enabled")
	}
	on := true
	_, err = service.UpdateResource(ctx, admin, second.ID, ResourceChange{Enabled: &on})
	must(err)

	for _, in := range []ResourceInput{
		{Audience: "http://plain.example.test", Scopes: []string{"read"}},
		{Audience: "https://user@plain.example.test", Scopes: []string{"read"}},
		{Audience: "https://plain.example.test#part", Scopes: []string{"read"}},
		{Audience: "https://plain.example.test"},
		{Audience: "https://plain.example.test", Scopes: []string{"openid"}},
		{Audience: "https://plain.example.test", Scopes: []string{"read", "read"}},
		{Audience: "https://plain.example.test", Scopes: []string{"two words"}},
	} {
		_, err := service.CreateResource(ctx, admin, in)
		invalid(err)
	}
	_, err = service.CreateResource(ctx, admin, ResourceInput{Audience: orders, Scopes: []string{"read"}})
	refused(err, ErrResourceExists)
	_, err = service.CreateResource(ctx, admin, ResourceInput{Audience: file, Scopes: []string{"read"}})
	refused(err, ErrResourceManaged)
	_, err = service.CreateResource(ctx, "resources-user-session", ResourceInput{Audience: "https://x.example.test", Scopes: []string{"read"}})
	refused(err, ErrForbidden)
	_, err = service.UpdateResource(ctx, admin, created.ID, ResourceChange{Scopes: []string{}})
	invalid(err)
	_, err = service.UpdateResource(ctx, admin, "missing", ResourceChange{})
	refused(err, ErrResourceNotFound)

	list, err := service.ListResources(ctx, admin)
	must(err)
	managed := list[slices.IndexFunc(list, func(r ResourceInfo) bool { return r.Audience == file })]
	if !managed.Managed {
		t.Fatalf("not marked as managed: %+v", managed)
	}
	_, err = service.UpdateResource(ctx, admin, managed.ID, ResourceChange{Enabled: &off})
	refused(err, ErrResourceManaged)
	refused(service.DeleteResource(ctx, admin, managed.ID), ErrResourceManaged)

	both := ResourceScopes{Allowed: []string{"read", "write"}, Default: []string{"read", "write"}}
	policy := OAuthPolicy{Grants: []string{"client_credentials", "password"}, PasswordEnabled: true, DefaultResource: orders, IntrospectionEnabled: true, IntrospectionAudiences: []string{"userinfo", orders, other},
		Resources: map[string]ResourceScopes{orders: both, other: {Allowed: []string{"read"}}, file: {Allowed: []string{"read"}}}}
	access := OAuthAccess{orders: {"read", "write"}, other: {"read"}}
	permit := func() {
		t.Helper()
		must(service.SetOAuthPolicy(ctx, admin, "resources-app", policy))
		must(service.SetOAuthAccess(ctx, admin, "resources-user", access))
	}
	permit()
	must(store.Write(ctx, func(tx Tx) error {
		tx.SaveConsent(Consent{UserID: "resources-user", ClientID: "resources-app", Scopes: []string{"openid"}, GrantedAt: now})
		tx.SaveAppSession(AppSession{ID: "resources-app-session", OPSessionID: "resources-user", ClientID: "resources-app", UserID: "resources-user", CreatedAt: now})
		return nil
	}))
	issue := func(audience string, scopes ...string) string {
		t.Helper()
		hash, err := randomToken()
		must(err)
		must(store.Write(ctx, func(tx Tx) error {
			tx.SaveAccessToken(AccessToken{Hash: hash, ClientID: "resources-app", UserID: "resources-user", SubjectKind: "user", GrantType: "password", Audience: audience, Scopes: scopes, IssuedAt: time.Now(), ExpiresAt: later})
			return nil
		}))
		return hash
	}
	active := func(hash string, want bool) {
		t.Helper()
		must(store.Read(ctx, func(tx ReadTx) error {
			token, err := tx.AccessToken(hash)
			if err != nil {
				return err
			}
			got, err := AccessTokenActive(tx, token, time.Now(), service.Resources(tx))
			if got != want {
				t.Errorf("token for %s %v is active: %v", token.Audience, token.Scopes, got)
			}
			return err
		}))
	}
	// Nothing but the permissions for the resource may change.
	signedIn := func() {
		t.Helper()
		must(store.Read(ctx, func(tx ReadTx) error {
			if _, err := tx.Consent("resources-user", "resources-app"); err != nil {
				t.Errorf("consent: %v", err)
			}
			app, err := tx.AppSession("resources-app-session")
			if err != nil || !app.EndedAt.IsZero() {
				t.Errorf("app session: %+v, %v", app, err)
			}
			return nil
		}))
	}
	permissions := func() (OAuthPolicy, OAuthAccess) {
		t.Helper()
		p, err := service.GetOAuthPolicy(ctx, admin, "resources-app")
		must(err)
		a, err := service.GetOAuthAccess(ctx, admin, "resources-user")
		must(err)
		return p, a
	}

	detail, err := service.GetResource(ctx, admin, created.ID)
	must(err)
	if detail.ClientCount != 1 || detail.UserCount != 1 || detail.Clients[0].ID != "resources-app" || !detail.Clients[0].Introspects || detail.Users[0].Email != "resources-user@example.test" || len(detail.Users[0].Scopes) != 2 {
		t.Fatalf("unexpected references %+v", detail)
	}

	read, write, elsewhere := issue(orders, "read"), issue(orders, "read", "write"), issue(other, "read")
	active(read, true)
	active(write, true)

	// Disabling keeps the permissions, so that enabling restores everything.
	_, err = service.UpdateResource(ctx, admin, created.ID, ResourceChange{Enabled: &off})
	must(err)
	active(read, false)
	active(elsewhere, true)
	if p, a := permissions(); len(p.Resources[orders].Allowed) != 2 || len(a[orders]) != 2 {
		t.Fatalf("disabling removed permissions: %+v, %+v", p, a)
	}
	_, err = service.UpdateResource(ctx, admin, created.ID, ResourceChange{Enabled: &on})
	must(err)
	active(read, true)

	// Adding a scope gives it to nobody, and affects no token.
	_, err = service.UpdateResource(ctx, admin, created.ID, ResourceChange{Scopes: []string{"read", "write", "admin"}})
	must(err)
	active(write, true)
	if p, a := permissions(); len(p.Resources[orders].Allowed) != 2 || len(a[orders]) != 2 {
		t.Fatalf("a new scope was given away: %+v, %+v", p, a)
	}

	_, err = service.UpdateResource(ctx, admin, created.ID, ResourceChange{Scopes: []string{"read"}})
	must(err)
	active(read, true)
	active(write, false)
	active(elsewhere, true)
	p, a := permissions()
	if scopes := p.Resources[orders]; !slices.Equal(scopes.Allowed, []string{"read"}) || !slices.Equal(scopes.Default, []string{"read"}) || p.DefaultResource != orders || !slices.Equal(a[orders], []string{"read"}) || len(a[other]) != 1 {
		t.Fatalf("unexpected permissions %+v, %+v", p, a)
	}
	signedIn()
	must(store.Read(ctx, func(tx ReadTx) error {
		token, err := tx.AccessToken(write)
		if !token.Revoked || token.Ended.Reason != "resource_changed" || token.Ended.By != "resources-admin" {
			t.Errorf("unexpected end %+v", token)
		}
		return err
	}))
	_, err = service.UpdateResource(ctx, admin, created.ID, ResourceChange{Scopes: []string{"read", "write"}})
	must(err)
	active(write, false)
	if p, a := permissions(); len(p.Resources[orders].Allowed) != 1 || len(a[orders]) != 1 {
		t.Fatalf("the removed scope came back: %+v, %+v", p, a)
	}

	must(service.DeleteResource(ctx, admin, created.ID))
	active(read, false)
	active(elsewhere, true)
	gone := func() {
		t.Helper()
		p, a := permissions()
		_, permitted := p.Resources[orders]
		_, entitled := a[orders]
		if permitted || entitled || p.DefaultResource != "" || slices.Contains(p.IntrospectionAudiences, orders) {
			t.Fatalf("references are left: %+v, %+v", p, a)
		}
		if len(p.Resources) != 2 || len(p.IntrospectionAudiences) != 2 || !slices.Contains(p.Grants, "password") || len(a[other]) != 1 {
			t.Fatalf("more was removed: %+v, %+v", p, a)
		}
	}
	gone()
	signedIn()
	// What is left can be saved again.
	p, a = permissions()
	must(service.SetOAuthPolicy(ctx, admin, "resources-app", p))
	must(service.SetOAuthAccess(ctx, admin, "resources-user", a))

	again, err := service.CreateResource(ctx, admin, ResourceInput{Audience: orders, Scopes: []string{"read", "write"}})
	must(err)
	if again.ID == created.ID || again.ClientCount != 0 || again.UserCount != 0 {
		t.Fatalf("the old resource came back: %+v", again)
	}
	active(read, false)
	gone()

	// The configuration file wins over a stored resource, whose end then
	// changes nothing for clients.
	permit()
	kept := issue(orders, "read")
	service.ConfigureOAuthResources([]Resource{{Audience: orders, Enabled: true, Scopes: []string{"read"}}})
	overridden, err := service.OverriddenResources(ctx)
	if err != nil || !slices.Equal(overridden, []string{orders}) {
		t.Fatalf("unexpected overridden %v, %v", overridden, err)
	}
	// The form gets only what it can save, without the resource and the scope
	// that the file does not have.
	p, a = permissions()
	if _, ok := p.Resources[file]; ok || len(p.Resources[orders].Allowed) != 1 || len(a[orders]) != 1 {
		t.Fatalf("stale references are shown: %+v, %+v", p, a)
	}
	_, err = service.UpdateResource(ctx, admin, again.ID, ResourceChange{Enabled: &off})
	refused(err, ErrResourceManaged)
	must(service.DeleteResource(ctx, admin, again.ID))
	active(kept, true)
	if p, _ := permissions(); len(p.Resources[orders].Allowed) != 1 {
		t.Fatalf("lost the permissions for the resource in the file: %+v", p)
	}

	// An audience that leaves the file and is then created starts from nothing.
	service.ConfigureOAuthResources(nil)
	_, err = service.CreateResource(ctx, admin, ResourceInput{Audience: orders, Scopes: []string{"read", "write"}})
	must(err)
	active(kept, false)
	if p, a := permissions(); len(p.Resources[orders].Allowed) != 0 || len(a[orders]) != 0 {
		t.Fatalf("old permissions came back: %+v, %+v", p, a)
	}

	entries := []string{}
	must(store.Read(ctx, func(tx ReadTx) error {
		found, err := tx.AuditEntries(AuditFilter{Query: orders}, 0, 100)
		for _, e := range found {
			if e.Actor.ID != "resources-admin" {
				t.Errorf("unexpected actor %+v", e.Actor)
			}
			if e.Target.Kind == "resource" {
				entries = append(entries, string(e.Action)+" | "+e.Detail)
			}
		}
		return err
	}))
	for _, want := range []string{
		"resource.create | scopes: read write", "resource.disable | ", "resource.enable | ", "resource.update | +admin",
		"resource.update | -write -admin; removed from clients: 1; removed from users: 1; access tokens revoked: 1", "resource.update | +write",
		"resource.delete | removed from clients: 1; removed from users: 1; access tokens revoked: 1",
		"resource.delete | the one in the configuration file stays",
	} {
		if !slices.Contains(entries, want) {
			t.Errorf("no audit entry %q in:\n%s", want, strings.Join(entries, "\n"))
		}
	}
}

func TestResourceLimitCountsBothSources(t *testing.T) {
	service, _, _ := fixture(t)
	configured := []Resource{}
	for i := range MaxResources - 1 {
		configured = append(configured, Resource{Audience: fmt.Sprintf("https://api-%d.example", i), Enabled: true, Scopes: []string{"read"}})
	}
	service.ConfigureOAuthResources(configured)
	add := func(audience string) ([]string, error) {
		return service.AddResources(t.Context(), AuditCommandLine(), []Resource{{Audience: audience, Enabled: true, Scopes: []string{"read"}}})
	}
	if added, err := add("https://last.example"); err != nil || len(added) != 1 {
		t.Fatal(added, err)
	}
	if added, err := add("https://last.example"); err != nil || len(added) != 0 {
		t.Fatal("added twice", added, err)
	}
	var validation ValidationError
	if _, err := add("https://too-many.example"); !errors.As(err, &validation) {
		t.Fatalf("exceeded the limit: %v", err)
	}
}
