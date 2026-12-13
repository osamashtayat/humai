package ws

import "sync"

// admission counts open connections, in total and per client IP hash. One small mutex: it's taken twice per
// connection (open and close), never on the message path.
type admission struct {
	max, perIP int

	mu    sync.Mutex
	total int
	byIP  map[uint64]int
}

type refusal int

const (
	admitted refusal = iota
	refusedFull
	refusedPerIP
)

func newAdmission(max, perIP int) *admission {
	return &admission{max: max, perIP: perIP, byIP: make(map[uint64]int)}
}

func (a *admission) acquire(ip uint64) refusal {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.total >= a.max {
		return refusedFull
	}
	if a.byIP[ip] >= a.perIP {
		return refusedPerIP
	}
	a.total++
	a.byIP[ip]++
	return admitted
}

func (a *admission) release(ip uint64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.total--
	if a.byIP[ip] <= 1 {
		delete(a.byIP, ip)
	} else {
		a.byIP[ip]--
	}
}

func (a *admission) open() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.total
}
