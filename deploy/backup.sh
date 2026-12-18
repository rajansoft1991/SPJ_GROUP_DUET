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
	printf 'time=%s level=ERROR msg=backup_failed source=%s stage=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$source" "$1" >&2
	return 1
}
chown "$API_UID:$API_UID" /backups || { failure directory; exit 1; }

dump() {
	file="/backups/spj-$(date +%Y-%m-%d_%H%M).dump"
	# The scheduler calls dump in a conditional, so set -e alone cannot guard these steps.
	if ! pg_dump -Fc -f "$file.part"; then
		rm -f "$file.part" || :
		failure dump
		return 1
	fi
	if ! chown "$API_UID:$API_UID" "$file.part"; then
		rm -f "$file.part" || :
		failure ownership
		return 1
	fi
	if ! mv "$file.part" "$file"; then
		rm -f "$file.part" || :
		failure publish
		return 1
	fi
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
