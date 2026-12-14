#!/usr/bin/env bash
# Check the deploy files without a server (CI job "Deploy config", docs/deploy.md):
#   - the Caddyfile adapts and validates with sample values, and is formatted (caddy fmt)
#   - every shell script passes shellcheck
#   - the systemd units parse (systemd-analyze verify; missing binaries are expected here)
# Needs caddy, shellcheck and systemd-analyze on PATH (or CADDY=/path/to/caddy).
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
caddy="${CADDY:-caddy}"
status=0

echo "== Caddyfile"
if ! "$caddy" fmt --diff caddy/Caddyfile >/dev/null 2>&1; then
	echo "caddy/Caddyfile is not formatted: run caddy fmt --overwrite deploy/caddy/Caddyfile" >&2
	status=1
fi
HUMAI_DOMAIN=humai.example.com ACME_EMAIL=ops@example.com \
	HUMAI_CDN_RANGES="173.245.48.0/20 2400:cb00::/32" HUMAI_GEOBLOCK="GB|AU" \
	"$caddy" validate --config caddy/Caddyfile --adapter caddyfile >/tmp/caddy-validate.log 2>&1 || {
	cat /tmp/caddy-validate.log >&2
	status=1
}
if grep -E '"level":"warn"' /tmp/caddy-validate.log; then
	status=1
fi
grep -q '^HUMAI_GEOBLOCK=GB|' caddy/caddy.env.example || {
	echo "caddy.env.example must block GB first (compliance memo §6)" >&2
	status=1
}

echo "== shellcheck"
shellcheck -x scripts/*.sh || status=1

echo "== systemd units"
out="$(systemd-analyze verify --man=no systemd/*.service systemd/*.timer 2>&1 |
	grep -e 'humai' -e '^systemd/' | grep -v -e 'is not executable: No such file or directory' -e 'Unit .* not found' || true)"
# (Only our units count: the host's own units can print deprecation notices.)
if [[ -n "$out" ]]; then
	echo "$out" >&2
	status=1
fi

[[ $status -eq 0 ]] && echo "deploy config ok"
exit $status
