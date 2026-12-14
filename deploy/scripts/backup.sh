#!/usr/bin/env bash
# Back up the SQLite database (anonymous round outcomes and encrypted reports) off the server (OPS-04).
# Installed as /usr/local/sbin/humai-backup; run daily by humai-backup.timer as the humai user.
#
# sqlite3's .backup takes a consistent copy while the server keeps writing (WAL). Reported conversations inside it
# are already age-encrypted to the reviewer's key (D6), and nothing in the file holds message text or IP addresses.
set -euo pipefail

DB="${ANALYTICS_DB:-/var/lib/humai/humai.db}"
DIR=/var/backups/humai
KEEP_DAYS="${BACKUP_KEEP_DAYS:-7}"
REMOTE="${BACKUP_REMOTE:-}"

[[ -f "$DB" ]] || {
	echo "humai-backup: no database at $DB" >&2
	exit 1
}
mkdir -p "$DIR"
stamp="$(date -u +%Y%m%dT%H%M%SZ)"
out="$DIR/humai-$stamp.db"

sqlite3 "$DB" ".backup '$out'"
[[ "$(sqlite3 "$out" 'PRAGMA integrity_check;')" == "ok" ]] || {
	echo "humai-backup: integrity check failed for $out" >&2
	exit 1
}
gzip -9 "$out"
echo "humai-backup: wrote $out.gz ($(du -h "$out.gz" | cut -f1))"

find "$DIR" -name 'humai-*.db.gz' -mtime +"$KEEP_DAYS" -delete

if [[ -n "$REMOTE" && "$REMOTE" != \[\[* ]]; then
	rclone copy "$out.gz" "$REMOTE/"
	rclone delete --min-age "${KEEP_DAYS}d" --include 'humai-*.db.gz' "$REMOTE/"
	echo "humai-backup: copied to $REMOTE"
else
	echo "humai-backup: BACKUP_REMOTE not set, kept a local copy only" >&2
fi
