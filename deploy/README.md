# Deploy notes

Hosting, TLS, Caddy and the systemd unit arrive with OPS-04. Until then, these settings are fixed by the plan and
must be carried into whatever runs the server.

## Memory: `GOMEMLIMIT`

Set `GOMEMLIMIT` in the server's environment to about **70% of the machine's RAM**, leaving the rest for Caddy, the
SQLite page cache and the OS (plan §5.1, D8). Keep `GOGC` at its default (100).

| Machine | `GOMEMLIMIT` |
|---|---|
| 8 GB VPS (launch, D8) | `5600MiB` |
| 2 GB box | `1400MiB` |

It's a static value read by the Go runtime, not by `internal/config`, so it isn't in `.env.example`.

## Shutdown

The server drains on `SIGTERM` (plan §3.5): `/healthz` turns `503 draining`, new games are refused, running rounds get
up to `SHUTDOWN_GRACE` (default 150 s) to finish while players can still reconnect, then HTTP closes and buffers
flush. The process manager's stop timeout must be longer than `SHUTDOWN_GRACE` plus ~20 s (e.g. systemd
`TimeoutStopSec=180`), or it will kill the server mid-drain.

## Metrics and profiling

`/metrics` (Prometheus text format) is served on a separate admin listener, `METRICS_ADDR`, default `127.0.0.1:9090`.
It is never on the public port (`HTTP_ADDR` answers `/metrics` with 404). Keep it on loopback and scrape it locally, or
bind it to a private interface and firewall it; don't put it behind Caddy. `METRICS_ADDR=off` disables it.

`net/http/pprof` is on the same listener under `/debug/pprof/`, **only when `METRICS_ADDR` is a loopback address**.
Reach it over SSH: `ssh -L 9090:127.0.0.1:9090 vps`, then `go tool pprof http://127.0.0.1:9090/debug/pprof/heap`.

Today the server exports runtime metrics (`go_goroutines`, `go_memory_*`, `go_gc_cycles_total`,
`process_start_time_seconds`) and `humai_draining`. Each feature adds its own as it lands, all wired in
`cmd/server/main.go` (see the list there): connections, queue length, real AI share, rooms by kind, LLM calls,
failovers and breaker state per model, budget spent, analytics drops and rejected messages.
