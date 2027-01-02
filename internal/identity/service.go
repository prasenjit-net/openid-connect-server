package identity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/mail"
	"sort"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

type Service struct {
	allowLogoutHTTP     bool
	configuredResources []Resource
	store               Store
	ttl                 time.Duration
	dummyHash           string
	now                 func() time.Time
	initialized         *atomic.Bool // set once a user is known to exist
}
type Principal struct {
	User    Profile
	Session Session
}
type LoginResult struct {
	Principal
	Token string
	// KnownBrowser lets the browser be recognised by Service.KnownBrowser.
	KnownBrowser string
}
type UserInput struct {
	*Claims
	// EmailVerified is nil to keep the current value, so that saving an old copy
	// of a user cannot undo, or repeat, a verification.
	EmailVerified       *bool  `json:"email_verified"`
	PhoneNumberVerified bool   `json:"phone_number_verified"`
	Name                string `json:"name"`
	Email               string `json:"email"`
	Role                Role   `json:"role"`
	Active              bool   `json:"active"`
}
type ListOptions struct {
	Query    string
	Role     Role
	Status   string
	Page     int
	PageSize int
}
type UserList struct {
	Users    []Profile `json:"users"`
	Total    int       `json:"total"`
	Page     int       `json:"page"`
	PageSize int       `json:"pageSize"`
}

func NewService(store Store, ttl time.Duration) (*Service, error) {
	dummy, err := randomToken()
	if err != nil {
		return nil, err
	}
	hash, err := HashPassword(dummy)
	if err != nil {
		return nil, err
	}
	return &Service{store: store, ttl: ttl, dummyHash: hash, now: time.Now, initialized: new(atomic.Bool)}, nil
}
func SessionHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
func normalize(input UserInput) (UserInput, error) {
	if input.PhoneNumberVerified && (input.Claims == nil || strings.TrimSpace(input.PhoneNumber) == "") {
		return input, ValidationError("A phone number is required before it can be marked verified.")
	}
	if err := validateClaims(input.Claims); err != nil {
		return input, err
	}
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	input.Name = strings.TrimSpace(input.Name)
	address, err := mail.ParseAddress(input.Email)
	if err != nil || address.Address != input.Email || len(input.Email) > 254 {
		return input, ValidationError("Enter a valid email address.")
	}
	if !utf8.ValidString(input.Name) || utf8.RuneCountInString(input.Name) < 1 || utf8.RuneCountInString(input.Name) > 100 {
		return input, ValidationError("Name must contain 1–100 characters.")
	}
	if input.Role != RoleUser && input.Role != RoleAdmin {
		return input, ValidationError("Role must be user or admin.")
	}
	return input, nil
}
func (s *Service) buildUser(input UserInput, password string) (User, error) {
	input, err := normalize(input)
	if err != nil {
		return User{}, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return User{}, err
	}
	id, err := randomToken()
	if err != nil {
		return User{}, err
	}
	now := s.now().UTC()
	claims := Claims{}
	if input.Claims != nil {
		claims = *input.Claims
	}
	return cloneUser(User{Profile: Profile{Claims: claims, EmailVerified: input.EmailVerified != nil && *input.EmailVerified, PhoneNumberVerified: input.PhoneNumberVerified, ID: id, Name: input.Name, Email: input.Email, Role: input.Role, Active: input.Active, CreatedAt: now, UpdatedAt: now}, PasswordHash: hash}), nil
}

// ValidateNewUser reports what Bootstrap would refuse about its input.
func ValidateNewUser(name, email, password string) error {
	if _, err := normalize(UserInput{Name: name, Email: email, Role: RoleAdmin}); err != nil {
		return err
	}
	return ValidatePassword(password)
}

// Bootstrap creates the first administrator, from the command line.
func (s *Service) Bootstrap(ctx context.Context, name, email, password string) (Profile, error) {
	return s.BootstrapAs(ctx, AuditCommandLine(), name, email, password)
}

// BootstrapAs creates the first administrator, or returns ErrInitialized if
// any user exists. It stores the resources in the same transaction.
func (s *Service) BootstrapAs(ctx context.Context, actor AuditParty, name, email, password string, resources ...Resource) (Profile, error) {
	user, err := s.buildUser(UserInput{Name: name, Email: email, Role: RoleAdmin, Active: true}, password)
	if err != nil {
		return Profile{}, err
	}
	err = s.store.Write(ctx, func(tx Tx) error {
		if len(tx.Users()) != 0 {
			return ErrInitialized
		}
		if err := tx.SaveUser(user); err != nil {
			return err
		}
		s.audit(ctx, tx, actor, AuditUserCreate, AuditUser(user.Profile), "first administrator")
		for _, r := range resources {
			if _, err := s.addResource(ctx, tx, actor, r); err != nil && !errors.Is(err, ErrResourceExists) {
				return err
			}
		}
		return nil
	})
	return user.Profile, err
}
func (s *Service) Initialized(ctx context.Context) (bool, error) {
	var yes bool
	err := s.store.Read(ctx, func(tx ReadTx) error { yes = len(tx.Users()) > 0; return nil })
	return yes, err
}

func (s *Service) principal(tx ReadTx, hash string, admin bool) (Principal, error) {
	sess, err := tx.Session(hash)
	if err != nil || !sess.ExpiresAt.After(s.now()) {
		return Principal{}, ErrUnauthorized
	}
	user, err := tx.User(sess.UserID)
	if err != nil || !user.Active {
		return Principal{}, ErrUnauthorized
	}
	if admin && user.Role != RoleAdmin {
		return Principal{}, ErrForbidden
	}
	return Principal{User: user.Profile, Session: sess}, nil
}
func (s *Service) Authenticate(ctx context.Context, hash string) (Principal, error) {
	var p Principal
	err := s.store.Read(ctx, func(tx ReadTx) error { var err error; p, err = s.principal(tx, hash, false); return err })
	return p, err
}
func (s *Service) Login(ctx context.Context, email, password, oldHash string) (LoginResult, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	var found User
	err := s.store.Read(ctx, func(tx ReadTx) error { var err error; found, err = tx.UserByEmail(email); return err })
	if err != nil && !errors.Is(err, ErrNotFound) {
		return LoginResult{}, err
	}
	hash := found.PasswordHash
	if err != nil {
		hash = s.dummyHash
	}
	// Every refusal does the same work, so timing does not reveal the reason.
	refuse := func() (LoginResult, error) {
		if err := s.AuditSignInFailure(ctx, found.Profile, ""); err != nil {
			return LoginResult{}, err
		}
		return LoginResult{}, ErrCredentials
	}
	if !VerifyPassword(hash, password) || err != nil || !found.Active {
		return refuse()
	}
	token, err := randomToken()
	if err != nil {
		return LoginResult{}, err
	}
	csrf, err := randomToken()
	if err != nil {
		return LoginResult{}, err
	}
	id, err := randomToken()
	if err != nil {
		return LoginResult{}, err
	}
	knownBrowser, err := s.newKnownBrowserToken(found)
	if err != nil {
		return LoginResult{}, err
	}
	now := s.now().UTC()
	result := LoginResult{Token: token, KnownBrowser: knownBrowser, Principal: Principal{User: found.Profile, Session: Session{ID: id, CreatedAt: now, LastSeenAt: now, Hash: SessionHash(token), UserID: found.ID, CSRF: csrf, ExpiresAt: now.Add(s.ttl), AuthTime: now}}}
	err = s.store.Write(ctx, func(tx Tx) error {
		current, err := tx.User(found.ID)
		if err != nil || !current.Active || current.PasswordHash != found.PasswordHash || current.Email != found.Email {
			return ErrCredentials
		}
		result.User = current.Profile
		tx.PruneLogoutState(s.now())
		if err := tx.CheckSessionCapacity("op"); err != nil {
			return err
		}
		if old, e := tx.Session(oldHash); e == nil && old.UserID == found.ID && old.ExpiresAt.After(now) {
			result.Session.ID = old.ID
			result.Session.CreatedAt = old.CreatedAt
			result.Session.Device, result.Session.Address = old.Device, old.Address
			tx.RemoveSessionCredential(oldHash)
		} else if e == nil {
			tx.EndSession(old.ID, found.ID, "account_switch", now)
			s.audit(WithAuditSession(ctx, old.ID), tx, AuditUser(current.Profile), AuditSignOut, AuditUserByID(tx, old.UserID), "another account signed in")
		}
		tx.SaveSession(result.Session)
		s.audit(WithAuditSession(ctx, result.Session.ID), tx, AuditUser(current.Profile), AuditSignIn, AuditUser(current.Profile), "")
		return nil
	})
	if errors.Is(err, ErrCredentials) {
		return refuse()
	}
	return result, err
}
func (s *Service) Logout(ctx context.Context, hash string) error {
	return s.store.Write(ctx, func(tx Tx) error {
		if session, err := tx.Session(hash); err == nil {
			tx.EndSession(session.ID, session.UserID, "sign_out", s.now())
			user := AuditUserByID(tx, session.UserID)
			s.audit(WithAuditSession(ctx, session.ID), tx, user, AuditSignOut, user, "")
		}
		return nil
	})
}

func (s *Service) GetUser(ctx context.Context, hash, id string) (Profile, error) {
	var result Profile
	err := s.store.Read(ctx, func(tx ReadTx) error {
		if _, err := s.principal(tx, hash, true); err != nil {
			return err
		}
		user, err := tx.User(id)
		if err != nil {
			return err
		}
		result = user.Profile
		return nil
	})
	return result, err
}
func (s *Service) ListUsers(ctx context.Context, hash string, opts ListOptions) (UserList, error) {
	if opts.Page < 1 {
		opts.Page = 1
	}
	if opts.PageSize < 1 || opts.PageSize > 100 {
		opts.PageSize = 10
	}
	if opts.Role != "" && opts.Role != RoleAdmin && opts.Role != RoleUser {
		return UserList{}, ValidationError("Invalid role filter.")
	}
	if opts.Status != "" && opts.Status != "active" && opts.Status != "disabled" {
		return UserList{}, ValidationError("Invalid status filter.")
	}
	result := UserList{Users: []Profile{}, Page: opts.Page, PageSize: opts.PageSize}
	q := strings.ToLower(strings.TrimSpace(opts.Query))
	err := s.store.Read(ctx, func(tx ReadTx) error {
		if _, err := s.principal(tx, hash, true); err != nil {
			return err
		}
		for _, u := range tx.Users() {
			if q != "" && !strings.Contains(strings.ToLower(u.Name+" "+u.Email), q) {
				continue
			}
			if opts.Role != "" && u.Role != opts.Role {
				continue
			}
			if opts.Status == "active" && !u.Active || opts.Status == "disabled" && u.Active {
				continue
			}
			result.Users = append(result.Users, u.Profile)
		}
		return nil
	})
	if err != nil {
		return result, err
	}
	sort.Slice(result.Users, func(i, j int) bool {
		a, b := result.Users[i], result.Users[j]
		if a.CreatedAt.Equal(b.CreatedAt) {
			return a.ID < b.ID
		}
		return a.CreatedAt.After(b.CreatedAt)
	})
	result.Total = len(result.Users)
	// Bound page before multiplication to avoid overflow from untrusted input.
	maxPage := (result.Total + opts.PageSize - 1) / opts.PageSize
	if maxPage < 1 {
		maxPage = 1
	}
	if result.Page > maxPage {
		result.Page = maxPage
	}
	start := (result.Page - 1) * opts.PageSize
	end := start + opts.PageSize
	if end > result.Total {
		end = result.Total
	}
	result.Users = result.Users[start:end]
	return result, nil
}
func (s *Service) CreateUser(ctx context.Context, hash string, input UserInput, password string) (Profile, error) {
	// Check permissions before doing expensive password hashing.
	p, err := s.Authenticate(ctx, hash)
	if err != nil {
		return Profile{}, err
	}
	if p.User.Role != RoleAdmin {
		return Profile{}, ErrForbidden
	}
	if input.Role == "" {
		input.Role = RoleUser
	}
	input.Active = true
	user, err := s.buildUser(input, password)
	if err != nil {
		return Profile{}, err
	}
	err = s.store.Write(ctx, func(tx Tx) error {
		p, err := s.principal(tx, hash, true)
		if err != nil {
			return err
		}
		if err := tx.SaveUser(user); err != nil {
			return err
		}
		s.audit(ctx, tx, AuditUser(p.User), AuditUserCreate, AuditUser(user.Profile), "role: "+string(user.Role))
		return nil
	})
	return user.Profile, err
}
func lastAdmin(tx ReadTx, user User) bool {
	if user.Role != RoleAdmin || !user.Active {
		return false
	}
	for _, other := range tx.Users() {
		if other.ID != user.ID && other.Role == RoleAdmin && other.Active {
			return false
		}
	}
	return true
}
func (s *Service) UpdateUser(ctx context.Context, hash, id string, input UserInput) (Profile, error) {
	input, err := normalize(input)
	if err != nil {
		return Profile{}, err
	}
	var result Profile
	err = s.store.Write(ctx, func(tx Tx) error {
		p, err := s.principal(tx, hash, true)
		if err != nil {
			return err
		}
		user, err := tx.User(id)
		if err != nil {
			return err
		}
		before := user.Profile
		if (!input.Active || input.Role != RoleAdmin) && lastAdmin(tx, user) {
			return ErrLastAdmin
		}
		if user.Role != input.Role || user.Active != input.Active || user.Email != input.Email {
			tx.DeleteUserSessions(id)
		}
		if input.Claims != nil {
			user.Claims = *input.Claims
		}
		if input.EmailVerified != nil {
			user.EmailVerified = *input.EmailVerified
		} else if user.Email != input.Email {
			user.EmailVerified = false
		}
		user.PhoneNumberVerified = input.PhoneNumberVerified
		user.Name = input.Name
		user.Email = input.Email
		user.Role = input.Role
		user.Active = input.Active
		user.UpdatedAt = s.now().UTC()
		user = cloneUser(user)
		if err = tx.SaveUser(user); err != nil {
			return err
		}
		s.auditUserUpdate(ctx, tx, AuditUser(p.User), before, user.Profile)
		result = user.Profile
		return nil
	})
	return result, err
}
func (s *Service) DeleteUser(ctx context.Context, hash, id string) error {
	return s.store.Write(ctx, func(tx Tx) error {
		p, err := s.principal(tx, hash, true)
		if err != nil {
			return err
		}
		user, err := tx.User(id)
		if err != nil {
			return err
		}
		if lastAdmin(tx, user) {
			return ErrLastAdmin
		}
		tx.DeleteUser(id)
		s.audit(ctx, tx, AuditUser(p.User), AuditUserDelete, AuditUser(user.Profile), "")
		return nil
	})
}
func (s *Service) UpdateProfile(ctx context.Context, hash string, input ProfileInput) (Profile, error) {
	if err := validateClaims(input.Claims); err != nil {
		return Profile{}, err
	}
	var result Profile
	err := s.store.Write(ctx, func(tx Tx) error {
		p, err := s.principal(tx, hash, false)
		if err != nil {
			return err
		}
		u, err := tx.User(p.User.ID)
		if err != nil {
			return err
		}
		before := u.Profile
		email := u.Email
		if input.Email != nil {
			email = *input.Email
		}
		normalized, err := normalize(UserInput{Name: input.Name, Email: email, Role: u.Role, Active: u.Active})
		if err != nil {
			return err
		}
		if normalized.Email != u.Email {
			u.EmailVerified = false
		}
		if input.Claims != nil {
			if input.PhoneNumber != u.PhoneNumber {
				u.PhoneNumberVerified = false
			}
			u.Claims = *input.Claims
		}
		u.Name = normalized.Name
		u.Email = normalized.Email
		u.UpdatedAt = s.now().UTC()
		u = cloneUser(u)
		if err = tx.SaveUser(u); err != nil {
			return err
		}
		s.auditUserUpdate(ctx, tx, AuditUser(before), before, u.Profile)
		result = u.Profile
		return nil
	})
	return result, err
}
func (s *Service) ChangePassword(ctx context.Context, hash, current, password string) error {
	var original User
	err := s.store.Read(ctx, func(tx ReadTx) error {
		p, err := s.principal(tx, hash, false)
		if err != nil {
			return err
		}
		original, err = tx.User(p.User.ID)
		return err
	})
	if err != nil {
		return err
	}
	if !VerifyPassword(original.PasswordHash, current) {
		// Repeated failures can mean that someone is using a stolen session.
		user := AuditUser(original.Profile)
		if err := s.store.Write(ctx, func(tx Tx) error {
			Audit(ctx, tx, s.now(), AuditEntry{Action: AuditPasswordChange, Result: AuditFailure, Actor: user, Target: user, Detail: "current password was incorrect"})
			return nil
		}); err != nil {
			return err
		}
		return ValidationError("Current password is incorrect.")
	}
	if current == password {
		return ValidationError("Choose a different password.")
	}
	encoded, err := HashPassword(password)
	if err != nil {
		return err
	}
	return s.store.Write(ctx, func(tx Tx) error {
		p, err := s.principal(tx, hash, false)
		if err != nil {
			return err
		}
		u, err := tx.User(p.User.ID)
		if err != nil {
			return err
		}
		if u.PasswordHash != original.PasswordHash {
			return ErrUnauthorized
		}
		u.PasswordHash = encoded
		u.UpdatedAt = s.now().UTC()
		if err = tx.SaveUser(u); err != nil {
			return err
		}
		tx.DeleteUserSessions(u.ID)
		s.audit(ctx, tx, AuditUser(u.Profile), AuditPasswordChange, AuditUser(u.Profile), "")
		return nil
	})
}

// ConfigureLogoutURLs is called once at server construction.
func (s *Service) ConfigureLogoutURLs(allowHTTP bool) { s.allowLogoutHTTP = allowHTTP }
