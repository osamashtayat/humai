package ratelimit

import (
	"net/http"
	"net/netip"
	"testing"
	"time"
)

func TestClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("2400:cb00::/32"),
		netip.MustParsePrefix("127.0.0.1/32")}
	c := NewClientIP(trusted)
	tests := []struct {
		name   string
		remote string
		header map[string][]string
		want   string
	}{
		{"direct client, no headers", "203.0.113.5:4000", nil, "203.0.113.5"},
		{"spoofed XFF from untrusted peer is ignored", "203.0.113.5:4000",
			map[string][]string{"X-Forwarded-For": {"1.2.3.4"}}, "203.0.113.5"},
		{"spoofed CF header from untrusted peer is ignored", "203.0.113.5:4000",
			map[string][]string{"Cf-Connecting-Ip": {"1.2.3.4"}}, "203.0.113.5"},
		{"trusted proxy, CF header alone is not believed", "10.1.2.3:443",
			map[string][]string{"Cf-Connecting-Ip": {"198.51.100.7"}}, "10.1.2.3"},
		{"cloudflare then caddy: right-most untrusted hop", "127.0.0.1:50000",
			map[string][]string{"Cf-Connecting-Ip": {"6.6.6.6"}, "X-Forwarded-For": {"6.6.6.6, 198.51.100.7, 10.9.9.9"}}, "198.51.100.7"},
		{"trusted proxy, XFF right-most untrusted hop", "10.1.2.3:443",
			map[string][]string{"X-Forwarded-For": {"6.6.6.6, 198.51.100.7, 10.9.9.9"}}, "198.51.100.7"},
		{"trusted proxy, XFF split over headers", "10.1.2.3:443",
			map[string][]string{"X-Forwarded-For": {"6.6.6.6", "198.51.100.8"}}, "198.51.100.8"},
		{"trusted proxy, garbled XFF hop stops at the peer", "10.1.2.3:443",
			map[string][]string{"X-Forwarded-For": {"6.6.6.6, junk"}}, "10.1.2.3"},
		{"trusted proxy, no headers", "10.1.2.3:443", nil, "10.1.2.3"},
		{"ipv6 trusted proxy", "[2400:cb00::1]:443",
			map[string][]string{"X-Forwarded-For": {"2001:db8::42"}}, "2001:db8::42"},
		{"v4-mapped peer is unmapped", "[::ffff:203.0.113.5]:4000", nil, "203.0.113.5"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &http.Request{RemoteAddr: tt.remote, Header: http.Header(tt.header)}
			if got := c.From(r); got != netip.MustParseAddr(tt.want) {
				t.Fatalf("From = %v, want %v", got, tt.want)
			}
		})
	}
	if got := c.From(&http.Request{RemoteAddr: "garbage"}); got.IsValid() {
		t.Fatalf("garbage peer = %v, want invalid", got)
	}
}

func TestIPHasher(t *testing.T) {
	h := NewIPHasher()
	a, b := netip.MustParseAddr("203.0.113.5"), netip.MustParseAddr("203.0.113.6")
	if h.Hash(a) != h.Hash(a) || h.Hash(a) == h.Hash(b) {
		t.Fatal("hash must be stable and tell addresses apart")
	}
	if h.Hash(a) != h.Hash(netip.MustParseAddr("::ffff:203.0.113.5")) {
		t.Fatal("v4-mapped address must hash like the v4 address")
	}
	if h.Hash(netip.MustParseAddr("2001:db8:1:2::1")) != h.Hash(netip.MustParseAddr("2001:db8:1:2:ffff::9")) {
		t.Fatal("addresses in one /64 must share a hash")
	}
	if h.Hash(netip.MustParseAddr("2001:db8:1:2::1")) == h.Hash(netip.MustParseAddr("2001:db8:1:3::1")) {
		t.Fatal("different /64s must not share a hash")
	}
	if NewIPHasher().Hash(a) == h.Hash(a) {
		t.Fatal("two hashers must use different salts")
	}
}

func TestBucket(t *testing.T) {
	t0 := time.Unix(1000, 0)
	b := NewBucket(2, 3)
	for i := range 3 {
		if !b.Allow(t0) {
			t.Fatalf("token %d of the burst refused", i)
		}
	}
	if b.Allow(t0) {
		t.Fatal("4th token at once allowed")
	}
	if !b.Allow(t0.Add(500 * time.Millisecond)) {
		t.Fatal("refill after 0.5 s at 2/s refused")
	}
	if b.Allow(t0.Add(500 * time.Millisecond)) {
		t.Fatal("only one token should have refilled")
	}
	if n := countAllowed(b, t0.Add(time.Hour)); n != 3 {
		t.Fatalf("after a long idle %d tokens, want the burst of 3", n)
	}
}

func countAllowed(b *Bucket, at time.Time) int {
	n := 0
	for b.Allow(at) {
		n++
	}
	return n
}
