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
| Errors | Error tracking (Sentry, as in Ithaca ADR-0028) **only if the owner wants it**: not set up here. If added, it must send no message text, no IPs (`send_default_pii` off, `server_name` generic) and no request bodies. | A Sentry project |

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
