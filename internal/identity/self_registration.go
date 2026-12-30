package identity

import (
	"context"
	"errors"
	"time"
)

var (
	// ErrConfirmationLink covers unknown, expired, and used links alike.
	ErrConfirmationLink = errors.New("account confirmation link is invalid or has expired")
	ErrNotInitialized   = errors.New("the first administrator has not been created")
)

// PendingRegistration is a requested account whose email address is not yet
// verified. It is separate from User so that it never blocks the address, can
// not sign in, and disappears when it expires. Only the token's hash is stored.
type PendingRegistration struct {
	Hash         string    `json:"hash"`
	Name         string    `json:"name"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"passwordHash"`
	CreatedAt    time.Time `json:"createdAt"`
	ExpiresAt    time.Time `json:"expiresAt"`
}

// prepareRegistration validates a request and hashes its password. It fixes the
// role: registration can never create an administrator.
func (s *Service) prepareRegistration(ctx context.Context, name, email, password string) (User, error) {
	user, err := s.buildUser(UserInput{Name: name, Email: email, Role: RoleUser, Active: true}, password)
	if err != nil {
		return User{}, err
	}
	// An account created first would stop init from creating the administrator.
	if !s.initialized.Load() {
		ready, err := s.Initialized(ctx)
		if err != nil {
			return User{}, err
		}
		if !ready {
			return User{}, ErrNotInitialized
		}
		s.initialized.Store(true)
	}
	return user, nil
}

// RegisterUnverified creates an active account without checking that the user
// controls the email address.
func (s *Service) RegisterUnverified(ctx context.Context, name, email, password string) (Profile, error) {
	user, err := s.prepareRegistration(ctx, name, email, password)
	if err != nil {
		return Profile{}, err
	}
	err = s.store.Write(ctx, func(tx Tx) error {
		if err := tx.SaveUser(user); err != nil {
			return err
		}
		s.audit(ctx, tx, AuditUser(user.Profile), AuditUserCreate, AuditUser(user.Profile), "self-registration, email not verified")
		return nil
	})
	return user.Profile, err
}

// PrepareRegistration does all work that is independent of existing accounts,
// so it is safe to report its result to the person registering.
func (s *Service) PrepareRegistration(ctx context.Context, name, email, password string, ttl time.Duration) (PendingRegistration, error) {
	user, err := s.prepareRegistration(ctx, name, email, password)
	if err != nil {
		return PendingRegistration{}, err
	}
	return PendingRegistration{Name: user.Name, Email: user.Email, PasswordHash: user.PasswordHash, CreatedAt: user.CreatedAt, ExpiresAt: user.CreatedAt.Add(ttl)}, nil
}

// SavePendingRegistration stores the request and returns its link token. When
// the address already has an account it returns ErrConflict and that account.
func (s *Service) SavePendingRegistration(ctx context.Context, pending PendingRegistration) (string, Profile, error) {
	token, err := randomToken()
	if err != nil {
		return "", Profile{}, err
	}
	pending.Hash = SessionHash(token)
	var existing *Profile
	err = s.store.Write(ctx, func(tx Tx) error {
		existing = nil
		tx.PrunePendingRegistrations(s.now().UTC())
		user, err := tx.UserByEmail(pending.Email)
		if err == nil {
			existing = &user.Profile
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		tx.SavePendingRegistration(pending)
		return nil
	})
	if err != nil {
		return "", Profile{}, err
	}
	if existing != nil {
		return "", *existing, ErrConflict
	}
	return token, Profile{}, nil
}

// ConfirmRegistration creates the account. It needs the password as well as the
// link, so that nobody can register someone else's address with a password they
// know and rely on the owner following the link.
func (s *Service) ConfirmRegistration(ctx context.Context, token, password string) (Profile, error) {
	hash := SessionHash(token)
	find := func(tx ReadTx) (PendingRegistration, error) {
		pending, err := tx.PendingRegistration(hash)
		if errors.Is(err, ErrNotFound) || err == nil && !pending.ExpiresAt.After(s.now()) {
			return PendingRegistration{}, ErrConfirmationLink
		}
		return pending, err
	}
	var pending PendingRegistration
	if err := s.store.Read(ctx, func(tx ReadTx) error { var err error; pending, err = find(tx); return err }); err != nil {
		return Profile{}, err
	}
	if !VerifyPassword(pending.PasswordHash, password) {
		return Profile{}, ErrCredentials
	}
	id, err := randomToken()
	if err != nil {
		return Profile{}, err
	}
	now := s.now().UTC()
	user := User{Profile: Profile{ID: id, Name: pending.Name, Email: pending.Email, EmailVerified: true, Role: RoleUser, Active: true, CreatedAt: now, UpdatedAt: now}, PasswordHash: pending.PasswordHash}
	user = cloneUser(user)
	err = s.store.Write(ctx, func(tx Tx) error {
		if _, err := find(tx); err != nil {
			return err
		}
		if err := tx.SaveUser(user); err != nil {
			return err
		}
		tx.DeletePendingRegistrations(pending.Email)
		s.audit(ctx, tx, AuditUser(user.Profile), AuditUserCreate, AuditUser(user.Profile), "self-registration, email verified")
		return nil
	})
	return user.Profile, err
}

func (s *fileState) PendingRegistration(hash string) (PendingRegistration, error) {
	v, ok := s.PendingRegistrations[hash]
	if !ok {
		return PendingRegistration{}, ErrNotFound
	}
	return v, nil
}

func (s *fileState) SavePendingRegistration(v PendingRegistration) {
	if s.PendingRegistrations == nil {
		s.PendingRegistrations = map[string]PendingRegistration{}
	}
	s.PendingRegistrations[v.Hash] = v
}

func (s *fileState) DeletePendingRegistrations(email string) {
	for hash, v := range s.PendingRegistrations {
		if v.Email == email {
			delete(s.PendingRegistrations, hash)
		}
	}
}

func (s *fileState) PrunePendingRegistrations(now time.Time) {
	for hash, v := range s.PendingRegistrations {
		if !v.ExpiresAt.After(now) {
			delete(s.PendingRegistrations, hash)
		}
	}
}
