#!/usr/bin/env bash
# Install a HUMAI release on the server and switch to it with a drain (OPS-04, docs/deploy.md).
# Installed as /usr/local/sbin/humai-release; the deploy workflow runs it over SSH through sudo.
#
#   humai-release <humai-<version>.tar.gz>   unpack, drain the running server, switch, start, health-check
#   humai-release --rollback                 switch back to the previous release the same way
#
# The drain is `systemctl stop humai`: the server stops admitting, lets running rounds finish (up to SHUTDOWN_GRACE,
# 150 s) and exits. New players see "server busy" for that time, then the new release starts. Deploy in a quiet window.
set -euo pipefail

ROOT=/opt/humai
RELEASES="$ROOT/releases"
CURRENT="$ROOT/current"
PREVIOUS="$ROOT/previous" # the release before the current one, for --rollback
KEEP=5
HEALTH_URL=http://127.0.0.1:8080/healthz
METRICS_URL=http://127.0.0.1:9090/metrics

log() { echo "humai-release: $*"; }
die() {
	log "$*" >&2
	exit 1
}

[[ $EUID -eq 0 ]] || die "run as root (sudo)"
[[ $# -eq 1 ]] || die "usage: humai-release <tarball> | --rollback"

previous="$(readlink -f "$CURRENT" 2>/dev/null || true)"

if [[ "$1" == "--rollback" ]]; then
	target="$(readlink -f "$PREVIOUS" 2>/dev/null || true)"
	[[ -n "$target" && -d "$target" && "$target" != "$previous" ]] || die "no earlier release to roll back to"
else
	tarball="$1"
	[[ -f "$tarball" ]] || die "no such file: $tarball"
	name="$(basename "$tarball" .tar.gz)"
	[[ "$name" =~ ^humai-[A-Za-z0-9._-]+$ ]] || die "unexpected tarball name: $name"
	target="$RELEASES/$name"
	if [[ "$target" == "$previous" ]]; then
		die "$name is already the current release"
	fi
	rm -rf "$target.tmp"
	mkdir -p "$target.tmp"
	tar -xzf "$tarball" -C "$target.tmp" --no-same-owner --no-same-permissions
	[[ -x "$target.tmp/bin/humai-server" ]] || die "release has no bin/humai-server"
	[[ -f "$target.tmp/web/index.html" ]] || die "release has no web/index.html"
	chmod -R u=rwX,go=rX "$target.tmp"
	rm -rf "$target"
	mv "$target.tmp" "$target"
	touch "$target"
fi

switch_to() { # atomic symlink swap
	ln -sfn "$1" "$2.new"
	mv -T "$2.new" "$2"
}

healthy() {
	for _ in $(seq 1 30); do
		if curl -fsS --max-time 2 "$HEALTH_URL" >/dev/null 2>&1; then
			return 0
		fi
		sleep 1
	done
	return 1
}

rooms="$(curl -fsS --max-time 2 "$METRICS_URL" 2>/dev/null | awk '$1 == "humai_rooms_open" {print $2}' || true)"
log "rounds running now: ${rooms:-unknown}; draining (up to ~150 s)"
started=$SECONDS
systemctl stop humai
log "drained in $((SECONDS - started)) s"

switch_to "$target" "$CURRENT"
systemctl start humai
if healthy; then
	if [[ -n "$previous" && -d "$previous" ]]; then
		switch_to "$previous" "$PREVIOUS"
	fi
	log "now serving $(basename "$target")"
else
	log "$(basename "$target") failed its health check" >&2
	if [[ -n "$previous" && -d "$previous" ]]; then
		systemctl stop humai || true
		switch_to "$previous" "$CURRENT"
		systemctl start humai
		healthy && log "rolled back to $(basename "$previous")" >&2
	fi
	[[ "${1}" == "--rollback" ]] || rm -rf "$target"
	exit 1
fi

# Keep the newest $KEEP releases, and always the current and previous ones.
find "$RELEASES" -mindepth 1 -maxdepth 1 -type d -printf '%T@ %p\n' | sort -rn | awk '{print $2}' |
	tail -n +"$((KEEP + 1))" | while read -r old; do
	[[ "$old" == "$(readlink -f "$CURRENT")" || "$old" == "$(readlink -f "$PREVIOUS")" ]] || rm -rf "$old"
done
