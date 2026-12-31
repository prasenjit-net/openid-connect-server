package clientaddr

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func resolved(t *testing.T, trusted []string, remote string, forwarded ...string) string {
	t.Helper()
	prefixes, err := ParseTrusted(trusted)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = remote
	for _, value := range forwarded {
		r.Header.Add("X-Forwarded-For", value)
	}
	var got string
	Middleware(prefixes)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = From(r) })).ServeHTTP(httptest.NewRecorder(), r)
	return got
}

func TestClientAddress(t *testing.T) {
	proxies := []string{"10.0.0.0/8", "192.0.2.10", "2001:db8:ffff::/48"}
	for _, test := range []struct {
		name      string
		trusted   []string
		remote    string
		forwarded []string
		want      string
	}{
		{"nothing trusted", nil, "10.0.0.1:80", []string{"203.0.113.1"}, "10.0.0.1"},
		{"direct client", proxies, "203.0.113.9:80", nil, "203.0.113.9"},
		{"untrusted connection", proxies, "203.0.113.9:80", []string{"203.0.113.1"}, "203.0.113.9"},
		{"untrusted connection claiming a proxy", proxies, "203.0.113.9:80", []string{"203.0.113.1, 10.0.0.1"}, "203.0.113.9"},
		{"one proxy", proxies, "10.0.0.1:80", []string{"203.0.113.1"}, "203.0.113.1"},
		{"single trusted address", proxies, "192.0.2.10:80", []string{"203.0.113.1"}, "203.0.113.1"},
		{"spoofed entry", proxies, "10.0.0.1:80", []string{"198.51.100.1, 203.0.113.1"}, "203.0.113.1"},
		{"spoofed trusted entry", proxies, "10.0.0.1:80", []string{"10.9.9.9, 203.0.113.1"}, "203.0.113.1"},
		{"several proxies", proxies, "10.0.0.1:80", []string{"198.51.100.1, 203.0.113.1, 10.0.0.3, 10.0.0.2"}, "203.0.113.1"},
		{"repeated headers", proxies, "10.0.0.1:80", []string{"198.51.100.1", "203.0.113.1", "10.0.0.2"}, "203.0.113.1"},
		{"only proxies", proxies, "10.0.0.1:80", []string{"10.0.0.3, 10.0.0.2"}, "10.0.0.3"},
		{"no header", proxies, "10.0.0.1:80", nil, "10.0.0.1"},
		{"invalid entry", proxies, "10.0.0.1:80", []string{"203.0.113.1, unknown, 10.0.0.2"}, "10.0.0.2"},
		{"empty entry", proxies, "10.0.0.1:80", []string{"203.0.113.1,"}, "10.0.0.1"},
		{"with a port", proxies, "10.0.0.1:80", []string{"203.0.113.1:5000"}, "203.0.113.1"},
		{"IPv6", proxies, "[2001:db8:ffff::1]:80", []string{"2001:DB8:0::1, 2001:db8:ffff::2"}, "2001:db8::1"},
		{"IPv6 with a port", proxies, "10.0.0.1:80", []string{"[2001:db8::1]:5000"}, "2001:db8::1"},
		{"IPv6 in brackets", proxies, "10.0.0.1:80", []string{"[2001:db8::1]"}, "2001:db8::1"},
		{"untrusted IPv6 connection", proxies, "[2001:db8::2]:80", []string{"203.0.113.1"}, "2001:db8::2"},
		{"IPv4-mapped", proxies, "[::ffff:10.0.0.1]:80", []string{"::ffff:203.0.113.1"}, "203.0.113.1"},
		{"address without a port", proxies, "10.0.0.1", []string{"203.0.113.1"}, "203.0.113.1"},
	} {
		if got := resolved(t, test.trusted, test.remote, test.forwarded...); got != test.want {
			t.Errorf("%s: got %s, want %s", test.name, got, test.want)
		}
	}
}

func TestParseTrusted(t *testing.T) {
	if got, err := ParseTrusted([]string{" 10.1.2.3/8", "::1"}); err != nil || got[0].String() != "10.0.0.0/8" || got[1].String() != "::1/128" {
		t.Fatalf("unexpected %v, %v", got, err)
	}
	for _, bad := range []string{"", "proxy.example.com", "10.0.0.0/33", "0.0.0.0/0", "::/0", "::ffff:10.0.0.0/104", "fe80::1%eth0"} {
		if _, err := ParseTrusted([]string{bad}); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
