#!/bin/sh
# Encrypted off-server copy of the SPJ_GROUP_DUET backups (INFRA-01, Phase 17). Runs on the host as
# root from spj-offsite-backup.timer (systemd), after the daily backup. It needs two tools from
# Ubuntu (apt install age rclone) and two settings in /var/lib/spj-group-duet/config/offsite.env:
#
#   OFFSITE_AGE_RECIPIENT=age1...        the PUBLIC key; the private key stays off this server
#   OFFSITE_REMOTE=spjremote:spj-backups rclone remote and folder (rclone config, as root)
#   OFFSITE_KEEP_DAYS=30                 optional: days to keep copies at the remote (default 30)
#
# Each run encrypts the newest daily custom dump, the newest plain SQL dump and EVERY pre-deploy dump
# not yet copied (oldest first), uploads them, checks the upload by size, and records what was sent.
# A failure with one file is logged and retried on the next run; the others still go (exit 1). Nothing is
# ever decrypted here, and the remote never sees an unencrypted byte. Without settings it exits 3
# (not configured) and changes nothing.
set -eu
SPJ_VAR=${SPJ_VAR:-/var/lib/spj-group-duet}
B=${SPJ_BACKUP_DIR:-$SPJ_VAR/backups}
CONF=${SPJ_OFFSITE_CONF:-$SPJ_VAR/config/offsite.env}
SENT=$SPJ_VAR/state/offsite-sent
log() { echo "$(date '+%Y-%m-%d %H:%M:%S %Z') offsite: $*"; }

[ -f "$CONF" ] || { log "NOT CONFIGURED: $CONF is missing"; exit 3; }
rcp=$(sed -n 's/^OFFSITE_AGE_RECIPIENT=//p' "$CONF" | tail -n 1)
remote=$(sed -n 's/^OFFSITE_REMOTE=//p' "$CONF" | tail -n 1)
keep=$(sed -n 's/^OFFSITE_KEEP_DAYS=//p' "$CONF" | tail -n 1)
case "$rcp" in age1*) ;; *) log "NOT CONFIGURED: OFFSITE_AGE_RECIPIENT must be an age public key (age1...)"; exit 3 ;; esac
[ -n "$remote" ] || { log "NOT CONFIGURED: OFFSITE_REMOTE is empty"; exit 3; }
command -v age >/dev/null && command -v rclone >/dev/null || { log "age and rclone are needed (apt install age rclone)"; exit 3; }
touch "$SENT"

pick() { ls -1t $1 2>/dev/null | head -n 1; }
files="$(pick "$B/spj-[0-9]*.dump") $(pick "$B/plain/spj-*.sql.gz")"
# Every pre-deploy dump still on disk, oldest first; those already sent are skipped below.
# (Backup file names have no spaces: backup.sh makes them.)
pre=$(ls -1tr "$B"/spj-predeploy-*.dump 2>/dev/null || true)
files="$files $pre"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
rc=0
for f in $files; do
	[ -f "$f" ] || continue
	n=$(basename "$f")
	grep -qxF "$n" "$SENT" && continue
	if ! age -r "$rcp" -o "$tmp/$n.age" "$f"; then
		log "FAILED to encrypt $n (retried next run)"
		rc=1; rm -f "$tmp/$n.age"; continue
	fi
	if rclone copyto --immutable "$tmp/$n.age" "$remote/$n.age" &&
		[ "$(rclone size --json "$remote/$n.age" | sed -n 's/.*"bytes":\([0-9]*\).*/\1/p')" = "$(stat -c %s "$tmp/$n.age")" ]; then
		echo "$n" >> "$SENT"
		log "sent $n.age ($(du -h "$tmp/$n.age" | cut -f1))"
	else
		log "FAILED to send $n (retried next run)"
		rc=1
	fi
	rm -f "$tmp/$n.age"
done
if [ -e "$SPJ_VAR/state/FAILED" ] || [ -e "$SPJ_VAR/state/IN_PROGRESS" ]; then
	log "remote pruning paused: a deploy failure is open"
else
	rclone delete --min-age "${keep:-30}d" "$remote" || log "could not prune old remote copies"
fi
# The sent list keeps every name still on disk (dropping one would send it again).
: > "$SENT.tmp"
while read -r n; do
	[ -n "$n" ] || continue
	if [ -e "$B/$n" ] || [ -e "$B/plain/$n" ]; then echo "$n" >> "$SENT.tmp"; fi
done < "$SENT"
mv "$SENT.tmp" "$SENT"
exit $rc
