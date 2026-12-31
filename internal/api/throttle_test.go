package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/prasenjit-net/openid-connect-server/internal/identity"
)

func (rig authRig) loginFrom(t *testing.T, ip, email, password string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	data, err := json.Marshal(map[string]string{"email": email, "password": password})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/auth/login", bytes.NewReader(data))
	req.RemoteAddr = ip + ":1234"
	req.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	res := httptest.NewRecorder()
	rig.handler.ServeHTTP(res, req)
	return res
}

func knownBrowserCookie(t *testing.T, res *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range res.Result().Cookies() {
		if c.Name == knownBrowserCookieName {
			return c
		}
	}
	t.Fatal("missing known browser cookie")
	return nil
}

func TestFailuresElsewhereDoNotStopTheOwner(t *testing.T) {
	rig := newAuthRig(t)
	for range 5 {
		expectStatus(t, rig.loginFrom(t, "192.0.2.1", "admin@example.com", "wrong"), 401)
	}
	refused := rig.loginFrom(t, "192.0.2.1", "admin@example.com", testPassword)
	expectStatus(t, refused, 429)
	if refused.Header().Get("Retry-After") == "" {
		t.Fatal("missing Retry-After")
	}
	expectStatus(t, rig.loginFrom(t, "192.0.2.2", "admin@example.com", testPassword), 200)
	// The owner's success must not give the other address a fresh start.
	expectStatus(t, rig.loginFrom(t, "192.0.2.1", "admin@example.com", "wrong"), 429)
}

func TestSuccessfulSignInsAreNotCounted(t *testing.T) {
	rig := newAuthRig(t)
	for range 35 {
		expectStatus(t, rig.loginFrom(t, "192.0.2.1", "admin@example.com", testPassword), 200)
	}
}

func TestDistributedGuessingIsSlowedExceptForKnownBrowsers(t *testing.T) {
	rig := newAuthRig(t)
	known := knownBrowserCookie(t, rig.loginFrom(t, "192.0.2.1", "admin@example.com", testPassword))
	if !known.HttpOnly || known.SameSite != http.SameSiteLaxMode || known.MaxAge <= 0 {
		t.Fatal("unsafe known browser cookie")
	}
	for i := range 50 {
		expectStatus(t, rig.loginFrom(t, fmt.Sprintf("198.51.100.%d", i), "admin@example.com", "wrong"), 401)
	}
	expectStatus(t, rig.loginFrom(t, "203.0.113.1", "admin@example.com", "wrong"), 429)
	forged := *known
	forged.Value += "x"
	expectStatus(t, rig.loginFrom(t, "203.0.113.1", "admin@example.com", testPassword, &forged), 429)
	expectStatus(t, rig.loginFrom(t, "203.0.113.1", "admin@example.com", testPassword, known), 200)
	// A known browser is still limited by its own failures.
	for range 5 {
		expectStatus(t, rig.loginFrom(t, "203.0.113.1", "admin@example.com", "wrong", known), 401)
	}
	expectStatus(t, rig.loginFrom(t, "203.0.113.2", "admin@example.com", testPassword, known), 429)
}

func TestThrottlingDoesNotRevealAccounts(t *testing.T) {
	rig := newAuthRig(t)
	for i := range 6 {
		existing := rig.loginFrom(t, "192.0.2.1", "admin@example.com", "wrong")
		missing := rig.loginFrom(t, "192.0.2.2", "nobody@example.com", "wrong")
		if existing.Code != missing.Code || len(existing.Header()) != len(missing.Header()) || i < 5 && existing.Body.String() != missing.Body.String() {
			t.Fatalf("attempt %d differs: %d %s / %d %s", i+1, existing.Code, existing.Body, missing.Code, missing.Body)
		}
	}
}

func TestConfirmationPasswordThrottle(t *testing.T) {
	rig := newAuthRig(t)
	first := rig.login(t, "admin@example.com", testPassword)
	second := rig.login(t, "admin@example.com", testPassword)
	third := rig.login(t, "admin@example.com", testPassword)
	p, err := rig.service.Authenticate(context.Background(), identity.SessionHash(third.cookie.Value))
	if err != nil {
		t.Fatal(err)
	}
	end := func(password string, s browserSession) int {
		return rig.request(t, "POST", "/user/sessions/logout", map[string]any{"scope": "other", "password": password}, s).Code
	}
	for range 4 {
		if code := end("wrong", first); code != 403 {
			t.Fatalf("unexpected %d", code)
		}
	}
	// This needs no password, so it must not clear the failures.
	expectStatus(t, rig.request(t, "POST", "/user/sessions/"+p.Session.ID+"/logout", map[string]any{}, first), 200)
	if code := end("wrong", first); code != 403 {
		t.Fatalf("unexpected %d", code)
	}
	if code := end(testPassword, first); code != 429 {
		t.Fatalf("expected a wait, got %d", code)
	}
	// Neither another session nor signing in is affected.
	rig.login(t, "admin@example.com", testPassword)
	if code := end(testPassword, second); code != 200 {
		t.Fatalf("another session was limited: %d", code)
	}
}

func testThrottle() (*passwordThrottle, *time.Time) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	throttle := newPasswordThrottle()
	throttle.now = func() time.Time { return now }
	return throttle, &now
}

func attempt(throttle *passwordThrottle, err error, keys ...throttleKey) time.Duration {
	wait, finish := throttle.begin(keys...)
	if wait == 0 {
		finish(err)
	}
	return wait
}

func TestThrottleDelaysGrowAndReset(t *testing.T) {
	throttle, now := testThrottle()
	keys := signInKeys("192.0.2.1", "a@example.com", "")
	fail := func() time.Duration { return attempt(throttle, identity.ErrCredentials, keys...) }
	for range 5 {
		if wait := fail(); wait != 0 {
			t.Fatalf("waited %s too early", wait)
		}
	}
	for _, want := range []time.Duration{5, 10, 20, 40, 80, 160, 320, 640, 900, 900} {
		// Refused attempts do not extend the wait.
		for range 3 {
			if wait := fail(); wait != want*time.Second {
				t.Fatalf("waited %s, want %ds", wait, want)
			}
		}
		*now = now.Add(want * time.Second)
		if wait := fail(); wait != 0 {
			t.Fatalf("still waiting %s after the delay", wait)
		}
	}
	*now = now.Add(15 * time.Minute)
	if wait := attempt(throttle, nil, keys...); wait != 0 {
		t.Fatalf("waited %s", wait)
	}
	if wait := fail(); wait != 0 {
		t.Fatal(wait)
	}
	if wait := fail(); wait != 0 {
		t.Fatal("success did not clear the source's failures")
	}
}

func TestOneAddressCannotReachTheAccountLimit(t *testing.T) {
	throttle, now := testThrottle()
	for end := now.Add(24 * time.Hour); now.Before(end); *now = now.Add(time.Second) {
		attempt(throttle, identity.ErrCredentials, signInKeys("192.0.2.1", "a@example.com", "")...)
		if wait, finish := throttle.begin(signInKeys("192.0.2.2", "a@example.com", "")...); wait > 0 {
			t.Fatalf("the owner has to wait %s at %s", wait, now)
		} else {
			finish(nil)
		}
	}
}

func TestThrottleCountsAttemptsInProgress(t *testing.T) {
	throttle, _ := testThrottle()
	key := throttleKey{"source", throttleSource}
	for range 5 {
		if wait, _ := throttle.begin(key); wait != 0 {
			t.Fatal(wait)
		}
	}
	if wait, _ := throttle.begin(key); wait == 0 {
		t.Fatal("parallel guesses were not counted")
	}
}

func TestThrottleIgnoresServerErrors(t *testing.T) {
	throttle, _ := testThrottle()
	for range 60 {
		if wait := attempt(throttle, errors.New("storage"), signInKeys("192.0.2.1", "a@example.com", "")...); wait != 0 {
			t.Fatal("a server error was counted as a failure")
		}
	}
	if len(throttle.entries) != 0 {
		t.Fatal("entries left behind")
	}
}

func TestThrottleStaysBounded(t *testing.T) {
	throttle, now := testThrottle()
	for i := range throttleMaxEntries {
		throttle.entries[fmt.Sprint(i)] = throttleEntry{failures: 1, expires: now.Add(time.Hour)}
	}
	throttle.nextPrune = now.Add(time.Hour)
	if wait := attempt(throttle, identity.ErrCredentials, signInKeys("192.0.2.1", "a@example.com", "")...); wait != 0 {
		t.Fatal("a full table refused an attempt")
	}
	if len(throttle.entries) > throttleMaxEntries {
		t.Fatal("table grew past its limit")
	}
}

func TestThrottleSourceAddress(t *testing.T) {
	for in, want := range map[string]string{
		"192.0.2.1":            "192.0.2.1",
		"::ffff:192.0.2.1":     "192.0.2.1",
		"2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64",
		"2001:db8:1:2::9":      "2001:db8:1:2::/64",
		"fe80::1%eth0":         "fe80::/64",
		"unix":                 "unix",
	} {
		if got := throttleSourceAddress(in); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}
