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
# and (Correction Round 8) verify refuses a truncated dump, a changed byte, a wrong or missing checksum.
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
# Correction Round 8: publishing links the temporary file into place (ln), so the "mv" faults apply
# to that step too; date gives a fixed time (two operations in the same second); pg_dump can be slowed.
cat > "$T/fault/ln" <<'SH'
#!/bin/sh
case "${FAULT:-}" in
	mv) case "$*" in *.dump* | *.sql.gz*) echo "fault: ln refused" >&2; exit 1 ;; esac ;;
	mv-noop) case "$*" in *.tmp.*) exit 0 ;; esac ;;
esac
PATH=${PATH#/fault:} exec ln "$@"
SH
cat > "$T/fault/date" <<'SH'
#!/bin/sh
[ -n "${FIXED_STAMP:-}" ] && [ "$*" = "+%Y-%m-%d_%H%M%S" ] && { echo "$FIXED_STAMP"; exit 0; }
PATH=${PATH#/fault:} exec date "$@"
SH
cat > "$T/fault/pg_dump" <<'SH'
#!/bin/sh
[ -z "${SLOW_DUMP:-}" ] || sleep "$SLOW_DUMP"
PATH=${PATH#/fault:} exec pg_dump "$@"
SH
chmod +x "$T/fault/ln" "$T/fault/date" "$T/fault/pg_dump"

docker network create "$id" >/dev/null
docker run -d --name "$id-db" --network "$id" -e POSTGRES_USER=spj -e POSTGRES_PASSWORD=pw -e POSTGRES_DB=spj postgres:17-alpine >/dev/null
for _ in $(seq 60); do docker exec "$id-db" pg_isready -U spj -d spj >/dev/null 2>&1 && break; sleep 1; done
sleep 2
docker exec "$id-db" psql -q -U spj -d spj -c "CREATE TABLE goose_db_version (id serial, version_id bigint, is_applied bool); INSERT INTO goose_db_version (version_id, is_applied) VALUES (1, true); CREATE TABLE t (a int, m text); INSERT INTO t SELECT g, md5(g::text) FROM generate_series(1, 100000) g" >/dev/null

# run FAULT ARGS...: the backup script in a fresh container on a fresh /backups (unless KEEP=1).
run() {
	local f=$1; shift
	[ "${KEEP:-}" = 1 ] || docker run --rm -v "$T:/t" postgres:17-alpine sh -c 'rm -rf /t/b; mkdir -p /t/b' >/dev/null
	docker run --rm ${NAME:+--name "$NAME"} --network "$id" -e PGHOST="$id-db" -e PGUSER=spj -e PGPASSWORD=pw -e PGDATABASE=spj \
		-e BACKUP_MIN_FREE_MB=1 -e TZ=Asia/Kolkata -e FAULT="$f" -e FIXED_STAMP="${FIXED_STAMP:-}" -e SLOW_DUMP="${SLOW_DUMP:-}" -v "$T/b:/backups" -v "$script:/backup.sh:ro" -v "$T/fault:/fault:ro" ${STATE:+-v "$T/state:/state"} \
		postgres:17-alpine sh -c 'export PATH=/fault:$PATH; sh /backup.sh "$@"' sh "$@" > "${OUT:-$T/out}" 2>&1
	echo $? > "${OUT:-$T/out}.rc"
	[ -n "${OUT:-}" ] || cp "$T/out.rc" "$T/rc"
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

# Correction Round 8: "verify" (used by deploy.sh before a release and by spj-ops before a restore)
# reads the whole archive and checks the checksum, so a truncated or changed dump is refused.
damage() { # damage HOW: a fresh predeploy dump, damaged; prints nothing; verify's result in $T/rc
	run "" predeploy abcdef1234567890
	in_b "f=\$(ls /b/spj-predeploy-*.dump); n=\$(basename \$f); s=\$(stat -c %s \$f); $1" >/dev/null
	KEEP=1 run "" verify "/backups/$(in_b 'cd /b && ls spj-predeploy-*.dump' | head -n 1)"
}
damage 'head -c $((s / 2)) $f > /tmp/x && cat /tmp/x > $f'
check "verify refuses a dump cut to half its size (its table of contents still reads)" bash -c "[ \$(cat $T/rc) != 0 ] && grep -q 'backup FAILED' $T/out"
damage 'head -c $((s - 64)) $f > /tmp/x && cat /tmp/x > $f'
check "verify refuses a dump missing its last 64 bytes" bash -c "[ \$(cat $T/rc) != 0 ] && grep -q 'backup FAILED' $T/out"
damage 'printf "0000000000000000000000000000000000000000000000000000000000000000  %s\n" $n > /b/meta/$n.sha256'
check "verify refuses a dump whose checksum does not match" bash -c "[ \$(cat $T/rc) != 0 ] && grep -q 'backup FAILED' $T/out"
damage 'printf X | dd of=$f bs=1 seek=$((s / 2)) conv=notrunc 2>/dev/null'
check "verify refuses a dump with one byte changed in the middle" bash -c "[ \$(cat $T/rc) != 0 ] && grep -q 'backup FAILED' $T/out"
damage 'rm -f /b/meta/$n.sha256'
check "verify refuses a dump of this script whose checksum is missing" bash -c "[ \$(cat $T/rc) != 0 ] && grep -q 'backup FAILED' $T/out"
damage ':'
check "verify accepts the same dump undamaged" bash -c "[ \$(cat $T/rc) = 0 ]"

# Correction Round 8: pruning never takes a protection list it cannot read as "nothing protected".
old_pre() { in_b 'rm -rf /b/*; mkdir -p /b/meta; for i in 1 2 3 4 5 6; do f=/b/spj-predeploy-2000-01-0${i}_000000-aaaaaaaaaaaa.dump; echo x > $f; touch -d "2000-01-0$i 00:00" $f; done' >/dev/null; }
pre_count() { in_b 'ls /b/spj-predeploy-*.dump | wc -l'; }
mkdir -p "$T/state"
old_pre; KEEP=1 STATE=1 run "" prune
check "prune with a readable state folder and no list: old pre-deploy dumps beyond the newest 3 go (6 -> 3)" test "$(pre_count)" = 3
old_pre; mkdir -p "$T/state/protected-backups"; KEEP=1 STATE=1 run "" prune
check "prune when the protection list is a folder: paused, nothing removed" bash -c "[ \"$(pre_count)\" = 6 ] && grep -q 'pruning paused' $T/out"
rmdir "$T/state/protected-backups"; ln -s /nonexistent/list "$T/state/protected-backups"
old_pre; KEEP=1 STATE=1 run "" prune
check "prune when the protection list is a dangling link: paused, nothing removed" bash -c "[ \"$(pre_count)\" = 6 ] && grep -q 'pruning paused' $T/out"
rm -f "$T/state/protected-backups"
old_pre; printf 'not a backup name\n' > "$T/state/protected-backups"; KEEP=1 STATE=1 run "" prune
check "prune when the protection list holds a malformed name: paused, nothing removed" bash -c "[ \"$(pre_count)\" = 6 ] && grep -q 'pruning paused' $T/out"
rm -f "$T/state/protected-backups"
old_pre
printf 'spj-predeploy-2000-01-01_000000-aaaaaaaaaaaa.dump\n' > "$T/state/protect-obligation"
KEEP=1 STATE=1 run "" prune
check "prune while a protection obligation is open: paused, five expired copies stay" bash -c "[ \"$(pre_count)\" = 6 ] && grep -q 'protection obligation' $T/out"
rm -f "$T/state/protect-obligation"
old_pre
printf 'spj-predeploy-2000-01-02_000000-aaaaaaaaaaaa.dump\n' > "$T/state/protected-backups"
KEEP=1 STATE=1 run "" prune
check "five expired pre-deploy copies: newest 3 and the permanent protection stay, the others go" \
	bash -c "[ \"$(pre_count)\" = 4 ] && docker run --rm -v $T/b:/b postgres:17-alpine test -f /b/spj-predeploy-2000-01-02_000000-aaaaaaaaaaaa.dump"
rm -f "$T/state/protected-backups"

# Correction Round 8: concurrent and interrupted operations. Same-second names never collide, a failed
# operation never removes another one's backup or checksum, and an interrupted one publishes nothing.
in_b 'rm -rf /b/*' >/dev/null
OUT=$T/c1 FIXED_STAMP=2030-01-01_000000 KEEP=1 run "" predeploy abcdef1234567890 &
OUT=$T/c2 FIXED_STAMP=2030-01-01_000000 KEEP=1 run "" predeploy abcdef1234567890 &
wait
names=$(cat "$T/c1" "$T/c2" | sed -n 's/^BACKUP=//p' | sort -u | wc -l)
valid=$(in_b 'cd /b && ls spj-predeploy-2030-01-01_000000-*.dump | wc -l; sha256sum -c meta/spj-predeploy-2030-01-01_000000-*.sha256 >/dev/null && echo sumok' | tr '\n' ' ')
check "two predeploy backups in the same second: both exit 0, two different names, both checksums valid" \
	bash -c "[ \$(cat $T/c1.rc) = 0 ] && [ \$(cat $T/c2.rc) = 0 ] && [ $names = 2 ] && [ '$valid' = '2 sumok ' ]"
in_b 'rm -rf /b/*' >/dev/null
OUT=$T/d1 FIXED_STAMP=2030-01-02_000000 KEEP=1 run "" predeploy abcdef1234567890 &
sleep 1
OUT=$T/d2 FIXED_STAMP=2030-01-02_000000 SLOW_DUMP=4 KEEP=1 run chown predeploy abcdef1234567890 &
wait
first=$(sed -n 's/^BACKUP=//p' "$T/d1")
intact=$(in_b "cd /b && [ -s $first ] && sha256sum -c meta/$first.sha256 >/dev/null && echo intact")
check "a failed operation in the same second leaves the other one's backup and checksum intact" \
	bash -c "[ \$(cat $T/d1.rc) = 0 ] && [ \$(cat $T/d2.rc) != 0 ] && [ -n '$first' ] && [ '$intact' = intact ]"
in_b 'rm -rf /b/*' >/dev/null
NAME=$id-int OUT=$T/e1 SLOW_DUMP=30 KEEP=1 run "" predeploy abcdef1234567890 &
bg=$!
for _ in $(seq 40); do [ -n "$(docker ps -q --filter name="$id-int")" ] && break; sleep 0.5; done
sleep 3
docker kill "$id-int" >/dev/null 2>&1
wait "$bg" 2>/dev/null
check "an interrupted backup publishes nothing (no dump, no checksum)" bash -c "[ \"$(published)\" = 0 ] && [ \"$(sums)\" = 0 ]"
KEEP=1 run "" predeploy abcdef1234567890
check "  the next backup after the interruption succeeds" bash -c "[ \$(cat $T/rc) = 0 ] && [ \"$(published)\" = 1 ]"

# --- Correction Round 8: backup health survives restarts -------------------------------------------
# hc: a restart of the backup service (the script starts as the service does, then is stopped) and
# then its health check, in one container, as Docker runs it. HEALTH_CMD can name another check.
hc() {
	docker run --rm --network "$id" -e PGHOST="$id-db" -e PGUSER=spj -e PGPASSWORD=pw -e PGDATABASE=spj -e BACKUP_TIME=99:99 \
		-e TZ=Asia/Kolkata -v "$T/b:/backups" -v "$script:/backup.sh:ro" postgres:17-alpine \
		sh -c 'timeout 3 sh /backup.sh >/dev/null 2>&1; '"${HEALTH_CMD:-sh /backup.sh health}" > "$T/hout" 2>&1
	echo $? > "$T/hrc"
}
healthy() { [ "$(cat "$T/hrc")" = 0 ]; }
# ago FILE HOURS: the marker's recorded time (and its file time) HOURS ago.
ago() { in_b "e=\$(( \$(date +%s) - $2 * 3600 )); sed -i \"s/^epoch=[0-9]*/epoch=\$e/\" /b/meta/$1; touch -d \"@\$e\" /b/meta/$1"; }
fresh_b() { docker run --rm -v "$T:/t" postgres:17-alpine sh -c 'rm -rf /t/b; mkdir -p /t/b' >/dev/null; }
fresh_b; hc
check "health: a genuinely new install (empty folder) is healthy during its grace period" healthy
ago installed-at 27; hc
check "health: new install, no daily backup after 26 hours: unhealthy, even right after a restart" bash -c "! { $(declare -f healthy); T=$T healthy; }"
hc
check "  repeated restarts do not reset the install time (still unhealthy)" bash -c "! { $(declare -f healthy); T=$T healthy; }"
fresh_b; run "" now; hc
check "health: a daily backup within 26 hours is healthy" healthy
ago last-daily-ok 27; hc
check "health: the last daily backup overdue (27 hours): unhealthy right after a restart" bash -c "! { $(declare -f healthy); T=$T healthy; }"
hc
check "  and after a second restart" bash -c "! { $(declare -f healthy); T=$T healthy; }"
fresh_b; run "" now; ago last-daily-ok 2; KEEP=1 run mv now; hc
check "health: a failed daily backup after a good one: unhealthy at once, after a restart too" \
	bash -c "[ \$(cat $T/rc) != 0 ] && [ \$(cat $T/hrc) != 0 ] && grep -q 'last daily backup failed' $T/hout"
KEEP=1 run "" now; hc
check "  recovery: the next successful daily backup is healthy again" healthy
fresh_b; run mv now; hc
check "health: no daily backup ever succeeded and one failed: unhealthy" bash -c "[ \$(cat $T/hrc) != 0 ] && grep -q 'last one failed' $T/hout"
fresh_b; run "" now; in_b 'rm -f /b/meta/last-daily-ok /b/meta/installed-at'; hc
check "health: success record missing while daily dumps exist: unhealthy, no new grace period after a restart" \
	bash -c "[ \$(cat $T/hrc) != 0 ] && [ -z \"\$(docker run --rm -v $T/b:/b postgres:17-alpine ls /b/meta/installed-at 2>/dev/null)\" ]"
fresh_b; run "" now; in_b 'rm -f /b/meta/last-daily-ok; mkdir /b/meta/last-daily-ok'; hc
check "health: success record unreadable (a folder): unhealthy" bash -c "[ \$(cat $T/hrc) != 0 ] && grep -q 'not a readable file' $T/hout"
fresh_b; run "" now; in_b 'mv /b/meta/last-daily-ok /b/meta/real; ln -s real /b/meta/last-daily-ok'; hc
check "health: success record is a link: unhealthy" bash -c "[ \$(cat $T/hrc) != 0 ] && grep -q 'not a readable file' $T/hout"

# Correction Round 9: health evidence is bound to the completed daily pair and its records.
unh() { [ "$(cat "$T/hrc")" != 0 ]; }
fresh_b; run "" now; in_b 'rm -f /b/spj-2*.dump'; hc
check "health: a recent success record whose daily dump is gone: unhealthy" bash -c "$(declare -f unh); T=$T unh && grep -q 'missing or empty' $T/hout"
fresh_b; run "" now; in_b 'rm -f /b/plain/*.sql.gz'; hc
check "health: a recent success record whose plain dump is gone: unhealthy" bash -c "$(declare -f unh); T=$T unh"
fresh_b; run "" now; in_b 'rm -f /b/meta/spj-2*.sql.gz.sha256'; hc
check "health: the pair's checksum record missing: unhealthy" bash -c "$(declare -f unh); T=$T unh"
fresh_b; run "" now; in_b ': > /b/meta/last-daily-ok'; hc
check "health: an empty success record: unhealthy" bash -c "$(declare -f unh); T=$T unh && grep -q 'empty or malformed' $T/hout"
fresh_b; run "" now; in_b ': > /b/meta/last-daily-ok; touch -d "@$(( $(date +%s) + 86400 ))" /b/meta/last-daily-ok'; hc
check "health: an empty success record dated in the future: unhealthy" bash -c "$(declare -f unh); T=$T unh"
fresh_b; run "" now; in_b 'sed -i "s/^epoch=[0-9]*/epoch=$(( $(date +%s) + 86400 ))/" /b/meta/last-daily-ok'; hc
check "health: a success record with a time in the future: unhealthy" bash -c "$(declare -f unh); T=$T unh && grep -q 'future' $T/hout"
fresh_b; run "" now; in_b 'echo garbage > /b/meta/last-daily-ok'; hc
check "health: a malformed success record: unhealthy" bash -c "$(declare -f unh); T=$T unh"
fresh_b; run "" now; in_b 'echo garbage > /b/meta/last-daily-failed'; hc
check "health: a malformed failure record: unhealthy" bash -c "$(declare -f unh); T=$T unh"
fresh_b; run "" now; hc
check "  control: the same completed pair is healthy" healthy

# Correction Round 10: one well-formed record, and a pair from the same publication.
fresh_b; run "" now
in_b 'c=$(sed -n "s/.* custom=\\([^ ]*\\).*/\\1/p" /b/meta/last-daily-ok); p=$(ls /b/plain/*.sql.gz | head -n 1)
	# a second daily pair from another publication
	true' >/dev/null
# Build a mismatched pair from two completed days.
FIXED_STAMP=2030-03-01_000000 KEEP=1 run "" now
c1=$(in_b 'basename $(ls /b/spj-2030-03-01_000000.dump)')
FIXED_STAMP=2030-03-02_000000 KEEP=1 run "" now
p2=$(in_b 'basename $(ls /b/plain/spj-2030-03-02_000000.sql.gz)')
in_b "printf 'epoch=%s custom=%s plain=%s\n' \"\$(date +%s)\" '$c1' '$p2' > /b/meta/last-daily-ok"
hc
check "health: a recent marker pairing dumps of two different days: unhealthy" bash -c "[ \$(cat $T/hrc) != 0 ]"
fresh_b; run "" now
in_b 'printf "%s\nINVALID" "$(cat /b/meta/last-daily-ok)" > /b/meta/last-daily-ok'
hc
check "health: a valid marker, newline, then INVALID without a final newline: unhealthy" bash -c "[ \$(cat $T/hrc) != 0 ]"
fresh_b; run "" now
in_b 'printf "%s\nINVALID\n" "$(cat /b/meta/last-daily-ok)" > /b/meta/last-daily-ok'
hc
check "health: a valid marker followed by trailing garbage and a newline: unhealthy" bash -c "[ \$(cat $T/hrc) != 0 ]"
fresh_b; run "" now; hc
check "health: restart control, the completed pair stays healthy" healthy
fresh_b
FIXED_STAMP=2030-04-01_000000 KEEP=1 run "" now
FIXED_STAMP=2030-04-01_000000 KEEP=1 run "" now
c0=$(in_b 'basename $(ls /b/spj-2030-04-01_000000.dump)')
p2=$(in_b 'basename $(ls /b/plain/spj-2030-04-01_000000-2.sql.gz)')
in_b "printf 'epoch=%s custom=%s plain=%s\n' \"\$(date +%s)\" '$c0' '$p2' > /b/meta/last-daily-ok"
hc
check "health: same-second pair with mismatched -2 suffix: unhealthy" bash -c "[ \$(cat $T/hrc) != 0 ]"
c2=$(in_b 'basename $(ls /b/spj-2030-04-01_000000-2.dump)')
in_b "printf 'epoch=%s custom=%s plain=%s\n' \"\$(date +%s)\" '$c2' '$p2' > /b/meta/last-daily-ok"
hc
check "health: same-second pair with matching -2 suffix: healthy" healthy

# A plain file alone can occupy the base name. Both new outputs must take one free stem.
fresh_b
in_b 'mkdir -p /b/plain /b/meta; printf "prior-plain\n" > /b/plain/spj-2030-05-01_000000.sql.gz; sha256sum /b/plain/spj-2030-05-01_000000.sql.gz | cut -d" " -f1 > /b/prior.sha'
FIXED_STAMP=2030-05-01_000000 KEEP=1 run "" now
check "plain-only collision: daily exit 0" bash -c "[ \$(cat $T/rc) = 0 ]"
pair=$(in_b 'test -s /b/spj-2030-05-01_000000-2.dump && test -s /b/plain/spj-2030-05-01_000000-2.sql.gz && test ! -e /b/spj-2030-05-01_000000.dump && echo same')
check "plain-only collision: both new files use the same -2 suffix" test "$pair" = same
prior=$(in_b 'got=$(sha256sum /b/plain/spj-2030-05-01_000000.sql.gz | cut -d" " -f1); want=$(cat /b/prior.sha); [ "$got" = "$want" ] && grep -qx prior-plain /b/plain/spj-2030-05-01_000000.sql.gz && echo same')
check "plain-only collision: the prior plain file is unchanged" test "$prior" = same
hc
check "plain-only collision: health passes" healthy
fresh_b
in_b 'mkdir -p /b/plain /b/meta; for sfx in "" -2 -3 -4 -5 -6 -7 -8 -9; do printf "kept\n" > /b/plain/spj-2030-05-02_000000$sfx.sql.gz; done'
FIXED_STAMP=2030-05-02_000000 KEEP=1 run "" now
kept=$(in_b 'n=0; for sfx in "" -2 -3 -4 -5 -6 -7 -8 -9; do grep -qx kept /b/plain/spj-2030-05-02_000000$sfx.sql.gz && n=$((n+1)); done; dumps=$(ls /b/spj-*.dump 2>/dev/null | wc -l); marker=nomarker; [ ! -e /b/meta/last-daily-ok ] || marker=marker; echo "$n $dumps $marker"')
check "exhausted names: daily fails, one alert, no success record, existing plain files kept" bash -c "[ \$(cat $T/rc) != 0 ] && [ \$(grep -c 'msg=backup_failed' $T/out) = 1 ] && [ '$kept' = '9 0 nomarker' ]"

# Correction Round 9: a checksum file must hold exactly one record for the selected file's own name,
# and the selected bytes must have that digest. Both formats, two valid archives A and B.
pair() { fresh_b; FIXED_STAMP=2030-02-01_000000 KEEP=1 run "" now; FIXED_STAMP=2030-02-02_000000 KEEP=1 run "" now; }
vcase() { # vcase NAME FILE(relative to /b) SETUP: verify FILE after SETUP, rc in $T/rc
	pair; in_b "cd /b && $3" >/dev/null; KEEP=1 run "" verify "/backups/$2"
}
for k in dump sql.gz; do
	if [ "$k" = dump ]; then A=spj-2030-02-01_000000.dump B2=spj-2030-02-02_000000.dump; else A=plain/spj-2030-02-01_000000.sql.gz B2=plain/spj-2030-02-02_000000.sql.gz; fi
	a=$(basename "$A") b=$(basename "$B2")
	vcase "" "$A" ":"
	check "$k: control, A with its own record: verified" bash -c "[ \$(cat $T/rc) = 0 ]"
	vcase "" "$A" "cp $B2 $A && cp meta/$b.sha256 meta/$a.sha256"
	check "$k: A changed to B's bytes, A's checksum file holding B's valid record: refused" bash -c "[ \$(cat $T/rc) != 0 ]"
	vcase "" "$A" "cat meta/$b.sha256 >> meta/$a.sha256"
	check "$k: A's checksum file with A's and B's records (mixed): refused" bash -c "[ \$(cat $T/rc) != 0 ]"
	vcase "" "$A" "cat meta/$a.sha256 meta/$a.sha256 > /tmp/x && cat /tmp/x > meta/$a.sha256"
	check "$k: A's record twice (duplicate): refused" bash -c "[ \$(cat $T/rc) != 0 ]"
	vcase "" "$A" "sed -i 's/  / */' meta/$a.sha256"
	check "$k: a malformed record (binary marker): refused" bash -c "[ \$(cat $T/rc) != 0 ]"
	vcase "" "$A" "d=\$(cut -c1-64 meta/$a.sha256); printf '%s  other.dump
' \$d > meta/$a.sha256"
	check "$k: A's digest under another name (unrelated record): refused" bash -c "[ \$(cat $T/rc) != 0 ]"
done

# Correction Round 9: local pruning counts and removes only exact backup names.
fresh_b
in_b 'mkdir -p /b/meta /b/plain; for i in 1 2 3 4 5; do f=/b/spj-2000-01-0${i}_023000.dump; echo x > $f; touch -d "2000-01-0$i" $f; done
	echo m > /b/spj-2019-manual.dump; touch -d 2000-01-01 /b/spj-2019-manual.dump
	echo m > /b/spj-2099-manual.dump; touch -d 2000-01-09 /b/spj-2099-manual.dump
	echo m > /b/plain/spj-manual.sql.gz; touch -d 2000-01-01 /b/plain/spj-manual.sql.gz' >/dev/null
KEEP=1 STATE=1 run "" prune
lp=$(in_b 'ls /b/spj-2000-*.dump | wc -l; ls /b/spj-2019-manual.dump /b/spj-2099-manual.dump /b/plain/spj-manual.sql.gz | wc -l' | tr '
' ' ')
check "local prune: lookalike manual names neither removed nor counted (3 genuine daily kept, 3 lookalikes kept)" test "$lp" = "3 3 "

echo
echo "== backup publishing tests: $pass passed, $failn failed"
[ "$failn" = 0 ]
