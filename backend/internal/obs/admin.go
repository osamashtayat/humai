package obs

import (
	"net"
	"net/http"
	"net/http/pprof"
	"net/netip"
)

// AdminHandler serves /metrics, and /debug/pprof/ when withPprof is set. It belongs on its own listener
// (METRICS_ADDR), never on the public one: the game port is reachable from the internet, and pprof shows stacks,
// memory and lets anyone trigger a CPU profile.
func AdminHandler(reg *Registry, withPprof bool) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", reg)
	if withPprof {
		mux.HandleFunc("/debug/pprof/", pprof.Index)
		mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
		mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
		mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
		mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	}
	return mux
}

// IsLoopback reports whether a listen address only accepts connections from this machine. pprof is served only
// then. An empty host (":9090") listens on every interface, so it is not loopback.
func IsLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	a, err := netip.ParseAddr(host)
	return err == nil && a.IsLoopback()
}
