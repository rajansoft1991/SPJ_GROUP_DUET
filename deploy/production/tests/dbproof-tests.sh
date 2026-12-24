#!/usr/bin/env bash
# Race tests for deploy/production/dbproof.sh (INFRA-01, Correction Round 5) against a real
# PostgreSQL 17 in a throwaway container (prefix spjdp<random>; nothing else is touched). Sessions
# are driven step by step through named pipes, so every interleaving is deterministic:
#   - a writing transaction open while marking: no mark (not provable)
#   - a writer that gets a transaction id after the mark and is still open when checking: changed
#   - a writer that commits after the check began: changed before and after its commit
#   - an API session idle in a transaction (no id yet) that would write later: without quiesce_db the
#     check says "unchanged" and the session then commits (the race); with quiesce_db the session is
#     ended first, its later write fails, and the database is really unchanged
#   - a writing transaction that is not the API's and stays open: quiesce_db gives up (not provable)
#   - aborted writes only: unchanged
# Usage: deploy/production/tests/dbproof-tests.sh   (DBPROOF=FILE tests another copy of the functions)
set -uo pipefail
repo=$(git rev-parse --show-toplevel)
C=spjdp$(od -An -N4 -tx4 /dev/urandom | tr -d ' \n')
T=$(mktemp -d)
pass=0 failn=0
ok() { pass=$((pass + 1)); echo "PASS: $1"; }
bad() { failn=$((failn + 1)); echo "FAIL: $1"; }
check() { local _cn=$1; shift; if "$@"; then ok "$_cn"; else bad "$_cn"; fi; }
cleanup() { for f in 7 8; do eval "exec $f>&-" 2>/dev/null; done; docker rm -f "$C" >/dev/null 2>&1; rm -rf "$T"; }
trap cleanup EXIT

docker info >/dev/null 2>&1 || { echo "no Docker engine"; exit 1; }
docker run -d --name "$C" -e POSTGRES_USER=spj -e POSTGRES_PASSWORD=pw -e POSTGRES_DB=spj postgres:17-alpine >/dev/null
for _ in $(seq 60); do docker exec "$C" pg_isready -U spj -d spj >/dev/null 2>&1 && break; sleep 1; done
sleep 2
docker exec "$C" psql -X -q -U spj -d spj -c "CREATE ROLE spj_runtime LOGIN; CREATE ROLE spj_owner LOGIN; CREATE TABLE t (a int); GRANT ALL ON t TO spj_runtime; CREATE SEQUENCE s" >/dev/null

# The interface deploy.sh gives dbproof.sh.
q() { docker exec -i "$C" psql -X -q -v ON_ERROR_STOP=1 -U spj -d spj -Atc "$1" < /dev/null 2>/dev/null; }
dc() { [ "$1" = exec ] && shift 3; docker exec -i "$C" "$@"; }
export SPJ_RUNTIME_USER=spj_runtime SPJ_OWNER_USER=spj_owner SPJ_QUIESCE_WAIT=6
export SPJ_STATE_DIR=$T/state
mkdir -p "$SPJ_STATE_DIR"
# shellcheck source=deploy/production/dbproof.sh
. "${DBPROOF:-$repo/deploy/production/dbproof.sh}"

# open FD USER APP: a psql session fed through a pipe on file descriptor FD.
open_session() {
	rm -f "$T/in$1"; mkfifo "$T/in$1"
	docker exec -i -e PGAPPNAME="$3" "$C" psql -X -q -U "$2" -d spj < "$T/in$1" > "$T/out$1" 2>&1 &
	eval "exec $1>\"$T/in$1\""
	sleep 1
}
say() { echo "$2" >&"$1"; sleep 1; }
close_session() { eval "exec $1>&-"; sleep 1; }
rows() { q "SELECT count(*) FROM t"; }
changed() { ! unchanged_since "$1"; }
# wait until a session of USER holds a transaction id (docker exec can take a moment to start psql)
held_xid() { for _ in $(seq 20); do [ -n "$(q "SELECT backend_xid FROM pg_stat_activity WHERE usename = '$1' AND backend_xid IS NOT NULL AND pid <> pg_backend_pid()")" ] && return 0; sleep 0.5; done; return 1; }

open_session 7 spj psql
say 7 "BEGIN; INSERT INTO t VALUES (1);"
held_xid spj || bad "setup: the writer holds a transaction id"
m=$(mark_db); rc=$?
check "a writing transaction open while marking: no mark" test "$rc" != 0 -a -z "$m"
say 7 "ROLLBACK;"

m=$(mark_db)
check "marked with nothing open" test -n "$m"
say 7 "BEGIN; INSERT INTO t VALUES (2);"
held_xid spj || bad "setup: the writer holds a transaction id"
check "a writer with an id after the mark, still open at the check: changed" changed "$m"
say 7 "COMMIT;"
check "  the same writer committed after the check: changed" changed "$m"
close_session 7

# The race: an API session in a transaction without an id yet, writing after the check.
before=$(rows)
m=$(mark_db)
open_session 8 spj_runtime spj_group_duet_api
say 8 "BEGIN; SELECT 1;"
if unchanged_since "$m"; then r1=unchanged; else r1=changed; fi
say 8 "INSERT INTO t VALUES (3); COMMIT;"
check "race without quiesce_db: 'unchanged' at the check, then the API session commits (why writers must be stopped first)" \
	bash -c "[ $r1 = unchanged ] && [ $(rows) = $((before + 1)) ]"
close_session 8
before=$(rows)
m=$(mark_db)
open_session 8 spj_runtime spj_group_duet_api
say 8 "BEGIN; SELECT 1;"
if quiesce_db && unchanged_since "$m"; then r2=unchanged; else r2="changed ${QUIESCE_WHY:-}${UNCHANGED_WHY:-}"; fi
say 8 "INSERT INTO t VALUES (4); COMMIT;"
check "with quiesce_db: the API session is ended first, its later write fails, the database is really unchanged" \
	bash -c "[ '$r2' = unchanged ] && [ $(rows) = $before ] && grep -qiE 'terminat|server closed|connection' $T/out8"
close_session 8

m=$(mark_db)
open_session 7 spj psql
say 7 "BEGIN; INSERT INTO t VALUES (5);"
held_xid spj || bad "setup: the non-API writer holds a transaction id"
if quiesce_db; then r3=quiet; else r3="not quiet"; fi
check "a writing transaction that is not the API's stays open: quiesce_db gives up (not provable)" test "$r3" = "not quiet"
say 7 "ROLLBACK;"
close_session 7

m=$(mark_db)
open_session 7 spj psql
say 7 "BEGIN; INSERT INTO t VALUES (6); ROLLBACK;"
say 7 "BEGIN; UPDATE t SET a = a + 1; ROLLBACK;"
close_session 7
check "aborted writes only: unchanged" unchanged_since "$m"
m=$(mark_db)
q "SELECT nextval('s')" >/dev/null
check "a sequence advanced (no transaction id): changed" changed "$m"

m=$(mark_db)
q "ANALYZE t" >/dev/null
check "ANALYZE after the mark commits a transaction id: changed" changed "$m"

check "autovacuum can be paused for the proof window" hold_autovacuum
check "  paused autovacuum reads off" test "$(q 'SHOW autovacuum')" = off
check "  the pause is recorded before it can be lost" grep -qx 'previous=on' "$SPJ_STATE_DIR/autovacuum-paused"
m=$(mark_db)
check "  marked while autovacuum is paused" test -n "$m"
q "BEGIN; INSERT INTO t VALUES (7); COMMIT;" >/dev/null
check "  a committed write is still changed while autovacuum is paused" changed "$m"
check "autovacuum is turned back on" release_autovacuum
check "  autovacuum reads on again" test "$(q 'SHOW autovacuum')" = on
check "  the pause record is removed" test ! -e "$SPJ_STATE_DIR/autovacuum-paused"
check "  RESET leaves no autovacuum override" bash -c "! docker exec '$C' grep -q '^autovacuum' /var/lib/postgresql/data/postgresql.auto.conf"

# A killed deploy cannot run release. The record is what the next resolve uses.
check "a pause can be left behind" hold_autovacuum
# shellcheck disable=SC2034 # read by release_autovacuum in dbproof.sh
PROOF_AUTOVACUUM_HELD=
check "  the left pause still reads off" test "$(q 'SHOW autovacuum')" = off
check "a leftover pause is restored from the record" restore_paused_autovacuum
check "  autovacuum reads on after that restore" test "$(q 'SHOW autovacuum')" = on
check "  the leftover record is gone" test ! -e "$SPJ_STATE_DIR/autovacuum-paused"

q "ALTER SYSTEM SET autovacuum = off" >/dev/null
q "SELECT pg_reload_conf()" >/dev/null
check "a pause leaves autovacuum off when it was already off" hold_autovacuum
check "  an already-off pause writes no record" test ! -e "$SPJ_STATE_DIR/autovacuum-paused"
release_autovacuum || bad "  release after an already-off pause failed"
check "  release does not turn that off setting back on" test "$(q 'SHOW autovacuum')" = off
q "ALTER SYSTEM SET autovacuum = on" >/dev/null
q "SELECT pg_reload_conf()" >/dev/null

echo
echo "== database proof race tests: $pass passed, $failn failed"
[ "$failn" = 0 ]
