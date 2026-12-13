# Load test

How to run `backend/cmd/loadgen` (BE-20) for the OPS-05 load test. The scenarios and pass criteria come from
[plan.md §7.2](plan.md); OPS-05 records the results in an ADR and sets `MAX_CONCURRENT_USERS` and
`AI_MAX_CONCURRENT_ROOMS` from them.

## What a synthetic player does

Each client opens `/ws`, sends `find_session{ageConfirmed:true}` and plays rounds the way a person would. It speaks
first in half the rounds. It reads a partner's message for 1 to 3 s before answering. It sends `typing start` and types
at about 5.5 characters a second. It writes up to 12 short English lines per round, and speaks again after 10 to 25 s
of silence. In 20% of rounds it asks to vote early once D11 allows it, and in 3% it skips after 45 s. It votes 2 to 8 s
into the vote window, or lets the window run out in 5% of rounds. After the reveal it queues again, or in 30% of rounds
it closes the socket and comes back on a new one. When the socket drops in a round, it reconnects and sends
`resume{token, lastSeq}`. On `server.busy`, `rate.limited` or `server.ai_capacity` it waits `retryAfterSec` and tries
again. `-pace 0.5` halves every think, read and typing time.

Each client sends its own `X-Forwarded-For` address in 10.0.0.0/8 (`-spoof-ips`, on by default). When the server trusts
the load generator's address in `TRUSTED_PROXIES`, the per-IP limits (`MAX_CONNS_PER_IP`, `ROUNDS_PER_HOUR`) apply to
each client as they would to real players. If the server doesn't trust it, every client counts as one IP and the run
fails with `rate.limited`.

## Running it

On the server (the VPS for OPS-05; a laptop only for a smoke run):

```bash
AI_PROVIDER=fake GOMEMLIMIT=5600MiB TRUSTED_PROXIES=<loadgen host IP> METRICS_ADDR=127.0.0.1:9090 \
  MAX_CONCURRENT_USERS=20000 ./server
```

The fake provider answers after the M0 latency (median 600 ms, p95 about 1.1 s) and costs nothing. `/metrics` stays on
loopback: reach it from the load generator through an SSH tunnel (`ssh -L 9090:127.0.0.1:9090 vps`), or run the
load generator on the server itself.

On the load generator host (raise the file limit first: one socket per client):

```bash
ulimit -n 65536
cd backend
go run ./cmd/loadgen -scenario ramp    -url wss://<domain>/ws -metrics http://127.0.0.1:9090/metrics -json ramp.json
go run ./cmd/loadgen -scenario steady  -url wss://<domain>/ws -json steady.json
go run ./cmd/loadgen -scenario storm   -url wss://<domain>/ws -json storm.json
# restart the server with AI_FAKE_FAIL=deepseek-v4.1-flash=1 first:
go run ./cmd/loadgen -scenario failing -failing-model deepseek-v4.1-flash -url wss://<domain>/ws -json failing.json
```

| Scenario | Clients | Ramp | Then | What it shows |
|---|---|---|---|---|
| `ramp` | 12,000 | 60 s | 60 s | a viral spike: admission, matchmaking and memory at peak |
| `steady` | 6,000 | 60 s | 10 min | the steady state with the server's 50% AI share (D1) |
| `storm` | 6,000 | 60 s | 5 min; 30% of sockets drop at once 3 min in | the reconnect storm: resumes within the 15 s grace |
| `failing` | 6,000 | 60 s | 10 min | one model returns fake 429s: its breaker opens and failover keeps AI rounds going |
| `custom` | 100 | 10 s | 3 min | a smoke run; set your own `-n`, `-ramp`, `-hold`, `-drop-at` |

Flags override a preset: for example `-scenario storm -n 1000 -hold 3m`. `-metrics ''` skips the server checks.
A progress line goes to stderr every 10 s. The report goes to stdout, and with `-json` to a file too. The exit code is
0 when every check passed, 1 when one failed and 2 for a usage or setup error.

## Checks

| Check | Pass when | Note |
|---|---|---|
| rounds played | at least one reveal | |
| relay p99 | under `-max-p99` (100 ms) | Time from one client's send to its partner's receive. Both clients are in this process, so the figure includes the network hop on each side. It is an upper bound of the server-side relay time in plan §7.2. |
| no `server.busy` | none received | below `MAX_CONCURRENT_USERS`, no client should be turned away |
| no `rate.limited` | none received | otherwise `TRUSTED_PROXIES` is probably missing the load generator |
| no rejected messages | no `message_rejected` | the chat lines pass the filters, so a rejection points at the server |
| connections | no failed dials | |
| resume after the storm | resumes succeed, under 5% `session.expired` | only with a storm |
| memory under GOMEMLIMIT | peak `go_memory_total_bytes` under `-memlimit` (5600 MiB) | from `/metrics` |
| goroutines back to baseline | within max(20, 5%) of the count before the run, after the settle | The settle (`-settle`, 3 min) lets abandoned rounds pass their grace and bot rounds run out their clock. |
| sockets closed after the run | `humai_connections_open` is 0 | |
| breaker opened, failover kept AI rounds going | the named model's breaker was open in a scrape, failovers > 0, AI rounds played | `failing` only |

Checked by hand during the OPS-05 run:

- **RSS** under `GOMEMLIMIT`: watch `ps -o rss= -p $(pgrep server)` on the VPS during `ramp`. `/metrics` only has the Go
  runtime's own figure.
- **0 races**: run one `steady` against a server built with `go build -race` (slower; use fewer clients).
- **The budget guard trips at its threshold**: start the server with a tiny `AI_DAILY_BUDGET_USD` (for example `0.05`)
  and run `steady`. The report's `budget exhausted peak` turns 1, and new AI rounds stop (`server.ai_capacity` or human
  pairings) until the next hour.

## A local smoke run (2026-12-14)

On the 4-vCPU cloud container, with server and load generator on one machine:
`-scenario storm -n 3000 -ramp 30s -hold 170s -drop-at 110s`. Every check passed. The clients played 3,216
player-rounds (49% AI) and sent 42,236 messages. Relay latency was p50 0.2 ms, p99 1.0 ms and max 52 ms. In the
storm, 900 sockets dropped and 887 resumed with none expired; the other 13 weren't in a round. Server goroutines went
from 9 to a peak of 11,294 and back to 9. Go memory peaked at 313 MiB. A 60-client `failing` run with
`AI_FAKE_FAIL=haiku-5.5=1` opened that model's breaker, and failover kept the AI rounds going. These numbers come
from a laptop-class machine and are not the OPS-05 result.
