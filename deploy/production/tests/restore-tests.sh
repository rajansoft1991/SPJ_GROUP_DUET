#!/usr/bin/env bash
# Tests for deploy/restore.sh and deploy/restore-db.sh (INFRA-01, Correction Round 9).
#
# Part 1, restore.sh with a stand-in "docker" (no Docker needed): the API and web are started again
# only when the live database is positively proven to be the one it was (prepare exit 10, the same
# identity read again; after a failed release, the set-aside database put back and checked). An
# unexpected exit (125, 137, 255, 1), exit 3, an identity that differs or cannot be read keep them
# stopped and end with exit 3; an open deploy failure keeps them stopped too.
#
# Part 2, restore-db.sh under the real container shell (BusyBox sh in postgres:17-alpine) against a
# real PostgreSQL 17 in a throwaway container (prefix spjrt<random>; nothing else is touched), with
# injected tool failures: a staging database is dropped only after this run created it and only
# while it is still that database. Catalog failure, failed create, same-name collision, a lost
# reply, valid cleanup after a confirmed create, and prepare's proven-unchanged and unresolved ends.
#
# Usage: deploy/production/tests/restore-tests.sh   (RESTORE_SH / RESTORE_DB_SH to test other copies;
#        RESTORE_PARTS="1" or "2" to run one part)
set -uo pipefail
repo=$(git rev-parse --show-toplevel)
rsh=${RESTORE_SH:-$repo/deploy/restore.sh}
rdb=${RESTORE_DB_SH:-$repo/deploy/restore-db.sh}
parts=${RESTORE_PARTS:-1 2}
T=$(mktemp -d)
C=spjrt$(od -An -N4 -tx4 /dev/urandom | tr -d ' \n')
pass=0 failn=0
ok() { pass=$((pass + 1)); echo "PASS: $1"; }
bad() { failn=$((failn + 1)); echo "FAIL: $1"; }
check() { local _cn=$1; shift; if "$@"; then ok "$_cn"; else bad "$_cn"; fi; }
cleanup() { docker rm -f "$C" >/dev/null 2>&1; rm -rf -- "${T:?}"; }
trap cleanup EXIT

# --- Part 1: restore.sh ------------------------------------------------------------------------------
if [[ " $parts " == *" 1 "* ]]; then
	mkdir -p "$T/p1/bin" "$T/p1/deploy"
	cp "$rsh" "$T/p1/deploy/restore.sh"; cp "$rdb" "$T/p1/deploy/restore-db.sh"
	echo "synthetic" > "$T/p1/backup.dump"
	# Stand-in docker: logs every call; answers identity from ID_BEFORE / ID_AFTER (the first identity
	# call gets ID_BEFORE, later ones ID_AFTER), prepare with PREP_RC and PREP_OUT, the release with
	# RELEASE_RC, rollback with ROLLBACK_RC; everything else succeeds.
	cat > "$T/p1/bin/docker" <<'SH'
#!/bin/bash
echo "$*" >> "$LOG"
case "$*" in
	*" api -schema-version"*) echo 53; exit 0 ;;
	*"spj-restore-db.sh identity"*)
		n=$(cat "$CNT" 2>/dev/null || echo 0); echo $((n + 1)) > "$CNT"
		v=${ID_AFTER:-}; [ "$n" = 0 ] && v=${ID_BEFORE:-}
		[ -z "$v" ] || [ "$v" = unreadable ] || echo "LIVE=$v"
		[ "$v" != unreadable ]; exit ;;
	*"spj-restore-db.sh prepare"*) printf '%b\n' "${PREP_OUT:-}"; exit "${PREP_RC:-0}" ;;
	*" api -release"*) exit "${RELEASE_RC:-0}" ;;
	*"spj-restore-db.sh rollback"*) exit "${ROLLBACK_RC:-0}" ;;
esac
exit 0
SH
	chmod +x "$T/p1/bin/docker"
	rs() { # rs NAME: run restore.sh with the stand-in; log in $T/p1/log, output in $T/p1/out, rc in $T/p1/rc
		: > "$T/p1/log"; rm -f "$T/p1/cnt"
		(cd "$T/p1/deploy" && printf 'RESTORE\n' | env PATH="$T/p1/bin:$PATH" LOG="$T/p1/log" CNT="$T/p1/cnt" sh ./restore.sh "$T/p1/backup.dump") > "$T/p1/out" 2>&1
		echo $? > "$T/p1/rc"
	}
	started() { grep -q 'up -d api web' "$T/p1/log"; }
	for code in 125 137 255 1; do
		ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=$code rs
		check "restore.sh: prepare exit $code (no deploy failure open): API and web NOT started, exit 3" \
			bash -c "! grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 3 ] && grep -q 'RESTORE UNRESOLVED' $T/p1/out"
	done
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=3 rs
	check "restore.sh: prepare exit 3: API and web NOT started, exit 3" bash -c "! grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 3 ]"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=10 PREP_OUT="refused\nLIVE_UNCHANGED=16384" rs
	check "restore.sh: refused with the live database proven the same (exit 10, same identity): API and web started again, exit 1" \
		bash -c "grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 1 ]"
	ID_BEFORE=16384 ID_AFTER=24576 PREP_RC=10 PREP_OUT="LIVE_UNCHANGED=16384" rs
	check "restore.sh: exit 10 but the identity read again differs: NOT started, exit 3" bash -c "! grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 3 ]"
	ID_BEFORE=16384 ID_AFTER=unreadable PREP_RC=10 PREP_OUT="LIVE_UNCHANGED=16384" rs
	check "restore.sh: exit 10 but the identity cannot be read again: NOT started, exit 3" bash -c "! grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 3 ]"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=10 PREP_OUT="refused" rs
	check "restore.sh: exit 10 without the proof line: NOT started" bash -c "! grep -q 'up -d api web' $T/p1/log"
	SPJ_WRITERS_STAY_STOPPED=1 ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=10 PREP_OUT="LIVE_UNCHANGED=16384" rs
	check "restore.sh: proven unchanged but a deploy failure is open: NOT started" bash -c "! grep -q 'up -d api web' $T/p1/log && grep -q 'deploy failure is open' $T/p1/out"
	ID_BEFORE=unreadable PREP_RC=0 rs
	check "restore.sh: live identity unreadable before anything: refused, writers never stopped, exit 1" \
		bash -c "[ \$(cat $T/p1/rc) = 1 ] && ! grep -q 'stop api web' $T/p1/log && ! grep -q 'prepare' $T/p1/log"
	ID_BEFORE=16384 ID_AFTER=20000 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=16384" RELEASE_RC=1 ROLLBACK_RC=0 rs
	check "restore.sh: failed release, set-aside database put back but not proven by identity: NOT started, exit 3" \
		bash -c "! grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 3 ]"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=16384" RELEASE_RC=1 ROLLBACK_RC=0 rs
	check "restore.sh: failed release, set-aside database put back and proven by identity: started again, exit 1" \
		bash -c "grep -q 'up -d api web' $T/p1/log && grep -q 'rollback spj_before_restore_1 16384' $T/p1/log && [ \$(cat $T/p1/rc) = 1 ]"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=16384" RELEASE_RC=1 ROLLBACK_RC=1 rs
	check "restore.sh: failed release and the put-back failed: NOT started, exit 3" bash -c "! grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 3 ]"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=16384" rs
	check "restore.sh: control, a successful restore starts the API and web, exit 0" bash -c "grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 0 ]"
fi

# --- Part 2: restore-db.sh under the container shell --------------------------------------------------
if [[ " $parts " == *" 2 "* ]]; then
	docker info >/dev/null 2>&1 || { echo "no Docker engine"; exit 1; }
	docker run -d --name "$C" -e POSTGRES_USER=spj -e POSTGRES_PASSWORD=pw -e POSTGRES_DB=spj postgres:17-alpine >/dev/null
	for _ in $(seq 60); do docker exec "$C" pg_isready -U spj -d spj >/dev/null 2>&1 && break; sleep 1; done
	sleep 2
	ex() { docker exec -i -u postgres "$C" "$@"; }
	ps_() { ex psql -X -q -U spj -d "${2:-postgres}" -Atc "$1"; }
	ps_ "CREATE TABLE goose_db_version (id serial, version_id bigint, is_applied bool); INSERT INTO goose_db_version (version_id, is_applied) VALUES (1, true); CREATE TABLE live_marker (x text); INSERT INTO live_marker VALUES ('live')" spj >/dev/null
	ex pg_dump -U spj -Fc -f /tmp/good.dump spj
	ex sh -c 'echo "not a backup" > /tmp/bad.dump'
	docker cp "$rdb" "$C:/tmp/restore-db.sh" >/dev/null
	# Fault wrappers on PATH inside the container. FAULT names the failure:
	#   catalog  psql fails for catalog lookups of the staging name; create  createdb fails;
	#   lost     createdb creates and then reports a failure; roles  the role step fails;
	#   restore  pg_restore into the staging database fails; renameback  every rename to the live name fails.
	ex mkdir -p /tmp/fault
	for t in psql createdb dropdb pg_restore; do
		ex sh -c "cat > /tmp/fault/$t" <<SH
#!/bin/sh
echo "$t \$*" >> /tmp/fault.log
has() { case " \${FAULT:-} " in *" \$1 "*) return 0 ;; esac; return 1; }
case "$t" in
	psql) if has catalog; then case "\$*" in *"datname = 'spj_restore_"*) exit 2 ;; esac; fi
		if has roles; then case "\$*" in *erp_app*) exit 1 ;; esac; fi
		if has renameback; then case "\$*" in *'RENAME TO "spj"'*) exit 1 ;; esac; fi ;;
	createdb) if has create; then exit 1; fi
		if has lost; then PATH=\${PATH#/tmp/fault:} createdb "\$@"; exit 1; fi ;;
	pg_restore) if has restore; then case " \$* " in *" -d "*) exit 1 ;; esac; fi ;;
esac
PATH=\${PATH#/tmp/fault:} exec $t "\$@"
SH
		ex chmod +x "/tmp/fault/$t"
	done
	rdbx() { # rdbx FAULT TS ARGS...: restore-db.sh in the container shell; output $T/o, rc $T/rc
		local f=$1 ts=$2; shift 2
		ex rm -f /tmp/fault.log
		docker exec -i -u postgres -e FAULT="$f" -e SPJ_RESTORE_TS="$ts" -e SPJ_DB=spj -e PGUSER=spj -e PATH="/tmp/fault:/usr/local/bin:/usr/bin:/bin" "$C" \
			sh /tmp/restore-db.sh "$@" > "$T/o" 2>&1
		echo $? > "$T/rc"
	}
	dropped() { ex sh -c 'grep -c "^dropdb" /tmp/fault.log 2>/dev/null' | tr -d ' \n'; }
	dbs() { ps_ "SELECT datname FROM pg_database WHERE datname LIKE 'spj%' ORDER BY 1" | tr '\n' ' '; }
	liveoid() { ps_ "SELECT oid FROM pg_database WHERE datname = 'spj'"; }
	o0=$(liveoid)

	# The owner's combined case, through prepare (where "set -e" does not apply to stage): catalog
	# lookups fail, then createdb fails, then the role step fails.
	rdbx "catalog create roles" 20300101000000 prepare /tmp/good.dump
	check "prepare: catalog error, failed create and failed roles: no dropdb of a name this run did not create" \
		bash -c "[ '$(dropped)' = 0 ] && [ \$(cat $T/rc) != 0 ] && [ '$(liveoid)' = '$o0' ]"
	rdbx catalog 20300101000001 stage /tmp/good.dump
	check "stage: catalog lookup fails: refused (exit 1), nothing created, nothing dropped" \
		bash -c "[ \$(cat $T/rc) = 1 ] && [ '$(dropped)' = 0 ] && ! echo '$(dbs)' | grep -q 20300101000001"
	rdbx create 20300101000002 stage /tmp/good.dump
	check "stage: createdb fails: refused, nothing dropped" bash -c "[ \$(cat $T/rc) = 1 ] && [ '$(dropped)' = 0 ]"
	ps_ "CREATE DATABASE spj_restore_20300101000003" >/dev/null; ps_ "CREATE TABLE keepme (x int); INSERT INTO keepme VALUES (7)" spj_restore_20300101000003 >/dev/null
	coid=$(ps_ "SELECT oid FROM pg_database WHERE datname = 'spj_restore_20300101000003'")
	rdbx roles 20300101000003 stage /tmp/good.dump
	check "stage: same-name collision (a synthetic database already there): refused, it survives unchanged" \
		bash -c "[ \$(cat $T/rc) = 1 ] && [ '$(dropped)' = 0 ] && [ \"\$(docker exec -u postgres $C psql -X -U spj -d spj_restore_20300101000003 -Atc 'SELECT x FROM keepme')\" = 7 ] && [ \"\$(docker exec -u postgres $C psql -X -U spj -d postgres -Atc \"SELECT oid FROM pg_database WHERE datname = 'spj_restore_20300101000003'\")\" = '$coid' ]"
	rdbx lost 20300101000004 stage /tmp/good.dump
	check "stage: createdb created it but reported a failure (lost reply): left for checking, not dropped" \
		bash -c "[ \$(cat $T/rc) = 1 ] && [ '$(dropped)' = 0 ] && echo '$(dbs)' | grep -q spj_restore_20300101000004 && grep -q 'not proven to be this run' $T/o"
	rdbx restore 20300101000005 stage /tmp/good.dump
	check "stage: a failure after a confirmed create: this run's staging database is dropped (by identity)" \
		bash -c "[ \$(cat $T/rc) = 1 ] && [ '$(dropped)' = 1 ] && ! echo '$(dbs)' | grep -q 20300101000005"
	rdbx "" 20300101000006 stage /tmp/good.dump
	check "stage: control, a good dump is staged and its identity printed" bash -c "[ \$(cat $T/rc) = 0 ] && grep -q '^STAGING=spj_restore_20300101000006' $T/o && grep -q '^STAGING_OID=[0-9]' $T/o"
	soid=$(sed -n 's/^STAGING_OID=//p' "$T/o")
	rdbx "" 0 discard spj_restore_20300101000006 999999
	check "discard with another identity: refused, the staging database stays" bash -c "[ \$(cat $T/rc) != 0 ] && echo '$(dbs)' | grep -q 20300101000006"
	rdbx "" 0 discard spj_restore_20300101000006 "$soid"
	check "discard with its own identity: dropped" bash -c "[ \$(cat $T/rc) = 0 ] && ! echo '$(dbs)' | grep -q 20300101000006"

	# prepare: proven-unchanged ends (exit 10) and the unresolved one (exit 3).
	rdbx "" 20300101000007 prepare /tmp/bad.dump
	check "prepare: a file that is not a backup: exit 10 with the live identity proven the same" \
		bash -c "[ \$(cat $T/rc) = 10 ] && grep -qx 'LIVE_UNCHANGED=$o0' $T/o && [ '$(liveoid)' = '$o0' ]"
	rdbx catalog 20300101000008 prepare /tmp/good.dump
	check "prepare: catalog lookup fails: exit 10 (refused, live database proven), nothing dropped" \
		bash -c "[ \$(cat $T/rc) = 10 ] && [ '$(dropped)' = 0 ]"
	docker exec -d -u postgres "$C" psql -X -U spj -d spj -c "SELECT pg_sleep(20)"
	sleep 2
	rdbx "" 20300101000009 prepare /tmp/good.dump
	check "prepare: the live database is in use: exit 10, this run's staging database dropped, live database the same" \
		bash -c "[ \$(cat $T/rc) = 10 ] && ! echo '$(dbs)' | grep -q 20300101000009 && [ '$(liveoid)' = '$o0' ]"
	ps_ "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = 'spj' AND pid <> pg_backend_pid()" >/dev/null
	sleep 1
	rdbx renameback 20300101000010 prepare /tmp/good.dump
	check "prepare: the restored copy cannot take the live name and the original cannot be renamed back: exit 3, every copy kept" \
		bash -c "[ \$(cat $T/rc) = 3 ] && echo '$(dbs)' | grep -q spj_restore_20300101000010 && echo '$(dbs)' | grep -q spj_before_restore_20300101000010"
	# Put the synthetic live database back by hand for the control.
	ps_ "ALTER DATABASE spj_before_restore_20300101000010 RENAME TO spj" >/dev/null
	rdbx "" 20300101000011 prepare /tmp/good.dump
	check "prepare: control, a good dump is swapped in (exit 0) and the old database kept aside" \
		bash -c "[ \$(cat $T/rc) = 0 ] && grep -q '^FALLBACK=spj_before_restore_20300101000011' $T/o && grep -q '^FALLBACK_OID=$o0' $T/o"
fi

echo
echo "== restore tests: $pass passed, $failn failed"
[ "$failn" = 0 ]
