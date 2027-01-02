package identity

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// SecretKeyInfo describes a key that encrypts client secrets. It never holds
// the key itself.
type SecretKeyInfo struct {
	ID        string     `json:"id"`
	Label     string     `json:"label,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
	RetiredAt *time.Time `json:"retiredAt,omitempty"`
	// Active marks the key that encrypts. The others only decrypt.
	Active bool `json:"active"`
	// Secrets counts the client secrets that it encrypts now.
	Secrets int `json:"secrets"`
}

type SecretKeyList struct {
	Keys []SecretKeyInfo `json:"keys"`
	// Unencrypted counts client secrets that an earlier release stored without
	// encryption in a database.
	Unencrypted int `json:"unencrypted"`
}

// NormalizeKeyLabel checks the name that an administrator gives a key.
func NormalizeKeyLabel(label string) (string, error) {
	label = strings.TrimSpace(label)
	if !utf8.ValidString(label) || utf8.RuneCountInString(label) > 100 || auditText(label, 200) != label {
		return "", ValidationError("The name can have at most 100 characters, without line breaks.")
	}
	return label, nil
}

// secretKeysOf finds the key files of a store.
func secretKeysOf(store Store) (*SecretKeys, error) {
	if s, ok := store.(interface{ secretKeys() *SecretKeys }); ok {
		if keys := s.secretKeys(); keys != nil {
			return keys, nil
		}
	}
	return nil, errors.New("this storage has no client encryption keys")
}

func (s observedStore) secretKeys() *SecretKeys {
	keys, _ := secretKeysOf(s.store)
	return keys
}

// Administrator returns who the session belongs to if that is an administrator.
func (s *Service) Administrator(ctx context.Context, session string) (AuditParty, error) {
	var out AuditParty
	err := s.store.Read(ctx, func(tx ReadTx) error {
		p, err := s.principal(tx, session, true)
		out = AuditUser(p.User)
		return err
	})
	return out, err
}

func (s *Service) SecretKeys(ctx context.Context, session string) (SecretKeyList, error) {
	files, err := secretKeysOf(s.store)
	if err != nil {
		return SecretKeyList{}, err
	}
	var counts map[string]int
	err = s.store.Read(ctx, func(tx ReadTx) error {
		if _, err := s.principal(tx, session, true); err != nil {
			return err
		}
		counts = tx.ClientSecretKeys()
		return nil
	})
	if err != nil {
		return SecretKeyList{}, err
	}
	ring, err := files.load()
	if err != nil {
		return SecretKeyList{}, err
	}
	out := SecretKeyList{Keys: []SecretKeyInfo{}, Unencrypted: counts[""]}
	for _, k := range ring.Keys {
		out.Keys = append(out.Keys, SecretKeyInfo{ID: k.ID, Label: k.Label, CreatedAt: k.CreatedAt, RetiredAt: k.RetiredAt, Active: k.ID == ring.Active, Secrets: counts[k.ID]})
	}
	slices.SortFunc(out.Keys, func(a, b SecretKeyInfo) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), strings.Compare(a.ID, b.ID))
	})
	return out, nil
}

// CreateSecretKey adds a key. With use, it replaces the one in use, and all
// client secrets are encrypted again.
func (s *Service) CreateSecretKey(ctx context.Context, session, label string, use bool) (string, error) {
	actor, err := s.Administrator(ctx, session)
	if err != nil {
		return "", err
	}
	if label, err = NormalizeKeyLabel(label); err != nil {
		return "", err
	}
	files, err := secretKeysOf(s.store)
	if err != nil {
		return "", err
	}
	// The files have changed from here on, so finish even if the browser leaves.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	key, err := files.create(ctx, label, use, s.now())
	if err != nil {
		return "", err
	}
	action := AuditSecretKeyCreate
	if use {
		action = AuditSecretKeyRotate
	}
	return key.ID, s.reencrypt(ctx, files, actor, action, key.ID, use)
}

// UseSecretKey makes a key the one that encrypts, and encrypts all client
// secrets again with it. Repeating it finishes what was interrupted.
func (s *Service) UseSecretKey(ctx context.Context, session, id string) error {
	actor, err := s.Administrator(ctx, session)
	if err != nil {
		return err
	}
	files, err := secretKeysOf(s.store)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := files.use(ctx, id, s.now()); err != nil {
		return err
	}
	return s.reencrypt(ctx, files, actor, AuditSecretKeyAssign, id, true)
}

func (s *Service) reencrypt(ctx context.Context, files *SecretKeys, actor AuditParty, action AuditAction, id string, all bool) error {
	label := ""
	if ring, err := files.load(); err == nil {
		if key := ring.find(id); key != nil {
			label = key.Label
		}
	}
	return s.store.Write(ctx, func(tx Tx) error {
		detail := ""
		if all {
			detail = fmt.Sprintf("client secrets encrypted again: %d", tx.ReencryptClientSecrets(id))
		}
		s.audit(ctx, tx, actor, action, AuditParty{Kind: "encryption_key", ID: id, Name: label}, detail)
		return nil
	})
}

// DeleteSecretKey removes a key that encrypts nothing any more.
func (s *Service) DeleteSecretKey(ctx context.Context, session, id string) error {
	list, err := s.SecretKeys(ctx, session)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list.Keys, func(k SecretKeyInfo) bool { return k.ID == id })
	if i < 0 {
		return ErrKeyNotFound
	}
	if list.Keys[i].Active || list.Keys[i].Secrets > 0 {
		return ErrKeyInUse
	}
	actor, err := s.Administrator(ctx, session)
	if err != nil {
		return err
	}
	files, err := secretKeysOf(s.store)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := files.delete(ctx, id, s.now()); err != nil {
		return err
	}
	return s.store.Write(ctx, func(tx Tx) error {
		s.audit(ctx, tx, actor, AuditSecretKeyDelete, AuditParty{Kind: "encryption_key", ID: id, Name: list.Keys[i].Label}, "")
		return nil
	})
}
