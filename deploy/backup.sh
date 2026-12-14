#!/bin/sh
# Daily database backup for SPJ_GROUP_DUET, run by the backup service in docker-compose.yml.
# Writes deploy/backups/spj-YYYY-MM-DD_HHMM.dump at BACKUP_TIME (India time) and deletes
# dumps older than BACKUP_KEEP_DAYS. Run "docker compose exec backup /bin/sh /backup.sh now"
# for a backup straight away.
set -eu
umask 077
# The api service (user 10001) lists, downloads and restores these files on the Database Backup screen.
API_UID=10001
chown "$API_UID:$API_UID" /backups

dump() {
	file="/backups/spj-$(date +%Y-%m-%d_%H%M).dump"
	if pg_dump -Fc -f "$file.part"; then
		mv "$file.part" "$file"
		chown "$API_UID:$API_UID" "$file"
		echo "backup written: $file ($(du -h "$file" | cut -f1))"
	else
		rm -f "$file.part"
		echo "backup FAILED at $(date)" >&2
		return 1
	fi
	find /backups -name 'spj-*.dump' -mtime +"${BACKUP_KEEP_DAYS:-14}" -delete
}

if [ "${1:-}" = "now" ]; then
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
