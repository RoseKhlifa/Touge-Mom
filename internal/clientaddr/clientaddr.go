// Package clientaddr finds the address of the client behind trusted reverse
// proxies. Both services sit behind Cloudflare and the host's OpenResty, so
// the connecting address of a real user is a proxy, never the student.
package clientaddr

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// DefaultTrusted are the peers allowed to state the client address they
// forward: loopback and private ranges, which cover the host's reverse proxy
// and Docker's bridge, and Cloudflare's published ranges
// (www.cloudflare.com/ips, checked 2026-11-21). Trusting Cloudflare lets the
// walk reach the student's own address that Cloudflare put in
// X-Forwarded-For; without it every student in one region would share an
// edge address and one budget.
var DefaultTrusted = []string{"127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "fc00::/7", "fe80::/10",
	"173.245.48.0/20", "103.21.244.0/22", "103.22.200.0/22", "103.31.4.0/22", "141.101.64.0/18", "108.162.192.0/18", "190.93.240.0/20", "188.114.96.0/20",
	"197.234.240.0/22", "198.41.128.0/17", "162.158.0.0/15", "104.16.0.0/13", "104.24.0.0/14", "172.64.0.0/13", "131.0.72.0/22",
	"2400:cb00::/32", "2606:4700::/32", "2803:f800::/32", "2405:b500::/32", "2405:8100::/32", "2a06:98c0::/29", "2c0f:f248::/32"}

// DefaultPrefixes returns DefaultTrusted parsed.
func DefaultPrefixes() []netip.Prefix {
	prefixes, err := ParseTrusted(strings.Join(DefaultTrusted, ","))
	if err != nil {
		return []netip.Prefix{}
	}
	return prefixes
}

// Configure reads a TRUSTED_PROXY_CIDRS value: empty keeps the defaults, so an
// unset deployment variable cannot collapse every student into one bucket;
// "none" trusts nobody; anything else is a comma-separated list.
func Configure(value string) ([]netip.Prefix, error) {
	value = strings.TrimSpace(value)
	switch {
	case value == "":
		return DefaultPrefixes(), nil
	case strings.EqualFold(value, "none"):
		return []netip.Prefix{}, nil
	}
	return ParseTrusted(value)
}

// ParseTrusted parses a comma-separated list of addresses and CIDR ranges.
func ParseTrusted(value string) ([]netip.Prefix, error) {
	prefixes := []netip.Prefix{}
	for _, raw := range strings.Split(value, ",") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if prefix, err := netip.ParsePrefix(raw); err == nil {
			prefixes = append(prefixes, prefix.Masked())
			continue
		}
		addr, err := netip.ParseAddr(raw)
		if err != nil {
			return nil, errors.New("invalid TRUSTED_PROXY_CIDRS: use IP addresses or CIDR ranges, or none")
		}
		addr = Normalize(addr)
		prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return prefixes, nil
}

// Normalize maps an IPv4-mapped IPv6 address to IPv4 and drops any zone.
func Normalize(addr netip.Addr) netip.Addr { return addr.Unmap().WithZone("") }

// Peer is the connecting address of r.
func Peer(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	host = strings.Trim(host, "[]")
	if addr, err := netip.ParseAddr(host); err == nil {
		return Normalize(addr).String()
	}
	return host
}

// Trusted reports whether value is an address inside prefixes.
func Trusted(prefixes []netip.Prefix, value string) bool {
	addr, err := netip.ParseAddr(value)
	if err != nil {
		return false
	}
	addr = Normalize(addr)
	for _, prefix := range prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// Forwarded lists the addresses a proxy chain claims, nearest hop first. An
// entry that is not an address ends the chain: nothing further left can be
// attributed to a trusted hop, so it is ignored rather than trusted.
func Forwarded(r *http.Request) []string {
	headers := r.Header.Values("X-Forwarded-For")
	if len(headers) == 0 {
		headers = r.Header.Values("X-Real-IP")
	}
	var fields []string
	for _, header := range headers {
		fields = append(fields, strings.Split(header, ",")...)
	}
	if len(fields) > 16 {
		fields = fields[len(fields)-16:]
	}
	clients := make([]string, 0, len(fields))
	for i := len(fields) - 1; i >= 0; i-- {
		value := strings.TrimSpace(fields[i])
		if host, _, err := net.SplitHostPort(value); err == nil {
			value = host
		}
		addr, err := netip.ParseAddr(strings.Trim(value, "[]"))
		if err != nil {
			break
		}
		clients = append(clients, Normalize(addr).String())
	}
	return clients
}

// Resolve identifies the client of r. A forwarded address is believed when,
// and only when, every hop after it is a trusted proxy; a direct caller's
// headers are ignored, so nobody can choose their own address.
func Resolve(r *http.Request, trusted []netip.Prefix) string {
	peer := Peer(r)
	if !Trusted(trusted, peer) {
		return peer
	}
	for _, client := range Forwarded(r) {
		if !Trusted(trusted, client) {
			return client
		}
	}
	return peer
}
