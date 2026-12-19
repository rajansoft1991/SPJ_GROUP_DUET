#!/usr/bin/env bash
# Publishing tests for deploy/production/backup.sh (INFRA-01, Correction Round 5), against a real
# PostgreSQL 17 in throwaway containers with their own network (prefix spjbt<random>; nothing else
# is touched). Each publishing step is made to fail on its own through stand-in commands placed
# first in PATH inside the backup container:
#   mv         the final move of the dump fails
#   mv-noop    the move reports success but moves nothing
#   chown      giving the file to the API user fails
#   sha256sum  the checksum cannot be computed
#   sum-empty  the checksum command prints nothing
#   marker     (daily) the success marker cannot be written
# A failure must end with a non-zero exit, no "BACKUP=" line, no published dump and no checksum; a
# daily run must leave the success marker as it was. Usage: deploy/production/tests/backup-tests.sh
#   BACKUP_SCRIPT=/path/to/backup.sh to test another copy (the reproduction of the old behaviour).
set -uo pipefail
repo=$(git rev-parse --show-toplevel)
script=${BACKUP_SCRIPT:-$repo/deploy/production/backup.sh}
id=spjbt$(od -An -N4 -tx4 /dev/urandom | tr -d ' \n')
T=$(mktemp -d /tmp/spj-bt-XXXXXX)
pass=0 failn=0
ok() { pass=$((pass + 1)); echo "PASS: $1"; }
bad() { failn=$((failn + 1)); echo "FAIL: $1"; }
check() { local _cn=$1; shift; if "$@"; then ok "$_cn"; else bad "$_cn"; fi; }
cleanup() { docker rm -f "$id-db" >/dev/null 2>&1; docker network rm "$id" >/dev/null 2>&1; docker run --rm -v "$T:/t" postgres:17-alpine rm -rf /t/b >/dev/null 2>&1; rm -rf "$T"; }
trap cleanup EXIT

mkdir -p "$T/fault"
for c in mv chown sha256sum; do
	cat > "$T/fault/$c" <<SH
#!/bin/sh
case "\${FAULT:-}" in
	$c) case "\$*" in *.dump* | *.sql.gz*) echo "fault: $c refused" >&2; exit 1 ;; esac ;;
	mv-noop) [ "$c" = mv ] && case "\$*" in *.part*) exit 0 ;; esac ;;
	sum-empty) [ "$c" = sha256sum ] && exit 0 ;;
esac
PATH=\${PATH#/fault:} exec $c "\$@"
SH
	chmod +x "$T/fault/$c"
done

docker network create "$id" >/dev/null
docker run -d --name "$id-db" --network "$id" -e POSTGRES_USER=spj -e POSTGRES_PASSWORD=pw -e POSTGRES_DB=spj postgres:17-alpine >/dev/null
for _ in $(seq 60); do docker exec "$id-db" pg_isready -U spj -d spj >/dev/null 2>&1 && break; sleep 1; done
sleep 2
docker exec "$id-db" psql -q -U spj -d spj -c "CREATE TABLE goose_db_version (id serial, version_id bigint, is_applied bool); INSERT INTO goose_db_version (version_id, is_applied) VALUES (1, true); CREATE TABLE t (a int); INSERT INTO t SELECT generate_series(1, 100)" >/dev/null

# run FAULT ARGS...: the backup script in a fresh container on a fresh /backups (unless KEEP=1).
run() {
	local f=$1; shift
	[ "${KEEP:-}" = 1 ] || docker run --rm -v "$T:/t" postgres:17-alpine sh -c 'rm -rf /t/b; mkdir -p /t/b' >/dev/null
	docker run --rm --network "$id" -e PGHOST="$id-db" -e PGUSER=spj -e PGPASSWORD=pw -e PGDATABASE=spj \
		-e BACKUP_MIN_FREE_MB=1 -e TZ=Asia/Kolkata -e FAULT="$f" -v "$T/b:/backups" -v "$script:/backup.sh:ro" -v "$T/fault:/fault:ro" \
		postgres:17-alpine sh -c 'export PATH=/fault:$PATH; sh /backup.sh "$@"' sh "$@" > "$T/out" 2>&1
	echo $? > "$T/rc"
}
in_b() { docker run --rm -v "$T/b:/b" postgres:17-alpine sh -c "$1" 2>/dev/null; }
published() { in_b 'ls /b/spj-predeploy-*.dump /b/spj-2*.dump /b/plain/*.sql.gz 2>/dev/null | wc -l'; }
sums() { in_b 'ls /b/meta/*.sha256 2>/dev/null | wc -l'; }

docker info >/dev/null 2>&1 || { echo "no Docker engine"; exit 1; }
run "" predeploy abcdef1234567890
got=$(in_b 'ls /b/spj-predeploy-*.dump | wc -l; stat -c %u /b/spj-predeploy-*.dump; cd /b && sha256sum -c meta/*.sha256 >/dev/null && echo sumok' | tr '\n' ' ')
check "no fault: predeploy exit 0, BACKUP= line, one dump, owned by the API user, checksum valid" \
	bash -c "[ \$(cat $T/rc) = 0 ] && grep -q '^BACKUP=spj-predeploy-' $T/out && [ '$got' = '1 10001 sumok ' ]"
for f in mv mv-noop chown sha256sum sum-empty; do
	run "$f" predeploy abcdef1234567890
	echo "  ($f: exit $(cat "$T/rc"), $(grep -c '^BACKUP=' "$T/out") BACKUP= line, $(published) dump(s) published)"
	check "fault $f: predeploy fails (exit != 0), no BACKUP= line, nothing published, no checksum" bash -c "
		[ \$(cat $T/rc) != 0 ] && grep -q 'backup FAILED' $T/out && ! grep -q '^BACKUP=' $T/out && [ \"$(published)\" = 0 ] && [ \"$(sums)\" = 0 ]"
done
run "" now
check "no fault: daily exit 0, custom + plain published, success marker written" bash -c "[ \$(cat $T/rc) = 0 ] && [ \"$(published)\" = 2 ] && [ -n \"$(in_b 'cat /b/meta/last-daily-ok')\" ]"
for f in mv mv-noop chown sha256sum sum-empty; do
	run "$f" now
	check "fault $f: daily fails, no success marker" bash -c "[ \$(cat $T/rc) != 0 ] && grep -q 'backup FAILED' $T/out && [ -z \"$(in_b 'cat /b/meta/last-daily-ok 2>/dev/null')\" ]"
done
docker run --rm -v "$T:/t" postgres:17-alpine sh -c 'rm -rf /t/b; mkdir -p /t/b/meta/last-daily-ok' >/dev/null
KEEP=1 run "" now
check "fault marker: daily fails when the success marker cannot be written" bash -c "[ \$(cat $T/rc) != 0 ] && grep -q 'backup FAILED' $T/out"

echo
echo "== backup publishing tests: $pass passed, $failn failed"
[ "$failn" = 0 ]
