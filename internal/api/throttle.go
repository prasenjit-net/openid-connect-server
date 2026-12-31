package api

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/prasenjit-net/openid-connect-server/internal/identity"
)

const (
	throttleFirstDelay = 5 * time.Second
	throttleMaxEntries = 100_000
)

// throttleRule allows a number of failures, then requires a wait that doubles
// with each further failure.
type throttleRule struct {
	free     int
	maxDelay time.Duration
	// window is how long failures are remembered: since the last one if
	// sliding, otherwise since the first.
	window  time.Duration
	sliding bool
}

var (
	// throttleSource covers one source guessing at one account.
	throttleSource = throttleRule{free: 5, maxDelay: 15 * time.Minute, window: time.Hour, sliding: true}
	// throttleAddress covers one address trying many accounts. The short delay
	// limits the effect on other people who share the address.
	throttleAddress = throttleRule{free: 30, maxDelay: time.Minute, window: 15 * time.Minute}
	// throttleAccount covers many addresses guessing at one account. A single
	// address must not be able to reach it: throttleSource allows it about 13
	// failures an hour.
	throttleAccount = throttleRule{free: 50, maxDelay: time.Minute, window: time.Hour}
)

func (r throttleRule) delay(failures int) time.Duration {
	if failures < r.free {
		return 0
	}
	// Past 20 doublings every rule is at its maximum.
	return min(throttleFirstDelay<<min(failures-r.free, 20), r.maxDelay)
}

type throttleKey struct {
	name string
	rule throttleRule
}

type throttleEntry struct {
	failures int
	until    time.Time // no attempts before this
	expires  time.Time
}

// passwordThrottle slows password guessing. Only failures count, and attempts
// refused while waiting do not extend the wait. Counters are per process.
type passwordThrottle struct {
	mu        sync.Mutex
	entries   map[string]throttleEntry
	nextPrune time.Time
	now       func() time.Time
}

func newPasswordThrottle() *passwordThrottle {
	return &passwordThrottle{entries: map[string]throttleEntry{}, now: time.Now}
}

// begin returns how long to wait before trying again, or zero and a function
// that must be called with the outcome of the password check. The attempt
// counts as a failure until then, so parallel guesses cannot outrun the count.
// The first key identifies the source, and a success clears it.
func (t *passwordThrottle) begin(keys ...throttleKey) (time.Duration, func(error)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	t.prune(now)
	var wait time.Duration
	for _, key := range keys {
		wait = max(wait, t.entries[key.name].until.Sub(now))
	}
	if wait > 0 {
		return wait, nil
	}
	set := make([]time.Time, len(keys))
	for i, key := range keys {
		entry, ok := t.entries[key.name]
		if ok && !entry.expires.After(now) {
			entry, ok = throttleEntry{}, false
		}
		if !ok && len(t.entries) >= throttleMaxEntries {
			t.evict()
		}
		entry.failures++
		if !ok || key.rule.sliding {
			entry.expires = now.Add(key.rule.window)
		}
		if delay := key.rule.delay(entry.failures); delay > 0 {
			entry.until = now.Add(delay)
		}
		set[i] = entry.until
		t.entries[key.name] = entry
	}
	return 0, func(err error) {
		if errors.Is(err, identity.ErrCredentials) {
			return
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		for i, key := range keys {
			entry, ok := t.entries[key.name]
			if !ok {
				continue
			}
			entry.failures--
			if entry.until.Equal(set[i]) {
				entry.until = time.Time{}
			}
			if entry.failures <= 0 || i == 0 && err == nil {
				delete(t.entries, key.name)
				continue
			}
			t.entries[key.name] = entry
		}
	}
}

func (t *passwordThrottle) prune(now time.Time) {
	if now.Before(t.nextPrune) {
		return
	}
	t.nextPrune = now.Add(time.Minute)
	for name, entry := range t.entries {
		if !entry.expires.After(now) && !entry.until.After(now) {
			delete(t.entries, name)
		}
	}
}

// evict makes room by dropping the entry closest to expiry. Refusing instead
// would let a flood of failures keep everyone out.
func (t *passwordThrottle) evict() {
	var oldest string
	var expires time.Time
	for name, entry := range t.entries {
		if oldest == "" || entry.expires.Before(expires) {
			oldest, expires = name, entry.expires
		}
	}
	delete(t.entries, oldest)
}

// throttleSourceAddress groups IPv6 addresses by /64, because one host can
// usually choose any address within its own.
func throttleSourceAddress(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	addr = addr.Unmap().WithZone("")
	if addr.Is4() {
		return addr.String()
	}
	prefix, err := addr.Prefix(64)
	if err != nil {
		return ip
	}
	return prefix.String()
}

// signInKeys returns what an attempt counts against. A browser that has signed
// in to the account before is limited only by its own failures, so guesses
// made elsewhere cannot keep its user out.
func signInKeys(ip, email, knownBrowser string) []throttleKey {
	if knownBrowser != "" {
		return []throttleKey{{"browser:" + identity.SessionHash(knownBrowser), throttleSource}}
	}
	address, account := throttleSourceAddress(ip), identity.SessionHash(email)
	return []throttleKey{
		{"source:" + address + "|" + account, throttleSource},
		{"address:" + address, throttleAddress},
		{"account:" + account, throttleAccount},
	}
}

// confirmKeys limits password confirmations by a signed-in user, separately
// from sign-in and from the user's other sessions.
func confirmKeys(p identity.Principal) []throttleKey {
	return []throttleKey{
		{"confirm-session:" + p.Session.Hash, throttleSource},
		{"confirm-account:" + p.User.ID, throttleAccount},
	}
}

func respondThrottled(w http.ResponseWriter, wait time.Duration, message string) {
	seconds := max(1, int(math.Ceil(wait.Seconds())))
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	count, unit := seconds, "second"
	if seconds > 90 {
		count, unit = (seconds+59)/60, "minute"
	}
	if count != 1 {
		unit += "s"
	}
	respondError(w, http.StatusTooManyRequests, "RATE_LIMITED", fmt.Sprintf("%s Try again in %d %s.", message, count, unit))
}
