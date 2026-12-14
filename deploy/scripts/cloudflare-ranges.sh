#!/usr/bin/env bash
# Print Cloudflare's current IP ranges in the three forms the server needs (docs/deploy.md):
#   caddy   HUMAI_CDN_RANGES=... for /etc/caddy/humai.env (space separated)
#   server  TRUSTED_PROXIES=...  for /etc/humai/humai.env (loopback first, comma separated)
#   list    one range per line (setup-vps.sh feeds this to the firewall)
# Run on the server; it fetches https://www.cloudflare.com/ips-v4 and ips-v6. Cloudflare rarely changes them, but
# re-run it every few months and after any Cloudflare notice.
set -euo pipefail

form="${1:-list}"
ranges="$(
	curl -fsS --max-time 15 https://www.cloudflare.com/ips-v4
	echo
	curl -fsS --max-time 15 https://www.cloudflare.com/ips-v6
	echo
)"
ranges="$(printf '%s\n' "$ranges" | sed '/^[[:space:]]*$/d')"
if [[ "$(printf '%s\n' "$ranges" | wc -l)" -lt 10 ]]; then
	echo "cloudflare-ranges: got too few ranges, refusing to continue" >&2
	exit 1
fi

case "$form" in
caddy) echo "HUMAI_CDN_RANGES=$(printf '%s\n' "$ranges" | paste -sd' ' -)" ;;
server) echo "TRUSTED_PROXIES=127.0.0.1,::1,$(printf '%s\n' "$ranges" | paste -sd, -)" ;;
list) printf '%s\n' "$ranges" ;;
*)
	echo "usage: $0 [caddy|server|list]" >&2
	exit 2
	;;
esac
