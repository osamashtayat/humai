#!/usr/bin/env bash
# One-time setup of a fresh HUMAI VPS (OPS-04, docs/deploy.md). Ubuntu 24.04 or Debian 12, run as root from a
# checkout of the repository:
#
#   sudo deploy/scripts/setup-vps.sh /path/to/deploy_key.pub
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
[[ $# -eq 1 && -f "$1" ]] || {
	echo "usage: $0 <deploy_key.pub>" >&2
	exit 2
}
deploy_pub="$1"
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
id deploy >/dev/null 2>&1 || useradd --create-home --shell /bin/bash deploy
passwd -l deploy >/dev/null
install -d -m 0700 -o deploy -g deploy /home/deploy/.ssh
install -m 0600 -o deploy -g deploy "$deploy_pub" /home/deploy/.ssh/authorized_keys
# The deploy user may run the release script as root, and nothing else.
echo 'deploy ALL=(root) NOPASSWD: /usr/local/sbin/humai-release' >/etc/sudoers.d/humai-deploy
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

# --- SSH: keys only ----------------------------------------------------------------------------------------------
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

# --- Firewall ----------------------------------------------------------------------------------------------------
# Only Cloudflare reaches the web ports. Logging is off: ufw would otherwise write blocked sources (IPs) to the kernel log.
log "configuring the firewall"
ufw --force reset >/dev/null
ufw default deny incoming
ufw default allow outgoing
ufw limit 22/tcp comment 'ssh'
while read -r range; do
	ufw allow proto tcp from "$range" to any port 80,443 comment 'cloudflare' >/dev/null
	ufw allow proto udp from "$range" to any port 443 comment 'cloudflare h3' >/dev/null
done < <(/usr/local/sbin/humai-cloudflare-ranges list)
ufw logging off
ufw --force enable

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

log "done. Next: fill in /etc/humai/humai.env, /etc/humai/backup.env and /etc/caddy/humai.env (docs/deploy.md),"
log "then run the Deploy workflow on GitHub for the first release."
