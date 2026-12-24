#!/usr/bin/env bash
# Focused check that production backup failures match the support collector contract.
# Uses a throwaway PostgreSQL 17 and the real deploy/production/backup.sh. Synthetic data only.
# The previous human line must not match the collector pattern. The corrected marker must be one
# line, with source and stage only, and a successful backup must emit none.
# SUPPORT_BIN, when set, is the #45 API binary: its -support mode is the collector and its stderr
# is the designated test receiver.
set -uo pipefail
repo=$(git rev-parse --show-toplevel)
script=${BACKUP_SCRIPT:-$repo/deploy/production/backup.sh}
id=spjba$(od -An -N4 -tx4 /dev/urandom | tr -d ' \n')
T=$(mktemp -d /tmp/spj-ba-XXXXXX)
pass=0 failn=0
ok() { pass=$((pass + 1)); echo "PASS: $1"; }
bad() { failn=$((failn + 1)); echo "FAIL: $1"; }
check() { local _cn=$1; shift; if "$@"; then ok "$_cn"; else bad "$_cn"; fi; }
# backup.sh checks BACKUP_TIME once, then sleeps 20s. If the minute changes between
# reading the clock and that first check, the scheduled run waits until the next day
# and the 40s poll sees no marker. Sample the clock only while enough of the minute remains.
sched_time() {
	local sec
	while true; do
		sec=$(docker run --rm -e TZ=Asia/Kolkata postgres:17-alpine date +%S)
		sec=${sec#0}
		[ -n "$sec" ] || sec=0
		if [ "$sec" -le 25 ]; then
			docker run --rm -e TZ=Asia/Kolkata postgres:17-alpine date +%H:%M
			return
		fi
		sleep 2
	done
}
cleanup() { docker rm -f "$id-db" "$id-sched" >/dev/null 2>&1; docker network rm "$id" >/dev/null 2>&1; docker run --rm -v "$T:/t" postgres:17-alpine rm -rf /t/b /t/bdir /t/state >/dev/null 2>&1; rm -rf "$T"; }
trap cleanup EXIT

marker='^time=[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z level=ERROR msg=backup_failed source=(scheduled|manual) stage=(directory|dump|ownership|publish|retention)$'
old='2026-12-23 02:30:00 IST backup FAILED: pg_dump: connection failed'
check "previous production failure line is not a collector marker" bash -c "! printf '%s\n' \"$old\" | grep -Eq '$marker'"

docker info >/dev/null 2>&1 || { echo "no Docker engine"; exit 1; }
docker network create "$id" >/dev/null
docker run -d --name "$id-db" --network "$id" -e POSTGRES_USER=spj -e POSTGRES_PASSWORD=pw -e POSTGRES_DB=spj postgres:17-alpine >/dev/null
for _ in $(seq 1 30); do docker exec "$id-db" pg_isready -U spj -d spj >/dev/null 2>&1 && break; sleep 1; done
sleep 2
docker exec "$id-db" psql -q -U spj -d spj -c "CREATE TABLE goose_db_version (id serial, version_id bigint, is_applied bool); INSERT INTO goose_db_version (version_id, is_applied) VALUES (1, true); CREATE TABLE t (a int); INSERT INTO t VALUES (1)" >/dev/null

mkdir -p "$T/fault" "$T/b"
cat > "$T/fault/pg_dump" << 'SH'
#!/bin/sh
if [ "${FAULT:-}" = pg_dump ]; then
	echo "pg_dump: connection failed for private-user" >&2
	exit 1
fi
PATH=${PATH#/fault:} exec pg_dump "$@"
SH
cat > "$T/fault/sha256sum" << 'SH'
#!/bin/sh
# A named file is the published dump. Report a different digest so checksum and publish both fail.
if [ "${FAULT:-}" = sha256sum ] && [ -n "${1:-}" ]; then
	echo "0000000000000000000000000000000000000000000000000000000000000000  $1"
	exit 0
fi
PATH=${PATH#/fault:} exec sha256sum "$@"
SH
chmod +x "$T/fault/pg_dump" "$T/fault/sha256sum"

run() {
	local fault=$1; shift
	docker run --rm -v "$T:/t" postgres:17-alpine sh -c 'rm -rf /t/b; mkdir -p /t/b' >/dev/null
	docker run --rm --network "$id" -e PGHOST="$id-db" -e PGUSER=spj -e PGPASSWORD=pw -e PGDATABASE=spj \
		-e BACKUP_MIN_FREE_MB=1 -e TZ=Asia/Kolkata -e FAULT="$fault" -v "$T/b:/backups" -v "$script:/backup.sh:ro" -v "$T/fault:/fault:ro" \
		postgres:17-alpine sh -c 'if [ -n "$FAULT" ]; then export PATH=/fault:$PATH; fi; sh /backup.sh "$@"' sh "$@" > "$T/out" 2>&1
	echo $? > "$T/rc"
}
markers() { grep -Ec "$marker" "$T/out" || true; }
human() { grep -c 'backup FAILED:' "$T/out" || true; }

run pg_dump now
check "manual dump failure keeps the human line and emits one manual dump marker" bash -c "
	[ \$(cat $T/rc) != 0 ] && [ \"$(human)\" -ge 1 ] && [ \"$(markers)\" = 1 ] && grep -q 'source=manual stage=dump' $T/out && grep -q 'backup FAILED:' $T/out"
check "manual dump marker carries no path, password or dump text" bash -c "
	line=\$(grep -E '$marker' $T/out) && ! printf '%s\n' \"\$line\" | grep -Eq 'backups|private-user|pg_dump|pw|FAILED:'"

run "" now
check "successful manual backup emits no failure marker" bash -c "[ \$(cat $T/rc) = 0 ] && [ \"$(markers)\" = 0 ] && ! grep -q 'backup FAILED:' $T/out"

run sha256sum now
check "publish failure that calls fail twice still emits one marker" bash -c "
	[ \$(cat $T/rc) != 0 ] && [ \"$(human)\" -ge 2 ] && [ \"$(markers)\" = 1 ] && grep -q 'source=manual stage=publish' $T/out"

run "" predeploy not-a-sha
check "bad predeploy argument is a manual directory failure" bash -c "
	[ \$(cat $T/rc) != 0 ] && [ \"$(markers)\" = 1 ] && grep -q 'source=manual stage=directory' $T/out"

# Scheduled loop: BACKUP_TIME is the container clock. A dump fault must alert as scheduled.
bt=$(sched_time)
docker run --rm -v "$T:/t" postgres:17-alpine sh -c 'rm -rf /t/b; mkdir -p /t/b' >/dev/null
docker rm -f "$id-sched" >/dev/null 2>&1 || true
docker run -d --name "$id-sched" --network "$id" -e PGHOST="$id-db" -e PGUSER=spj -e PGPASSWORD=pw -e PGDATABASE=spj \
	-e BACKUP_MIN_FREE_MB=1 -e TZ=Asia/Kolkata -e BACKUP_TIME="$bt" -e FAULT=pg_dump -v "$T/b:/backups" -v "$script:/backup.sh:ro" -v "$T/fault:/fault:ro" \
	postgres:17-alpine sh -c 'export PATH=/fault:$PATH; sh /backup.sh' >/dev/null
for _ in $(seq 1 40); do
	docker logs "$id-sched" > "$T/sched" 2>&1 || true
	grep -q 'source=scheduled stage=dump' "$T/sched" && break
	sleep 1
done
docker rm -f "$id-sched" >/dev/null 2>&1 || true
check "scheduled dump failure emits one scheduled dump marker" bash -c "
	[ \"\$(grep -Ec '$marker' $T/sched || true)\" = 1 ] && grep -q 'source=scheduled stage=dump' $T/sched && grep -q 'backup FAILED:' $T/sched"

# Overlap on one shared volume: the scheduled dump holds the lock, the manual run clears its own
# dedup and then fails. Each operation must keep its own marker.
cat > "$T/fault/pg_dump" << 'SH'
#!/bin/sh
if [ "${FAULT:-}" = overlap ]; then
	if [ ! -f /backups/meta/dump-started ]; then
		echo started > /backups/meta/dump-started
		sleep 6
	fi
	echo "pg_dump: connection failed for private-user" >&2
	exit 1
fi
if [ "${FAULT:-}" = pg_dump ]; then
	echo "pg_dump: connection failed for private-user" >&2
	exit 1
fi
PATH=${PATH#/fault:} exec pg_dump "$@"
SH
chmod +x "$T/fault/pg_dump"
bt=$(sched_time)
docker run --rm -v "$T:/t" postgres:17-alpine sh -c 'rm -rf /t/b; mkdir -p /t/b' >/dev/null
docker rm -f "$id-sched" >/dev/null 2>&1 || true
docker run -d --name "$id-sched" --network "$id" -e PGHOST="$id-db" -e PGUSER=spj -e PGPASSWORD=pw -e PGDATABASE=spj \
	-e BACKUP_MIN_FREE_MB=1 -e TZ=Asia/Kolkata -e BACKUP_TIME="$bt" -e FAULT=overlap -v "$T/b:/backups" -v "$script:/backup.sh:ro" -v "$T/fault:/fault:ro" \
	postgres:17-alpine sh -c 'export PATH=/fault:$PATH; sh /backup.sh' >/dev/null
for _ in $(seq 1 30); do
	docker run --rm -v "$T/b:/b" postgres:17-alpine test -f /b/meta/dump-started && break
	sleep 1
done
docker run --rm --network "$id" -e PGHOST="$id-db" -e PGUSER=spj -e PGPASSWORD=pw -e PGDATABASE=spj \
	-e BACKUP_MIN_FREE_MB=1 -e BACKUP_LOCK_WAIT=20 -e TZ=Asia/Kolkata -e FAULT=overlap -v "$T/b:/backups" -v "$script:/backup.sh:ro" -v "$T/fault:/fault:ro" \
	postgres:17-alpine sh -c 'export PATH=/fault:$PATH; sh /backup.sh now' > "$T/manual" 2>&1 || true
sleep 1
docker logs "$id-sched" > "$T/sched" 2>&1 || true
docker rm -f "$id-sched" >/dev/null 2>&1 || true
check "overlapping scheduled and manual failures each emit their own marker" bash -c "
	[ \"\$(grep -Ec '$marker' $T/sched || true)\" = 1 ] && grep -q 'source=scheduled stage=dump' $T/sched &&
	[ \"\$(grep -Ec '$marker' $T/manual || true)\" = 1 ] && grep -q 'source=manual stage=dump' $T/manual"

docker run --rm -v "$T:/t" postgres:17-alpine sh -c 'rm -rf /t/bdir; echo x > /t/bdir'
docker run --rm -e BACKUP_MIN_FREE_MB=1 -e TZ=Asia/Kolkata -v "$T/bdir:/backups" -v "$script:/backup.sh:ro" \
	postgres:17-alpine sh /backup.sh now > "$T/dir" 2>&1 || true
check "directory creation failure emits one manual directory marker" bash -c "
	[ \"\$(grep -Ec '$marker' $T/dir || true)\" = 1 ] && grep -q 'source=manual stage=directory' $T/dir && grep -q 'backup FAILED:' $T/dir"

cat > "$T/fault/chown" << 'SH'
#!/bin/sh
if [ "${FAULT:-}" = chown ]; then case "$*" in */backups|*/backups/) echo "chown refused" >&2; exit 1 ;; esac; fi
PATH=${PATH#/fault:} exec chown "$@"
SH
chmod +x "$T/fault/chown"
docker run --rm -v "$T:/t" postgres:17-alpine sh -c 'rm -rf /t/b; mkdir -p /t/b' >/dev/null
docker run --rm -e BACKUP_MIN_FREE_MB=1 -e TZ=Asia/Kolkata -e FAULT=chown -v "$T/b:/backups" -v "$script:/backup.sh:ro" -v "$T/fault:/fault:ro" \
	postgres:17-alpine sh -c 'export PATH=/fault:$PATH; sh /backup.sh now' > "$T/own" 2>&1 || true
check "ownership failure before the backup starts emits one manual ownership marker" bash -c "
	[ \"\$(grep -Ec '$marker' $T/own || true)\" = 1 ] && grep -q 'source=manual stage=ownership' $T/own"

cat > "$T/fault/rm" << 'SH'
#!/bin/sh
if [ "${FAULT:-}" = rm ]; then case "$*" in *spj-2000-*) echo "rm refused" >&2; exit 1 ;; esac; fi
PATH=${PATH#/fault:} exec rm "$@"
SH
chmod +x "$T/fault/rm"
docker run --rm -v "$T:/t" postgres:17-alpine sh -c 'rm -rf /t/b /t/state; mkdir -p /t/b/meta /t/b/plain /t/state
	for i in 1 2 3 4 5; do f=/t/b/spj-2000-01-0${i}_023000.dump; echo x > $f; touch -d 2000-01-0$i $f; done'
docker run --rm --network "$id" -e PGHOST="$id-db" -e PGUSER=spj -e PGPASSWORD=pw -e PGDATABASE=spj \
	-e BACKUP_MIN_FREE_MB=1 -e TZ=Asia/Kolkata -e FAULT=rm -v "$T/b:/backups" -v "$T/state:/state" -v "$script:/backup.sh:ro" -v "$T/fault:/fault:ro" \
	postgres:17-alpine sh -c 'export PATH=/fault:$PATH; sh /backup.sh prune' > "$T/prune" 2>&1 || true
check "retention delete failure emits one manual retention marker and no success log" bash -c "
	[ \"\$(grep -Ec '$marker' $T/prune || true)\" = 1 ] && grep -q 'source=manual stage=retention' $T/prune && ! grep -q 'backup: disk:' $T/prune"

docker run --rm -v "$T:/t" postgres:17-alpine sh -c 'rm -rf /t/b; mkdir -p /t/b' >/dev/null
docker run --rm --network "$id" -e PGHOST="$id-db" -e PGUSER=spj -e PGPASSWORD=pw -e PGDATABASE=spj \
	-e BACKUP_MIN_FREE_MB=1 -e TZ=Asia/Kolkata -v "$T/b:/backups" -v "$script:/backup.sh:ro" \
	postgres:17-alpine sh /backup.sh now > "$T/ok" 2>&1
kept=$(docker run --rm -v "$T/b:/b" postgres:17-alpine sh -c 'ls /b/spj-2*.dump | wc -l')
docker run --rm -v "$T:/t" postgres:17-alpine sh -c 'for i in 1 2 3 4 5; do f=/t/b/spj-2000-01-0${i}_023000.dump; echo x > $f; touch -d 2000-01-0$i $f; done'
docker run --rm --network "$id" -e PGHOST="$id-db" -e PGUSER=spj -e PGPASSWORD=pw -e PGDATABASE=spj \
	-e BACKUP_MIN_FREE_MB=1 -e TZ=Asia/Kolkata -e FAULT=rm -v "$T/b:/backups" -v "$T/state:/state" -v "$script:/backup.sh:ro" -v "$T/fault:/fault:ro" \
	postgres:17-alpine sh -c 'export PATH=/fault:$PATH; sh /backup.sh now' > "$T/dailyret" 2>&1 || true
still=$(docker run --rm -v "$T/b:/b" postgres:17-alpine sh -c 'ls /b/spj-2*.dump | wc -l')
check "daily retention failure keeps the published backup and emits one retention marker" bash -c "
	[ \"\$(grep -Ec '$marker' $T/dailyret || true)\" = 1 ] && grep -q 'source=manual stage=retention' $T/dailyret && [ \"$still\" -gt \"$kept\" ] && ! grep -q 'backup: disk:' $T/dailyret"

docker run --rm -v "$T:/t" postgres:17-alpine mkdir -p /t/state/FAILED
docker run --rm --network "$id" -e PGHOST="$id-db" -e PGUSER=spj -e PGPASSWORD=pw -e PGDATABASE=spj \
	-e BACKUP_MIN_FREE_MB=1 -e TZ=Asia/Kolkata -v "$T/b:/backups" -v "$T/state:/state" -v "$script:/backup.sh:ro" \
	postgres:17-alpine sh /backup.sh prune > "$T/pause" 2>&1 || true
check "intentional retention pause emits no failure marker" bash -c "
	grep -q 'pruning paused' $T/pause && [ \"\$(grep -Ec '$marker' $T/pause || true)\" = 0 ]"

if [ -n "${SUPPORT_BIN:-}" ]; then
	run pg_dump now
	printf '%s\n' "$old" > "$T/old.log"
	if "$SUPPORT_BIN" -support < "$T/old.log" > "$T/old.bundle" 2> "$T/old.recv"; then
		bad "previous format was accepted by the collector"
	else
		ok "previous format fails collector recognition"
	fi
	if "$SUPPORT_BIN" -support < "$T/out" > "$T/new.bundle" 2> "$T/new.recv" && grep -q '"kind":"backup_failed"' "$T/new.recv" && grep -q '"source":"manual"' "$T/new.recv" && grep -q '"stage":"dump"' "$T/new.recv" && ! grep -Eq 'private-user|/backups|pg_dump' "$T/new.recv"; then
		ok "corrected format reaches the designated test receiver"
	else
		bad "corrected format did not reach the designated test receiver"
	fi
	if "$SUPPORT_BIN" -support < "$T/manual" > "$T/ov.bundle" 2> "$T/ov.recv" && grep -q '"source":"manual"' "$T/ov.recv" && grep -q '"stage":"dump"' "$T/ov.recv" && "$SUPPORT_BIN" -support < "$T/prune" > "$T/rt.bundle" 2> "$T/rt.recv" && grep -q '"stage":"retention"' "$T/rt.recv"; then
		ok "overlap and retention markers reach the designated test receiver"
	else
		bad "overlap or retention marker did not reach the designated test receiver"
	fi
fi

echo
echo "== backup alert tests: $pass passed, $failn failed"
[ "$failn" = 0 ]
