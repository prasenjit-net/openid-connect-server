package identity

import (
	"context"
	"errors"
	"strings"
	"time"
)

// ErrResetLink deliberately covers unknown, expired, used, and superseded
// links alike.
var ErrResetLink = errors.New("password reset link is invalid or has expired")

// PasswordReset is a pending emailed reset link. Only the hash of its token is
// stored. Security changes to the user delete it; see Tx.
type PasswordReset struct {
	Hash      string    `json:"hash"`
	UserID    string    `json:"userId"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// CreatePasswordReset returns the token for a new reset link, or ErrNotFound
// when no active account uses the address. Both outcomes perform a store
// write, so contention does not reveal which one occurred.
func (s *Service) CreatePasswordReset(ctx context.Context, email string, ttl time.Duration) (string, Profile, error) {
	token, err := randomToken()
	if err != nil {
		return "", Profile{}, err
	}
	now := s.now().UTC()
	var owner Profile
	found := false
	err = s.store.Write(ctx, func(tx Tx) error {
		// Backends may retry this callback.
		owner, found = Profile{}, false
		tx.PrunePasswordResets(now)
		user, err := tx.UserByEmail(strings.ToLower(strings.TrimSpace(email)))
		if errors.Is(err, ErrNotFound) || err == nil && !user.Active {
			return nil
		}
		if err != nil {
			return err
		}
		owner, found = user.Profile, true
		tx.SavePasswordReset(PasswordReset{Hash: SessionHash(token), UserID: user.ID, CreatedAt: now, ExpiresAt: now.Add(ttl)})
		return nil
	})
	if err != nil {
		return "", Profile{}, err
	}
	if !found {
		return "", Profile{}, ErrNotFound
	}
	return token, owner, nil
}

// AdminCreatePasswordReset signs another user out everywhere, revokes their
// grants, and returns the token for a new reset link. Their current password
// keeps working until they choose a new one.
func (s *Service) AdminCreatePasswordReset(ctx context.Context, adminHash, id string, ttl time.Duration) (string, Profile, error) {
	token, err := randomToken()
	if err != nil {
		return "", Profile{}, err
	}
	now := s.now().UTC()
	var owner Profile
	err = s.store.Write(ctx, func(tx Tx) error {
		admin, err := s.principal(tx, adminHash, true)
		if err != nil {
			return err
		}
		if admin.User.ID == id {
			return ValidationError("Change your own password from your profile.")
		}
		user, err := tx.User(id)
		if err != nil {
			return err
		}
		if !user.Active {
			return ValidationError("This account is disabled. Enable it before sending a password reset.")
		}
		// This also deletes earlier reset links, so it must precede the new one.
		tx.DeleteUserSessions(id)
		tx.PrunePasswordResets(now)
		tx.SavePasswordReset(PasswordReset{Hash: SessionHash(token), UserID: id, CreatedAt: now, ExpiresAt: now.Add(ttl)})
		s.audit(ctx, tx, AuditUser(admin.User), AuditPasswordResetSend, AuditUser(user.Profile), "all sessions ended and app access revoked")
		owner = user.Profile
		return nil
	})
	if err != nil {
		return "", Profile{}, err
	}
	return token, owner, nil
}

func (s *Service) passwordResetUser(tx ReadTx, token string) (User, error) {
	reset, err := tx.PasswordReset(SessionHash(token))
	if errors.Is(err, ErrNotFound) || err == nil && !reset.ExpiresAt.After(s.now()) {
		return User{}, ErrResetLink
	}
	if err != nil {
		return User{}, err
	}
	user, err := tx.User(reset.UserID)
	if errors.Is(err, ErrNotFound) || err == nil && !user.Active {
		return User{}, ErrResetLink
	}
	return user, err
}

// ResetPassword consumes a reset link. Saving the new password ends the user's
// sessions, revokes their grants, and deletes every outstanding reset link.
func (s *Service) ResetPassword(ctx context.Context, token, password string) (Profile, error) {
	// Reject bad links before doing expensive password hashing.
	if err := s.store.Read(ctx, func(tx ReadTx) error { _, err := s.passwordResetUser(tx, token); return err }); err != nil {
		return Profile{}, err
	}
	encoded, err := HashPassword(password)
	if err != nil {
		return Profile{}, err
	}
	var result Profile
	err = s.store.Write(ctx, func(tx Tx) error {
		user, err := s.passwordResetUser(tx, token)
		if err != nil {
			return err
		}
		user.PasswordHash = encoded
		user.UpdatedAt = s.now().UTC()
		if err := tx.SaveUser(user); err != nil {
			return err
		}
		s.audit(ctx, tx, AuditUser(user.Profile), AuditPasswordReset, AuditUser(user.Profile), "used an emailed link")
		result = user.Profile
		return nil
	})
	return result, err
}

func (s *fileState) PasswordReset(hash string) (PasswordReset, error) {
	v, ok := s.PasswordResets[hash]
	if !ok {
		return PasswordReset{}, ErrNotFound
	}
	return v, nil
}

func (s *fileState) SavePasswordReset(v PasswordReset) {
	if s.PasswordResets == nil {
		s.PasswordResets = map[string]PasswordReset{}
	}
	s.PasswordResets[v.Hash] = v
}

func (s *fileState) PrunePasswordResets(now time.Time) {
	for hash, v := range s.PasswordResets {
		if !v.ExpiresAt.After(now) {
			delete(s.PasswordResets, hash)
		}
	}
}
