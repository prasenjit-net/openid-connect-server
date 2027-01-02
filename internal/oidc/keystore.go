// Package oidc implements the OpenID Connect protocol surface: signing
// keys, discovery/JWKS, the authorization/token/userinfo endpoints, PKCE,
// client authentication, and claims projection. It is hand-rolled against
// internal/identity.Store's existing atomic-transaction pattern rather than
// built on a third-party OAuth provider framework; see
// OIDC_IMPLEMENTATION_PLAN.md section 4 for the recorded decision.
package oidc

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/gofrs/flock"

	"github.com/prasenjit-net/openid-connect-server/internal/identity"
)

const (
	keyBits        = 3072
	certValidity   = 365 * 24 * time.Hour
	clockSkewGrace = 5 * time.Minute
)

// ErrNoActiveKey is returned by Sign/ActiveKID before Load or Provision has
// established an active signing key.
var ErrNoActiveKey = errors.New("no active signing key loaded")

// Purpose is a use that exactly one signing key has at a time.
type Purpose string

const (
	PurposeIDToken     Purpose = "id_token"
	PurposeLogoutToken Purpose = "logout_token"
)

// Purposes lists all uses of signing keys.
var Purposes = []Purpose{PurposeIDToken, PurposeLogoutToken}

// reloadRetry is how long a failed reload of changed keys is left alone.
const reloadRetry = 10 * time.Second

// KeyRecord describes one RSA signing key's public identity and lifecycle.
// It never carries private material.
type KeyRecord struct {
	Label     string    `json:"label,omitempty"`
	KID       string    `json:"kid"`
	CreatedAt time.Time `json:"createdAt"`
	NotBefore time.Time `json:"notBefore"`
	NotAfter  time.Time `json:"notAfter"`
	// Retired means that the key has signed, and no longer does.
	Retired bool `json:"retired"`
	// RetiredAt is absent for keys retired by earlier releases.
	RetiredAt *time.Time `json:"retiredAt,omitempty"`
}

type keyManifest struct {
	// Active signs ID tokens.
	Active string `json:"active"`
	// LogoutToken signs logout tokens. When empty, Active does.
	LogoutToken string      `json:"logoutToken,omitempty"`
	Keys        []KeyRecord `json:"keys"`
}

func (m *keyManifest) keyFor(p Purpose) string {
	if p == PurposeLogoutToken && m.LogoutToken != "" {
		return m.LogoutToken
	}
	return m.Active
}

func (m *keyManifest) purposes(kid string) []Purpose {
	out := []Purpose{}
	for _, p := range Purposes {
		if m.keyFor(p) == kid {
			out = append(out, p)
		}
	}
	return out
}

// assign gives a key the purposes. Other purposes stay with the keys they have.
func (m *keyManifest) assign(kid string, purposes []Purpose, now time.Time) {
	before := map[string]bool{}
	next := map[Purpose]string{}
	for _, p := range Purposes {
		next[p] = m.keyFor(p)
		before[next[p]] = true
		if slices.Contains(purposes, p) {
			next[p] = kid
		}
	}
	m.Active, m.LogoutToken = next[PurposeIDToken], next[PurposeLogoutToken]
	if m.LogoutToken == m.Active {
		m.LogoutToken = ""
	}
	for i := range m.Keys {
		k := &m.Keys[i]
		if len(m.purposes(k.KID)) > 0 {
			k.Retired, k.RetiredAt = false, nil
		} else if before[k.KID] {
			at := now.UTC()
			k.Retired, k.RetiredAt = true, &at
		}
	}
}

// signingKey holds one key pair's in-memory material.
type signingKey struct {
	record  KeyRecord
	private *rsa.PrivateKey
	public  jose.JSONWebKey
	cert    *x509.Certificate
}

// Loaded reports the outcome of a successful Load.
type Loaded struct {
	ActiveKID string
	NotAfter  time.Time
}

// KeyStore manages the provider's RSA signing keys on disk, under
// <dir>/manifest.json and <dir>/<kid>/{private.pem,certificate.pem}. Its
// lifecycle (provision/load/rotate) is independent of identity.json's lock
// and schema version, per OIDC_IMPLEMENTATION_PLAN.md section 9: signing
// material has a different lifecycle than grant/session state.
type KeyStore struct {
	dir string

	// OnReloadError is told when keys that changed on disk cannot be loaded.
	// The server then keeps using the ones it has. Set it before use.
	OnReloadError func(error)

	mu      sync.RWMutex
	active  *signingKey // signs ID tokens
	logout  *signingKey // signs logout tokens
	retired []*signingKey
	loaded  os.FileInfo // the manifest that these came from

	reloading sync.Mutex
	failed    os.FileInfo // the manifest that could not be loaded
	retryAt   time.Time
}

// NewFileKeyStore prepares (but does not populate) a key store rooted at
// dir. Call Provision (typically from `init`) or Load (from `serve`) next.
func NewFileKeyStore(dir string) (*KeyStore, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("signing key directory is required")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0700); err != nil {
		return nil, fmt.Errorf("create signing key directory: %w", err)
	}
	if err := os.Chmod(abs, 0700); err != nil {
		return nil, err
	}
	return &KeyStore{dir: abs}, nil
}

func (k *KeyStore) manifestPath() string     { return filepath.Join(k.dir, "manifest.json") }
func (k *KeyStore) lockPath() string         { return filepath.Join(k.dir, "manifest.json.lock") }
func (k *KeyStore) keyDir(kid string) string { return filepath.Join(k.dir, kid) }

func (k *KeyStore) withLock(ctx context.Context, fn func() error) error {
	lock := flock.New(k.lockPath())
	defer lock.Close()
	ok, err := lock.TryLockContext(ctx, 10*time.Millisecond)
	if err != nil {
		return err
	}
	if !ok {
		return ctx.Err()
	}
	defer lock.Unlock()
	return fn()
}

// Provision idempotently ensures an active signing key exists, generating
// one only if none is present. Rerunning it (including from `init --force`,
// which must never reach this call with force semantics) preserves any
// valid existing key. It also resumes an interrupted prior run: a key
// directory that already exists and is internally consistent (its own
// computed thumbprint matches its directory name) but isn't yet referenced
// by the manifest is activated in place rather than duplicated.
func (k *KeyStore) Provision(ctx context.Context) (KeyRecord, error) {
	var result KeyRecord
	err := k.withLock(ctx, func() error {
		m, err := k.readManifest()
		if err != nil {
			return err
		}
		if m.Active != "" {
			key, err := k.loadKey(m.Active, m)
			if err != nil {
				return fmt.Errorf("existing signing key %q is invalid: %w", m.Active, err)
			}
			result = key.record
			return nil
		}
		if kid, key, err := k.findOrphanedKey(); err != nil {
			return err
		} else if kid != "" {
			m.Active = kid
			m.Keys = append(m.Keys, key.record)
			if err := k.writeManifest(m); err != nil {
				return err
			}
			result = key.record
			return nil
		}
		key, err := generateSigningKey(time.Now())
		if err != nil {
			return err
		}
		if err := k.stageAndCommitKey(key); err != nil {
			return err
		}
		m.Active = key.record.KID
		m.Keys = append(m.Keys, key.record)
		if err := k.writeManifest(m); err != nil {
			return err
		}
		result = key.record
		return nil
	})
	return result, err
}

// EnsureSigningKey prepares the signing key of a new server, and records it in
// the audit log if it had to be created. It never replaces an existing key.
func EnsureSigningKey(ctx context.Context, service *identity.Service, dataDir string, actor identity.AuditParty) (KeyRecord, error) {
	keys, err := NewFileKeyStore(filepath.Join(dataDir, "signing-keys"))
	if err != nil {
		return KeyRecord{}, fmt.Errorf("prepare signing key directory: %w", err)
	}
	_, existing, err := keys.Status(ctx)
	if err != nil {
		return KeyRecord{}, fmt.Errorf("read signing keys: %w", err)
	}
	record, err := keys.Provision(ctx)
	if err != nil {
		return KeyRecord{}, fmt.Errorf("provision signing key: %w", err)
	}
	if !slices.ContainsFunc(existing, func(r KeyRecord) bool { return r.KID == record.KID }) {
		if err := service.AuditSigningKey(ctx, actor, identity.AuditKeyCreate, record.KID, "", ""); err != nil {
			return KeyRecord{}, fmt.Errorf("the signing key was created, but not recorded in the audit log: %w", err)
		}
	}
	return record, nil
}

// Load validates and activates the on-disk signing material for runtime
// use. Unlike Provision, it never generates a key: with OIDC enabled,
// `serve` must fail startup on missing/invalid/expired material rather than
// run with an ephemeral key.
func (k *KeyStore) Load(ctx context.Context) (Loaded, error) {
	var result Loaded
	err := k.withLock(ctx, func() error {
		m, err := k.readManifest()
		if err != nil {
			return err
		}
		if m.Active == "" {
			return errors.New("no active signing key; run `init` or `keys rotate` first")
		}
		active, err := k.loadKey(m.Active, m)
		if err != nil {
			return fmt.Errorf("active signing key %q is invalid: %w", m.Active, err)
		}
		if !time.Now().Before(active.record.NotAfter) {
			return fmt.Errorf("active signing key %q expired at %s; rotate it", m.Active, active.record.NotAfter)
		}
		logout := active
		if kid := m.keyFor(PurposeLogoutToken); kid != m.Active {
			if logout, err = k.loadKey(kid, m); err != nil {
				return fmt.Errorf("signing key %q for logout tokens is invalid: %w", kid, err)
			}
			if !time.Now().Before(logout.record.NotAfter) {
				return fmt.Errorf("signing key %q for logout tokens expired at %s; rotate it", kid, logout.record.NotAfter)
			}
		}
		info, err := os.Stat(k.manifestPath())
		if err != nil {
			return err
		}
		var retired []*signingKey
		for _, r := range m.Keys {
			if r.KID == active.record.KID || r.KID == logout.record.KID {
				continue
			}
			rk, err := k.loadKey(r.KID, m)
			if err != nil {
				return fmt.Errorf("retired signing key %q is invalid: %w", r.KID, err)
			}
			retired = append(retired, rk)
		}
		k.mu.Lock()
		k.active = active
		k.logout = logout
		k.retired = retired
		k.loaded = info
		k.mu.Unlock()
		result = Loaded{ActiveKID: active.record.KID, NotAfter: active.record.NotAfter}
		return nil
	})
	return result, err
}

// refresh loads the keys again if another process, such as another server or
// the command line, has changed them since.
func (k *KeyStore) refresh() {
	k.mu.RLock()
	loaded := k.loaded
	k.mu.RUnlock()
	if loaded == nil {
		return // not loaded yet
	}
	info, err := os.Stat(k.manifestPath())
	if err != nil || sameFile(info, loaded) {
		return
	}
	k.reloading.Lock()
	defer k.reloading.Unlock()
	k.mu.RLock()
	loaded = k.loaded
	k.mu.RUnlock()
	if sameFile(info, loaded) || (sameFile(info, k.failed) && time.Now().Before(k.retryAt)) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := k.Load(ctx); err != nil {
		k.failed, k.retryAt = info, time.Now().Add(reloadRetry)
		if k.OnReloadError != nil {
			k.OnReloadError(err)
		}
	}
}

// sameFile relies on writeManifest replacing the file rather than editing it.
func sameFile(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) && a.ModTime().Equal(b.ModTime())
}

// change edits the manifest while no other process does, then loads the result.
func (k *KeyStore) change(ctx context.Context, fn func(*keyManifest) error) error {
	err := k.withLock(ctx, func() error {
		m, err := k.readManifest()
		if err != nil {
			return err
		}
		if err := fn(&m); err != nil {
			return err
		}
		return k.writeManifest(m)
	})
	if err != nil {
		return err
	}
	_, err = k.Load(ctx)
	return err
}

// Create generates a key. It is published right away, and signs only for the
// given purposes. Without any, apps can learn about it before it is used.
func (k *KeyStore) Create(ctx context.Context, label string, purposes ...Purpose) (KeyRecord, error) {
	return k.create(ctx, label, identity.MaxKeys, func(*keyManifest) ([]Purpose, error) { return purposes, nil })
}

// Rotate generates a key that takes over everything that signing keys do. The
// previous ones are retired, never deleted, so what they signed stays
// verifiable. It ignores the limit on keys: a server whose key has expired does
// not start, so this must always work.
func (k *KeyStore) Rotate(ctx context.Context) (KeyRecord, error) {
	return k.create(ctx, "", math.MaxInt, func(*keyManifest) ([]Purpose, error) { return Purposes, nil })
}

// Replace generates a key that takes over the purposes of the key kid.
func (k *KeyStore) Replace(ctx context.Context, kid, label string) (KeyRecord, []Purpose, error) {
	var taken []Purpose
	record, err := k.create(ctx, label, identity.MaxKeys, func(m *keyManifest) ([]Purpose, error) {
		if recordForKID(*m, kid).KID == "" {
			return nil, identity.ErrKeyNotFound
		}
		if taken = m.purposes(kid); len(taken) == 0 {
			return nil, identity.ValidationError("Only a key that is in use can be rotated.")
		}
		return taken, nil
	})
	return record, taken, err
}

func (k *KeyStore) create(ctx context.Context, label string, limit int, purposes func(*keyManifest) ([]Purpose, error)) (KeyRecord, error) {
	now := time.Now()
	key, err := generateSigningKey(now) // slow, so before taking the lock
	if err != nil {
		return KeyRecord{}, err
	}
	key.record.Label = label
	err = k.change(ctx, func(m *keyManifest) error {
		if len(m.Keys) >= limit {
			return identity.ValidationError(fmt.Sprintf("There can be at most %d keys of each type. Delete one that is not in use.", identity.MaxKeys))
		}
		uses, err := purposes(m)
		if err != nil {
			return err
		}
		if m.Active == "" {
			uses = Purposes
		}
		if err := k.stageAndCommitKey(key); err != nil {
			return err
		}
		m.Keys = append(m.Keys, key.record)
		m.assign(key.record.KID, uses, now)
		return nil
	})
	return key.record, err
}

// Assign gives an existing key the purposes, taking them from other keys.
func (k *KeyStore) Assign(ctx context.Context, kid string, purposes ...Purpose) (KeyRecord, error) {
	var record KeyRecord
	err := k.change(ctx, func(m *keyManifest) error {
		if record = recordForKID(*m, kid); record.KID == "" {
			return identity.ErrKeyNotFound
		}
		if !time.Now().Before(record.NotAfter) {
			return identity.ValidationError("This key has expired. Create a new one.")
		}
		m.assign(kid, purposes, time.Now())
		return nil
	})
	return record, err
}

// Delete removes a key that signs nothing any more, and stops publishing it.
// What it signed can then no longer be verified.
func (k *KeyStore) Delete(ctx context.Context, kid string) (KeyRecord, error) {
	var record KeyRecord
	err := k.change(ctx, func(m *keyManifest) error {
		if record = recordForKID(*m, kid); record.KID == "" {
			return identity.ErrKeyNotFound
		}
		if len(m.purposes(kid)) > 0 {
			return identity.ErrKeyInUse
		}
		m.Keys = slices.DeleteFunc(m.Keys, func(r KeyRecord) bool { return r.KID == kid })
		return nil
	})
	if err != nil {
		return record, err
	}
	// Last, because the server does not start if a listed key has no files.
	if err := os.RemoveAll(k.keyDir(kid)); err != nil {
		return record, fmt.Errorf("the key is no longer used, but its files remain: %w", err)
	}
	return record, nil
}

// KeyInfo describes a signing key for administrators, without its private part.
type KeyInfo struct {
	KeyRecord
	Purposes    []Purpose       `json:"purposes"`
	Algorithm   string          `json:"algorithm"`
	Bits        int             `json:"bits"`
	JWK         jose.JSONWebKey `json:"jwk"`
	PublicKey   string          `json:"publicKey"`
	Certificate string          `json:"certificate"`
}

// List returns all keys, newest first.
func (k *KeyStore) List() ([]KeyInfo, error) {
	k.refresh()
	k.mu.RLock()
	defer k.mu.RUnlock()
	out := []KeyInfo{}
	for _, key := range k.all() {
		der, err := x509.MarshalPKIXPublicKey(&key.private.PublicKey)
		if err != nil {
			return nil, err
		}
		info := KeyInfo{
			KeyRecord: key.record, Purposes: []Purpose{}, Algorithm: key.public.Algorithm, Bits: key.private.N.BitLen(), JWK: key.public,
			PublicKey:   string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})),
			Certificate: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: key.cert.Raw})),
		}
		if key == k.active {
			info.Purposes = append(info.Purposes, PurposeIDToken)
		}
		if key == k.logout {
			info.Purposes = append(info.Purposes, PurposeLogoutToken)
		}
		out = append(out, info)
	}
	slices.SortStableFunc(out, func(a, b KeyInfo) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out, nil
}

// all returns the loaded keys, those in use first. The caller holds mu.
func (k *KeyStore) all() []*signingKey {
	var out []*signingKey
	if k.active != nil {
		out = append(out, k.active)
	}
	if k.logout != nil && k.logout != k.active {
		out = append(out, k.logout)
	}
	return append(out, k.retired...)
}

// Status reports the manifest's recorded keys without requiring a prior
// Load, for the `keys status` CLI command. It never returns private
// material.
func (k *KeyStore) Status(ctx context.Context) (active string, keys []KeyRecord, err error) {
	active, _, keys, err = k.StatusByPurpose(ctx)
	return active, keys, err
}

// StatusByPurpose is Status with the purposes of each key that has any.
func (k *KeyStore) StatusByPurpose(ctx context.Context) (active string, purposes map[string][]Purpose, keys []KeyRecord, err error) {
	err = k.withLock(ctx, func() error {
		m, e := k.readManifest()
		if e != nil {
			return e
		}
		active, keys, purposes = m.Active, m.Keys, map[string][]Purpose{}
		for _, r := range m.Keys {
			purposes[r.KID] = m.purposes(r.KID)
		}
		return nil
	})
	return active, purposes, keys, err
}

// ActiveKID is the key that signs ID tokens.
func (k *KeyStore) ActiveKID() string {
	k.refresh()
	k.mu.RLock()
	defer k.mu.RUnlock()
	if k.active == nil {
		return ""
	}
	return k.active.record.KID
}

// ActiveExpiry is when the first of the keys in use stops being able to sign.
// It is zero before Load.
func (k *KeyStore) ActiveExpiry() time.Time {
	k.refresh()
	k.mu.RLock()
	defer k.mu.RUnlock()
	if k.active == nil {
		return time.Time{}
	}
	expiry := k.active.cert.NotAfter
	if k.logout != nil && k.logout.cert.NotAfter.Before(expiry) {
		expiry = k.logout.cert.NotAfter
	}
	return expiry
}

// PublicJWKS returns the provider's public signing keys only; private
// material is never included, per OIDC_IMPLEMENTATION_PLAN.md section 5.
func (k *KeyStore) PublicJWKS() jose.JSONWebKeySet {
	k.refresh()
	k.mu.RLock()
	defer k.mu.RUnlock()
	set := jose.JSONWebKeySet{}
	for _, key := range k.all() {
		set.Keys = append(set.Keys, key.public)
	}
	return set
}

// Sign builds and signs a JWT from the given claims values (merged in
// order, per jwt.Builder.Claims) using the active RSA key and its kid.
func (k *KeyStore) Sign(claims ...interface{}) (string, error) {
	return k.signAt(time.Now(), claims...)
}
func (k *KeyStore) signAt(now time.Time, claims ...interface{}) (string, error) {
	return k.signTypedAt(now, "JWT", claims...)
}

// signLogoutTokenAt uses the key for logout tokens.
func (k *KeyStore) signLogoutTokenAt(now time.Time, claims ...interface{}) (string, error) {
	k.refresh()
	k.mu.RLock()
	key := k.logout
	k.mu.RUnlock()
	return signWith(key, now, "logout+jwt", claims...)
}
func (k *KeyStore) signTypedAt(now time.Time, typ jose.ContentType, claims ...interface{}) (string, error) {
	k.refresh()
	k.mu.RLock()
	active := k.active
	k.mu.RUnlock()
	return signWith(active, now, typ, claims...)
}
func signWith(active *signingKey, now time.Time, typ jose.ContentType, claims ...interface{}) (string, error) {
	if active == nil {
		return "", ErrNoActiveKey
	}
	if now.Before(active.cert.NotBefore) || !now.Before(active.cert.NotAfter) {
		return "", errors.New("signing certificate is not currently valid")
	}
	// Inspect the merged claims, including later overrides, before signing.
	merged := map[string]json.RawMessage{}
	for _, c := range claims {
		encoded, err := json.Marshal(c)
		if err != nil {
			return "", err
		}
		fields := map[string]json.RawMessage{}
		if err := json.Unmarshal(encoded, &fields); err != nil {
			return "", err
		}
		for name, value := range fields {
			merged[name] = value
		}
	}
	for _, name := range []string{"iat", "nbf", "exp"} {
		if raw, ok := merged[name]; ok {
			var stamp float64
			if err := json.Unmarshal(raw, &stamp); err != nil {
				return "", err
			}
			if stamp < float64(active.cert.NotBefore.Unix()) || stamp > float64(active.cert.NotAfter.Unix()) {
				return "", errors.New("JWT validity exceeds signing certificate lifetime")
			}
		}
	}
	opts := (&jose.SignerOptions{}).WithType(typ).WithHeader("kid", active.record.KID)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: active.private}, opts)
	if err != nil {
		return "", fmt.Errorf("create signer: %w", err)
	}
	builder := jwt.Signed(signer)
	for _, c := range claims {
		builder = builder.Claims(c)
	}
	return builder.Serialize()
}

func generateSigningKey(now time.Time) (*signingKey, error) {
	priv, err := rsa.GenerateKey(rand.Reader, keyBits)
	if err != nil {
		return nil, fmt.Errorf("generate RSA key: %w", err)
	}
	pub := jose.JSONWebKey{Key: &priv.PublicKey, Algorithm: string(jose.RS256), Use: "sig"}
	thumb, err := pub.Thumbprint(crypto.SHA256)
	if err != nil {
		return nil, fmt.Errorf("compute key thumbprint: %w", err)
	}
	kid := base64.RawURLEncoding.EncodeToString(thumb)
	pub.KeyID = kid

	notBefore := now.Add(-clockSkewGrace)
	notAfter := now.Add(certValidity)
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 159))
	if err != nil {
		return nil, fmt.Errorf("generate certificate serial: %w", err)
	}
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: kid},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  false,
	}
	certDER, err := x509.CreateCertificate(rand.Reader, template, template, &priv.PublicKey, priv)
	if err != nil {
		return nil, fmt.Errorf("create self-signed certificate: %w", err)
	}
	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		return nil, fmt.Errorf("parse generated certificate: %w", err)
	}
	return &signingKey{
		record:  KeyRecord{KID: kid, CreatedAt: now, NotBefore: notBefore, NotAfter: notAfter},
		private: priv,
		public:  pub,
		cert:    cert,
	}, nil
}

func (k *KeyStore) parseKeyFiles(kid string) (*rsa.PrivateKey, *x509.Certificate, error) {
	dir := k.keyDir(kid)
	privPEM, err := os.ReadFile(filepath.Join(dir, "private.pem"))
	if err != nil {
		return nil, nil, fmt.Errorf("read private key: %w", err)
	}
	block, _ := pem.Decode(privPEM)
	if block == nil {
		return nil, nil, fmt.Errorf("invalid private key PEM")
	}
	privAny, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("parse private key: %w", err)
	}
	priv, ok := privAny.(*rsa.PrivateKey)
	if !ok {
		return nil, nil, fmt.Errorf("signing key is not RSA")
	}
	certPEM, err := os.ReadFile(filepath.Join(dir, "certificate.pem"))
	if err != nil {
		return nil, nil, fmt.Errorf("read certificate: %w", err)
	}
	certBlock, _ := pem.Decode(certPEM)
	if certBlock == nil {
		return nil, nil, fmt.Errorf("invalid certificate PEM")
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("parse certificate: %w", err)
	}
	certKey, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok || certKey.N.Cmp(priv.PublicKey.N) != 0 || certKey.E != priv.PublicKey.E {
		return nil, nil, fmt.Errorf("certificate does not match private key")
	}
	return priv, cert, nil
}

func toSigningKey(kid string, priv *rsa.PrivateKey, cert *x509.Certificate, record KeyRecord) (*signingKey, error) {
	pub := jose.JSONWebKey{Key: &priv.PublicKey, KeyID: kid, Algorithm: string(jose.RS256), Use: "sig"}
	thumb, err := pub.Thumbprint(crypto.SHA256)
	if err != nil {
		return nil, err
	}
	if base64.RawURLEncoding.EncodeToString(thumb) != kid {
		return nil, fmt.Errorf("key thumbprint does not match kid %q", kid)
	}
	return &signingKey{record: record, private: priv, public: pub, cert: cert}, nil
}

func recordForKID(m keyManifest, kid string) KeyRecord {
	for _, r := range m.Keys {
		if r.KID == kid {
			return r
		}
	}
	return KeyRecord{}
}

func (k *KeyStore) loadKey(kid string, m keyManifest) (*signingKey, error) {
	priv, cert, err := k.parseKeyFiles(kid)
	if err != nil {
		return nil, err
	}
	record := recordForKID(m, kid)
	if record.KID == "" {
		record = KeyRecord{KID: kid, CreatedAt: cert.NotBefore.Add(clockSkewGrace), NotBefore: cert.NotBefore, NotAfter: cert.NotAfter}
	}
	return toSigningKey(kid, priv, cert, record)
}

// findOrphanedKey looks for a key directory left behind by an interrupted
// Provision: its own computed thumbprint matches its directory name, but it
// isn't yet referenced by the manifest. A directory that fails to parse or
// whose thumbprint doesn't match its name is reported as an error rather
// than silently skipped, since it may represent corrupted material.
func (k *KeyStore) findOrphanedKey() (string, *signingKey, error) {
	entries, err := os.ReadDir(k.dir)
	if err != nil {
		return "", nil, fmt.Errorf("read signing key directory: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		kid := e.Name()
		priv, cert, err := k.parseKeyFiles(kid)
		if err != nil {
			return "", nil, fmt.Errorf("existing key directory %q is invalid: %w", kid, err)
		}
		key, err := toSigningKey(kid, priv, cert, KeyRecord{KID: kid, CreatedAt: cert.NotBefore.Add(clockSkewGrace), NotBefore: cert.NotBefore, NotAfter: cert.NotAfter})
		if err != nil {
			return "", nil, fmt.Errorf("existing key directory %q does not match its name: %w", kid, err)
		}
		return kid, key, nil
	}
	return "", nil, nil
}

// stageAndCommitKey writes the key pair to a staging directory, fsyncs it,
// then atomically renames it into place as <dir>/<kid>/ so a crash never
// leaves a partially written key directory visible under its final name.
func (k *KeyStore) stageAndCommitKey(key *signingKey) error {
	staging, err := os.MkdirTemp(k.dir, ".staging-*")
	if err != nil {
		return fmt.Errorf("create staging directory: %w", err)
	}
	defer os.RemoveAll(staging)
	if err := os.Chmod(staging, 0700); err != nil {
		return err
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(key.private)
	if err != nil {
		return fmt.Errorf("marshal private key: %w", err)
	}
	privPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER})
	if err := writeFileSynced(filepath.Join(staging, "private.pem"), privPEM, 0600); err != nil {
		return err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: key.cert.Raw})
	if err := writeFileSynced(filepath.Join(staging, "certificate.pem"), certPEM, 0600); err != nil {
		return err
	}
	if err := syncDir(staging); err != nil {
		return err
	}
	target := k.keyDir(key.record.KID)
	if err := os.Rename(staging, target); err != nil {
		return fmt.Errorf("activate signing key directory: %w", err)
	}
	return syncDir(k.dir)
}

func (k *KeyStore) readManifest() (keyManifest, error) {
	data, err := os.ReadFile(k.manifestPath())
	if os.IsNotExist(err) {
		return keyManifest{}, nil
	}
	if err != nil {
		return keyManifest{}, fmt.Errorf("read signing key manifest: %w", err)
	}
	var m keyManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return keyManifest{}, fmt.Errorf("invalid signing key manifest: %w", err)
	}
	return m, nil
}

func (k *KeyStore) writeManifest(m keyManifest) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(k.dir, ".manifest-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, 0600); err != nil {
		return err
	}
	return os.Rename(name, k.manifestPath())
}

func writeFileSynced(path string, data []byte, perm os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func syncDir(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
