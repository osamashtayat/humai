# Deploy files

The production setup (OPS-04): one VPS, the Go server under systemd, Caddy in front for TLS and the SPA, Cloudflare in
front of Caddy. **The runbook is [docs/deploy.md](../docs/deploy.md)**; the why is
[ADR-0004](../docs/decisions/0004-hosting.md).

| Path | What | Installed as |
|---|---|---|
| `caddy/Caddyfile` | TLS, SPA, proxy, security headers, geoblock, IP-free logs | `/etc/caddy/Caddyfile` |
| `caddy/unavailable.html` | the 451 page for geoblocked countries | `/etc/caddy/humai/unavailable.html` |
| `caddy/caddy.env.example` | domain, Cloudflare ranges, geoblock list | `/etc/caddy/humai.env` |
| `humai.env.example` | the server's production settings and secrets | `/etc/humai/humai.env` |
| `backup.env.example` | backup remote and retention | `/etc/humai/backup.env` |
| `systemd/humai.service` | the server (drain, `GOMEMLIMIT`, sandbox) | `/etc/systemd/system/` |
| `systemd/humai-backup.{service,timer}` | daily SQLite backup | `/etc/systemd/system/` |
| `systemd/caddy-humai.conf` | gives Caddy its env file | `/etc/systemd/system/caddy.service.d/humai.conf` |
| `systemd/journald-humai.conf` | journal kept 14 days | `/etc/systemd/journald.conf.d/humai.conf` |
| `scripts/setup-vps.sh` | one-time server setup | run from a checkout |
| `scripts/release.sh` | unpack, drain, switch, health-check, roll back | `/usr/local/sbin/humai-release` |
| `scripts/backup.sh` | SQLite backup off the server | `/usr/local/sbin/humai-backup` |
| `scripts/cloudflare-ranges.sh` | Cloudflare's IP ranges for the firewall, Caddy and the server | `/usr/local/sbin/humai-cloudflare-ranges` |
| `scripts/check-config.sh` | CI check of all of the above | (CI only) |

The settings below are fixed by the plan; the files above already carry them.

## Memory: `GOMEMLIMIT`

Set `GOMEMLIMIT` in the server's environment to about **70% of the machine's RAM**, leaving the rest for Caddy, the
SQLite page cache and the OS (plan §5.1, D8). Keep `GOGC` at its default (100).

| Machine | `GOMEMLIMIT` |
|---|---|
| 8 GB VPS of HUMAI's own (D8) | `5600MiB` |
| 8 GB server shared with Ithaca (`setup-vps.sh --shared` writes it to `humai.env`) | `3072MiB` |
| 2 GB box | `1400MiB` |

It's a static value read by the Go runtime, not by `internal/config`, so it isn't in `.env.example`.

## Shutdown

The server drains on `SIGTERM` (plan §3.5): `/healthz` turns `503 draining`, new games are refused, running rounds get
up to `SHUTDOWN_GRACE` (default 150 s) to finish while players can still reconnect, then HTTP closes and buffers
flush. The process manager's stop timeout must be longer than `SHUTDOWN_GRACE` plus ~20 s (`humai.service` has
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
