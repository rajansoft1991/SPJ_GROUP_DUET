#!/bin/sh
# Production database backups for SPJ_GROUP_DUET (INFRA-01). Runs in the backup service of
# deploy/production/compose.prod.yml as the maintenance login acting as the schema owner
# (PGUSER, PGPASSWORD, PGOPTIONS=-c role=<owner>), so a dump holds every company's rows.
#
#   /backup.sh                 wait and take the daily backup at BACKUP_TIME (India time)
#   /backup.sh now             a daily backup straight away
#   /backup.sh predeploy SHA   the verified backup deploy.sh takes before a release
#   /backup.sh prune           apply the retention rules only
#   /backup.sh verify FILE [AS] check one file (AS: the backup it is a copy of, which names its kind)
#   /backup.sh health          the service's health check (below); changes nothing
#
# Files in /backups (the Database Backup screen lists the .dump files):
#   spj-YYYY-MM-DD_HHMMSS.dump                     daily, custom format, BACKUP_KEEP_DAYS (14)
#   spj-predeploy-YYYY-MM-DD_HHMMSS-<sha12>.dump  before a deploy, PRERELEASE_KEEP_DAYS (30)
#   before-release-*.dump                          written by "api -release", PRERELEASE_KEEP_DAYS (30)
#   plain/spj-YYYY-MM-DD_HHMMSS.sql.gz             daily, plain SQL, portable, PLAIN_KEEP_DAYS (14)
#   meta/<file>.sha256                             checksum of each file written here
# Files the app manages itself (spj_group_duet-*, before-restore-*, uploaded-*) are never deleted
# here. The newest 3 of each kind are always kept, and so is every file named in
# /state/protected-backups (deploy.sh writes it when a deploy fails), whatever its age.
set -eu
umask 077
API_UID=10001
B=/backups
H=${BACKUP_HEALTH_MINUTES:-1560}

# managed KIND NAME: NAME is exactly a file name this script (or, for before-release, the API's
# release) writes: daily custom, plain, pre-deploy or before-release, with a same-second suffix.
# Only such names are counted, pruned or required to have a checksum (Correction Round 9: a glob
# such as spj-[0-9]*.dump also took names like spj-2019-manual.dump).
managed() {
	case "$1" in
		daily) printf '%s\n' "$2" | grep -Eqx 'spj-[0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{6}(-[2-9])?\.dump' ;;
		plain) printf '%s\n' "$2" | grep -Eqx 'spj-[0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{6}(-[2-9])?\.sql\.gz' ;;
		predeploy) printf '%s\n' "$2" | grep -Eqx 'spj-predeploy-[0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{6}-[0-9a-f]{12}(-[2-9])?\.dump' ;;
		release) printf '%s\n' "$2" | grep -Eqx 'before-release-[0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{6}(-[A-Z2-7]{26})?\.dump' ;;
		*) return 1 ;;
	esac
}
ours() { managed daily "$1" || managed plain "$1" || managed predeploy "$1"; }
# sum_record META NAME: prints the digest of META when it holds exactly one checksum record, for NAME
# and nothing else ("<64 hex>  NAME", one line, optional final newline); fails otherwise.
sum_record() {
	[ -f "$1" ] && [ ! -L "$1" ] || return 1
	rec=$(cat "$1") || return 1
	[ "$(wc -c < "$1")" -le $(( ${#rec} + 1 )) ] || return 1
	case "$rec" in *"
"*) return 1 ;; esac
	[ "${rec#*  }" = "$2" ] || return 1
	d=${rec%%  *}
	printf '%s\n' "$d" | grep -Eqx '[0-9a-f]{64}' || return 1
	echo "$d"
}
# sum_bound FILE META: FILE's own bytes have the digest of META's one record for FILE's name.
sum_bound() {
	d=$(sum_record "$2" "$(basename "$1")") || return 1
	[ "$(sha256sum < "$1" | cut -d' ' -f1)" = "$d" ]
}

# Health (Correction Rounds 8 and 9): from evidence kept in /backups/meta, so a restart of the
# container never makes an overdue or failed daily backup look healthy. Healthy only when
#   - meta/last-daily-ok names a completed daily pair (custom and plain dump, both present, not empty,
#     each with its own checksum record) and its time is within 26 hours and not in the future, and
#     no later daily backup failed (meta/last-daily-failed), or
#   - this is a genuinely new install: no daily backup has ever been taken or failed, no daily dump
#     exists, and meta/installed-at (written once, when the service first finds an empty folder)
#     holds a time within 26 hours and not in the future.
# Missing, empty, malformed, future-dated, linked or inconsistent evidence is unhealthy. This is the
# light check run at every poll; each file was read whole and checked when it was published. It
# changes nothing and prints the reason.
# one_line FILE: the single record in FILE. Fails unless FILE is a regular non-link file holding
# exactly one line, with at most one newline and only as the final byte.
one_line() {
	[ -f "$1" ] && [ ! -L "$1" ] && [ -s "$1" ] || return 1
	nlc=$(tr -cd '\n' < "$1" | wc -c | tr -d ' ')
	last=$(tail -c 1 "$1" | od -An -tx1 | tr -d ' \n')
	if [ "$nlc" = 0 ]; then :
	elif [ "$nlc" = 1 ] && [ "$last" = 0a ]; then :
	else return 1
	fi
	IFS= read -r line < "$1" || [ -n "$line" ] || return 1
	[ -n "$line" ] || return 1
	printf '%s\n' "$line"
}
epoch_of() { # epoch_of FILE: the epoch of a marker that is exactly epoch=<seconds>
	line=$(one_line "$1") || return 1
	e=${line#epoch=}
	[ "$e" != "$line" ] || return 1
	printf '%s\n' "$e" | grep -Eqx '[0-9][0-9]*' || return 1
	echo "$e"
}
# pair_id NAME: the publication identity of a daily custom or plain name (stamp and same-second suffix).
pair_id() {
	printf '%s\n' "$1" | sed -n 's/^spj-\([0-9]\{4\}-[0-9]\{2\}-[0-9]\{2\}_[0-9]\{6\}\(-[2-9]\)\{0,1\}\)\.\(dump\|sql\.gz\)$/\1/p'
}
health() {
	ok=$B/meta/last-daily-ok bad=$B/meta/last-daily-failed inst=$B/meta/installed-at
	now=$(date +%s) win=$((H * 60))
	for f in "$ok" "$bad" "$inst"; do
		if [ -L "$f" ] || { [ -e "$f" ] && { [ ! -f "$f" ] || ! cat "$f" >/dev/null 2>&1; }; }; then echo "unhealthy: $f is not a readable file"; return 1; fi
	done
	if [ -e "$bad" ]; then
		be=$(epoch_of "$bad") || { echo "unhealthy: the failure record is malformed"; return 1; }
	fi
	if [ -e "$ok" ]; then
		rec=$(one_line "$ok") || { echo "unhealthy: the success record is empty or malformed"; return 1; }
		oe=$(printf '%s\n' "$rec" | sed -n 's/^epoch=\([0-9][0-9]*\) custom=\([^ ]*\) plain=\([^ ]*\)$/\1/p')
		c=$(printf '%s\n' "$rec" | sed -n 's/^epoch=\([0-9][0-9]*\) custom=\([^ ]*\) plain=\([^ ]*\)$/\2/p')
		p=$(printf '%s\n' "$rec" | sed -n 's/^epoch=\([0-9][0-9]*\) custom=\([^ ]*\) plain=\([^ ]*\)$/\3/p')
		[ -n "$oe" ] && [ -n "$c" ] && [ -n "$p" ] || { echo "unhealthy: the success record is empty or malformed"; return 1; }
		[ "$oe" -le $((now + 300)) ] || { echo "unhealthy: the success record is dated in the future"; return 1; }
		if [ -n "${be:-}" ] && [ "$be" -ge "$oe" ]; then echo "unhealthy: the last daily backup failed"; return 1; fi
		managed daily "$c" && managed plain "$p" || { echo "unhealthy: the success record names no completed daily pair"; return 1; }
		[ "$(pair_id "$c")" = "$(pair_id "$p")" ] && [ -n "$(pair_id "$c")" ] ||
			{ echo "unhealthy: the success record pairs dumps of different publications"; return 1; }
		[ -s "$B/$c" ] && [ -s "$B/plain/$p" ] || { echo "unhealthy: a file of the last daily pair is missing or empty"; return 1; }
		sum_record "$B/meta/$c.sha256" "$c" >/dev/null && sum_record "$B/meta/$p.sha256" "$p" >/dev/null ||
			{ echo "unhealthy: the last daily pair has no valid checksum records"; return 1; }
		[ $((now - oe)) -le "$win" ] || { echo "unhealthy: the last daily backup is overdue ($c)"; return 1; }
		echo "healthy: last daily backup $c"; return 0
	fi
	if [ -n "${be:-}" ]; then echo "unhealthy: no daily backup has succeeded; the last one failed"; return 1; fi
	for f in "$B"/spj-*.dump; do
		[ -e "$f" ] || continue
		if managed daily "$(basename "$f")"; then echo "unhealthy: daily dumps exist but no success record (meta/last-daily-ok missing)"; return 1; fi
	done
	if [ -e "$inst" ]; then
		ie=$(epoch_of "$inst") || { echo "unhealthy: the install record is malformed"; return 1; }
		[ "$ie" -le $((now + 300)) ] || { echo "unhealthy: the install record is dated in the future"; return 1; }
		[ $((now - ie)) -le "$win" ] && { echo "healthy: new install, first daily backup not due yet"; return 0; }
	fi
	echo "unhealthy: no daily backup within 26 hours of the install (or no install record)"; return 1
}
if [ "${1:-}" = health ]; then health; exit $?; fi

log() { echo "$(date '+%Y-%m-%d %H:%M:%S %Z') backup: $*"; }
# fail STAGE TEXT: the human line stays on stderr. One structured marker per operation is what the
# support collector accepts. STAGE is only directory, dump, ownership, publish or retention. The
# marker never carries TEXT, a path, a size or a database message. Dedup is local to this operation:
# a file unique to this process, inherited by nested shells, and never shared with another operation.
# The marker is written before that file, so a metadata write failure cannot hide the alert.
source=scheduled
case "${1:-}" in
	now|predeploy|prune|verify) source=manual ;;
esac
alert_sent=0
alert_mark=
begin_alert() {
	alert_sent=0
	[ -z "$alert_mark" ] || rm -f "$alert_mark"
	alert_mark=$(mktemp /tmp/spj-backup-alert.XXXXXX 2>/dev/null) || alert_mark=
	[ -z "$alert_mark" ] || rm -f "$alert_mark"
}
end_alert() { [ -z "$alert_mark" ] || rm -f "$alert_mark"; alert_mark=; alert_sent=0; }
fail() {
	stage=$1
	shift
	echo "$(date '+%Y-%m-%d %H:%M:%S %Z') backup FAILED: $*" >&2
	case "$stage" in
		directory|dump|ownership|publish|retention) ;;
		*) stage=dump ;;
	esac
	if [ "$alert_sent" = 1 ] || { [ -n "$alert_mark" ] && [ -e "$alert_mark" ]; }; then
		return 1
	fi
	alert_sent=1
	printf '\ntime=%s level=ERROR msg=backup_failed source=%s stage=%s\n' \
		"$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$source" "$stage" >&2
	[ -z "$alert_mark" ] || : > "$alert_mark" 2>/dev/null || true
	return 1
}
begin_alert
mkdir -p "$B/plain" "$B/meta" || { fail directory "cannot create the backup folders"; end_alert; exit 1; }
chown "$API_UID:$API_UID" "$B" || { fail ownership "cannot give the backup folder to the API user"; end_alert; exit 1; }
# A genuinely new install (no backup evidence, no daily dump): the start of its grace period, once.
daily_exists() { for f in "$B"/spj-*.dump; do [ -e "$f" ] && managed daily "$(basename "$f")" && return 0; done; return 1; }
if [ ! -e "$B/meta/installed-at" ] && [ ! -L "$B/meta/installed-at" ] && [ ! -e "$B/meta/last-daily-ok" ] && [ ! -e "$B/meta/last-daily-failed" ] &&
	! daily_exists; then
	(set -C; echo "epoch=$(date +%s)" > "$B/meta/installed-at") 2>/dev/null || true
fi


free_mb() { df -Pm "$B" | awk 'NR==2 {print $4}'; }
db_mb() { psql -X -Atc "SELECT (pg_database_size(current_database()) / 1048576)::int" 2>/dev/null || echo 0; }

# Refuses to start a dump when the disk could fill: at least BACKUP_MIN_FREE_MB free, and twice
# the database size.
space_ok() {
	free=$(free_mb)
	need=$(( $(db_mb) * 2 ))
	min=${BACKUP_MIN_FREE_MB:-4096}
	[ "$need" -gt "$min" ] || need=$min
	if [ "$free" -lt "$need" ]; then
		fail directory "only ${free} MB free in $B, need ${need} MB; no backup written"
		return 1
	fi
	used=$(df -P "$B" | awk 'NR==2 {gsub("%","",$5); print $5}')
	[ "$used" -lt 85 ] || log "WARNING: the backup disk is ${used}% full"
	return 0
}

# A custom dump is good when pg_restore reads the WHOLE archive (not only its table of contents: a
# truncated dump still lists, Correction Round 8) and it has the schema history table; a plain dump
# when gzip reads it whole and it ends with pg_dump's closing line. A final file (not a .part) must
# also match its checksum in meta/; for the files this script writes the checksum must exist.
verify() {
	f=$1 as=${2:-$1}
	[ -s "$f" ] || { fail dump "$f is empty or missing"; return 1; }
	case "$as" in
		*.dump)
			toc=$(pg_restore --list "$f" 2>/dev/null) || { fail dump "$f cannot be read by pg_restore"; return 1; }
			printf '%s\n' "$toc" | grep 'TABLE DATA public goose_db_version' >/dev/null ||
				{ fail dump "$f has no schema history (goose_db_version)"; return 1; }
			pg_restore -f /dev/null "$f" 2>/dev/null || { fail dump "$f cannot be read to its end (truncated or damaged)"; return 1; } ;;
		*.sql.gz)
			gzip -t "$f" 2>/dev/null || { fail dump "$f is not a complete gzip file"; return 1; }
			gzip -dc "$f" | tail -n 5 | grep 'PostgreSQL database dump complete' >/dev/null ||
				{ fail dump "$f does not end like a complete dump"; return 1; } ;;
		*) fail dump "$f: unknown kind"; return 1 ;;
	esac
	# A temporary file (VERIFY FILE FINAL) has no checksum yet.
	[ "$as" = "$f" ] || return 0
	# The checksum record must be exactly one record for this file's own name, and the file's own
	# bytes must have that digest (Correction Round 9: "sha256sum -c" checked whatever file the record
	# named, so the record of another backup passed).
	n=$(basename "$f")
	m="$B/meta/$n.sha256"
	if [ -e "$m" ] || [ -L "$m" ]; then
		sum_bound "$f" "$m" || { fail dump "$f does not match a valid checksum record of its own in $m"; return 1; }
	elif ours "$n"; then
		fail dump "$f has no checksum in meta/"; return 1
	fi
	return 0
}

# Each step of publishing is checked on its own. These functions are called in "||" lists, where
# "set -e" does not apply, so nothing here may rely on it (Correction Round 5: a failed mv used to
# end with exit 0, "BACKUP=" printed and no dump).
# checksum FILE WANT: writes meta/FILE.sha256 through an operation-owned temporary file and a hard
# link, which never replaces an existing checksum. WANT is the sum of the checked temporary file: the
# final file must still be exactly that content. Sets MADE_SUM when it made the checksum file.
checksum() {
	n=$(basename "$1")
	sum=$(cd "$(dirname "$1")" && sha256sum "$n") || return 1
	case "$sum" in [0-9a-f]*"  $n") ;; *) return 1 ;; esac
	[ "${sum%%  *}" = "$2" ] || { fail publish "$1 changed while it was moved into place"; return 1; }
	st=$(mktemp "$B/meta/.$n.sha256.XXXXXX") || return 1
	printf '%s\n' "$sum" > "$st" || { rm -f "$st"; return 1; }
	ln "$st" "$B/meta/$n.sha256" 2>/dev/null || { rm -f "$st"; fail publish "a checksum $B/meta/$n.sha256 already exists"; return 1; }
	MADE_SUM=yes
	rm -f "$st"
	[ "$(cat "$B/meta/$n.sha256" 2>/dev/null)" = "$sum" ]
}

# publish TMP FINAL [OWNER]: puts a checked temporary file in place with a hard link (atomic, and it
# never replaces an existing file: two operations can never publish over each other), gives it to
# OWNER, writes its checksum and checks the final file again. On any failure it removes only what this
# operation made (its temporary file, and the final file and checksum only if it made them), so a
# failed operation never removes another one's backup, and it returns 1 (Correction Round 8).
publish() {
	part=$1 final=$2 owner=${3:-}
	MADE_FINAL='' MADE_SUM=''
	unpublish() {
		rm -f "$part"
		[ -z "$MADE_FINAL" ] || rm -f "$final"
		[ -z "$MADE_SUM" ] || rm -f "$B/meta/$(basename "$final").sha256"
	}
	want=$(sha256sum < "$part" 2>/dev/null | cut -d' ' -f1)
	case "$want" in [0-9a-f]*) [ "${#want}" = 64 ] || want= ;; *) want= ;; esac
	[ -n "$want" ] || { fail publish "could not read the checksum of $part"; unpublish; return 1; }
	if ! ln "$part" "$final" 2>/dev/null; then fail publish "could not publish $final (it exists already, or the link failed)"; unpublish; return 1; fi
	MADE_FINAL=yes
	rm -f "$part"
	if [ ! -s "$final" ] || [ -e "$part" ]; then fail publish "$final is not in place after publishing"; unpublish; return 1; fi
	if [ -n "$owner" ] && ! chown "$owner" "$final"; then fail ownership "could not give $final to the API user"; unpublish; return 1; fi
	if ! checksum "$final" "$want"; then fail publish "could not write the checksum of $final"; unpublish; return 1; fi
	if ! verify "$final"; then unpublish; return 1; fi
	return 0
}

# tmpfor FINAL: a new temporary file for FINAL, owned by this operation (unique name), in the same
# folder so the hard link stays on one file system.
tmpfor() { mktemp "$1.tmp.XXXXXX"; }

# custom NAME: writes /backups/NAME through its own temporary file, checks it, then gives it to the API user.
custom() {
	out="$B/$1"
	[ ! -e "$out" ] || { fail directory "$out already exists"; return 1; }
	part=$(tmpfor "$out") || { fail directory "cannot make a temporary file for $out"; return 1; }
	if ! pg_dump -Fc --no-owner -f "$part" 2>"$part.err"; then
		fail dump "pg_dump: $(head -c 400 "$part.err")"
		rm -f "$part" "$part.err"
		return 1
	fi
	rm -f "$part.err"
	if ! verify "$part" "$out"; then rm -f "$part"; return 1; fi
	publish "$part" "$out" "$API_UID:$API_UID" || return 1
	log "written and checked: $out ($(du -h "$out" | cut -f1))"
}

plain() {
	out="$B/plain/$1"
	[ ! -e "$out" ] || { fail directory "$out already exists"; return 1; }
	part=$(tmpfor "$out") || { fail directory "cannot make a temporary file for $out"; return 1; }
	rm -f "$part.rc"
	{ pg_dump -Fp --no-owner || echo "$?" > "$part.rc"; } | gzip -6 > "$part"
	if [ -e "$part.rc" ] || [ ! -s "$part" ]; then
		fail dump "plain pg_dump failed"
		rm -f "$part" "$part.rc"
		return 1
	fi
	if ! verify "$part" "$out"; then rm -f "$part"; return 1; fi
	publish "$part" "$out" || return 1
	log "written and checked: $out ($(du -h "$out" | cut -f1))"
}

protected() { [ -f /state/protected-backups ] && grep -qxF "$1" /state/protected-backups; }

# prune_kind DIR KIND DAYS: deletes files of KIND (exact names, see managed) older than DAYS days, but
# never the newest 3 of that kind and never a protected one. Any other name is never counted or
# removed (Correction Round 9).
prune_kind() {
	dir=$1 kind=$2 days=$3
	list=$(for f in "$dir"/*; do if [ -f "$f" ] && [ ! -L "$f" ] && managed "$kind" "$(basename "$f")"; then echo "$f"; fi; done)
	[ -n "$list" ] || return 0
	# shellcheck disable=SC2086 # list holds plain file names without spaces (managed)
	keep=$(ls -1t $list | head -n 3)
	# shellcheck disable=SC2086
	find $list -maxdepth 0 -type f -mtime +"$days" | while read -r f; do
		name=$(basename "$f")
		case "
$keep
" in *"
$f
"*) continue ;; esac
		if protected "$name"; then log "kept (protected): $name"; continue; fi
		rm -f "$f" "$B/meta/$name.sha256" || exit 1
		log "removed after $days days: $name"
	done || return 1
}
prune() {
	# While a deploy failure is open (or the state folder cannot be read), nothing is pruned: the
	# backups it may need stay even if writing state/protected-backups failed.
	if [ ! -r /state ] || [ ! -x /state ] || [ -e /state/FAILED ] || [ -e /state/IN_PROGRESS ] || [ -e /state/PROTECT_FAILED ]; then
		log "pruning paused: a deploy failure is open or the state folder cannot be read"
		return 0
	fi
	if [ -e /state/protect-obligation ] || [ -L /state/protect-obligation ]; then
		log "pruning paused: a protection obligation is open"
		return 0
	fi
	if [ -f /state/required-backups ]; then
		while IFS= read -r _rq || [ -n "$_rq" ]; do
			[ -n "$_rq" ] || continue
			grep -qxF "$_rq" /state/protected-backups 2>/dev/null || {
				log "pruning paused: required backup $_rq is not listed"
				return 0
			}
		done < /state/required-backups
	fi
	# The protection list must be readable as a plain file whenever it exists (Correction Round 8): a
	# folder, a link or an unreadable file in its place would make every file look unprotected.
	pl=/state/protected-backups
	if { [ -e "$pl" ] || [ -L "$pl" ]; } && { [ -L "$pl" ] || [ ! -f "$pl" ] || [ ! -r "$pl" ] || ! cat "$pl" >/dev/null 2>&1; }; then
		log "pruning paused: $pl cannot be read as a list"
		return 0
	fi
	if [ -f "$pl" ]; then
		while IFS= read -r _pn || [ -n "$_pn" ]; do
			[ -n "$_pn" ] || { log "pruning paused: $pl holds a line that is not a backup name"; return 0; }
			managed daily "$_pn" || managed plain "$_pn" || managed predeploy "$_pn" || managed release "$_pn" || {
				log "pruning paused: $pl holds a line that is not a backup name"
				return 0
			}
		done < "$pl"
	fi
	if [ -L /state/FAILED ] || [ -L /state/IN_PROGRESS ]; then
		log "pruning paused: a deploy marker is a link"
		return 0
	fi
	prune_kind "$B" daily "${BACKUP_KEEP_DAYS:-14}" || return 1
	prune_kind "$B" predeploy "${PRERELEASE_KEEP_DAYS:-30}" || return 1
	prune_kind "$B" release "${PRERELEASE_KEEP_DAYS:-30}" || return 1
	prune_kind "$B/plain" plain "${PLAIN_KEEP_DAYS:-14}" || return 1
	find "$B" "$B/plain" -maxdepth 1 -type f \( -name '*.part' -o -name '*.tmp.??????' \) -mtime +0 -delete || return 1
	find "$B/meta" -maxdepth 1 -type f -name '.*.sha256.??????' -mtime +0 -delete || return 1
	log "disk: $(free_mb) MB free in $B"
}

stamp() { date +%Y-%m-%d_%H%M%S; }
# free_name DIR BASE EXT: BASE.EXT, or BASE-2.EXT ... BASE-9.EXT when taken (two operations in one
# second). Called under the lock, so no other operation of this script takes the same name meanwhile.
free_name() {
	for sfx in "" -2 -3 -4 -5 -6 -7 -8 -9; do
		[ -e "$1/$2$sfx.$3" ] || { echo "$2$sfx.$3"; return 0; }
	done
	fail directory "no free name for $2.$3"; return 1
}
# free_pair STAMP: one stem whose daily dump, plain file and both checksum paths are all free.
# Called under the lock, before either output is created, so the published pair keeps one identity.
free_pair() {
	for sfx in "" -2 -3 -4 -5 -6 -7 -8 -9; do
		stem="spj-$1$sfx"
		[ -e "$B/$stem.dump" ] || [ -e "$B/plain/$stem.sql.gz" ] ||
			[ -e "$B/meta/$stem.dump.sha256" ] || [ -e "$B/meta/$stem.sql.gz.sha256" ] ||
			{ echo "$stem"; return 0; }
	done
	fail directory "no free name for spj-$1.dump"; return 1
}
# locked CMD...: one backup operation at a time (daily, now, predeploy, prune); waits up to
# BACKUP_LOCK_WAIT seconds (default 3600) for another one to finish.
locked() {
	( : ) 8>"$B/meta/.lock" || { fail directory "cannot open the backup lock"; return 1; }
	( w=0
	  # BusyBox flock has no wait time: try every 2 seconds.
	  until flock -n 8; do
		w=$((w + 2)); [ "$w" -le "${BACKUP_LOCK_WAIT:-3600}" ] || { fail directory "another backup operation is still running"; exit 1; }
		sleep 2
	  done
	  "$@" ) 8>"$B/meta/.lock" || return 1
}

daily() {
	space_ok || return 1
	s=$(stamp)
	# (cname and pname: the helpers below use n, m and sum for their own work.)
	stem=$(free_pair "$s") || return 1
	cname=$stem.dump
	pname=$stem.sql.gz
	custom "$cname" || return 1
	plain "$pname" || return 1
	# The success marker (the service's health check reads it) only after both are published.
	# It names the completed pair, so the health check can see that both are there (Correction Round 9).
	rec="epoch=$(date +%s) custom=$cname plain=$pname"
	if ! { echo "$rec" > "$B/meta/last-daily-ok.tmp" && mv -f "$B/meta/last-daily-ok.tmp" "$B/meta/last-daily-ok" && [ "$(cat "$B/meta/last-daily-ok")" = "$rec" ]; }; then
		fail publish "could not write the daily success marker"; rm -f "$B/meta/last-daily-ok.tmp"; return 1
	fi
	if ! prune; then
		fail retention "pruning after the daily backup failed (the backup itself is in place)"
		return 1
	fi
}
# daily_run: a daily backup that did not complete is recorded (meta/last-daily-failed), so the
# health check reports it until a later daily backup succeeds.
daily_run() {
	locked daily && return 0
	{ echo "epoch=$(date +%s)" > "$B/meta/last-daily-failed.tmp" && mv -f "$B/meta/last-daily-failed.tmp" "$B/meta/last-daily-failed"; } 2>/dev/null ||
		fail directory "could not record the failed daily backup"
	return 1
}

case "${1:-}" in
	now) begin_alert; daily_run; rc=$?; end_alert; exit $rc ;;
	predeploy)
		begin_alert
		sha=${2:-}
		case "$sha" in *[!0-9a-f]* | "") fail directory "predeploy needs the commit (hex)"; end_alert; exit 2 ;; esac
		predeploy() {
			space_ok || return 1
			name=$(free_name "$B" "spj-predeploy-$(stamp)-$(printf '%.12s' "$sha")" dump) || return 1
			custom "$name" || return 1
			# Printed only for a dump that is in place, owned, checksummed and verified.
			[ -s "$B/$name" ] && verify "$B/$name" || { fail publish "$name is not published"; return 1; }
			echo "BACKUP=$name"
		}
		locked predeploy; rc=$?; end_alert; exit $rc ;;
	prune) begin_alert; if locked prune; then end_alert; exit 0; fi; fail retention "pruning failed"; end_alert; exit 1 ;;
	verify) begin_alert; verify "${2:?file}" "${3:-}" && log "ok: $2"; rc=$?; end_alert; exit $rc ;;
	"") ;;
	*) echo "usage: backup.sh [now | predeploy SHA | prune | verify FILE [AS] | health]" >&2; exit 2 ;;
esac

log "daily backups at ${BACKUP_TIME:-02:30} (custom + plain SQL), keeping ${BACKUP_KEEP_DAYS:-14} days; pre-release ${PRERELEASE_KEEP_DAYS:-30} days"
while true; do
	if [ "$(date +%H:%M)" = "${BACKUP_TIME:-02:30}" ]; then
		begin_alert
		daily_run || true
		end_alert
		sleep 61
	fi
	sleep 20
done
