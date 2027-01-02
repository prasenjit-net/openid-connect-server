// Package identity defines the identity domain and its transactional storage
// boundary. A database adapter can implement Store without changing HTTP or UI code.
package identity

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound     = errors.New("record not found")
	ErrConflict     = errors.New("email address is already in use")
	ErrUnauthorized = errors.New("sign in required")
	ErrForbidden    = errors.New("administrator access required")
	ErrCredentials  = errors.New("invalid email or password")
	ErrLastAdmin    = errors.New("at least one active administrator must remain")
	ErrInitialized  = errors.New("identity storage is already initialized")
)

// SessionCookieName is the browser session cookie's name, shared by the
// management API (internal/api) and the OpenID Connect protocol endpoints
// (internal/oidc) so both recognize the same signed-in browser session.
const SessionCookieName = "ocs_session"

type Role string

const (
	RoleUser  Role = "user"
	RoleAdmin Role = "admin"
)

type Profile struct {
	Claims
	Sub                 string    `json:"sub"`
	ClaimUpdatedAt      int64     `json:"updated_at"`
	EmailVerified       bool      `json:"email_verified"`
	PhoneNumberVerified bool      `json:"phone_number_verified"`
	ID                  string    `json:"id"`
	Email               string    `json:"email"`
	Name                string    `json:"name"`
	Role                Role      `json:"role"`
	Active              bool      `json:"active"`
	CreatedAt           time.Time `json:"createdAt"`
	UpdatedAt           time.Time `json:"updatedAt"`
}

type User struct {
	Profile
	PasswordHash string `json:"passwordHash"`
}

type Session struct {
	ID         string    `json:"id"`
	CreatedAt  time.Time `json:"createdAt"`
	LastSeenAt time.Time `json:"lastSeenAt"`
	Device     string    `json:"device,omitempty"`
	Address    string    `json:"address,omitempty"`
	EndedAt    time.Time `json:"endedAt,omitempty"`
	EndReason  string    `json:"endReason,omitempty"`
	Hash       string    `json:"hash"`
	UserID     string    `json:"userId"`
	CSRF       string    `json:"csrf"`
	ExpiresAt  time.Time `json:"expiresAt"`
	// AuthTime is when the credential check that created this session
	// succeeded. It is the authentication-timestamp evidence OpenID Connect's
	// auth_time claim and max_age freshness checks require. Sessions from
	// before this field existed decode with a zero value, which is always
	// treated as stale by freshness checks, forcing reauthentication.
	AuthTime time.Time `json:"authTime,omitempty"`
}

// ReadTx values are snapshots; callers cannot mutate stored records through them.
type ReadTx interface {
	LogoutMaintenanceDue(time.Time) bool
	CheckSessionCapacity(kind string) error
	LogoutOperation(string) (LogoutOperation, error)
	ListSessions() []Session
	ListAppSessions() []AppSession
	AppSession(string) (AppSession, error)
	ListLogoutDeliveries() []LogoutDelivery
	LogoutInteraction(string) (LogoutInteraction, error)
	OAuthPolicy(id string) OAuthPolicy
	OAuthAccess(id string) OAuthAccess
	// OAuthPolicies and OAuthAccesses return what is stored, by client and user.
	OAuthPolicies() map[string]OAuthPolicy
	OAuthAccesses() map[string]OAuthAccess
	OAuthResources() []StoredResource
	RefreshFamily(id string) (RefreshFamily, error)
	RefreshToken(hash string) (RefreshToken, error)
	ListRefreshFamilies() []RefreshFamily
	ListRefreshTokens() []RefreshToken
	InitialTokens() []InitialAccessToken
	InitialToken(hash string) (InitialAccessToken, error)
	RegistrationToken(clientID string) (RegistrationAccessToken, error)
	ListAuthzTransactions() []AuthzTransaction
	ListAuthorizationCodes() []AuthorizationCode
	ListAccessTokens() []AccessToken
	ListConsents() []Consent
	Client(id string) (ClientRecord, error)
	Clients() []ClientRecord
	// ClientSecretKeys counts the stored client secrets by the ID of the key
	// that encrypts them. The ID is empty for those that are not encrypted.
	ClientSecretKeys() map[string]int
	User(id string) (User, error)
	UserByEmail(email string) (User, error)
	Users() []User
	Session(hash string) (Session, error)
	AuthzTransaction(id string) (AuthzTransaction, error)
	AuthorizationCode(hash string) (AuthorizationCode, error)
	AccessToken(hash string) (AccessToken, error)
	Consent(userID, clientID string) (Consent, error)
	PasswordReset(hash string) (PasswordReset, error)
	PendingRegistration(hash string) (PendingRegistration, error)
	EmailVerification(hash string) (EmailVerification, error)
	CountAuditEntries(AuditFilter) (int, error)
	// CountAuditByHour counts matches by whole hours since filter.From, which
	// must be set. Hours without a match are absent.
	CountAuditByHour(AuditFilter) (map[int]int, error)
	// AuditEntries returns matches, newest first.
	AuditEntries(filter AuditFilter, offset, limit int) ([]AuditEntry, error)
}

// Security mutations must invalidate protocol grants atomically: SaveClient and
// DeleteClient invalidate the client's codes, transactions, consent and tokens.
// SaveUser on password/email/role/active changes, DeleteUser and
// DeleteUserSessions invalidate the user's same protocol state as well as sessions.
// The same user changes delete the user's outstanding password reset links.
// SaveUser on an email change and DeleteUser also delete the user's email
// verification links; the other changes keep them.
// SaveClient must advance UpdatedAt monotonically, even with an unchanged clock.
// DeleteClient must also delete its registration access token. Registration-token
// replacement is independent of SaveClient and must not invalidate user grants.
type Tx interface {
	// ReencryptClientSecrets encrypts all client secrets with the key in use,
	// whose ID is active, and returns how many used another one or none. The
	// secrets stay the same, so grants are kept.
	ReencryptClientSecrets(active string) int
	SaveAppSession(AppSession)
	SaveLogoutOperation(LogoutOperation)
	SaveLogoutDelivery(LogoutDelivery)
	SaveLogoutInteraction(LogoutInteraction)
	EndSession(id, actor, reason string, now time.Time)
	EndAppSession(id, actor, reason string, now time.Time)
	PruneLogoutState(time.Time)
	RemoveSessionCredential(string)
	SaveOAuthPolicy(id string, policy OAuthPolicy)
	SaveOAuthAccess(id string, access OAuthAccess)
	// The Replace methods leave existing grants alone. They are only for taking
	// permissions away; the caller revokes the tokens that depended on those.
	ReplaceOAuthPolicy(id string, policy OAuthPolicy)
	ReplaceOAuthAccess(id string, access OAuthAccess)
	SaveOAuthResource(StoredResource)
	DeleteOAuthResource(id string)
	SaveRefreshFamily(RefreshFamily)
	SaveRefreshToken(RefreshToken)
	RevokeRefreshFamily(id string, end Ending)
	SaveInitialToken(InitialAccessToken)
	SaveRegistrationToken(RegistrationAccessToken)
	DeleteRegistrationToken(clientID string)
	SaveClient(ClientRecord)
	DeleteClient(id string)
	ReadTx
	SaveUser(User) error
	DeleteUser(id string)
	SaveSession(Session)
	DeleteSession(hash string)
	DeleteUserSessions(userID string)
	PruneSessions(now time.Time)
	SaveAuthzTransaction(AuthzTransaction)
	DeleteAuthzTransaction(id string)
	SaveAuthorizationCode(AuthorizationCode)
	SaveAccessToken(AccessToken)
	RevokeAccessToken(hash string, end Ending)
	RevokeAccessTokensForUser(userID string, end Ending)
	RevokeAccessTokensForClient(clientID string, end Ending)
	RevokeAccessTokensForCode(codeHash string, end Ending)
	SaveConsent(Consent)
	PruneOIDCState(now time.Time)
	SavePasswordReset(PasswordReset)
	PrunePasswordResets(now time.Time)
	SavePendingRegistration(PendingRegistration)
	DeletePendingRegistrations(email string)
	PrunePendingRegistrations(now time.Time)
	SaveEmailVerification(EmailVerification)
	DeleteEmailVerifications(userID string)
	PruneEmailVerifications(now time.Time)
	// The audit log has no update, and PruneAudit is its only delete.
	AppendAudit(AuditEntry)
	PruneAudit(before time.Time) (int, error)
}

// Refresh families and consumed credential hashes must be retained through their
// replay-retention deadline. RevokeRefreshFamily atomically revokes every linked
// access token. Security mutations above also revoke affected refresh families.
// Whatever revokes a record also stores its Ending, unless it has ended before.
// SaveOAuthPolicy invalidates client grants; SaveOAuthAccess invalidates user
// tokens/families. A revoked consent invalidates its refresh families. Ordinary
// DeleteSession and registration-token changes leave offline grants unchanged.
//
// Store callbacks execute atomically and serializably, including concurrent
// refresh exchanges and security mutations. Write must roll back all changes when the
// callback returns an error. Callbacks must not call back into Store.
type Store interface {
	Read(context.Context, func(ReadTx) error) error
	Write(context.Context, func(Tx) error) error
}
