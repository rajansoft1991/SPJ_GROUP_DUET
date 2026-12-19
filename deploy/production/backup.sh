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
mkdir -p "$B/plain" "$B/meta"
chown "$API_UID:$API_UID" "$B"
touch /tmp/backup-started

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

# A custom dump is good when pg_restore can read its whole table of contents and it has the schema
# history table; a plain dump when gzip reads it whole and it ends with pg_dump's closing line.
verify() {
	f=$1
	[ -s "$f" ] || { fail "$f is empty or missing"; return 1; }
	case "${f%.part}" in
		*.dump)
			toc=$(pg_restore --list "$f" 2>/dev/null) || { fail "$f cannot be read by pg_restore"; return 1; }
			printf '%s\n' "$toc" | grep 'TABLE DATA public goose_db_version' >/dev/null ||
				{ fail "$f has no schema history (goose_db_version)"; return 1; } ;;
		*.sql.gz)
			gzip -t "$f" 2>/dev/null || { fail "$f is not a complete gzip file"; return 1; }
			gzip -dc "$f" | tail -n 5 | grep 'PostgreSQL database dump complete' >/dev/null ||
				{ fail "$f does not end like a complete dump"; return 1; } ;;
		*) fail "$f: unknown kind"; return 1 ;;
	esac
	return 0
}

# Each step of publishing is checked on its own. These functions are called in "||" lists, where
# "set -e" does not apply, so nothing here may rely on it (Correction Round 5: a failed mv used to
# end with exit 0, "BACKUP=" printed and no dump).
# checksum FILE: writes meta/FILE.sha256 through a temporary file and checks what was written.
checksum() {
	n=$(basename "$1")
	sum=$(cd "$(dirname "$1")" && sha256sum "$n") || return 1
	case "$sum" in [0-9a-f]*"  $n") ;; *) return 1 ;; esac
	printf '%s\n' "$sum" > "$B/meta/$n.sha256.tmp" || return 1
	mv -f "$B/meta/$n.sha256.tmp" "$B/meta/$n.sha256" || return 1
	[ "$(cat "$B/meta/$n.sha256" 2>/dev/null)" = "$sum" ]
}

# publish PART FINAL [OWNER]: puts a checked .part file in place, gives it to OWNER, writes its
# checksum and checks the final file again. On any failure the final file and its checksum are
# removed, so nothing half-published remains, and it returns 1.
publish() {
	part=$1 final=$2 owner=${3:-}
	unpublish() { rm -f "$final" "$part" "$B/meta/$(basename "$final").sha256" "$B/meta/$(basename "$final").sha256.tmp"; }
	if ! mv "$part" "$final"; then fail "could not move $part to $final"; unpublish; return 1; fi
	if [ ! -s "$final" ] || [ -e "$part" ]; then fail "$final is not in place after the move"; unpublish; return 1; fi
	if [ -n "$owner" ] && ! chown "$owner" "$final"; then fail "could not give $final to the API user"; unpublish; return 1; fi
	if ! checksum "$final"; then fail "could not write the checksum of $final"; unpublish; return 1; fi
	if ! verify "$final"; then unpublish; return 1; fi
	return 0
}

# custom NAME: writes /backups/NAME through a .part file, checks it, then gives it to the API user.
custom() {
	out="$B/$1"
	[ ! -e "$out" ] || { fail "$out already exists"; return 1; }
	if ! pg_dump -Fc --no-owner -f "$out.part" 2>"$out.err"; then
		fail "pg_dump: $(head -c 400 "$out.err")"
		rm -f "$out.part" "$out.err"
		return 1
	fi
	rm -f "$out.err"
	if ! verify "$out.part"; then rm -f "$out.part"; return 1; fi
	publish "$out.part" "$out" "$API_UID:$API_UID" || return 1
	log "written and checked: $out ($(du -h "$out" | cut -f1))"
}

plain() {
	out="$B/plain/$1"
	[ ! -e "$out" ] || { fail "$out already exists"; return 1; }
	rm -f "$out.rc"
	{ pg_dump -Fp --no-owner || echo "$?" > "$out.rc"; } | gzip -6 > "$out.part"
	if [ -e "$out.rc" ] || [ ! -s "$out.part" ]; then
		fail "plain pg_dump failed"
		rm -f "$out.part" "$out.rc"
		return 1
	fi
	if ! verify "$out.part"; then rm -f "$out.part"; return 1; fi
	publish "$out.part" "$out" || return 1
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
	prune_kind "$B" 'spj-[0-9]*.dump' "${BACKUP_KEEP_DAYS:-14}"
	prune_kind "$B" 'spj-predeploy-*.dump' "${PRERELEASE_KEEP_DAYS:-30}"
	prune_kind "$B" 'before-release-*.dump' "${PRERELEASE_KEEP_DAYS:-30}"
	prune_kind "$B/plain" 'spj-*.sql.gz' "${PLAIN_KEEP_DAYS:-14}"
	find "$B" "$B/plain" -maxdepth 1 -type f -name '*.part' -mtime +0 -delete
	log "disk: $(free_mb) MB free in $B"
}

stamp() { date +%Y-%m-%d_%H%M%S; }

daily() {
	space_ok || return 1
	s=$(stamp)
	custom "spj-$s.dump" || return 1
	plain "spj-$s.sql.gz" || return 1
	# The success marker (the service's health check reads it) only after both are published.
	if ! { date > "$B/meta/last-daily-ok.tmp" && mv -f "$B/meta/last-daily-ok.tmp" "$B/meta/last-daily-ok" && [ -f "$B/meta/last-daily-ok" ] && [ -s "$B/meta/last-daily-ok" ]; }; then
		fail "could not write the daily success marker"; rm -f "$B/meta/last-daily-ok.tmp"; return 1
	fi
	prune
}

case "${1:-}" in
	now) daily; exit $? ;;
	predeploy)
		sha=${2:-}
		case "$sha" in *[!0-9a-f]* | "") fail "predeploy needs the commit (hex)"; exit 2 ;; esac
		space_ok || exit 1
		name="spj-predeploy-$(stamp)-$(printf '%.12s' "$sha").dump"
		custom "$name" || exit 1
		# Printed only for a dump that is in place, owned, checksummed and verified.
		[ -s "$B/$name" ] && verify "$B/$name" || { fail "$name is not published"; exit 1; }
		echo "BACKUP=$name"
		exit 0 ;;
	prune) prune; exit 0 ;;
	verify) verify "${2:?file}" && log "ok: $2"; exit $? ;;
	"") ;;
	*) echo "usage: backup.sh [now | predeploy SHA | prune | verify FILE]" >&2; exit 2 ;;
esac

log "daily backups at ${BACKUP_TIME:-02:30} (custom + plain SQL), keeping ${BACKUP_KEEP_DAYS:-14} days; pre-release ${PRERELEASE_KEEP_DAYS:-30} days"
while true; do
	if [ "$(date +%H:%M)" = "${BACKUP_TIME:-02:30}" ]; then
		daily || true
		sleep 61
	fi
	sleep 20
done
