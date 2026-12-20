#!/bin/sh
# Production database backups for SPJ_GROUP_DUET (INFRA-01). Runs in the backup service of
# deploy/production/compose.prod.yml as the maintenance login acting as the schema owner
# (PGUSER, PGPASSWORD, PGOPTIONS=-c role=<owner>), so a dump holds every company's rows.
#
#   /backup.sh                 wait and take the daily backup at BACKUP_TIME (India time)
#   /backup.sh now             a daily backup straight away
#   /backup.sh predeploy SHA   the verified backup deploy.sh takes before a release
#   /backup.sh prune           apply the retention rules only
#   /backup.sh verify FILE     check one file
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

# Health (Correction Round 8): from evidence kept in /backups/meta, so a restart of the container
# never makes an overdue or failed daily backup look healthy. Healthy only when
#   - the last daily backup succeeded (meta/last-daily-ok) within 26 hours and no later daily
#     backup failed (meta/last-daily-failed), or
#   - this is a genuinely new install: no daily backup has ever been taken or failed, no daily dump
#     exists, and meta/installed-at (written once, when the service first finds an empty folder)
#     is younger than 26 hours.
# Missing, linked or unreadable evidence is unhealthy. Changes nothing; prints the reason.
health() {
	ok=$B/meta/last-daily-ok bad=$B/meta/last-daily-failed inst=$B/meta/installed-at
	for f in "$ok" "$bad" "$inst"; do
		if [ -L "$f" ] || { [ -e "$f" ] && { [ ! -f "$f" ] || ! cat "$f" >/dev/null 2>&1; }; }; then echo "unhealthy: $f is not a readable file"; return 1; fi
	done
	if [ -e "$ok" ]; then
		if [ -e "$bad" ] && [ ! "$ok" -nt "$bad" ]; then echo "unhealthy: the last daily backup failed ($(cat "$bad"))"; return 1; fi
		if [ -n "$(find "$ok" -mmin -"$H" 2>/dev/null)" ]; then echo "healthy: last daily backup $(cat "$ok")"; return 0; fi
		echo "unhealthy: the last daily backup is overdue (last success $(cat "$ok"))"; return 1
	fi
	if [ -e "$bad" ]; then echo "unhealthy: no daily backup has succeeded; the last one failed ($(cat "$bad"))"; return 1; fi
	if [ -n "$(find "$B" -maxdepth 1 -type f -name 'spj-[0-9]*.dump' 2>/dev/null | head -n 1)" ]; then
		echo "unhealthy: daily dumps exist but no success record (meta/last-daily-ok missing)"; return 1
	fi
	if [ -e "$inst" ] && [ -n "$(find "$inst" -mmin -"$H" 2>/dev/null)" ]; then echo "healthy: new install, first daily backup not due yet"; return 0; fi
	echo "unhealthy: no daily backup within 26 hours of the install (or no install record)"; return 1
}
if [ "${1:-}" = health ]; then health; exit $?; fi

mkdir -p "$B/plain" "$B/meta"
chown "$API_UID:$API_UID" "$B"
# A genuinely new install (no backup evidence, no daily dump): the start of its grace period, once.
if [ ! -e "$B/meta/installed-at" ] && [ ! -L "$B/meta/installed-at" ] && [ ! -e "$B/meta/last-daily-ok" ] && [ ! -e "$B/meta/last-daily-failed" ] &&
	[ -z "$(find "$B" -maxdepth 1 -type f -name 'spj-[0-9]*.dump' 2>/dev/null | head -n 1)" ]; then
	(set -C; date > "$B/meta/installed-at") 2>/dev/null || true
fi

log() { echo "$(date '+%Y-%m-%d %H:%M:%S %Z') backup: $*"; }
fail() { echo "$(date '+%Y-%m-%d %H:%M:%S %Z') backup FAILED: $*" >&2; }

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
		fail "only ${free} MB free in $B, need ${need} MB; no backup written"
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
	[ -s "$f" ] || { fail "$f is empty or missing"; return 1; }
	case "$as" in
		*.dump)
			toc=$(pg_restore --list "$f" 2>/dev/null) || { fail "$f cannot be read by pg_restore"; return 1; }
			printf '%s\n' "$toc" | grep 'TABLE DATA public goose_db_version' >/dev/null ||
				{ fail "$f has no schema history (goose_db_version)"; return 1; }
			pg_restore -f /dev/null "$f" 2>/dev/null || { fail "$f cannot be read to its end (truncated or damaged)"; return 1; } ;;
		*.sql.gz)
			gzip -t "$f" 2>/dev/null || { fail "$f is not a complete gzip file"; return 1; }
			gzip -dc "$f" | tail -n 5 | grep 'PostgreSQL database dump complete' >/dev/null ||
				{ fail "$f does not end like a complete dump"; return 1; } ;;
		*) fail "$f: unknown kind"; return 1 ;;
	esac
	# A temporary file (VERIFY FILE FINAL) has no checksum yet.
	[ "$as" = "$f" ] || return 0
	n=$(basename "$f")
	m="$B/meta/$n.sha256"
	if [ -e "$m" ]; then
		(cd "$(dirname "$f")" && sha256sum -c "$m" >/dev/null 2>&1) || { fail "$f does not match its checksum $m"; return 1; }
	else
		case "$n" in
			spj-[0-9]*.dump | spj-predeploy-*.dump | spj-[0-9]*.sql.gz) fail "$f has no checksum in meta/"; return 1 ;;
		esac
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
	[ "${sum%%  *}" = "$2" ] || { fail "$1 changed while it was moved into place"; return 1; }
	st=$(mktemp "$B/meta/.$n.sha256.XXXXXX") || return 1
	printf '%s\n' "$sum" > "$st" || { rm -f "$st"; return 1; }
	ln "$st" "$B/meta/$n.sha256" 2>/dev/null || { rm -f "$st"; fail "a checksum $B/meta/$n.sha256 already exists"; return 1; }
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
	[ -n "$want" ] || { fail "could not read the checksum of $part"; unpublish; return 1; }
	if ! ln "$part" "$final" 2>/dev/null; then fail "could not publish $final (it exists already, or the link failed)"; unpublish; return 1; fi
	MADE_FINAL=yes
	rm -f "$part"
	if [ ! -s "$final" ] || [ -e "$part" ]; then fail "$final is not in place after publishing"; unpublish; return 1; fi
	if [ -n "$owner" ] && ! chown "$owner" "$final"; then fail "could not give $final to the API user"; unpublish; return 1; fi
	if ! checksum "$final" "$want"; then fail "could not write the checksum of $final"; unpublish; return 1; fi
	if ! verify "$final"; then unpublish; return 1; fi
	return 0
}

# tmpfor FINAL: a new temporary file for FINAL, owned by this operation (unique name), in the same
# folder so the hard link stays on one file system.
tmpfor() { mktemp "$1.tmp.XXXXXX"; }

# custom NAME: writes /backups/NAME through its own temporary file, checks it, then gives it to the API user.
custom() {
	out="$B/$1"
	[ ! -e "$out" ] || { fail "$out already exists"; return 1; }
	part=$(tmpfor "$out") || { fail "cannot make a temporary file for $out"; return 1; }
	if ! pg_dump -Fc --no-owner -f "$part" 2>"$part.err"; then
		fail "pg_dump: $(head -c 400 "$part.err")"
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
	[ ! -e "$out" ] || { fail "$out already exists"; return 1; }
	part=$(tmpfor "$out") || { fail "cannot make a temporary file for $out"; return 1; }
	rm -f "$part.rc"
	{ pg_dump -Fp --no-owner || echo "$?" > "$part.rc"; } | gzip -6 > "$part"
	if [ -e "$part.rc" ] || [ ! -s "$part" ]; then
		fail "plain pg_dump failed"
		rm -f "$part" "$part.rc"
		return 1
	fi
	if ! verify "$part" "$out"; then rm -f "$part"; return 1; fi
	publish "$part" "$out" || return 1
	log "written and checked: $out ($(du -h "$out" | cut -f1))"
}

protected() { [ -f /state/protected-backups ] && grep -qxF "$1" /state/protected-backups; }

# prune DIR PATTERN DAYS: deletes files older than DAYS days, but never the newest 3 and never a
# protected one. Stale .part files from a killed dump go after a day.
prune_kind() {
	dir=$1 pattern=$2 days=$3
	keep=$(find "$dir" -maxdepth 1 -type f -name "$pattern" -exec ls -1t {} + 2>/dev/null | head -n 3)
	find "$dir" -maxdepth 1 -type f -name "$pattern" -mtime +"$days" | while read -r f; do
		name=$(basename "$f")
		case "
$keep
" in *"
$f
"*) continue ;; esac
		if protected "$name"; then log "kept (protected): $name"; continue; fi
		rm -f "$f" "$B/meta/$name.sha256"
		log "removed after $days days: $name"
	done
}
prune() {
	# While a deploy failure is open (or the state folder cannot be read), nothing is pruned: the
	# backups it may need stay even if writing state/protected-backups failed.
	if [ ! -r /state ] || [ ! -x /state ] || [ -e /state/FAILED ] || [ -e /state/IN_PROGRESS ]; then
		log "pruning paused: a deploy failure is open or the state folder cannot be read"
		return 0
	fi
	# The protection list must be readable as a plain file whenever it exists (Correction Round 8): a
	# folder, a link or an unreadable file in its place would make every file look unprotected.
	pl=/state/protected-backups
	if { [ -e "$pl" ] || [ -L "$pl" ]; } && { [ -L "$pl" ] || [ ! -f "$pl" ] || [ ! -r "$pl" ] || ! cat "$pl" >/dev/null 2>&1; }; then
		log "pruning paused: $pl cannot be read as a list"
		return 0
	fi
	if [ -L /state/FAILED ] || [ -L /state/IN_PROGRESS ]; then
		log "pruning paused: a deploy marker is a link"
		return 0
	fi
	prune_kind "$B" 'spj-[0-9]*.dump' "${BACKUP_KEEP_DAYS:-14}"
	prune_kind "$B" 'spj-predeploy-*.dump' "${PRERELEASE_KEEP_DAYS:-30}"
	prune_kind "$B" 'before-release-*.dump' "${PRERELEASE_KEEP_DAYS:-30}"
	prune_kind "$B/plain" 'spj-*.sql.gz' "${PLAIN_KEEP_DAYS:-14}"
	find "$B" "$B/plain" -maxdepth 1 -type f \( -name '*.part' -o -name '*.tmp.??????' \) -mtime +0 -delete
	find "$B/meta" -maxdepth 1 -type f -name '.*.sha256.??????' -mtime +0 -delete
	log "disk: $(free_mb) MB free in $B"
}

stamp() { date +%Y-%m-%d_%H%M%S; }
# free_name DIR BASE EXT: BASE.EXT, or BASE-2.EXT ... BASE-9.EXT when taken (two operations in one
# second). Called under the lock, so no other operation of this script takes the same name meanwhile.
free_name() {
	for sfx in "" -2 -3 -4 -5 -6 -7 -8 -9; do
		[ -e "$1/$2$sfx.$3" ] || { echo "$2$sfx.$3"; return 0; }
	done
	fail "no free name for $2.$3"; return 1
}
# locked CMD...: one backup operation at a time (daily, now, predeploy, prune); waits up to
# BACKUP_LOCK_WAIT seconds (default 3600) for another one to finish.
locked() {
	( w=0
	  # BusyBox flock has no wait time: try every 2 seconds.
	  until flock -n 8; do
		w=$((w + 2)); [ "$w" -le "${BACKUP_LOCK_WAIT:-3600}" ] || { fail "another backup operation is still running"; exit 1; }
		sleep 2
	  done
	  "$@" ) 8>"$B/meta/.lock"
}

daily() {
	space_ok || return 1
	s=$(stamp)
	n=$(free_name "$B" "spj-$s" dump) || return 1
	custom "$n" || return 1
	pn=$(free_name "$B/plain" "${n%.dump}" sql.gz) || return 1
	plain "$pn" || return 1
	# The success marker (the service's health check reads it) only after both are published.
	if ! { date > "$B/meta/last-daily-ok.tmp" && mv -f "$B/meta/last-daily-ok.tmp" "$B/meta/last-daily-ok" && [ -f "$B/meta/last-daily-ok" ] && [ -s "$B/meta/last-daily-ok" ]; }; then
		fail "could not write the daily success marker"; rm -f "$B/meta/last-daily-ok.tmp"; return 1
	fi
	prune || fail "pruning after the daily backup failed (the backup itself is in place)"
}
# daily_run: a daily backup that did not complete is recorded (meta/last-daily-failed), so the
# health check reports it until a later daily backup succeeds.
daily_run() {
	locked daily && return 0
	{ date > "$B/meta/last-daily-failed.tmp" && mv -f "$B/meta/last-daily-failed.tmp" "$B/meta/last-daily-failed"; } 2>/dev/null ||
		fail "could not record the failed daily backup"
	return 1
}

case "${1:-}" in
	now) daily_run; exit $? ;;
	predeploy)
		sha=${2:-}
		case "$sha" in *[!0-9a-f]* | "") fail "predeploy needs the commit (hex)"; exit 2 ;; esac
		predeploy() {
			space_ok || return 1
			name=$(free_name "$B" "spj-predeploy-$(stamp)-$(printf '%.12s' "$sha")" dump) || return 1
			custom "$name" || return 1
			# Printed only for a dump that is in place, owned, checksummed and verified.
			[ -s "$B/$name" ] && verify "$B/$name" || { fail "$name is not published"; return 1; }
			echo "BACKUP=$name"
		}
		locked predeploy; exit $? ;;
	prune) locked prune; exit $? ;;
	verify) verify "${2:?file}" && log "ok: $2"; exit $? ;;
	"") ;;
	*) echo "usage: backup.sh [now | predeploy SHA | prune | verify FILE | health]" >&2; exit 2 ;;
esac

log "daily backups at ${BACKUP_TIME:-02:30} (custom + plain SQL), keeping ${BACKUP_KEEP_DAYS:-14} days; pre-release ${PRERELEASE_KEEP_DAYS:-30} days"
while true; do
	if [ "$(date +%H:%M)" = "${BACKUP_TIME:-02:30}" ]; then
		daily_run || true
		sleep 61
	fi
	sleep 20
done
