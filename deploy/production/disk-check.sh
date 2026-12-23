#!/bin/sh
# Disk usage check for the SPJ_GROUP_DUET server (INFRA-01). Exit 1 and a WARNING line in
# /var/log/spj-group-duet/disk.log (and the systemd journal) when a watched filesystem is above
# SPJ_DISK_MAX_PCT (80) percent full or has less than SPJ_DISK_MIN_GB (10) GB free. Read-only.
SPJ_VAR=${SPJ_VAR:-/var/lib/spj-group-duet}
LOG=${SPJ_LOG_DIR:-/var/log/spj-group-duet}/disk.log
max=${SPJ_DISK_MAX_PCT:-80}
min=${SPJ_DISK_MIN_GB:-10}
rc=0
for d in / /var/lib/docker "$SPJ_VAR/backups"; do
	[ -e "$d" ] || continue
	# shellcheck disable=SC2046 # three plain words on purpose
	set -- $(df -Pk "$d" | awk 'NR==2 {gsub("%","",$5); print $5, int($4/1048576), $6}')
	if [ "$1" -gt "$max" ] || [ "$2" -lt "$min" ]; then
		msg="$(date -u +%Y-%m-%dT%H:%M:%SZ) WARNING $3 is $1% full, $2 GB free (watched: $d)"
		rc=1
	else
		msg="$(date -u +%Y-%m-%dT%H:%M:%SZ) ok $3 $1% full, $2 GB free"
	fi
	echo "$msg"
	echo "$msg" >> "$LOG" 2>/dev/null || true
done
exit $rc
