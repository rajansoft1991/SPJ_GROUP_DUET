#!/bin/sh
# Daily database backup for SPJ_GROUP_DUET, run by the backup service in docker-compose.yml.
# Writes deploy/backups/spj-YYYY-MM-DD_HHMM.dump at BACKUP_TIME (India time) and deletes
# dumps older than BACKUP_KEEP_DAYS. Run "docker compose exec backup /bin/sh /backup.sh now"
# for a backup straight away.
set -eu
umask 077
# The api service (user 10001) lists, downloads and restores these files on the Database Backup screen.
API_UID=10001
source=scheduled
if [ "${1:-}" = now ]; then source=manual; fi

# Only fixed tokens and UTC time enter the support stream. Keep pg_dump stderr private.
failure() {
	# Start a fresh line even if a tool did not terminate its diagnostic.
	printf '\ntime=%s level=ERROR msg=backup_failed source=%s stage=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$source" "$1" >&2
	return 1
}
chown "$API_UID:$API_UID" /backups || { failure directory; exit 1; }

# Only this invocation owns the mktemp name. Never sweep a shared backup folder.
part=
dump_pid=
cleanup_part() {
	[ -n "$part" ] || return 0
	rm -f "$part" || return 1
	part=
}

stop_backup() {
	trap '' HUP INT TERM
	if [ -n "$dump_pid" ]; then
		kill -TERM "$dump_pid" 2>/dev/null || :
		wait "$dump_pid" 2>/dev/null || :
		failure dump || :
	fi
	exit "$1"
}
trap 'cleanup_part' 0
trap 'stop_backup 129' HUP
trap 'stop_backup 130' INT
trap 'stop_backup 143' TERM

# A same-directory hard link publishes a complete file atomically without
# overwriting a concurrent run. The first writer keeps the familiar name.
publish() {
	if [ ! -e "$file" ] && [ ! -L "$file" ] && ln "$part" "$file" 2>/dev/null; then
		return 0
	fi
	[ -f "$file" ] || return 1
	file="${file%.dump}-${part##*.}.dump"
	[ ! -e "$file" ] && [ ! -L "$file" ] && ln "$part" "$file"
}

dump() {
	stamp=$(date +%Y-%m-%d_%H%M) || { failure directory; return 1; }
	file="/backups/spj-$stamp.dump"
	# Each run owns a distinct temporary path outside the *.dump inventory.
	part=$(mktemp "/backups/.spj-$stamp.part.XXXXXX") || { failure directory; return 1; }
	# The scheduler calls dump in a conditional, so set -e alone cannot guard these steps.
	# Waiting on an asynchronous child lets sh handle signals sent to the shell alone.
	pg_dump -Fc -f "$part" &
	dump_pid=$!
	status=0
	wait "$dump_pid" || status=$?
	dump_pid=
	if [ "$status" -ne 0 ]; then
		cleanup_part || :
		failure dump
		return 1
	fi
	if ! chown "$API_UID:$API_UID" "$part"; then
		cleanup_part || :
		failure ownership
		return 1
	fi
	if ! publish; then
		cleanup_part || :
		failure publish
		return 1
	fi
	cleanup_part || { failure publish; return 1; }
	echo "backup written: $file ($(du -h "$file" | cut -f1))"
	if ! find /backups -name 'spj-*.dump' -mtime +"${BACKUP_KEEP_DAYS:-14}" -delete; then
		failure retention
		return 1
	fi
}

if [ "$source" = manual ]; then
	dump
	exit $?
fi

echo "backups run daily at ${BACKUP_TIME:-02:30}, keeping ${BACKUP_KEEP_DAYS:-14} days"
while true; do
	if [ "$(date +%H:%M)" = "${BACKUP_TIME:-02:30}" ]; then
		dump || true
		sleep 61
	fi
	sleep 20
done
