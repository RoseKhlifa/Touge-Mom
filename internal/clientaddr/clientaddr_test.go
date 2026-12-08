package clientaddr

import (
	"net/http/httptest"
	"testing"
)

func TestResolveBelievesOnlyTrustedHops(t *testing.T) {
	// The host's reverse proxy on loopback and an edge network in front of
	// it, as Cloudflare is in production (documentation ranges only).
	trusted, err := Configure("127.0.0.0/8, 192.0.2.0/24")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, peer, forwarded, want string
	}{
		{"direct client ignores its own header", "203.0.113.7:5000", "198.51.100.1", "203.0.113.7"},
		{"proxy and edge", "127.0.0.1:5000", "198.51.100.1, 192.0.2.10", "198.51.100.1"},
		{"forged hop before the real one", "127.0.0.1:5000", "203.0.113.99, 198.51.100.1, 192.0.2.10", "198.51.100.1"},
		{"garbage ends the chain", "127.0.0.1:5000", "198.51.100.1, junk, 192.0.2.10", "127.0.0.1"},
		{"mapped IPv6 peer", "[::ffff:127.0.0.1]:5000", "2001:db8::1", "2001:db8::1"},
		{"no header", "127.0.0.1:5000", "", "127.0.0.1"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.peer
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-For", c.forwarded)
		}
		if got := Resolve(r, trusted); got != c.want {
			t.Errorf("%s: Resolve = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestConfigure(t *testing.T) {
	if p, err := Configure(""); err != nil || len(p) != len(DefaultTrusted) {
		t.Fatalf("empty = %d %v", len(p), err)
	}
	if p, err := Configure(" NONE "); err != nil || len(p) != 0 {
		t.Fatalf("none = %d %v", len(p), err)
	}
	if p, err := Configure("10.1.2.3, 192.0.2.0/24"); err != nil || len(p) != 2 || !Trusted(p, "192.0.2.77") || Trusted(p, "10.1.2.4") {
		t.Fatalf("list = %v %v", p, err)
	}
	if _, err := Configure("nonsense"); err == nil {
		t.Fatal("accepted nonsense")
	}
}
