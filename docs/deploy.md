# Deploy runbook (OPS-04)

How HUMAI runs in production and how to set it up, deploy it, roll it back and back it up. The files are in
[deploy/](../deploy/); the why is in [ADR-0004](decisions/0004-hosting.md). Values in `[[double brackets]]` are
placeholders the owner fills in; nothing here creates accounts or needs credentials in the repository.

## Shape

```
player ──TLS──▶ Cloudflare (proxied DNS, geoblock headers) ──TLS──▶ Caddy :443 on the VPS
                                                                      ├─ /            SPA files from /opt/humai/current/web
                                                                      ├─ /ws, /api/*  ─▶ Go server 127.0.0.1:8080
                                                                      └─ /healthz     ─▶ Go server (not geoblocked)
                                                       Go server admin listener 127.0.0.1:9090 (/metrics, pprof), never public
```

- **One 8 GB VPS** (D8), Ubuntu 24.04+ or Debian 12: a VPS of its own, or the one Ithaca already uses (see Shared server). The Go server is a static binary run by systemd
  ([humai.service](../deploy/systemd/humai.service)) as the unprivileged `humai` user, with `GOMEMLIMIT=5600MiB`,
  `TimeoutStopSec=180` (longer than the 150 s drain) and a hardened sandbox. No containers and no registry.
- **Caddy** ([Caddyfile](../deploy/caddy/Caddyfile)) gets the certificate from Let's Encrypt, serves the SPA from the same
  origin, proxies the game, and sets the security headers.
- **Cloudflare** in front, as in Ithaca ADR-0030. It hides the VPS address, absorbs floods, and tells Caddy the
  player's country for the geoblock. The firewall lets only Cloudflare reach ports 80 and 443.
- **Releases** live in `/opt/humai/releases/<name>/{bin/humai-server,web/}`; `/opt/humai/current` points at the running
  one and `/opt/humai/previous` at the one before.
- **State**: `/var/lib/humai/humai.db` (anonymous outcomes and encrypted reports), backed up daily off the server.
- **Settings and secrets**: `/etc/humai/humai.env` (server), `/etc/caddy/humai.env` (Caddy), `/etc/humai/backup.env`
  (backups). Mode 0640, never in git. Templates: [humai.env.example](../deploy/humai.env.example),
  [caddy.env.example](../deploy/caddy/caddy.env.example), [backup.env.example](../deploy/backup.env.example).

## Privacy: no IP addresses in any log

The privacy notice ([docs/legal/privacy.md](legal/privacy.md)) says the server and hosting logs keep no IP addresses.
That holds only while every one of these stays true; check them again before launch (OPS-07) and after any change here:

| Where | How it's kept IP-free |
|---|---|
| Go server (journald) | It never logs IPs or message text (AGENTS.md §2); IPs exist only as salted hashes in memory. |
| Caddy access log | Off: the site has no `log` directive. Don't add one without the same filter. |
| Caddy's own log | The default log drops `remote_ip`, `client_ip`, `remote_port`, request headers and TLS details, and leaves out `http.stdlib`, whose messages print "TLS handshake error from <ip>". Checked: a full round, 502s and TLS junk left no client address in the log. |
| Firewall | `ufw logging off`, so blocked sources aren't written to the kernel log. |
| journald | Kept at most 14 days and 1 GB ([journald-humai.conf](../deploy/systemd/journald-humai.conf)), in case anything slips through. |
| Cloudflare | It sees IPs as the CDN; leave Logpush and Instant Logs off. Name it (or "our CDN provider") as a recipient in the privacy notice, a P-02 placeholder. |
| SSH | `sshd` logs the addresses of *admin* logins in the auth log. These are the operator's, not players'. |

## Geoblock

Decided in [compliance memo §6](legal/compliance-memo.md): the UK, Australia, China, Hong Kong, Macau, sanctioned
places, and anywhere the AI providers don't serve. Blocked players get [unavailable.html](../deploy/caddy/unavailable.html)
with status 451 on every path, including `/ws` and `/api`, so no game can start.

- **Countries:** `HUMAI_GEOBLOCK` in `/etc/caddy/humai.env`, ISO codes joined by `|`, matched against the
  `Cf-Ipcountry` header Cloudflare adds. The template has `GB|AU|CN|HK|MO|IR|KP|CU|SY|RU|BY`.
- **Regions:** Crimea (`UA` 43), Sevastopol (40), Donetsk (14) and Luhansk (09) are matched on `Cf-Region-Code`, which
  Cloudflare adds only with **Rules → Transform Rules → Managed Transforms → "Add visitor location headers"** turned on.
- **Before launch:** check the current US/EU/UK sanctions lists and Anthropic's and OpenRouter's supported-country lists,
  and add every missing country to `HUMAI_GEOBLOCK`. Then `systemctl reload caddy`.
- The headers can be trusted only because the origin talks to nobody but Cloudflare (the firewall, plus `abort` for
  non-Cloudflare peers in the Caddyfile). Without Cloudflare, the geoblock needs a GeoIP database instead (for example
  the `caddy-maxmind-geolocation` plugin with MaxMind GeoLite2, which needs a MaxMind account).
- VPN users get through; the memo accepts that as reasonable steps.

## First setup (owner)

1. **Buy the VPS** (8 GB, 4 vCPU, Ubuntu 24.04) and the **domain**. Add your own SSH key when creating the server.
2. **Cloudflare:** add the domain, an `A` (and `AAAA`) record for `[[DOMAIN]]` pointing at the VPS, **proxied** (orange
   cloud). SSL/TLS mode **Full (strict)**; leave "Always Use HTTPS" off (Caddy redirects itself, and Let's Encrypt's first
   check arrives over plain HTTP). Network → **WebSockets on**. Turn on the "Add visitor location headers"
   managed transform. Leave Logpush off.
3. **Deploy key:** on your machine, `ssh-keygen -t ed25519 -f humai_deploy -C humai-deploy` (no passphrase). The public
   half goes to the server, the private half to GitHub.
4. **On the VPS**, as root:
   ```bash
   git clone https://github.com/osamashtayat/humai.git /root/humai
   /root/humai/deploy/scripts/setup-vps.sh /root/humai_deploy.pub   # after copying the .pub there
   ```
   It installs Caddy, creates the `humai` and `deploy` users, turns SSH passwords off, sets the firewall (it resets any
   existing ufw rules) and installs the units and scripts. Re-running it is safe; it never overwrites the env files.
5. **Fill in the env files** (`sudoedit`):
   - `/etc/caddy/humai.env`: `HUMAI_DOMAIN`, `HUMAI_TLS` (your email, for Let's Encrypt), `HUMAI_GEOBLOCK` after the pre-launch check. Then
     `systemctl restart caddy`.
   - `/etc/humai/humai.env`: `ANTHROPIC_API_KEY`, `OPENROUTER_API_KEY`, `REPORTS_PUBLIC_KEY` (from
     `go run ./cmd/reports keygen` on the reviewer's machine; the private key never goes on the server).
     `TRUSTED_PROXIES` is already filled with loopback and Cloudflare's ranges.
   - `/etc/humai/backup.env` and `/etc/humai/rclone.conf` (mode 0640, root:humai): see Backups.
6. **Spend limits first:** set the Anthropic and OpenRouter dashboard limits just above $20/day (D8) before the first
   live deploy. `AI_DAILY_BUDGET_USD=20` in the server is the soft cap; the dashboards are the hard one.
7. **GitHub:** Settings → Environments → new environment `production`, with yourself as required reviewer. Add secrets
   `DEPLOY_SSH_KEY` (the private key) and `DEPLOY_KNOWN_HOSTS` (`ssh-keyscan -t ed25519 [[SERVER_ADDRESS]]`, compared with
   the fingerprint the VPS console shows), and variable `DEPLOY_HOST` = `[[SERVER_ADDRESS]]`.
8. **First deploy:** Actions → Deploy → Run workflow on `main`. Then open `https://[[DOMAIN]]` and play a round.

## Shared server (Ithaca's VPS)

HUMAI can run on the server Ithaca already uses (checked 2026-12-14: Ubuntu 26.04, 2 vCPU, 7.7 GB RAM with about 1 GB in
use, 93 GB free disk). Ithaca's API container already owns port 443 with a Cloudflare origin certificate, and its
firewall rules must survive, so the setup differs from a fresh VPS in five ways. `setup-vps.sh --shared` does the
server side:

| | Fresh VPS | Shared server |
|---|---|---|
| Caddy's ports | 443 and 80 | 2053 and 2052 (`HUMAI_HTTPS_PORT`, `HUMAI_HTTP_PORT`); Cloudflare still serves 443 to players |
| Certificate | Let's Encrypt (`HUMAI_TLS=<email>`) | Cloudflare origin certificate (`HUMAI_TLS=<pem> <key>`), no port 80 needed |
| Firewall | ufw reset, then SSH and Cloudflare only | the host's rules kept; only HUMAI's `humai-cloudflare` rules are replaced (ufw must already be on) |
| SSH and CI user | sshd hardened; CI user `deploy` | sshd left alone; CI user `humai-deploy` (Ithaca already has `deploy`) |
| Memory | `GOMEMLIMIT=5600MiB` | `GOMEMLIMIT=3072MiB` in `humai.env`, plus a 2 GB swap file if the host has none |

`ufw logging off` is host-wide, so it also stops ufw logging Ithaca's blocked traffic. HUMAI needs it (no IPs in logs).

Differences from the first-setup steps above:

- **Step 1:** nothing to buy but the domain.
- **Step 2, Cloudflare:** everything as above, plus:
  - SSL/TLS → Origin Server → **Create certificate** for `[[DOMAIN]]` and `*.[[DOMAIN]]`. Save the two files on the
    server as `/etc/caddy/humai/origin.pem` and `/etc/caddy/humai/origin.key` (`install -m 0640 -o root -g caddy`).
  - Rules → **Origin Rules** → create a rule: hostname equals `[[DOMAIN]]` → destination port **2053**.
- **Step 4:** `setup-vps.sh --shared /root/humai_deploy.pub`. It needs root, so you run it; the `ithaca` account has no
  passwordless sudo.
- **Step 5:** in `/etc/caddy/humai.env` set
  `HUMAI_TLS=/etc/caddy/humai/origin.pem /etc/caddy/humai/origin.key`.
- **Step 7:** also set the GitHub variable `DEPLOY_USER` = `humai-deploy`.
- **Rollback and SSH tunnels** below use `humai-deploy@` instead of `deploy@`.

Two vCPU instead of four is enough at launch: a round spends most of its time waiting on the model. OPS-05's load test
should run against this server, with Ithaca running, before launch.

## Deploy

Actions → **Deploy** → Run workflow (ref `main`). The [workflow](../.github/workflows/deploy.yml) builds the static server
binary and the SPA from that commit, uploads them, and runs `humai-release` on the VPS:

1. unpack into `/opt/humai/releases/humai-<time>-<sha>/`;
2. print how many rounds are running, then `systemctl stop humai`: the server stops admitting (`/healthz` says
   `draining`, new players get "server busy"), lets running rounds finish for up to 150 s while players can still
   reconnect, flushes analytics and exits;
3. point `current` at the new release (SPA and server switch together) and start it;
4. wait up to 30 s for `/healthz`; if it never answers, switch back to the previous release and fail the workflow.

A running round is never cut, but for up to ~150 s nobody can start a new one. **Deploy in a quiet window:** check
`humai_rooms_open` first (below) and pick an hour when it's low. Zero-downtime deploys (two processes behind Caddy) would
need resume tokens shared between processes; not worth it at launch.

**Roll back:** `ssh deploy@[[SERVER_ADDRESS]] sudo humai-release --rollback` switches to the previous release the same
way. The last five releases are kept.

**Caddy changes** (Caddyfile or `/etc/caddy/humai.env`): copy the file, then `systemctl reload caddy`. A reload keeps
running WebSockets open for up to 5 minutes (`stream_close_delay`), so rounds aren't cut.

## Backups

[humai-backup.timer](../deploy/systemd/humai-backup.timer) runs [backup.sh](../deploy/scripts/backup.sh) daily at about
03:30 UTC: a consistent `sqlite3 .backup` copy, an integrity check, gzip, then `rclone copy` to `BACKUP_REMOTE`. Copies
older than `BACKUP_KEEP_DAYS` (7) are deleted here and on the remote.

- Configure the remote as the humai user: `sudo -u humai rclone config --config /etc/humai/rclone.conf`. Use object
  storage at a different provider from the VPS, wrapped in an rclone **crypt** remote so the bucket only sees ciphertext.
- Reports inside the copy are already encrypted to the reviewer's key (D6). Analytics hold no message text or IPs.
- A report expires after 14 days in the database but survives in backups for up to `BACKUP_KEEP_DAYS` more. The privacy
  notice should say so, or keep the setting short.
- **Restore** (and test it once before launch, OPS-07):
  ```bash
  rclone copy [[BACKUP_REMOTE]]/humai-<stamp>.db.gz /tmp/ && gunzip /tmp/humai-<stamp>.db.gz
  sqlite3 /tmp/humai-<stamp>.db 'PRAGMA integrity_check;'
  systemctl stop humai && install -o humai -g humai -m 0640 /tmp/humai-<stamp>.db /var/lib/humai/humai.db \
    && rm -f /var/lib/humai/humai.db-wal /var/lib/humai/humai.db-shm && systemctl start humai
  ```
- Run one now: `systemctl start humai-backup.service && journalctl -u humai-backup -n 20`.

## Day to day

```bash
systemctl status humai caddy                      # running?
journalctl -u humai -f                            # server log (no IPs, no message text)
curl -s 127.0.0.1:9090/metrics | grep '^humai_'   # rooms, queue, AI share, spend, breaker state
curl -s 127.0.0.1:8080/healthz                    # {"status":"ok"} or draining
ssh -L 9090:127.0.0.1:9090 deploy@[[SERVER_ADDRESS]]   # then pprof from your machine (deploy/README.md)
```

**Cloudflare ranges** change rarely. Every few months, re-run `setup-vps.sh` (it refreshes the firewall, `TRUSTED_PROXIES`
and `HUMAI_CDN_RANGES`), then `systemctl restart caddy` and deploy or `systemctl restart humai` in a quiet window.

## Checks

`deploy/scripts/check-config.sh` (CI job "Deploy config") validates the Caddyfile with sample values, checks its
formatting, runs shellcheck on the scripts and parses the systemd units. It can't prove the server works; the
acceptance test is a full round at `https://[[DOMAIN]]` and a deploy during a running round that doesn't cut it.
