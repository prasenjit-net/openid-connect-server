package identity

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

var (
	ErrKeyNotFound = errors.New("key not found")
	ErrKeyInUse    = errors.New("this key is in use")
	// ErrKeyBusy means that a request that began before the key was replaced
	// may still save something with it.
	ErrKeyBusy = errors.New("this key was in use until a moment ago")
)

// MaxKeys limits how many keys of each type there can be.
const MaxKeys = 20

// secretKeyQuietTime must exceed the longest time that a transaction can take.
const secretKeyQuietTime = time.Minute

const sealedPrefix = "enc:v1:"

// SecretKeys keeps the AES-256 keys that encrypt client secrets in files, apart
// from the identity data. New secrets use the active key; the others only
// decrypt. Every replica must share the directory.
//
// The first key is in client-secrets.key. Once there is a choice of keys, all
// are in client-secret-keys.json.
type SecretKeys struct{ dir string }

type secretKey struct {
	ID        string     `json:"id"`
	Label     string     `json:"label,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
	RetiredAt *time.Time `json:"retiredAt,omitempty"`
	Key       []byte     `json:"key"`
}
type secretRing struct {
	Active string      `json:"active"`
	Keys   []secretKey `json:"keys"`
}

func newSecretKeys(dir string) (*SecretKeys, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0700); err != nil {
		return nil, err
	}
	if err := os.Chmod(abs, 0700); err != nil {
		return nil, err
	}
	return &SecretKeys{abs}, nil
}

func (k *SecretKeys) firstKeyPath() string { return filepath.Join(k.dir, "client-secrets.key") }
func (k *SecretKeys) ringPath() string     { return filepath.Join(k.dir, "client-secret-keys.json") }

// secretKeyID is derived from the key, so that it never changes.
func secretKeyID(key []byte) string {
	sum := sha256.Sum256(append([]byte("client-secret-key-id:"), key...))
	return hex.EncodeToString(sum[:8])
}

func (r *secretRing) find(id string) *secretKey {
	if i := slices.IndexFunc(r.Keys, func(k secretKey) bool { return k.ID == id }); i >= 0 {
		return &r.Keys[i]
	}
	return nil
}

func (k *SecretKeys) load() (*secretRing, error) {
	ring, err := k.readRing()
	if !os.IsNotExist(err) {
		return ring, err
	}
	key, err := os.ReadFile(k.firstKeyPath())
	if os.IsNotExist(err) {
		// It may just have moved to the other file.
		if ring, err = k.readRing(); os.IsNotExist(err) {
			return &secretRing{}, nil
		}
		return ring, err
	}
	if err != nil {
		return nil, fmt.Errorf("read client encryption key: %w", err)
	}
	if len(key) != 32 {
		return nil, errors.New("invalid client encryption key")
	}
	if err := os.Chmod(k.firstKeyPath(), 0600); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	first := secretKey{ID: secretKeyID(key), Key: key}
	if info, err := os.Stat(k.firstKeyPath()); err == nil {
		first.CreatedAt = info.ModTime().UTC()
	}
	return &secretRing{Active: first.ID, Keys: []secretKey{first}}, nil
}

func (k *SecretKeys) readRing() (*secretRing, error) {
	content, err := os.ReadFile(k.ringPath())
	if os.IsNotExist(err) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("read client encryption keys: %w", err)
	}
	var ring secretRing
	if err := json.Unmarshal(content, &ring); err != nil {
		return nil, errors.New("invalid client encryption key file") // never quote it
	}
	for _, key := range ring.Keys {
		if len(key.Key) != 32 || key.ID != secretKeyID(key.Key) {
			return nil, errors.New("invalid client encryption key")
		}
	}
	if ring.find(ring.Active) == nil {
		return nil, errors.New("the client encryption key in use is missing")
	}
	return &ring, nil
}

// change runs fn on the keys while no other process changes them.
func (k *SecretKeys) change(ctx context.Context, fn func(*secretRing) error) error {
	lock := flock.New(k.ringPath() + ".lock")
	defer lock.Close()
	if ok, err := lock.TryLockContext(ctx, 10*time.Millisecond); err != nil {
		return err
	} else if !ok {
		return ctx.Err()
	}
	defer lock.Unlock()
	ring, err := k.load()
	if err != nil {
		return err
	}
	return fn(ring)
}

func (k *SecretKeys) save(ring *secretRing) error {
	content, err := json.MarshalIndent(ring, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileAtomically(k.ringPath(), content); err != nil {
		return err
	}
	// Left behind, it would outlive the deletion of its key.
	if err := os.Remove(k.firstKeyPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// loadForWriting creates the first key if there is none.
func (k *SecretKeys) loadForWriting(ctx context.Context) (*secretRing, error) {
	ring, err := k.load()
	if err != nil || ring.Active != "" {
		return ring, err
	}
	err = k.change(ctx, func(current *secretRing) error {
		if ring = current; ring.Active != "" {
			return nil
		}
		key := make([]byte, 32)
		_, _ = rand.Read(key) // never fails; see crypto/rand
		if err := writeFileAtomically(k.firstKeyPath(), key); err != nil {
			return err
		}
		ring, err = k.load()
		return err
	})
	return ring, err
}

func (k *SecretKeys) create(ctx context.Context, label string, use bool, now time.Time) (secretKey, error) {
	key := make([]byte, 32)
	_, _ = rand.Read(key) // never fails; see crypto/rand
	created := secretKey{ID: secretKeyID(key), Label: label, CreatedAt: now.UTC(), Key: key}
	err := k.change(ctx, func(ring *secretRing) error {
		if len(ring.Keys) >= MaxKeys {
			return ValidationError(fmt.Sprintf("There can be at most %d keys of each type. Delete one that is not in use.", MaxKeys))
		}
		ring.Keys = append(ring.Keys, created)
		if use || ring.Active == "" {
			ring.use(created.ID, now)
		}
		return k.save(ring)
	})
	return created, err
}

func (r *secretRing) use(id string, now time.Time) {
	if old := r.find(r.Active); old != nil && old.ID != id {
		at := now.UTC()
		old.RetiredAt = &at
	}
	r.Active = id
	r.find(id).RetiredAt = nil
}

func (k *SecretKeys) use(ctx context.Context, id string, now time.Time) error {
	return k.change(ctx, func(ring *secretRing) error {
		if ring.find(id) == nil {
			return ErrKeyNotFound
		}
		if ring.Active == id {
			return nil
		}
		ring.use(id, now)
		return k.save(ring)
	})
}

// delete removes a key for good. The caller checks that no secret needs it.
func (k *SecretKeys) delete(ctx context.Context, id string, now time.Time) error {
	return k.change(ctx, func(ring *secretRing) error {
		key := ring.find(id)
		switch {
		case key == nil:
			return ErrKeyNotFound
		case ring.Active == id:
			return ErrKeyInUse
		case key.RetiredAt != nil && now.Sub(*key.RetiredAt) < secretKeyQuietTime:
			return ErrKeyBusy
		}
		ring.Keys = slices.DeleteFunc(ring.Keys, func(k secretKey) bool { return k.ID == id })
		return k.save(ring)
	})
}

func (k secretKey) cipher() (cipher.AEAD, error) {
	block, err := aes.NewCipher(k.Key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// seal encrypts a client's secret with the active key. The result names the key
// and can only be opened for the same client.
func (r *secretRing) seal(clientID, secret string) (string, error) {
	key := r.find(r.Active)
	if key == nil {
		return "", errors.New("no client encryption key")
	}
	gcm, err := key.cipher()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	_, _ = rand.Read(nonce) // never fails; see crypto/rand
	return sealedPrefix + key.ID + ":" + base64.RawStdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte(secret), []byte(clientID))), nil
}

func isSealed(stored string) bool { return strings.HasPrefix(stored, sealedPrefix) }

// open decrypts what seal returned, and what earlier releases wrote without
// naming the key. It also returns the ID of the key.
func (r *secretRing) open(clientID, stored string) (string, string, error) {
	keys, encoded := r.Keys, stored
	if isSealed(stored) {
		id, rest, _ := strings.Cut(strings.TrimPrefix(stored, sealedPrefix), ":")
		key := r.find(id)
		if key == nil {
			return "", "", fmt.Errorf("decrypt client secret: key %q: %w", id, ErrKeyNotFound)
		}
		keys, encoded = []secretKey{*key}, rest
	}
	data, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return "", "", errors.New("invalid encrypted client secret")
	}
	for _, key := range keys {
		gcm, err := key.cipher()
		if err != nil {
			return "", "", err
		}
		if len(data) < gcm.NonceSize() {
			return "", "", errors.New("invalid encrypted client secret")
		}
		if plain, err := gcm.Open(nil, data[:gcm.NonceSize()], data[gcm.NonceSize():], []byte(clientID)); err == nil {
			return string(plain), key.ID, nil
		}
	}
	return "", "", errors.New("decrypt client secret: no key fits")
}

// transformClientSecrets runs under the store's cross-process lock. Every write
// encrypts all secrets again, with the key that is active by then.
func (s *FileStore) transformClientSecrets(ctx context.Context, state *fileState, encrypt bool) error {
	if !encrypt {
		state.secretKeyIDs = map[string]string{}
	}
	var ring *secretRing
	for id, c := range state.ClientsMap {
		if c.Secret == "" {
			continue
		}
		var err error
		if ring == nil {
			if encrypt {
				ring, err = s.secrets.loadForWriting(ctx)
			} else {
				ring, err = s.secrets.load()
			}
			if err != nil {
				return err
			}
		}
		if encrypt {
			c.Secret, err = ring.seal(id, c.Secret)
		} else {
			c.Secret, state.secretKeyIDs[id], err = ring.open(id, c.Secret)
		}
		if err != nil {
			return err
		}
		state.ClientsMap[id] = c
	}
	return nil
}

// secretBox encrypts client secrets for one transaction of a database store.
type secretBox struct {
	ctx  context.Context
	keys *SecretKeys
	ring *secretRing
}

// open returns a secret that is not encrypted as it is, with an empty key ID:
// earlier releases stored them that way in databases.
func (b *secretBox) open(clientID, stored string) (secret, keyID string, err error) {
	if !isSealed(stored) {
		return stored, "", nil
	}
	fresh := b.ring == nil
	if fresh {
		if b.ring, err = b.keys.load(); err != nil {
			return "", "", err
		}
	}
	secret, keyID, err = b.ring.open(clientID, stored)
	if errors.Is(err, ErrKeyNotFound) && !fresh {
		// Another replica may have added the key since.
		if b.ring, err = b.keys.load(); err != nil {
			return "", "", err
		}
		return b.ring.open(clientID, stored)
	}
	return secret, keyID, err
}

func (b *secretBox) seal(clientID, secret string) (string, error) {
	if secret == "" {
		return "", nil
	}
	ring, err := b.keys.loadForWriting(b.ctx)
	if err != nil {
		return "", err
	}
	b.ring = ring
	return ring.seal(clientID, secret)
}

// reseal encrypts a stored secret again, unless it already uses the active key.
func (b *secretBox) reseal(clientID, stored string) (sealed string, changed bool, err error) {
	if stored == "" {
		return "", false, nil
	}
	secret, keyID, err := b.open(clientID, stored)
	if err != nil {
		return "", false, err
	}
	ring, err := b.keys.loadForWriting(b.ctx)
	if err != nil || keyID == ring.Active {
		return "", false, err
	}
	sealed, err = ring.seal(clientID, secret)
	return sealed, err == nil, err
}

func countSecretKeys(stored map[string]string) map[string]int {
	out := map[string]int{}
	for _, secret := range stored {
		id := ""
		if isSealed(secret) {
			id, _, _ = strings.Cut(strings.TrimPrefix(secret, sealedPrefix), ":")
		}
		out[id]++
	}
	return out
}
