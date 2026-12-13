package ratelimit

import (
	"hash/maphash"
	"net/netip"
)

// IPHasher turns a client address into a salted 64-bit hash. The salt is random per process and never leaves RAM,
// so a hash can't be linked to an address after a restart, and hashes are never written anywhere (plan §0.3).
//
// IPv6 addresses are hashed by their /64 prefix: one subscriber usually gets a whole /64, so a per-address cap
// would be trivial to dodge.
type IPHasher struct {
	seed maphash.Seed
}

// NewIPHasher returns a hasher with a fresh random salt.
func NewIPHasher() IPHasher {
	return IPHasher{seed: maphash.MakeSeed()}
}

// Hash returns the salted hash of a. An invalid address hashes like any other value, so a client whose address
// can't be parsed still has a stable bucket for its connection.
func (h IPHasher) Hash(a netip.Addr) uint64 {
	a = a.Unmap()
	if a.Is6() {
		a = netip.PrefixFrom(a, 64).Masked().Addr()
	}
	b, _ := a.MarshalBinary()
	return maphash.Bytes(h.seed, b)
}
