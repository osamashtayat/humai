# Owner stats page (BE-27)

A private page for the owner: how many people are playing right now, and how many rounds were played today, in the last
7 and 30 days and in total, with a table of the last 14 days. It reads the anonymous round outcomes that already exist
(BE-14) and the server's live counters. Nothing new is collected for it, and nothing on it is about one player.

## How it stays private

- The page is `/api/owner`. Without the owner's cookie it, and every path under it, answers exactly like a path that
  doesn't exist: the same `404 page not found`, the same headers, for every method. A wrong token looks the same.
- `/api/owner/<OWNER_TOKEN>` is the only way in. It sets a cookie (`__Host-humai_owner`, Secure, HttpOnly, one year)
  holding an HMAC of the token, never the token itself, and goes to the page. Bookmark `/api/owner` afterwards.
- Changing `OWNER_TOKEN` signs out every device. "Sign this device out" on the page removes the cookie on that device.
- The token is compared through SHA-256 hashes, so timing says nothing about it. It must be at least 32 characters;
  `openssl rand -hex 24` gives 48. That is far beyond guessing, so there is no lockout (a lockout would answer
  differently and give the page away).
- The page has no script, can't be framed, is never cached (`no-store`) and asks not to be indexed. Its routes are not
  traced to Sentry, and no request log records paths (docs/deploy.md), so the token path isn't written anywhere on the
  server. It stays in the owner's browser history.
- The cookie is only ever set on the owner's own browser. Players get none, so "No cookies" in the privacy notice holds.

## Turning it on (production)

On the server, as root:

```bash
openssl rand -hex 24                 # copy the output: this is the token
nano /etc/humai/humai.env            # add the two lines below, save with Ctrl+O, Enter, Ctrl+X
systemctl restart humai              # or run the Deploy workflow; a restart drains running rounds first
```

```
OWNER_TOKEN=<the 48 characters from openssl>
OWNER_TIMEZONE=Asia/Amman
```

Then open `https://<domain>/api/owner/<token>` once on each device (Mac, phone), and bookmark `https://<domain>/api/owner`
(on iPhone: Share → Add to Home Screen). Keep the token in a password manager.

## What the numbers mean

- **Rounds**: one per player per round, so it is how many times someone played. **Games** counts a human pair once.
- **vs AI**: the share of rounds with an AI partner. **Guessed right**: of the rounds with a guess.
- Players are anonymous (no accounts, no stored IPs), so the page can't count different people. For unique visitors use
  Cloudflare's dashboard: the domain → Analytics & Logs → Traffic. It counts at the edge and needs no change here.
- Days are counted in `OWNER_TIMEZONE` (default UTC). Rounds are stored by UTC hour, so a time zone with a half-hour
  offset is off by up to 30 minutes at midnight.
