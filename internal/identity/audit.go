package identity

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
)

type AuditAction string

const (
	AuditSignIn                  AuditAction = "user.sign_in"
	AuditSignOut                 AuditAction = "user.sign_out"
	AuditSessionEnd              AuditAction = "session.end"
	AuditUserCreate              AuditAction = "user.create"
	AuditUserUpdate              AuditAction = "user.update"
	AuditUserRole                AuditAction = "user.role_change"
	AuditUserEnable              AuditAction = "user.enable"
	AuditUserDisable             AuditAction = "user.disable"
	AuditUserDelete              AuditAction = "user.delete"
	AuditUserPermissions         AuditAction = "user.permissions"
	AuditPasswordChange          AuditAction = "password.change"
	AuditPasswordResetSend       AuditAction = "password.reset_send"
	AuditPasswordReset           AuditAction = "password.reset"
	AuditEmailVerificationSend   AuditAction = "email.verification_send"
	AuditEmailVerify             AuditAction = "email.verify"
	AuditClientCreate            AuditAction = "client.create"
	AuditClientUpdate            AuditAction = "client.update"
	AuditClientDelete            AuditAction = "client.delete"
	AuditClientSecret            AuditAction = "client.secret_rotate"
	AuditClientPermissions       AuditAction = "client.permissions"
	AuditRegistrationTokenIssue  AuditAction = "registration_token.issue"
	AuditRegistrationTokenRevoke AuditAction = "registration_token.revoke"
	AuditTokenRevoke             AuditAction = "token.revoke"
	AuditTokenReuse              AuditAction = "token.reuse"
	AuditConsentGrant            AuditAction = "consent.grant"
	AuditConsentRefuse           AuditAction = "consent.refuse"
	AuditConsentRevoke           AuditAction = "consent.revoke"
	AuditAuthorizationRevoke     AuditAction = "authorization.revoke"
	AuditKeyCreate               AuditAction = "signing_key.create"
	AuditKeyRotate               AuditAction = "signing_key.rotate"
	AuditKeyAssign               AuditAction = "signing_key.assign"
	AuditKeyDelete               AuditAction = "signing_key.delete"
	AuditSecretKeyCreate         AuditAction = "encryption_key.create"
	AuditSecretKeyRotate         AuditAction = "encryption_key.rotate"
	AuditSecretKeyAssign         AuditAction = "encryption_key.assign"
	AuditSecretKeyDelete         AuditAction = "encryption_key.delete"
	AuditResourceCreate          AuditAction = "resource.create"
	AuditResourceUpdate          AuditAction = "resource.update"
	AuditResourceEnable          AuditAction = "resource.enable"
	AuditResourceDisable         AuditAction = "resource.disable"
	AuditResourceDelete          AuditAction = "resource.delete"
)

var auditActions = []AuditAction{
	AuditSignIn, AuditSignOut, AuditSessionEnd, AuditUserCreate, AuditUserUpdate, AuditUserRole, AuditUserEnable, AuditUserDisable,
	AuditUserDelete, AuditUserPermissions, AuditPasswordChange, AuditPasswordResetSend, AuditPasswordReset, AuditEmailVerificationSend, AuditEmailVerify, AuditClientCreate,
	AuditClientUpdate, AuditClientDelete, AuditClientSecret, AuditClientPermissions, AuditRegistrationTokenIssue,
	AuditRegistrationTokenRevoke, AuditTokenRevoke, AuditTokenReuse, AuditConsentGrant, AuditConsentRefuse, AuditConsentRevoke, AuditAuthorizationRevoke, AuditKeyCreate, AuditKeyRotate, AuditKeyAssign, AuditKeyDelete,
	AuditSecretKeyCreate, AuditSecretKeyRotate, AuditSecretKeyAssign, AuditSecretKeyDelete,
	AuditResourceCreate, AuditResourceUpdate, AuditResourceEnable, AuditResourceDisable, AuditResourceDelete,
}

const (
	AuditSuccess = "success"
	AuditFailure = "failure"
)

// AuditParty is a snapshot: it stays readable after its record is deleted.
type AuditParty struct {
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
}

// AuditEntry must never hold a password, token, secret, or a hash of one.
type AuditEntry struct {
	// ID starts with the time, so sorting by it sorts chronologically.
	ID        string      `json:"id"`
	At        time.Time   `json:"at"`
	Action    AuditAction `json:"action"`
	Result    string      `json:"result"`
	Actor     AuditParty  `json:"actor"`
	Target    AuditParty  `json:"target"`
	Detail    string      `json:"detail,omitempty"`
	Address   string      `json:"address,omitempty"`
	RequestID string      `json:"requestId,omitempty"`
	// SessionID is the browser session that the event is about, or in which it
	// happened.
	SessionID string `json:"sessionId,omitempty"`
}

// AuditFilter selects entries. Each word of Query must be in the parties, the
// detail, the address, the request ID or the session ID, ignoring case. From is
// inclusive and To is exclusive.
type AuditFilter struct {
	Query  string
	Action AuditAction
	Result string
	From   time.Time
	To     time.Time
}

type AuditList struct {
	Entries  []AuditEntry `json:"entries"`
	Total    int          `json:"total"`
	Page     int          `json:"page"`
	PageSize int          `json:"pageSize"`
}

type auditRequestKey struct{}
type auditRequest struct{ address, id, session string }

// WithAuditRequest attaches the origin of a request to entries recorded for it.
func WithAuditRequest(ctx context.Context, address, requestID string) context.Context {
	return context.WithValue(ctx, auditRequestKey{}, auditRequest{address: address, id: requestID})
}

// WithAuditSession attaches the browser session that entries are about, or in
// which the events happen. An empty ID leaves the session that ctx has.
func WithAuditSession(ctx context.Context, sessionID string) context.Context {
	request, _ := ctx.Value(auditRequestKey{}).(auditRequest)
	if sessionID != "" {
		request.session = sessionID
	}
	return context.WithValue(ctx, auditRequestKey{}, request)
}

// requestAddress is where the request came from, if ctx is that of a request.
func requestAddress(ctx context.Context) string {
	request, _ := ctx.Value(auditRequestKey{}).(auditRequest)
	return auditText(request.address, 64)
}

// auditText keeps outside input, such as a request ID header, bounded and
// storable by every backend.
func auditText(value string, limit int) string {
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(value, ""))
	if runes := []rune(value); len(runes) > limit {
		value = string(runes[:limit-1]) + "…"
	}
	return value
}

// Audit records an event in the transaction that makes the change, so neither
// can be stored without the other.
func Audit(ctx context.Context, tx Tx, now time.Time, e AuditEntry) {
	suffix := make([]byte, 8)
	_, _ = rand.Read(suffix) // never fails; see crypto/rand
	e.At = now.UTC()
	e.ID = fmt.Sprintf("%016x%s", e.At.UnixNano(), hex.EncodeToString(suffix))
	if e.Result == "" {
		e.Result = AuditSuccess
	}
	request, _ := ctx.Value(auditRequestKey{}).(auditRequest)
	e.Address = requestAddress(ctx)
	e.RequestID = auditText(request.id, 128)
	e.SessionID = request.session
	e.Detail = auditText(e.Detail, 1000)
	for _, party := range []*AuditParty{&e.Actor, &e.Target} {
		party.ID = auditText(party.ID, 300)
		party.Name = auditText(party.Name, 300)
	}
	tx.AppendAudit(e)
}

func (s *Service) audit(ctx context.Context, tx Tx, actor AuditParty, action AuditAction, target AuditParty, detail string) {
	Audit(ctx, tx, s.now(), AuditEntry{Action: action, Actor: actor, Target: target, Detail: detail})
}

func AuditUser(u Profile) AuditParty { return AuditParty{Kind: "user", ID: u.ID, Name: u.Email} }
func AuditClient(c ClientRecord) AuditParty {
	return AuditParty{Kind: "client", ID: c.ID, Name: c.DisplayName()}
}
func AuditSystem() AuditParty { return AuditParty{Kind: "system", Name: "Server"} }

// AuditCommandLine is whoever can run this program on the server.
func AuditCommandLine() AuditParty { return AuditParty{Kind: "system", Name: "Command line"} }

// AuditBrowserSetup is whoever completes the setup page of a new server.
func AuditBrowserSetup() AuditParty { return AuditParty{Kind: "system", Name: "Browser setup"} }

// AuditUserByID names a user when they still exist.
func AuditUserByID(tx ReadTx, id string) AuditParty {
	if u, err := tx.User(id); err == nil {
		return AuditUser(u.Profile)
	}
	return AuditParty{Kind: "user", ID: id}
}
func auditClientByID(tx ReadTx, id string) AuditParty {
	if c, err := tx.Client(id); err == nil {
		return AuditClient(c)
	}
	return AuditParty{Kind: "client", ID: id}
}

// AuditSignInFailure records a refused sign-in. user is the zero value when no
// account matched. What was typed is then left out: it may be a password
// entered in the wrong field.
func (s *Service) AuditSignInFailure(ctx context.Context, user Profile, detail string) error {
	party := AuditParty{Kind: "user", Name: "Unknown account"}
	if user.ID != "" {
		party = AuditUser(user)
	}
	return s.store.Write(ctx, func(tx Tx) error {
		Audit(ctx, tx, s.now(), AuditEntry{Action: AuditSignIn, Result: AuditFailure, Actor: party, Target: party, Detail: detail})
		return nil
	})
}

// AuditSigningKey records a change to a key. Keys are files, so this cannot
// share a transaction with the change itself.
func (s *Service) AuditSigningKey(ctx context.Context, actor AuditParty, action AuditAction, keyID, label, detail string) error {
	return s.store.Write(ctx, func(tx Tx) error {
		s.audit(ctx, tx, actor, action, AuditParty{Kind: "signing_key", ID: keyID, Name: label}, detail)
		return nil
	})
}

// auditUserUpdate records role and status changes as events of their own.
func (s *Service) auditUserUpdate(ctx context.Context, tx Tx, actor AuditParty, before, after Profile) {
	target := AuditUser(after)
	if before.Role != after.Role {
		s.audit(ctx, tx, actor, AuditUserRole, target, fmt.Sprintf("%s → %s", before.Role, after.Role))
	}
	if before.Active != after.Active {
		action := AuditUserDisable
		if after.Active {
			action = AuditUserEnable
		}
		s.audit(ctx, tx, actor, action, target, "")
	}
	details := []string{}
	if before.Email != after.Email {
		details = append(details, fmt.Sprintf("email: %s → %s", before.Email, after.Email))
	}
	// These are recorded above, or are not part of the change.
	ignored := []string{"id", "sub", "email", "role", "active", "createdAt", "updatedAt", "updated_at"}
	if changed := changedFields(before, after, ignored...); len(changed) > 0 {
		details = append(details, "changed: "+strings.Join(changed, ", "))
	}
	if len(details) > 0 {
		s.audit(ctx, tx, actor, AuditUserUpdate, target, strings.Join(details, "; "))
	}
}

// changedFields names the JSON fields that differ. Values are left out because
// they can be personal data.
func changedFields(before, after any, ignored ...string) []string {
	fields := func(v any) map[string]json.RawMessage {
		out := map[string]json.RawMessage{}
		data, err := json.Marshal(v)
		if err == nil {
			_ = json.Unmarshal(data, &out)
		}
		return out
	}
	a, b := fields(before), fields(after)
	changed := []string{}
	for key := range a {
		if !bytes.Equal(a[key], b[key]) {
			changed = append(changed, key)
		}
	}
	for key := range b {
		if _, ok := a[key]; !ok {
			changed = append(changed, key)
		}
	}
	changed = slices.DeleteFunc(changed, func(key string) bool { return slices.Contains(ignored, key) })
	sort.Strings(changed)
	return changed
}

const noChanges = "saved without changes"

func changedOrNone(changed []string) string {
	if len(changed) == 0 {
		return noChanges
	}
	return "changed: " + strings.Join(changed, ", ")
}

// scopeChanges describes added and removed scopes for each resource.
func scopeChanges(before, after OAuthAccess) string {
	audiences := []string{}
	for aud := range before {
		audiences = append(audiences, aud)
	}
	for aud := range after {
		if _, ok := before[aud]; !ok {
			audiences = append(audiences, aud)
		}
	}
	sort.Strings(audiences)
	out := []string{}
	for _, aud := range audiences {
		changes := []string{}
		for _, scope := range after[aud] {
			if !slices.Contains(before[aud], scope) {
				changes = append(changes, "+"+scope)
			}
		}
		for _, scope := range before[aud] {
			if !slices.Contains(after[aud], scope) {
				changes = append(changes, "-"+scope)
			}
		}
		if len(changes) > 0 {
			out = append(out, aud+": "+strings.Join(changes, " "))
		}
	}
	if len(out) == 0 {
		return noChanges
	}
	return strings.Join(out, "; ")
}

const (
	auditPageSize = 25
	// MaxAuditExport bounds the memory one export uses.
	MaxAuditExport = 50000
)

func (f *AuditFilter) validate() error {
	f.Query = strings.TrimSpace(f.Query)
	if f.Action != "" && !slices.Contains(auditActions, f.Action) {
		return ValidationError("Invalid action filter.")
	}
	if f.Result != "" && f.Result != AuditSuccess && f.Result != AuditFailure {
		return ValidationError("Invalid result filter.")
	}
	return nil
}

func (s *Service) AuditLog(ctx context.Context, hash string, filter AuditFilter, page int) (AuditList, error) {
	result := AuditList{Entries: []AuditEntry{}, Page: page, PageSize: auditPageSize}
	if err := filter.validate(); err != nil {
		return result, err
	}
	err := s.store.Read(ctx, func(tx ReadTx) error {
		if _, err := s.principal(tx, hash, true); err != nil {
			return err
		}
		var err error
		if result.Total, err = tx.CountAuditEntries(filter); err != nil {
			return err
		}
		result.Page = max(1, min(page, (result.Total+auditPageSize-1)/auditPageSize))
		result.Entries, err = tx.AuditEntries(filter, (result.Page-1)*auditPageSize, auditPageSize)
		return err
	})
	return result, err
}

// ExportAuditLog refuses, rather than truncates, an export that is too large.
func (s *Service) ExportAuditLog(ctx context.Context, hash string, filter AuditFilter) ([]AuditEntry, error) {
	if err := filter.validate(); err != nil {
		return nil, err
	}
	var entries []AuditEntry
	err := s.store.Read(ctx, func(tx ReadTx) error {
		if _, err := s.principal(tx, hash, true); err != nil {
			return err
		}
		total, err := tx.CountAuditEntries(filter)
		if err != nil {
			return err
		}
		if total > MaxAuditExport {
			return ValidationError(fmt.Sprintf("%d entries match, and an export can hold %d. Choose a shorter period.", total, MaxAuditExport))
		}
		entries, err = tx.AuditEntries(filter, 0, MaxAuditExport)
		return err
	})
	return entries, err
}

// PruneAuditLog deletes entries older than the retention period and reports how
// many. Nothing else deletes entries.
func (s *Service) PruneAuditLog(ctx context.Context, retention time.Duration) (int, error) {
	deleted := 0
	err := s.store.Write(ctx, func(tx Tx) error {
		var err error
		deleted, err = tx.PruneAudit(s.now().UTC().Add(-retention))
		return err
	})
	return deleted, err
}

func (f AuditFilter) matches(e AuditEntry) bool {
	if f.Action != "" && e.Action != f.Action || f.Result != "" && e.Result != f.Result {
		return false
	}
	if !f.From.IsZero() && e.At.Before(f.From) || !f.To.IsZero() && !e.At.Before(f.To) {
		return false
	}
	return matchesWords(f.Query, e.Actor.ID, e.Actor.Name, e.Target.ID, e.Target.Name, e.Detail, e.Address, e.RequestID, e.SessionID)
}

// policyChanges names changed settings, and lists changed scopes.
func policyChanges(before, after OAuthPolicy) string {
	scopes := func(p OAuthPolicy) OAuthAccess {
		out := OAuthAccess{}
		for aud, v := range p.Resources {
			out[aud] = v.Allowed
		}
		return out
	}
	detail := changedOrNone(changedFields(clonePolicy(before), clonePolicy(after)))
	if changes := scopeChanges(scopes(before), scopes(after)); changes != noChanges {
		detail += "; " + changes
	}
	return detail
}

func auditInitialToken(t InitialAccessToken) AuditParty {
	return AuditParty{Kind: "registration_token", ID: t.ID, Name: t.Label}
}

// auditRevocation describes an activity record by its client and user. Its ID
// is left out because it is derived from the credential.
func (s *Service) auditRevocation(ctx context.Context, tx Tx, actor AuditParty, r ActivityRecord) {
	action, name := AuditTokenRevoke, "access token"
	switch r.Kind {
	case "refresh":
		name = "refresh token"
	case "codes":
		action, name = AuditAuthorizationRevoke, "authorization code"
	case "transactions":
		action, name = AuditAuthorizationRevoke, "sign-in request"
	case "consents":
		action, name = AuditConsentRevoke, "consent"
	}
	if r.UserID != "" {
		name += " of " + AuditUserByID(tx, r.UserID).Name
	}
	s.audit(WithAuditSession(ctx, r.SessionID), tx, actor, action, auditClientByID(tx, r.ClientID), name)
}
