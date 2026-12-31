package identity

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"
)

// KnownBrowserTTL is how long a browser is recognised after signing in.
const KnownBrowserTTL = 90 * 24 * time.Hour

// knownBrowserMAC is keyed by the salted password hash, so changing the
// password forgets every browser and nothing needs to be stored.
func knownBrowserMAC(passwordHash, userID, payload string) string {
	mac := hmac.New(sha256.New, []byte(passwordHash))
	mac.Write([]byte("known-browser\x00" + userID + "\x00" + payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// newKnownBrowserToken marks a browser as having signed in to the account. It
// is not a credential: it only affects how failed sign-ins are limited.
func (s *Service) newKnownBrowserToken(user User) (string, error) {
	nonce, err := randomToken()
	if err != nil {
		return "", err
	}
	payload := nonce + "." + strconv.FormatInt(s.now().Add(KnownBrowserTTL).Unix(), 10)
	return payload + "." + knownBrowserMAC(user.PasswordHash, user.ID, payload), nil
}

// KnownBrowser reports whether token came from an earlier sign-in to the
// account with this email address.
func (s *Service) KnownBrowser(ctx context.Context, email, token string) (bool, error) {
	parts := strings.Split(token, ".")
	if len(token) > 128 || len(parts) != 3 {
		return false, nil
	}
	expires, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || !s.now().Before(time.Unix(expires, 0)) {
		return false, nil
	}
	var user User
	err = s.store.Read(ctx, func(tx ReadTx) error {
		var err error
		user, err = tx.UserByEmail(strings.ToLower(strings.TrimSpace(email)))
		return err
	})
	if err != nil && !errors.Is(err, ErrNotFound) {
		return false, err
	}
	found := err == nil
	key := user.PasswordHash
	if !found {
		key = s.dummyHash // do the same work for an unknown account
	}
	matches := hmac.Equal([]byte(parts[2]), []byte(knownBrowserMAC(key, user.ID, parts[0]+"."+parts[1])))
	return matches && found, nil
}
