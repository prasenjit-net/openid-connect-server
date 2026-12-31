// Package clientaddr finds the address a request came from, for rate limits
// and the audit log.
package clientaddr

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

const forwardedHeader = "X-Forwarded-For"

type contextKey struct{}

// ParseTrusted parses CIDR ranges or single addresses.
func ParseTrusted(values []string) ([]netip.Prefix, error) {
	prefixes := make([]netip.Prefix, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		prefix, err := netip.ParsePrefix(value)
		if err != nil {
			addr, addrErr := netip.ParseAddr(value)
			if addrErr != nil || addr.Zone() != "" {
				return nil, fmt.Errorf("%q is not a CIDR range or IP address", value)
			}
			addr = addr.Unmap()
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		}
		if prefix.Addr().Is4In6() {
			return nil, fmt.Errorf("%q must be written as an IPv4 range", value)
		}
		if prefix.Bits() == 0 {
			return nil, fmt.Errorf("%q would let every client forge its address", value)
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	return prefixes, nil
}

// Middleware makes From read the forwarding header of requests that arrive
// from a trusted proxy.
func Middleware(trusted []netip.Prefix) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if len(trusted) == 0 {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), contextKey{}, resolve(r, trusted))))
		})
	}
}

// From returns the client's address: that of the direct connection, unless
// Middleware found one forwarded by a trusted proxy.
func From(r *http.Request) string {
	if address, ok := r.Context().Value(contextKey{}).(string); ok {
		return address
	}
	return peer(r)
}

func peer(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// resolve walks the chain of proxies back from the direct connection to the
// first address that is not trusted. Clients can put anything to the left of
// that address, so it is never read.
func resolve(r *http.Request, trusted []netip.Prefix) string {
	direct := peer(r)
	addr, err := netip.ParseAddr(direct)
	if err != nil || !contains(trusted, addr) {
		return direct
	}
	// Repeated headers form one list, in order.
	hops := strings.Split(strings.Join(r.Header.Values(forwardedHeader), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		hop, ok := parseHop(hops[i])
		if !ok {
			break // nothing further left can be relied on
		}
		addr = hop
		if !contains(trusted, addr) {
			break
		}
	}
	return addr.Unmap().String()
}

// parseHop also accepts a port, which some proxies add.
func parseHop(value string) (netip.Addr, bool) {
	value = strings.TrimSpace(value)
	if addrPort, err := netip.ParseAddrPort(value); err == nil {
		return addrPort.Addr().Unmap(), true
	}
	if strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]") {
		value = value[1 : len(value)-1]
	}
	addr, err := netip.ParseAddr(value)
	return addr.Unmap(), err == nil
}

func contains(trusted []netip.Prefix, addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	for _, prefix := range trusted {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}
