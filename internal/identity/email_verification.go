package identity

import (
	"context"
	"errors"
	"time"
)

var (
	// ErrVerificationLink covers unknown, expired, used, and replaced links
	// alike, and links for an address the account no longer has.
	ErrVerificationLink = errors.New("email verification link is invalid or has expired")
	// ErrVerificationAccount means the link works, but for another account.
	ErrVerificationAccount = errors.New("email verification link is for another account")
	ErrEmailVerified       = errors.New("email address is already verified")
)

// EmailVerification is an emailed link that proves its user controls Email.
// Only the hash of its token is stored. Unlike a PasswordReset, it survives the
// end of the user's sessions; see Tx for what deletes it.
type EmailVerification struct {
	Hash      string    `json:"hash"`
	UserID    string    `json:"userId"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// saveEmailVerification replaces the user's earlier links.
func (s *Service) saveEmailVerification(tx Tx, user Profile, token string, ttl time.Duration) {
	now := s.now().UTC()
	tx.PruneEmailVerifications(now)
	tx.DeleteEmailVerifications(user.ID)
	tx.SaveEmailVerification(EmailVerification{Hash: SessionHash(token), UserID: user.ID, Email: user.Email, CreatedAt: now, ExpiresAt: now.Add(ttl)})
}

// CreateEmailVerification returns the token for a link that verifies the
// signed-in user's own address, or ErrEmailVerified.
func (s *Service) CreateEmailVerification(ctx context.Context, hash string, ttl time.Duration) (string, Profile, error) {
	token, err := randomToken()
	if err != nil {
		return "", Profile{}, err
	}
	var owner Profile
	err = s.store.Write(ctx, func(tx Tx) error {
		p, err := s.principal(tx, hash, false)
		if err != nil {
			return err
		}
		if p.User.EmailVerified {
			return ErrEmailVerified
		}
		s.saveEmailVerification(tx, p.User, token, ttl)
		s.audit(ctx, tx, AuditUser(p.User), AuditEmailVerificationSend, AuditUser(p.User), "")
		owner = p.User
		return nil
	})
	if err != nil {
		return "", Profile{}, err
	}
	return token, owner, nil
}

// AdminCreateEmailVerification returns the token for a link that verifies
// another user's address. A verified address becomes unverified at once, until
// the user opens the link.
func (s *Service) AdminCreateEmailVerification(ctx context.Context, adminHash, id string, ttl time.Duration) (string, Profile, error) {
	token, err := randomToken()
	if err != nil {
		return "", Profile{}, err
	}
	var owner Profile
	err = s.store.Write(ctx, func(tx Tx) error {
		admin, err := s.principal(tx, adminHash, true)
		if err != nil {
			return err
		}
		if admin.User.ID == id {
			return ValidationError("Verify your own email from your profile.")
		}
		user, err := tx.User(id)
		if err != nil {
			return err
		}
		if !user.Active {
			return ValidationError("This account is disabled. Enable it before sending a verification email.")
		}
		detail := ""
		if user.EmailVerified {
			detail = "email is unverified until the link is used"
			user.EmailVerified = false
			user.UpdatedAt = s.now().UTC()
			user = cloneUser(user)
			if err := tx.SaveUser(user); err != nil {
				return err
			}
		}
		s.saveEmailVerification(tx, user.Profile, token, ttl)
		s.audit(ctx, tx, AuditUser(admin.User), AuditEmailVerificationSend, AuditUser(user.Profile), detail)
		owner = user.Profile
		return nil
	})
	if err != nil {
		return "", Profile{}, err
	}
	return token, owner, nil
}

// VerifyEmail uses up a link and marks the address it was sent to as verified.
// Only the account the link was sent for can use it: anyone may register an
// address that is not theirs, and its owner must not verify that account by
// opening the link.
func (s *Service) VerifyEmail(ctx context.Context, hash, token string) (Profile, error) {
	var result Profile
	err := s.store.Write(ctx, func(tx Tx) error {
		p, err := s.principal(tx, hash, false)
		if err != nil {
			return err
		}
		link, err := tx.EmailVerification(SessionHash(token))
		if errors.Is(err, ErrNotFound) || err == nil && !link.ExpiresAt.After(s.now()) {
			return ErrVerificationLink
		}
		if err != nil {
			return err
		}
		if link.UserID != p.User.ID {
			return ErrVerificationAccount
		}
		user, err := tx.User(link.UserID)
		if err != nil {
			return err
		}
		if user.Email != link.Email {
			return ErrVerificationLink
		}
		user.EmailVerified = true
		user.UpdatedAt = s.now().UTC()
		user = cloneUser(user)
		if err := tx.SaveUser(user); err != nil {
			return err
		}
		tx.DeleteEmailVerifications(user.ID)
		s.audit(ctx, tx, AuditUser(user.Profile), AuditEmailVerify, AuditUser(user.Profile), "used an emailed link")
		result = user.Profile
		return nil
	})
	return result, err
}

func (s *fileState) EmailVerification(hash string) (EmailVerification, error) {
	v, ok := s.EmailVerifications[hash]
	if !ok {
		return EmailVerification{}, ErrNotFound
	}
	return v, nil
}

func (s *fileState) SaveEmailVerification(v EmailVerification) {
	if s.EmailVerifications == nil {
		s.EmailVerifications = map[string]EmailVerification{}
	}
	s.EmailVerifications[v.Hash] = v
}

func (s *fileState) DeleteEmailVerifications(userID string) {
	for hash, v := range s.EmailVerifications {
		if v.UserID == userID {
			delete(s.EmailVerifications, hash)
		}
	}
}

func (s *fileState) PruneEmailVerifications(now time.Time) {
	for hash, v := range s.EmailVerifications {
		if !v.ExpiresAt.After(now) {
			delete(s.EmailVerifications, hash)
		}
	}
}
