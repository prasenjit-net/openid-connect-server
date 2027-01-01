package identity

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
)

var (
	ErrResourceNotFound = errors.New("API resource not found")
	ErrResourceExists   = errors.New("an API resource with this audience already exists")
	ErrResourceManaged  = errors.New("this API resource is managed in the server's configuration file")
)

// MaxResources limits how many resources there can be, from both sources.
const MaxResources = 100

// StoredResource is an API resource that administrators manage. Others come
// from the configuration file, which wins if both have the same audience.
type StoredResource struct {
	Resource
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func cloneResource(r Resource) Resource { r.Scopes = append([]string{}, r.Scopes...); return r }

// ValidateResource checks a resource from either source.
func ValidateResource(r Resource) error {
	u, err := url.Parse(r.Audience)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" || len(r.Audience) > 2048 {
		return ValidationError("The audience must be an HTTPS address of at most 2048 characters, without user information or a fragment.")
	}
	if len(r.Scopes) == 0 {
		return ValidationError("An API resource needs at least one scope.")
	}
	if !ValidResourceScopes(r.Scopes) {
		return ValidationError("Scopes must be unique, without spaces, quotes or backslashes, and at most 100. OpenID Connect scopes such as openid and profile are not allowed.")
	}
	return nil
}

// ConfigureOAuthResources sets the resources of the configuration file. Call it
// before serving requests.
func (s *Service) ConfigureOAuthResources(resources []Resource) {
	s.configuredResources = make([]Resource, len(resources))
	for i, r := range resources {
		s.configuredResources[i] = cloneResource(r)
	}
}

func (s *Service) configured(audience string) bool {
	_, ok := ResourceByAudience(s.configuredResources, audience)
	return ok
}

// Resources returns the resources that apply now, from both sources. Read them
// in the transaction that depends on them.
func (s *Service) Resources(tx ReadTx) []Resource {
	out := slices.Clone(s.configuredResources)
	for _, r := range tx.OAuthResources() {
		if !s.configured(r.Audience) {
			out = append(out, r.Resource)
		}
	}
	return out
}

// OverriddenResources lists the audiences of stored resources that do not apply
// because the configuration file has them too.
func (s *Service) OverriddenResources(ctx context.Context) ([]string, error) {
	var out []string
	err := s.store.Read(ctx, func(tx ReadTx) error {
		out = nil
		for _, r := range tx.OAuthResources() {
			if s.configured(r.Audience) {
				out = append(out, r.Audience)
			}
		}
		return nil
	})
	return out, err
}

// ResourceInfo describes a resource for administrators.
type ResourceInfo struct {
	ID       string   `json:"id"`
	Audience string   `json:"audience"`
	Scopes   []string `json:"scopes"`
	Enabled  bool     `json:"enabled"`
	// Managed resources come from the configuration file and are read-only here.
	Managed bool `json:"managed"`
	// Overridden marks a stored resource that the configuration file replaces.
	// It can only be deleted, which leaves the references to the other one.
	Overridden  bool       `json:"overridden,omitempty"`
	ClientCount int        `json:"clientCount"`
	UserCount   int        `json:"userCount"`
	CreatedAt   *time.Time `json:"createdAt,omitempty"`
	UpdatedAt   *time.Time `json:"updatedAt,omitempty"`
}

// ResourceDetail adds who refers to the resource.
type ResourceDetail struct {
	ResourceInfo
	Clients []ResourceClient `json:"clients"`
	Users   []ResourceUser   `json:"users"`
}

// ResourceClient is a client that may request tokens for a resource, with the
// allowed scopes, or that may inspect them.
type ResourceClient struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Scopes      []string `json:"scopes"`
	Introspects bool     `json:"introspects"`
}
type ResourceUser struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Email  string   `json:"email"`
	Scopes []string `json:"scopes"`
}

// resourceDetails returns all resources by audience, with their references.
func (s *Service) resourceDetails(tx ReadTx) []ResourceDetail {
	out := []ResourceDetail{}
	for _, r := range s.configuredResources {
		out = append(out, ResourceDetail{ResourceInfo: ResourceInfo{ID: activityID("configured-resource", r.Audience), Audience: r.Audience, Scopes: r.Scopes, Enabled: r.Enabled, Managed: true}})
	}
	for _, r := range tx.OAuthResources() {
		out = append(out, ResourceDetail{ResourceInfo: ResourceInfo{ID: r.ID, Audience: r.Audience, Scopes: r.Scopes, Enabled: r.Enabled, Overridden: s.configured(r.Audience), CreatedAt: activityTime(r.CreatedAt), UpdatedAt: activityTime(r.UpdatedAt)}})
	}
	slices.SortFunc(out, func(a, b ResourceDetail) int {
		return cmp.Or(strings.Compare(a.Audience, b.Audience), strings.Compare(a.ID, b.ID))
	})
	clients, policies := tx.Clients(), tx.OAuthPolicies()
	users, access := tx.Users(), tx.OAuthAccesses()
	slices.SortFunc(clients, func(a, b ClientRecord) int {
		return cmp.Or(strings.Compare(a.DisplayName(), b.DisplayName()), strings.Compare(a.ID, b.ID))
	})
	slices.SortFunc(users, func(a, b User) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.ID, b.ID))
	})
	for i := range out {
		r := &out[i]
		r.Clients, r.Users = []ResourceClient{}, []ResourceUser{}
		if r.Overridden {
			continue
		}
		for _, c := range clients {
			policy := policies[c.ID]
			scopes, permitted := policy.Resources[r.Audience]
			introspects := slices.Contains(policy.IntrospectionAudiences, r.Audience)
			if permitted || introspects {
				r.Clients = append(r.Clients, ResourceClient{ID: c.ID, Name: c.DisplayName(), Scopes: common(scopes.Allowed, r.Scopes), Introspects: introspects})
			}
		}
		for _, u := range users {
			if scopes := common(access[u.ID][r.Audience], r.Scopes); len(scopes) > 0 {
				r.Users = append(r.Users, ResourceUser{ID: u.ID, Name: u.Name, Email: u.Email, Scopes: scopes})
			}
		}
		r.ClientCount, r.UserCount = len(r.Clients), len(r.Users)
	}
	return out
}

func (s *Service) resourceDetail(tx ReadTx, id string) (ResourceDetail, error) {
	for _, r := range s.resourceDetails(tx) {
		if r.ID == id {
			return r, nil
		}
	}
	return ResourceDetail{}, ErrResourceNotFound
}

func (s *Service) ListResources(ctx context.Context, session string) ([]ResourceInfo, error) {
	var out []ResourceInfo
	err := s.store.Read(ctx, func(tx ReadTx) error {
		if _, err := s.principal(tx, session, true); err != nil {
			return err
		}
		out = []ResourceInfo{}
		for _, r := range s.resourceDetails(tx) {
			out = append(out, r.ResourceInfo)
		}
		return nil
	})
	return out, err
}

func (s *Service) GetResource(ctx context.Context, session, id string) (ResourceDetail, error) {
	var out ResourceDetail
	err := s.store.Read(ctx, func(tx ReadTx) error {
		if _, err := s.principal(tx, session, true); err != nil {
			return err
		}
		var err error
		out, err = s.resourceDetail(tx, id)
		return err
	})
	return out, err
}

// PermittedResources returns what client and user permissions can refer to.
func (s *Service) PermittedResources(ctx context.Context, session string) ([]Resource, error) {
	var out []Resource
	err := s.store.Read(ctx, func(tx ReadTx) error {
		if _, err := s.principal(tx, session, true); err != nil {
			return err
		}
		out = append([]Resource{}, s.Resources(tx)...)
		return nil
	})
	return out, err
}

// ResourceInput creates a resource, which is enabled unless it says otherwise.
type ResourceInput struct {
	Audience string   `json:"audience"`
	Scopes   []string `json:"scopes"`
	Enabled  *bool    `json:"enabled"`
}

func (s *Service) CreateResource(ctx context.Context, session string, input ResourceInput) (ResourceDetail, error) {
	var out ResourceDetail
	err := s.store.Write(ctx, func(tx Tx) error {
		p, err := s.principal(tx, session, true)
		if err != nil {
			return err
		}
		id, err := s.addResource(ctx, tx, AuditUser(p.User), Resource{Audience: input.Audience, Scopes: input.Scopes, Enabled: input.Enabled == nil || *input.Enabled})
		if err != nil {
			return err
		}
		out, err = s.resourceDetail(tx, id)
		return err
	})
	return out, err
}

// AddResources stores resources for someone who runs this program on the
// server. It leaves those alone that exist already, and returns the others.
func (s *Service) AddResources(ctx context.Context, actor AuditParty, resources []Resource) ([]string, error) {
	var added []string
	err := s.store.Write(ctx, func(tx Tx) error {
		added = nil
		for _, r := range resources {
			switch _, err := s.addResource(ctx, tx, actor, r); {
			case err == nil:
				added = append(added, r.Audience)
			case !errors.Is(err, ErrResourceExists):
				return err
			}
		}
		return nil
	})
	return added, err
}

func (s *Service) addResource(ctx context.Context, tx Tx, actor AuditParty, r Resource) (string, error) {
	if err := ValidateResource(r); err != nil {
		return "", err
	}
	if s.configured(r.Audience) {
		return "", ErrResourceManaged
	}
	existing := s.Resources(tx)
	if _, ok := ResourceByAudience(existing, r.Audience); ok {
		return "", ErrResourceExists
	}
	if len(existing) >= MaxResources {
		return "", ValidationError(fmt.Sprintf("There can be at most %d API resources.", MaxResources))
	}
	id, err := randomToken()
	if err != nil {
		return "", err
	}
	now := s.now().UTC()
	// The configuration file may have had this audience before. What still refers
	// to it must not come back to life.
	removed := s.removeReferences(ctx, tx, actor, r.Audience, nil, true)
	stored := StoredResource{Resource: cloneResource(r), ID: id, CreatedAt: now, UpdatedAt: now}
	tx.SaveOAuthResource(stored)
	detail := "scopes: " + strings.Join(r.Scopes, " ")
	if !r.Enabled {
		detail += "; disabled"
	}
	s.audit(ctx, tx, actor, AuditResourceCreate, auditResource(stored), detail+removed)
	return id, nil
}

// ResourceChange leaves what is nil as it is. The audience cannot change.
type ResourceChange struct {
	Scopes  []string `json:"scopes"`
	Enabled *bool    `json:"enabled"`
}

func (s *Service) UpdateResource(ctx context.Context, session, id string, change ResourceChange) (ResourceDetail, error) {
	var out ResourceDetail
	err := s.store.Write(ctx, func(tx Tx) error {
		p, err := s.principal(tx, session, true)
		if err != nil {
			return err
		}
		before, err := s.storedResource(tx, id)
		if err != nil {
			return err
		}
		if s.configured(before.Audience) {
			return ErrResourceManaged
		}
		after := before
		if change.Scopes != nil {
			after.Scopes = change.Scopes
		}
		if change.Enabled != nil {
			after.Enabled = *change.Enabled
		}
		if err := ValidateResource(after.Resource); err != nil {
			return err
		}
		actor, changed := AuditUser(p.User), false
		if scopes := scopeChanges(OAuthAccess{before.Audience: before.Scopes}, OAuthAccess{before.Audience: after.Scopes}); scopes != noChanges {
			changed = true
			// Also for a scope that is added: nothing from before it existed may use it.
			removed := s.removeReferences(ctx, tx, actor, before.Audience, common(before.Scopes, after.Scopes), false)
			s.audit(ctx, tx, actor, AuditResourceUpdate, auditResource(before), strings.TrimPrefix(scopes, before.Audience+": ")+removed)
		}
		if before.Enabled != after.Enabled {
			changed = true
			action := AuditResourceDisable
			if after.Enabled {
				action = AuditResourceEnable
			}
			s.audit(ctx, tx, actor, action, auditResource(before), "")
		}
		if changed {
			after.UpdatedAt = s.now().UTC()
			tx.SaveOAuthResource(after)
		}
		out, err = s.resourceDetail(tx, id)
		return err
	})
	return out, err
}

func (s *Service) DeleteResource(ctx context.Context, session, id string) error {
	return s.store.Write(ctx, func(tx Tx) error {
		p, err := s.principal(tx, session, true)
		if err != nil {
			return err
		}
		r, err := s.storedResource(tx, id)
		if err != nil {
			return err
		}
		actor, detail := AuditUser(p.User), ""
		if s.configured(r.Audience) {
			detail = "the one in the configuration file stays"
		} else {
			detail = strings.TrimPrefix(s.removeReferences(ctx, tx, actor, r.Audience, nil, true), "; ")
		}
		tx.DeleteOAuthResource(id)
		s.audit(ctx, tx, actor, AuditResourceDelete, auditResource(r), detail)
		return nil
	})
}

func (s *Service) storedResource(tx ReadTx, id string) (StoredResource, error) {
	for _, r := range tx.OAuthResources() {
		if r.ID == id {
			return r, nil
		}
	}
	for _, r := range s.configuredResources {
		if activityID("configured-resource", r.Audience) == id {
			return StoredResource{}, ErrResourceManaged
		}
	}
	return StoredResource{}, ErrResourceNotFound
}

// removeReferences takes a resource, or its scopes other than those in keep,
// from all clients and users, and revokes the access tokens that had them.
// Everything else that the clients and users have stays. It returns what it did
// as a continuation of an audit detail.
func (s *Service) removeReferences(ctx context.Context, tx Tx, actor AuditParty, audience string, keep []string, gone bool) string {
	now, clients, users, tokens := s.now(), 0, 0, 0
	for id, policy := range tx.OAuthPolicies() {
		if next, changed := policy.without(audience, keep, gone); changed {
			clients++
			tx.ReplaceOAuthPolicy(id, next)
			s.audit(ctx, tx, actor, AuditClientPermissions, auditClientByID(tx, id), policyChanges(policy, next))
		}
	}
	for id, access := range tx.OAuthAccesses() {
		if next, changed := access.without(audience, keep, gone); changed {
			users++
			tx.ReplaceOAuthAccess(id, next)
			s.audit(ctx, tx, actor, AuditUserPermissions, AuditUserByID(tx, id), scopeChanges(access, next))
		}
	}
	end := Ending{now, cmp.Or(actor.ID, "system"), "resource_changed"}
	for _, t := range tx.ListAccessTokens() {
		if t.Audience == audience && !t.Revoked && now.Before(t.ExpiresAt) && (gone || !ScopeSubset(t.Scopes, keep)) {
			tokens++
			tx.RevokeAccessToken(t.Hash, end)
		}
	}
	out := ""
	for _, part := range []struct {
		count int
		text  string
	}{{clients, "removed from clients: %d"}, {users, "removed from users: %d"}, {tokens, "access tokens revoked: %d"}} {
		if part.count > 0 {
			out += "; " + fmt.Sprintf(part.text, part.count)
		}
	}
	return out
}

// common returns the scopes that are in both lists, in the order of the first.
func common(scopes, other []string) []string {
	out := []string{}
	for _, scope := range scopes {
		if slices.Contains(other, scope) {
			out = append(out, scope)
		}
	}
	return out
}

// without returns the policy with no reference to the audience if it is gone,
// or else with only the scopes to keep, and whether that is a change.
func (p OAuthPolicy) without(audience string, keep []string, gone bool) (OAuthPolicy, bool) {
	p = clonePolicy(p)
	scopes, changed := p.Resources[audience]
	if !gone {
		next := ResourceScopes{common(scopes.Allowed, keep), common(scopes.Default, keep)}
		if changed = len(next.Allowed) != len(scopes.Allowed) || len(next.Default) != len(scopes.Default); changed {
			p.Resources[audience] = next
		}
		return p, changed
	}
	delete(p.Resources, audience)
	if p.DefaultResource == audience {
		p.DefaultResource, changed = "", true
	}
	if slices.Contains(p.IntrospectionAudiences, audience) {
		p.IntrospectionAudiences = slices.DeleteFunc(p.IntrospectionAudiences, func(a string) bool { return a == audience })
		changed = true
	}
	return p, changed
}

func (a OAuthAccess) without(audience string, keep []string, gone bool) (OAuthAccess, bool) {
	scopes, ok := a[audience]
	next := []string{}
	if !gone {
		next = common(scopes, keep)
	}
	if !ok || !gone && len(next) == len(scopes) {
		return a, false
	}
	a = cloneAccess(a)
	if len(next) == 0 {
		delete(a, audience)
	} else {
		a[audience] = next
	}
	return a, true
}

// only leaves out references to what no longer exists. Entries removed from the
// configuration file stay in the stored policy, but have no effect.
func (p OAuthPolicy) only(resources []Resource) OAuthPolicy {
	audiences := slices.Clone(p.IntrospectionAudiences)
	for audience := range p.Resources {
		audiences = append(audiences, audience)
	}
	for _, audience := range audiences {
		if audience != "userinfo" {
			r, ok := ResourceByAudience(resources, audience)
			p, _ = p.without(audience, r.Scopes, !ok)
		}
	}
	return p
}

func (a OAuthAccess) only(resources []Resource) OAuthAccess {
	for audience := range a {
		r, ok := ResourceByAudience(resources, audience)
		a, _ = a.without(audience, r.Scopes, !ok)
	}
	return a
}

func auditResource(r StoredResource) AuditParty {
	return AuditParty{Kind: "resource", ID: r.ID, Name: r.Audience}
}
