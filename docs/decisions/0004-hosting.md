# ADR-0004: One VPS, systemd and Caddy behind Cloudflare; geoblock and IP-free logs at the edge

- **Status:** Proposed (OPS-04; the owner provisions the server and accounts)
- **Date:** 2026-12-14
- **Inputs:** plan §3.5, §5.1, §5.2, D8; backlog OPS-04; docs/legal/compliance-memo.md §6; docs/legal/privacy.md

## Context
HUMAI launches on one 8 GB VPS (D8). The server is one Go process that holds every round in memory, drains on SIGTERM
(plan §3.5) and needs the real client IP from trusted proxies only (plan §5.2). The legal drafts add two hard
requirements: hosting and CDN logs keep no IP addresses, and some countries are blocked before a game can start.

## Decision
- **systemd, not containers.** The server is a static binary with one data file; a unit with a sandbox, a 180 s stop
  timeout and `GOMEMLIMIT` does everything a container would, with no registry, image builds or Docker daemon.
- **Releases are directories and a symlink**, switched by `humai-release` while the service is stopped, so the SPA and
  the server change together. A deploy drains: running rounds finish, new ones wait up to ~150 s. The deploy workflow is
  manual (`workflow_dispatch`) and gated by a GitHub environment.
- **Caddy** for TLS, the SPA on the same origin, security headers and the proxy, with `stream_close_delay` so a config
  reload doesn't cut rounds.
- **Cloudflare in front** (Ithaca ADR-0030), with the firewall and Caddy refusing everyone else. Caddy trusts
  `X-Forwarded-For` only from Cloudflare's ranges and the Go server only from loopback plus those ranges, so the
  right-most untrusted hop is the player.
- **Geoblock in Caddy from Cloudflare's country and region headers**, answering a static 451 page on every path. That
  needs no backend or frontend change, works for regions (occupied Ukraine) as well as countries, and shows an honest
  page instead of Cloudflare's block screen.
- **No access log**, and Caddy's own log filtered of IP fields, headers and the stdlib messages that embed addresses;
  firewall logging off; journald kept 14 days.

## Rejected
- **Docker/Compose.** More moving parts for one binary; a registry would be one more account.
- **Blue/green with two processes.** A dropped player resumes on whichever process Caddy picks, and resume tokens live
  in one process's memory. Revisit if deploy downtime becomes a problem.
- **Geoblock in the Go server** (GeoIP at `/ws`). A refused upgrade is invisible to the browser (issue #18), it needs a
  GeoIP database and licence, and the SPA would still load. A Cloudflare WAF rule instead would show Cloudflare's page,
  not ours.

## Consequences
- The geoblock depends on Cloudflare: without it, use a GeoIP plugin in Caddy (docs/deploy.md).
- Cloudflare processes player IPs as the CDN, so the privacy notice must name it (or a CDN) as a recipient.
- Backups keep a report up to `BACKUP_KEEP_DAYS` (7) past its 14-day expiry; the privacy notice must match.
