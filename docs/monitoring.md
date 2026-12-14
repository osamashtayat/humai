# Monitoring, alerts and spend limits (OPS-06)

What to watch on the production server ([docs/deploy.md](deploy.md)) and how to be told when it breaks or costs too much.
The config is in [deploy/monitoring/](../deploy/monitoring/). Values in `[[double brackets]]` are placeholders the owner
fills in after creating the accounts.

## Layers

| What | How | Needs |
|---|---|---|
| Is the site up? | An external uptime check on `https://[[DOMAIN]]/healthz` every minute, alerting after 2 failures. `/healthz` isn't geoblocked, so any check location works. `{"status":"draining"}` with 503 during a deploy is expected for up to ~3 minutes. | An uptime service (Grafana Cloud Synthetic Monitoring, UptimeRobot, Better Stack…) |
| Is it healthy inside? | Grafana Alloy scrapes the loopback `/metrics` every 30 s and remote-writes it ([config.alloy](../deploy/monitoring/config.alloy)). | A Prometheus-compatible store (Grafana Cloud free tier) |
| Alerts | [alerts.rules.yml](../deploy/monitoring/alerts.rules.yml), loaded into the store's alerting (Grafana Cloud: Alerting → Alert rules → import, or `mimirtool rules load`). Route `severity: page` to phone push, the rest to email. | Same account, a contact point |
| Spend | Hard limits on the provider dashboards, plus the server's own budget (`AI_DAILY_BUDGET_USD=20`) and the alerts below. | The owner's Anthropic and OpenRouter accounts |
| Errors | Sentry error tracking, tracing and logs (OPS-12): see [Error tracking](#error-tracking-sentry) below. Off until the DSNs are set. | The `humai-server` and `humai-frontend` projects in the `osama-vz` Sentry organization (EU region) |

The metrics carry no IPs or message text: their only labels are `model`, `rule`, `result`, `partner` and `code`. Sending
them to a third-party store doesn't change the privacy notice.

## Alerts

| Alert | Fires when | Severity |
|---|---|---|
| `HumaiMetricsMissing` | no metrics for 5 min (server, box or agent down) | page |
| `HumaiDrainingTooLong` | draining for 10 min (a stuck deploy) | page |
| `HumaiLLMBreakerOpen` | a model's circuit breaker open for 2 min | warn |
| `HumaiLLMFailureRateHigh` | over 10% of a model's calls fail over 10 min | warn |
| `HumaiBudgetExhausted` | the server stopped starting AI rounds (budget cap) | warn |
| `HumaiDailySpendNearCap` | spend today over $18 of $20 | warn |
| `HumaiAIShareOffTarget` | real AI share outside 0.35–0.65 for 30 min (D1) | info |
| `HumaiAnalyticsWriteErrors` | outcomes dropped or failing to write | warn |
| `HumaiReportsFailing` | a report failed to store (D6) | warn |
| `HumaiNearCapacity` | connections over 80% of `MAX_CONCURRENT_USERS` (20,000 until OPS-05) | warn |
| `HumaiMemoryHigh` | Go memory over 90% of `GOMEMLIMIT` for 10 min | warn |

Thresholds are launch guesses. After OPS-05 sets `MAX_CONCURRENT_USERS`, update `HumaiNearCapacity` to match.
`promtool check rules deploy/monitoring/alerts.rules.yml` validates the file.

## Spend limits (owner, before the first live deploy)

The server's budget counter is in memory and resets on restart (plan §5.3), so the provider dashboards are the hard
stop. GUESS: the menus below are from memory; check each dashboard's current limit settings.

- **Anthropic Console** → Settings → Limits: set a monthly spend limit, and an email notification at about $20 × days
  so far. Anthropic limits are monthly; `[[ANTHROPIC_MONTHLY_LIMIT]]` ≈ $650 covers $20/day plus headroom.
- **OpenRouter** → Settings → Credits / API key: give the production key its own **credit limit** (OpenRouter keys can
  have a limit, and some plans allow a daily one) just above its share of $20/day; keep auto top-up off or capped.
- Check both dashboards after the first day against `humai_llm_cost_usd_total`. The server's prices are estimates.

## Setup on the VPS (owner, after the accounts exist)

```bash
# Grafana's apt repository (https://grafana.com/docs/alloy/latest/set-up/install/linux/)
sudo mkdir -p /etc/apt/keyrings
curl -fsSL https://apt.grafana.com/gpg.key | sudo gpg --dearmor -o /etc/apt/keyrings/grafana.gpg
echo "deb [signed-by=/etc/apt/keyrings/grafana.gpg] https://apt.grafana.com stable main" | sudo tee /etc/apt/sources.list.d/grafana.list
sudo apt-get update && sudo apt-get install -y alloy

cd /root/humai   # the checkout used by setup-vps.sh
sudo install -m 0644 deploy/monitoring/config.alloy /etc/alloy/config.alloy
sudo install -m 0640 -o root -g alloy deploy/monitoring/alloy.env.example /etc/alloy/humai.env   # then fill it in
sudo install -D -m 0644 deploy/monitoring/alloy-humai.conf /etc/systemd/system/alloy.service.d/humai.conf
sudo systemctl daemon-reload && sudo systemctl enable --now alloy
journalctl -u alloy -n 30   # no errors; the store shows humai_connections_open within a minute
```

Alloy's own UI listens on `127.0.0.1:12345` only; keep it that way.

## Error tracking (Sentry)

Two projects in the `osama-vz` organization, EU data region (`de.sentry.io`): **humai-server** (Go) and
**humai-frontend** (React). Each has a DSN under Project Settings → Client Keys. They go in `/etc/humai/humai.env` as
`SENTRY_DSN` and `SENTRY_FRONTEND_DSN` (with `SENTRY_ENVIRONMENT=production`); both empty means nothing is sent anywhere.
The DSNs aren't secrets (Sentry DSNs are public keys), but they stay out of the repository so a fork or a dev machine
never reports into production.

### What is sent

| From | What | When |
|---|---|---|
| Server | An **issue** for every `logger.Error` line: the log message, the error (with quoted parts replaced by `"[redacted]"`) and the goroutine's stack, plus the line's other attributes as strings. Attributes named `text`, `message`, `content` or `body` are `[redacted]` by the log guard first. | Errors only |
| Server | A **log** for every line at info and above (under `LOG_LEVEL`), same redaction. Debug lines stay local. | Always |
| Server | A **trace** of plain HTTP routes (`/api/stats`) and panics in them. Never `/ws`, `/healthz` or the tunnel. | `SENTRY_TRACES_SAMPLE_RATE` (default 0.1) |
| Browser | An **issue** for an uncaught error, an unhandled promise rejection, or a render crash caught by the error boundary: error type, message with quoted parts redacted, stack, component names. | Errors only |
| Browser | **Page-load and fetch timings** (spans), and a **session** ping (started / crashed) for release health. | Same sample rate |

Every event carries the environment, the release (`humai@<commit>`, from the build) and the server name `humai`.
Browser events also carry the browser and OS (from the User-Agent) and the page path.

### What is never sent

- **Chat text.** No Session Replay, no console capture, no request or response bodies, no props or state. Quoted
  strings are removed from every message, because errors like `JSON.parse` quote their input.
- **IP addresses.** The browser never talks to Sentry: it posts to our own `POST /api/monitor`, and the server
  forwards to Sentry with only its own address (`infer_ip: never` is set as well). The server sends no client address,
  no `X-Forwarded-For`, no `Cf-Connecting-Ip`.
- **Identifiers.** No user, cookies, query strings, referrer, or request headers other than User-Agent.
- **Anything else the SDK could add later.** The tunnel forwards only event, transaction, span, log, session and
  client-report items, and scrubs them again (`backend/internal/obs/tunnel.go`); replays, attachments, feedback and
  profiles are dropped. The server SDK scrubs in `BeforeSend` the same way (`sentry.go`).

The tunnel is capped at 120 envelopes a minute for the whole server, so a script can't burn the quota. The CSP stays
`connect-src 'self'` and the build check still forbids third-party URLs: the SDK is a separate chunk
(`assets/sentry-*.js`, ~55 KB gzipped, own budget) that the SPA loads only when `GET /api/monitor` says Sentry is on.

### Owner steps

1. In each project: Settings → Security & Privacy → turn on **Prevent Storing of IP Addresses** and keep **Data
   Scrubber** and **Use Default Scrubbers** on. (Belt and braces: no IP should arrive anyway.)
2. Organization Settings → Legal & Compliance: accept the **Data Processing Addendum** (the privacy notice names
   Sentry as a processor; see `docs/legal/privacy.md`).
3. Put the two DSNs and `SENTRY_ENVIRONMENT=production` in `/etc/humai/humai.env` and restart (`humai-release`).
4. Set alerts in Sentry: Alerts → Create → Issues → "A new issue is created" → email, for both projects. Spike
   protection is on by default.
5. Check: after a deploy, `curl -s https://[[DOMAIN]]/api/monitor` returns JSON (not 404).

