#!/bin/sh
# Encrypted off-server copy of the SPJ_GROUP_DUET backups (INFRA-01, Phase 17). Runs on the host as
# root from spj-offsite-backup.timer (systemd), after the daily backup. It needs two tools from
# Ubuntu (apt install age rclone) and settings in /var/lib/spj-group-duet/config/offsite.env:
#
#   OFFSITE_AGE_RECIPIENT=age1...        the PUBLIC key; the private key stays off this server
#   OFFSITE_REMOTE=spjremote:spj-backups rclone remote and folder (rclone config, as root)
#   OFFSITE_KEEP_DAYS=30                 optional: days to keep copies at the remote (default 30)
#   OFFSITE_KEEP_MIN=7                   optional: newest copies of each kind always kept (default 7)
#
# Each run encrypts the newest daily custom dump, the newest plain SQL dump and EVERY pre-deploy dump
# not yet copied (oldest first), each only after it matches its checksum in meta/, uploads it, checks
# the upload by size, and records what was sent. A failure with one file is logged and retried on the
# next run; the others still go (exit 1). An upload that reported a failure but left a complete copy
# counts as sent; an incomplete copy (an interrupted upload) is removed so the next run can send it.
# Nothing is ever decrypted here, and the remote never sees an unencrypted byte. Without settings it
# exits 3 (not configured) and changes nothing.
#
# Remote pruning (Correction Round 8) runs only after a fully successful cycle: every file sent and
# verified, a daily dump from the last 26 hours present, the remote listed, and no deploy failure open.
# It deletes only this application's copies (spj-<time>.dump.age, spj-predeploy-*.dump.age,
# spj-<time>.sql.gz.age, at the top of the remote folder) older than OFFSITE_KEEP_DAYS, never the
# newest OFFSITE_KEEP_MIN of each kind and never a copy of a file listed in state/protected-backups.
# Anything else at the remote is never touched.
set -eu
SPJ_VAR=${SPJ_VAR:-/var/lib/spj-group-duet}
B=${SPJ_BACKUP_DIR:-$SPJ_VAR/backups}
CONF=${SPJ_OFFSITE_CONF:-$SPJ_VAR/config/offsite.env}
SENT=$SPJ_VAR/state/offsite-sent
PROTECT=$SPJ_VAR/state/protected-backups
log() { echo "$(date '+%Y-%m-%d %H:%M:%S %Z') offsite: $*"; }

[ -f "$CONF" ] || { log "NOT CONFIGURED: $CONF is missing"; exit 3; }
rcp=$(sed -n 's/^OFFSITE_AGE_RECIPIENT=//p' "$CONF" | tail -n 1)
remote=$(sed -n 's/^OFFSITE_REMOTE=//p' "$CONF" | tail -n 1)
keep=$(sed -n 's/^OFFSITE_KEEP_DAYS=//p' "$CONF" | tail -n 1)
kmin=$(sed -n 's/^OFFSITE_KEEP_MIN=//p' "$CONF" | tail -n 1)
keep=${keep:-30} kmin=${kmin:-7}
case "$rcp" in age1*) ;; *) log "NOT CONFIGURED: OFFSITE_AGE_RECIPIENT must be an age public key (age1...)"; exit 3 ;; esac
[ -n "$remote" ] || { log "NOT CONFIGURED: OFFSITE_REMOTE is empty"; exit 3; }
case "$keep" in *[!0-9]*) log "NOT CONFIGURED: OFFSITE_KEEP_DAYS must be a number of days"; exit 3 ;; esac
case "$kmin" in *[!0-9]* | 0) log "NOT CONFIGURED: OFFSITE_KEEP_MIN must be a number of copies, at least 1"; exit 3 ;; esac
command -v age >/dev/null && command -v rclone >/dev/null || { log "age and rclone are needed (apt install age rclone)"; exit 3; }
[ ! -L "$SENT" ] || { log "FAILED: $SENT is a link; nothing was done"; exit 1; }
touch "$SENT"

pick() { ls -1t $1 2>/dev/null | head -n 1; }
daily=$(pick "$B/spj-[0-9]*.dump")
files="$daily $(pick "$B/plain/spj-*.sql.gz")"
# Every pre-deploy dump not yet sent, oldest first: a burst of deploys never leaves an older one
# behind (Correction Round 5: "head -n 5" skipped every older unsent one for good).
pre=$(ls -1tr "$B"/spj-predeploy-*.dump 2>/dev/null || true)
files="$files $pre"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
rc=0
# A cycle with no daily dump from the last 26 hours is not a successful one: the remote is not pruned.
if [ -z "$daily" ] || [ -z "$(find "$daily" -mmin -1560 2>/dev/null)" ]; then
	log "FAILED: no daily dump from the last 26 hours in $B; remote pruning is skipped"
	rc=1
fi
rsize() { rclone size --json "$remote/$1" 2>/dev/null | sed -n 's/.*"bytes":\([0-9]*\).*/\1/p'; }
for f in $files; do
	[ -f "$f" ] || continue
	n=$(basename "$f")
	grep -qxF "$n" "$SENT" && continue
	# Only a file that matches its checksum from backup.sh (meta/) is sent: a dump cut or changed
	# after it was written, or one without a checksum, would be an unusable off-server copy.
	if [ ! -f "$B/meta/$n.sha256" ] || ! (cd "$(dirname "$f")" && sha256sum -c "$B/meta/$n.sha256" >/dev/null 2>&1); then
		log "FAILED: $n does not match its checksum in meta/ (or has none); not sent (retried next run)"
		rc=1; continue
	fi
	if ! age -r "$rcp" -o "$tmp/$n.age" "$f"; then
		log "FAILED to encrypt $n (retried next run)"
		rc=1; rm -f "$tmp/$n.age"; continue
	fi
	want=$(stat -c %s "$tmp/$n.age")
	if rclone copyto --immutable "$tmp/$n.age" "$remote/$n.age"; then up=yes; else up=no; fi
	got=$(rsize "$n.age")
	if [ "$got" = "$want" ]; then
		[ "$up" = yes ] || log "the upload of $n.age reported a failure, but the remote copy is complete"
		echo "$n" >> "$SENT"
		log "sent $n.age ($(du -h "$tmp/$n.age" | cut -f1))"
	else
		if [ -n "$got" ]; then
			# An incomplete copy (interrupted upload) of this very object: removed, sent again next run.
			rclone deletefile "$remote/$n.age" >/dev/null 2>&1 || log "could not remove the incomplete remote copy $n.age"
			log "FAILED: the remote copy of $n.age is incomplete ($got of $want bytes); removed, retried next run"
		else
			log "FAILED to send $n (retried next run)"
		fi
		rc=1
	fi
	rm -f "$tmp/$n.age"
done

# Remote pruning only after a fully successful cycle (see the header).
if [ "$rc" != 0 ]; then
	log "remote pruning skipped: this cycle was not fully successful"
elif [ -e "$SPJ_VAR/state/FAILED" ] || [ -e "$SPJ_VAR/state/IN_PROGRESS" ] || [ -L "$SPJ_VAR/state/FAILED" ] || [ -L "$SPJ_VAR/state/IN_PROGRESS" ]; then
	log "remote pruning paused: a deploy failure is open"
elif { [ -e "$PROTECT" ] || [ -L "$PROTECT" ]; } && { [ -L "$PROTECT" ] || [ ! -f "$PROTECT" ] || ! cat "$PROTECT" >/dev/null 2>&1; }; then
	log "remote pruning skipped: $PROTECT cannot be read as a list"; rc=1
elif ! names=$(rclone lsf --files-only --max-depth 1 "$remote" 2>/dev/null); then
	log "remote pruning skipped: the remote could not be listed"; rc=1
else
	# Rules for rclone, first match wins: keep (-) the newest copies of each kind (names carry their
	# time, so name order is time order) and every protected one; offer (+) only this application's
	# copies; leave (-) everything else.
	rules=$tmp/rules
	: > "$rules"
	for k in 'spj-[0-9]*.dump.age' 'spj-predeploy-*.dump.age' 'spj-[0-9]*.sql.gz.age'; do
		printf '%s\n' "$names" | while read -r r; do
			# shellcheck disable=SC2254 # k is a pattern on purpose
			case "$r" in $k) echo "$r" ;; esac
		done | sort -r | head -n "$kmin" | sed 's/^/- /' >> "$rules"
	done
	if [ -f "$PROTECT" ]; then
		while read -r p; do [ -z "$p" ] || echo "- $p.age"; done < "$PROTECT" >> "$rules"
	fi
	printf '%s\n' '+ spj-[0-9]*.dump.age' '+ spj-predeploy-*.dump.age' '+ spj-[0-9]*.sql.gz.age' '- *' >> "$rules"
	rclone delete --min-age "${keep}d" --max-depth 1 --filter-from "$rules" "$remote" || { log "could not prune old remote copies"; rc=1; }
fi

# The sent list keeps every name still on disk; names of files pruned here are dropped.
: > "$SENT.tmp"
while read -r n; do
	[ -n "$n" ] || continue
	if [ -e "$B/$n" ] || [ -e "$B/plain/$n" ]; then echo "$n" >> "$SENT.tmp"; fi
done < "$SENT"
mv "$SENT.tmp" "$SENT"
exit $rc
