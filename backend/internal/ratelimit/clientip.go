package ratelimit

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// ClientIP finds the real client address of a request. X-Forwarded-For is believed only when the TCP peer is inside
// one of the trusted proxy ranges; anyone else could write it. This is Ithaca's EdgeClientAddress lesson (plan §5.2).
//
// CF-Connecting-IP is deliberately not read: with Caddy alone in front (TRUSTED_PROXIES=127.0.0.1) a client could
// set it and Caddy would pass it on. Cloudflare appends the client to X-Forwarded-For too, so with Cloudflare's ranges
// and the local Caddy both trusted, the right-most untrusted hop is the same address CF-Connecting-IP would give.
type ClientIP struct {
	trusted []netip.Prefix
}

// NewClientIP returns a resolver that trusts forwarding headers from the given ranges only.
func NewClientIP(trusted []netip.Prefix) ClientIP {
	return ClientIP{trusted: trusted}
}

// From returns the client address of r, or an invalid Addr if even the TCP peer can't be parsed.
//
// From a trusted peer: the right-most X-Forwarded-For entry that is not itself a trusted proxy (entries to its left
// were written by the client and prove nothing), else the peer.
func (c ClientIP) From(r *http.Request) netip.Addr {
	peer := parseAddr(r.RemoteAddr)
	if !peer.IsValid() || !c.isTrusted(peer) {
		return peer
	}
	hops := forwardedFor(r.Header.Values("X-Forwarded-For"))
	for i := len(hops) - 1; i >= 0; i-- {
		a := parseAddr(hops[i])
		if !a.IsValid() {
			return peer // a garbled hop: stop believing the chain
		}
		if !c.isTrusted(a) {
			return a
		}
	}
	return peer
}

func (c ClientIP) isTrusted(a netip.Addr) bool {
	for _, p := range c.trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// forwardedFor flattens every X-Forwarded-For header into one list of hops, left to right.
func forwardedFor(values []string) []string {
	var hops []string
	for _, v := range values {
		for hop := range strings.SplitSeq(v, ",") {
			if hop = strings.TrimSpace(hop); hop != "" {
				hops = append(hops, hop)
			}
		}
	}
	return hops
}

// parseAddr accepts "ip", "ip:port" and "[ipv6]:port", and unmaps IPv4-in-IPv6 so one client has one form.
func parseAddr(s string) netip.Addr {
	s = strings.TrimSpace(s)
	if s == "" {
		return netip.Addr{}
	}
	if a, err := netip.ParseAddr(s); err == nil {
		return a.Unmap().WithZone("")
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		if a, err := netip.ParseAddr(host); err == nil {
			return a.Unmap().WithZone("")
		}
	}
	return netip.Addr{}
}
