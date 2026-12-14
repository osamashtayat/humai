#!/usr/bin/env bash
# One-time setup of a HUMAI server (OPS-04, docs/deploy.md). Ubuntu 24.04+ or Debian 12, run as root from a checkout of
# the repository:
#
#   sudo deploy/scripts/setup-vps.sh /path/to/deploy_key.pub            # a fresh VPS that is HUMAI's alone
#   sudo deploy/scripts/setup-vps.sh --shared /path/to/deploy_key.pub   # a server another app already uses (Ithaca)
#
# --shared leaves the host's own setup alone, so the other app keeps working (docs/deploy.md → Shared server):
#   - Caddy listens on HUMAI_HTTPS_PORT (default 2053) instead of 443, and HTTP on 2052 instead of 80; a Cloudflare
#     Origin Rule sends the domain there. The certificate is a Cloudflare origin certificate, not Let's Encrypt.
#   - The firewall is not reset: only HUMAI's own rules (comment "humai-cloudflare") are replaced. ufw must be active.
#   - sshd is not touched, and the CI user is humai-deploy (HUMAI_DEPLOY_USER), not deploy.
#   - GOMEMLIMIT=3072MiB goes into humai.env (when it has none), and a 2 GB swap file is added if the host has no swap.
#
# deploy_key.pub is the public half of the SSH key the GitHub deploy workflow uses (DEPLOY_SSH_KEY). The script is safe
# to run again: it never overwrites the filled-in env files, and it refreshes everything else.
#
# What it does: packages and automatic security updates; Caddy from its official repository; the humai (service) and
# deploy (CI) users; SSH by key only; a firewall that lets only Cloudflare reach ports 80 and 443 and logs nothing;
# the systemd units, the Caddyfile and the release and backup scripts; short journald retention.
set -euo pipefail

[[ $EUID -eq 0 ]] || {
	echo "run as root" >&2
	exit 1
}
shared=0
if [[ "${1:-}" == --shared ]]; then
	shared=1
	shift
fi
[[ $# -eq 1 && -f "$1" ]] || {
	echo "usage: $0 [--shared] <deploy_key.pub>" >&2
	exit 2
}
deploy_pub="$1"
if [[ $shared -eq 1 ]]; then
	https_port="${HUMAI_HTTPS_PORT:-2053}"
	http_port="${HUMAI_HTTP_PORT:-2052}"
	deploy_user="${HUMAI_DEPLOY_USER:-humai-deploy}"
	grep -q '^Status: active' <<<"$(ufw status)" || {
		echo "setup-vps: --shared needs ufw already active (the host's own rules); refusing to turn it on" >&2
		exit 1
	}
else
	https_port=443
	http_port=80
	deploy_user="${HUMAI_DEPLOY_USER:-deploy}"
fi
here="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)" # the repository's deploy/ directory
log() { echo "setup-vps: $*"; }

# --- Packages ----------------------------------------------------------------------------------------------------
log "installing packages"
export DEBIAN_FRONTEND=noninteractive
apt-get update -q
apt-get install -yq curl ca-certificates gnupg debian-keyring debian-archive-keyring apt-transport-https \
	ufw sqlite3 rclone unattended-upgrades
if ! [[ -f /etc/apt/sources.list.d/caddy-stable.list ]]; then
	# Caddy's official Debian repository (https://caddyserver.com/docs/install#debian-ubuntu-raspbian).
	curl -fsSL https://dl.cloudsmith.io/public/caddy/stable/gpg.key |
		gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
	curl -fsSL https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt >/etc/apt/sources.list.d/caddy-stable.list
	apt-get update -q
fi
apt-get install -yq caddy
dpkg-reconfigure -f noninteractive unattended-upgrades

# --- Users -------------------------------------------------------------------------------------------------------
log "creating users"
id humai >/dev/null 2>&1 || useradd --system --home-dir /var/lib/humai --shell /usr/sbin/nologin humai
id "$deploy_user" >/dev/null 2>&1 || useradd --create-home --shell /bin/bash "$deploy_user"
passwd -l "$deploy_user" >/dev/null
deploy_home="$(getent passwd "$deploy_user" | cut -d: -f6)"
install -d -m 0700 -o "$deploy_user" -g "$deploy_user" "$deploy_home/.ssh"
install -m 0600 -o "$deploy_user" -g "$deploy_user" "$deploy_pub" "$deploy_home/.ssh/authorized_keys"
# The deploy user may run the release script as root, and nothing else.
echo "$deploy_user ALL=(root) NOPASSWD: /usr/local/sbin/humai-release" >/etc/sudoers.d/humai-deploy
chmod 0440 /etc/sudoers.d/humai-deploy
visudo -cf /etc/sudoers.d/humai-deploy >/dev/null

# --- Files -------------------------------------------------------------------------------------------------------
log "installing config, units and scripts"
install -d -m 0755 /opt/humai /opt/humai/releases
install -d -m 0750 -o root -g humai /etc/humai
install -d -m 0750 -o humai -g humai /var/backups/humai
install -d -m 0755 /etc/caddy/humai
install -m 0644 "$here/caddy/Caddyfile" /etc/caddy/Caddyfile
install -m 0644 "$here/caddy/unavailable.html" /etc/caddy/humai/unavailable.html
install -m 0755 "$here/scripts/release.sh" /usr/local/sbin/humai-release
install -m 0755 "$here/scripts/backup.sh" /usr/local/sbin/humai-backup
install -m 0755 "$here/scripts/cloudflare-ranges.sh" /usr/local/sbin/humai-cloudflare-ranges
install -m 0644 "$here/systemd/humai.service" /etc/systemd/system/humai.service
install -m 0644 "$here/systemd/humai-backup.service" /etc/systemd/system/humai-backup.service
install -m 0644 "$here/systemd/humai-backup.timer" /etc/systemd/system/humai-backup.timer
install -d -m 0755 /etc/systemd/system/caddy.service.d /etc/systemd/journald.conf.d
install -m 0644 "$here/systemd/caddy-humai.conf" /etc/systemd/system/caddy.service.d/humai.conf
install -m 0644 "$here/systemd/journald-humai.conf" /etc/systemd/journald.conf.d/humai.conf

# Env files: copied once from the templates, then edited by hand. Never overwritten.
[[ -f /etc/humai/humai.env ]] || install -m 0640 -o root -g humai "$here/humai.env.example" /etc/humai/humai.env
[[ -f /etc/humai/backup.env ]] || install -m 0640 -o root -g humai "$here/backup.env.example" /etc/humai/backup.env
[[ -f /etc/caddy/humai.env ]] || install -m 0640 -o root -g caddy "$here/caddy/caddy.env.example" /etc/caddy/humai.env

# Cloudflare's ranges into both env files (refreshed on every run).
cdn_caddy="$(/usr/local/sbin/humai-cloudflare-ranges caddy)"
cdn_server="$(/usr/local/sbin/humai-cloudflare-ranges server)"
sed -i "s|^HUMAI_CDN_RANGES=.*|$cdn_caddy|" /etc/caddy/humai.env
sed -i "s|^TRUSTED_PROXIES=.*|$cdn_server|" /etc/humai/humai.env

# Caddy's ports follow the mode (an env file from before these lines existed gets them appended).
set_env() { # file key value
	if grep -q "^$2=" "$1"; then sed -i "s|^$2=.*|$2=$3|" "$1"; else echo "$2=$3" >>"$1"; fi
}
set_env /etc/caddy/humai.env HUMAI_HTTPS_PORT "$https_port"
set_env /etc/caddy/humai.env HUMAI_HTTP_PORT "$http_port"
if [[ $shared -eq 1 ]]; then
	# Room for the other app's database next to HUMAI (docs/deploy.md → Shared server). An existing value wins.
	grep -q '^GOMEMLIMIT=' /etc/humai/humai.env || echo 'GOMEMLIMIT=3072MiB' >>/etc/humai/humai.env
fi

# --- SSH: keys only ----------------------------------------------------------------------------------------------
# On a shared server the host's own sshd settings stay: a drop-in named 10-* would win over the host's later files.
if [[ $shared -eq 0 ]]; then
	log "hardening sshd"
	if ! compgen -G "/root/.ssh/authorized_keys" >/dev/null && ! compgen -G "/home/*/.ssh/authorized_keys" >/dev/null; then
		echo "setup-vps: no SSH key for any admin user; refusing to turn passwords off" >&2
		exit 1
	fi
	cat >/etc/ssh/sshd_config.d/10-humai.conf <<'SSHD'
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitRootLogin prohibit-password
PermitEmptyPasswords no
X11Forwarding no
SSHD
	sshd -t
	systemctl reload ssh 2>/dev/null || systemctl reload sshd
fi

# --- Firewall ----------------------------------------------------------------------------------------------------
# Only Cloudflare reaches the web ports. Logging is off: ufw would otherwise write blocked sources (IPs) to the kernel log.
# A shared server keeps its own rules: only HUMAI's (comment humai-cloudflare) are deleted and written again.
log "configuring the firewall"
if [[ $shared -eq 1 ]]; then
	while n="$(sed -nE '/# humai-cloudflare/{s/^\[ *([0-9]+)\].*/\1/p;q;}' <<<"$(ufw status numbered)")" && [[ -n "$n" ]]; do
		ufw --force delete "$n" >/dev/null
	done
else
	ufw --force reset >/dev/null
	ufw default deny incoming
	ufw default allow outgoing
	ufw limit 22/tcp comment 'ssh'
fi
while read -r range; do
	ufw allow proto tcp from "$range" to any port "$http_port,$https_port" comment 'humai-cloudflare' >/dev/null
	ufw allow proto udp from "$range" to any port "$https_port" comment 'humai-cloudflare h3' >/dev/null
done < <(/usr/local/sbin/humai-cloudflare-ranges list)
ufw logging off
ufw --force enable

# --- Swap (shared server) ----------------------------------------------------------------------------------------
# Two apps on one box: a little swap absorbs a spike instead of the OOM killer picking one of them.
if [[ $shared -eq 1 ]] && [[ -z "$(swapon --show --noheadings)" ]]; then
	log "adding a 2 GB swap file"
	fallocate -l 2G /swapfile
	chmod 0600 /swapfile
	mkswap /swapfile >/dev/null
	swapon /swapfile
	grep -q '^/swapfile ' /etc/fstab || echo '/swapfile none swap sw 0 0' >>/etc/fstab
fi

# --- Kernel: many sockets -----------------------------------------------------------------------------------------
cat >/etc/sysctl.d/90-humai.conf <<'SYSCTL'
net.core.somaxconn = 4096
net.ipv4.tcp_max_syn_backlog = 4096
SYSCTL
sysctl --system >/dev/null

# --- Services ----------------------------------------------------------------------------------------------------
systemctl restart systemd-journald
systemctl daemon-reload
systemctl enable humai.service humai-backup.timer >/dev/null
systemctl start humai-backup.timer
systemctl enable caddy >/dev/null
if grep -q '\[\[' /etc/caddy/humai.env; then
	log "/etc/caddy/humai.env still has [[placeholders]]; fill it in, then: systemctl restart caddy"
else
	systemctl restart caddy
fi

if [[ $shared -eq 1 ]]; then
	log "shared mode: Caddy is on port $https_port; CI user $deploy_user (set DEPLOY_USER=$deploy_user on GitHub)."
	log "Put the Cloudflare origin certificate in /etc/caddy/humai/ and add the Origin Rule (docs/deploy.md)."
fi
log "done. Next: fill in /etc/humai/humai.env, /etc/humai/backup.env and /etc/caddy/humai.env (docs/deploy.md),"
log "then run the Deploy workflow on GitHub for the first release."
