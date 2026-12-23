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
		if [ -n "${ID_PRINT_FAIL:-}" ] && [ "$n" != 0 ]; then echo "LIVE=${ID_AFTER:-16384}"; exit 1; fi
		if [ -n "${ID_DUP:-}" ] && [ "$n" != 0 ]; then echo "LIVE=${v:-16384}"; echo "LIVE=${v:-16384}"; exit 0; fi
		if [ -n "${ID_RAW:-}" ]; then printf '%s\n' "$ID_RAW"; exit 0; fi
		[ -z "$v" ] || [ "$v" = unreadable ] || echo "LIVE=$v"
		[ "$v" != unreadable ]; exit ;;
	*"spj-restore-db.sh prepare"*) printf '%b\n' "${PREP_OUT:-}"; exit "${PREP_RC:-0}" ;;
	*" api -release"*) exit "${RELEASE_RC:-0}" ;;
	*"spj-restore-db.sh rollback"*) exit "${ROLLBACK_RC:-0}" ;;
	*"cp restore-db.sh"*)
		n=$(cat "$CNT.cp" 2>/dev/null || echo 0); echo $((n + 1)) > "$CNT.cp"
		[ -z "${CP_FAIL:-}" ] || [ "$n" = 0 ] || exit 1
		exit 0 ;;
	*"up -d api web"*)
		[ -z "${UP_PARTIAL:-}" ] || echo api >> "$LOG.running"
		if [ -n "${UP_LOST:-}" ]; then echo api >> "$LOG.running"; echo web >> "$LOG.running"; exit 255; fi
		[ -z "${UP_FAIL:-}" ] || exit 1
		echo api >> "$LOG.running"; echo web >> "$LOG.running"
		exit 0 ;;
	*"stop api web"*)
		n=$(cat "$LOG.stops" 2>/dev/null || echo 0); echo $((n + 1)) > "$LOG.stops"
		if [ -n "${STOP_FAIL:-}" ] && [ "$n" -ge 1 ]; then exit 1; fi
		: > "$LOG.running"
		exit 0 ;;
	*"ps --status running -q api"*)
		[ -z "${PS_FAIL:-}" ] || exit 1
		grep -qx api "$LOG.running" 2>/dev/null && echo fake-api
		exit 0 ;;
	*"ps --status running -q web"*)
		[ -z "${PS_FAIL:-}" ] || exit 1
		grep -qx web "$LOG.running" 2>/dev/null && echo fake-web
		exit 0 ;;
	*"wget -qO- http://127.0.0.1:8080/api/v1/health"*) [ -z "${HEALTH_FAIL:-}" ] || exit 1; exit 0 ;;
	*"wget -qO- http://127.0.0.1:3000/login"*) [ -z "${WEB_HEALTH_FAIL:-}" ] || exit 1; exit 0 ;;
esac
exit 0
SH
	chmod +x "$T/p1/bin/docker"
	rs() { # rs NAME: run restore.sh with the stand-in; log in $T/p1/log, output in $T/p1/out, rc in $T/p1/rc
		: > "$T/p1/log"; : > "$T/p1/log.running"; rm -f "$T/p1/cnt" "$T/p1/cnt.cp" "$T/p1/log.stops"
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
	ID_BEFORE=16384 ID_AFTER=16384 ID_PRINT_FAIL=1 PREP_RC=10 PREP_OUT="LIVE_UNCHANGED=16384" rs
	check "restore.sh: identity prints LIVE=16384 then exits 1: writers NOT started, exit 3" \
		bash -c "! grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 3 ]"
	ID_BEFORE=16384 ID_AFTER=16384 ID_DUP=1 PREP_RC=10 PREP_OUT="LIVE_UNCHANGED=16384" rs
	check "restore.sh: duplicate identity lines: writers NOT started, exit 3" \
		bash -c "! grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 3 ]"
	ID_BEFORE=16384 ID_RAW='LIVE=16384x' PREP_RC=0 rs
	check "restore.sh: malformed identity is refused before writers stop" \
		bash -c "[ \$(cat $T/p1/rc) = 1 ] && ! grep -q 'stop api web' $T/p1/log && ! grep -q 'prepare' $T/p1/log"
	ID_BEFORE=none ID_AFTER=none PREP_RC=10 PREP_OUT="LIVE_UNCHANGED=none" rs
	check "restore.sh: absence sentinel none, proven unchanged: writers started again, exit 1" \
		bash -c "grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 1 ]"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=10 PREP_OUT="LIVE_UNCHANGED=16384\nLIVE_UNCHANGED=222" rs
	check "restore.sh: conflicting LIVE_UNCHANGED lines do not restart writers" \
		bash -c "! grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 3 ]"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=10 PREP_OUT="LIVE_UNCHANGED=16384\nLIVE_UNCHANGED=16384" rs
	check "restore.sh: nested identical LIVE_UNCHANGED lines still prove the same database, exit 1" \
		bash -c "grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 1 ]"
	ID_BEFORE=16384 ID_AFTER=20000 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=16384" RELEASE_RC=1 ROLLBACK_RC=0 rs
	check "restore.sh: failed release, set-aside database put back but not proven by identity: NOT started, exit 3" \
		bash -c "! grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 3 ]"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=16384" RELEASE_RC=1 ROLLBACK_RC=0 rs
	check "restore.sh: failed release, set-aside database put back and proven by identity: started again, exit 1" \
		bash -c "grep -q 'up -d api web' $T/p1/log && grep -q 'rollback spj_before_restore_1 16384' $T/p1/log && [ \$(cat $T/p1/rc) = 1 ]"
	ID_BEFORE=16384 ID_AFTER=222 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=222" RELEASE_RC=1 ROLLBACK_RC=0 rs
	check "restore.sh: fallback identity 222 is not the original 16384: no put-back, writers stay stopped" \
		bash -c "! grep -q 'rollback spj_before_restore_1' $T/p1/log && ! grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 3 ]"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=not-a-number" RELEASE_RC=1 ROLLBACK_RC=0 rs
	check "restore.sh: nonnumeric fallback identity is not put back automatically" \
		bash -c "! grep -q 'rollback spj_before_restore_1' $T/p1/log && ! grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 3 ]"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=16384\nFALLBACK_OID=222" RELEASE_RC=1 ROLLBACK_RC=0 rs
	check "restore.sh: duplicate fallback identity is not put back automatically" \
		bash -c "! grep -q 'rollback spj_before_restore_1' $T/p1/log && ! grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 3 ]"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=16384" RELEASE_RC=1 ROLLBACK_RC=1 rs
	check "restore.sh: failed release and the put-back failed: NOT started, exit 3" bash -c "! grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 3 ]"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=16384" RELEASE_RC=1 CP_FAIL=1 rs
	check "restore.sh: failed release and the helper copy failed: NOT started, exit 3" \
		bash -c "! grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 3 ] && grep -q 'RESTORE UNRESOLVED' $T/p1/out"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=16384" rs
	check "restore.sh: control, a successful restore starts the API and web, exit 0" bash -c "grep -q 'up -d api web' $T/p1/log && grep -q 'wget -qO- http://127.0.0.1:8080/api/v1/health' $T/p1/log && grep -q 'wget -qO- http://127.0.0.1:3000/login' $T/p1/log && [ \$(cat $T/p1/rc) = 0 ]"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=16384" SPJ_WRITERS_STAY_STOPPED=1 rs
	check "restore.sh: successful restore while a deploy failure is open does not start writers" \
		bash -c "! grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 0 ] && grep -q 'deploy failure is open' $T/p1/out && grep -q 'prepare /tmp/spj-restore.dump 16384' $T/p1/log"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=16384" HEALTH_FAIL=1 SPJ_RESTORE_WAIT=2 rs
	check "restore.sh: health check failure after a successful restore keeps writers stopped, exit 3" \
		bash -c "[ \$(cat $T/p1/rc) = 3 ] && grep -q 'RESTORE UNRESOLVED' $T/p1/out && grep -q 'stop api web' $T/p1/log"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=16384" UP_FAIL=1 rs
	check "restore.sh: restart after a successful swap failed: NOT started as success, exit 3" \
		bash -c "[ \$(cat $T/p1/rc) = 3 ] && grep -q 'RESTORE UNRESOLVED' $T/p1/out && grep -q 'stop api web' $T/p1/log && grep -q 'stay stopped' $T/p1/out"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=16384" UP_FAIL=1 UP_PARTIAL=1 rs
	check "restore.sh: partial start after a successful swap is stopped and verified, exit 3" \
		bash -c "[ \$(cat $T/p1/rc) = 3 ] && grep -q 'stop api web' $T/p1/log && ! grep -qx api $T/p1/log.running && grep -q 'stay stopped' $T/p1/out"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=16384" UP_FAIL=1 UP_PARTIAL=1 STOP_FAIL=1 rs
	check "restore.sh: partial start whose stop fails does not claim stopped" \
		bash -c "[ \$(cat $T/p1/rc) = 3 ] && grep -qx api $T/p1/log.running && ! grep -q 'stay stopped' $T/p1/out && grep -q 'still running' $T/p1/out"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=16384" HEALTH_FAIL=1 STOP_FAIL=1 SPJ_RESTORE_WAIT=2 rs
	check "restore.sh: health timeout with a failed stop does not claim stopped" \
		bash -c "[ \$(cat $T/p1/rc) = 3 ] && grep -qx api $T/p1/log.running && ! grep -q 'stay stopped' $T/p1/out && grep -q 'still running' $T/p1/out"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=16384" WEB_HEALTH_FAIL=1 SPJ_RESTORE_WAIT=2 rs
	check "restore.sh: unhealthy web after a successful restore stops writers, exit 3" \
		bash -c "[ \$(cat $T/p1/rc) = 3 ] && grep -q 'stop api web' $T/p1/log && grep -q 'stay stopped' $T/p1/out"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=16384" HEALTH_FAIL=1 PS_FAIL=1 SPJ_RESTORE_WAIT=2 rs
	check "restore.sh: health timeout with an unreadable service state does not claim stopped" \
		bash -c "[ \$(cat $T/p1/rc) = 3 ] && ! grep -q 'stay stopped' $T/p1/out && grep -q 'state is unknown' $T/p1/out"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=16384" UP_LOST=1 rs
	check "restore.sh: lost start reply after the API and web began is stopped and verified, exit 3" \
		bash -c "[ \$(cat $T/p1/rc) = 3 ] && grep -q 'stop api web' $T/p1/log && ! grep -qx api $T/p1/log.running && ! grep -qx web $T/p1/log.running && grep -q 'stay stopped' $T/p1/out"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=10 PREP_OUT="LIVE_UNCHANGED=16384" UP_FAIL=1 UP_PARTIAL=1 rs
	check "restore.sh: partial restart after a proven unchanged refusal is stopped and verified, exit 3" \
		bash -c "[ \$(cat $T/p1/rc) = 3 ] && grep -q 'stop api web' $T/p1/log && ! grep -qx api $T/p1/log.running && grep -q 'stay stopped' $T/p1/out"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=222" RELEASE_RC=0 rs
	check "restore.sh: fallback identity 222 is not the original 16384: no release, writers stay stopped" \
		bash -c "! grep -q ' api -release' $T/p1/log && ! grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 3 ]"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=\nFALLBACK_OID=" RELEASE_RC=0 rs
	check "restore.sh: empty fallback pair with a live original: no release, writers stay stopped" \
		bash -c "! grep -q ' api -release' $T/p1/log && ! grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 3 ]"
	ID_BEFORE=16384 ID_AFTER=16384 PREP_RC=0 PREP_OUT="FALLBACK=spj_before_restore_1\nFALLBACK_OID=not-a-number" RELEASE_RC=0 rs
	check "restore.sh: malformed fallback identity: no release, writers stay stopped" \
		bash -c "! grep -q ' api -release' $T/p1/log && ! grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 3 ]"
	ID_BEFORE=none ID_AFTER=none PREP_RC=0 PREP_OUT="FALLBACK=\nFALLBACK_OID=" RELEASE_RC=0 rs
	check "restore.sh: empty fallback pair only when the live database was proven absent: release runs, exit 0" \
		bash -c "grep -q ' api -release' $T/p1/log && grep -q 'up -d api web' $T/p1/log && [ \$(cat $T/p1/rc) = 0 ]"
	# protect_add keeps the original names when the old list cannot be copied in full.
	mkdir -p "$T/p1/prot"
	. "$repo/deploy/production/lib.sh"
	printf 'A.dump\nB.dump\n' > "$T/p1/prot/list"
	mkdir -p "$T/p1/prot/bin"
	cat > "$T/p1/prot/bin/cp" <<'SH'
#!/bin/sh
# partial copy: only the first line
head -n 1 "$1" > "$2"
SH
	chmod +x "$T/p1/prot/bin/cp"
	PATH="$T/p1/prot/bin:$PATH" protect_add "$T/p1/prot/list" C.dump && prc=0 || prc=1
	check "protect_add: a partial copy of [A,B] does not publish C and keeps A and B" \
		bash -c "[ $prc = 1 ] && grep -qx A.dump $T/p1/prot/list && grep -qx B.dump $T/p1/prot/list && ! grep -qx C.dump $T/p1/prot/list"
	printf 'A.dump\nB.dump' > "$T/p1/prot/list"
	protect_add "$T/p1/prot/list" C.dump
	check "protect_add: a last line without a newline keeps A and B and adds C" \
		bash -c "grep -qx A.dump $T/p1/prot/list && grep -qx B.dump $T/p1/prot/list && grep -qx C.dump $T/p1/prot/list"
	protect_add "$T/p1/prot/list" C.dump
	check "protect_add: a duplicate name stays one line and keeps the originals" \
		bash -c "[ \$(grep -cx C.dump $T/p1/prot/list) = 1 ] && grep -qx A.dump $T/p1/prot/list && grep -qx B.dump $T/p1/prot/list"
	cat > "$T/p1/prot/bin/mv" <<'SH'
#!/bin/sh
echo "mv: simulated failure" >&2
exit 1
SH
	chmod +x "$T/p1/prot/bin/mv"
	printf 'A.dump\nB.dump\n' > "$T/p1/prot/list"
	PATH="$T/p1/prot/bin:$PATH" protect_add "$T/p1/prot/list" C.dump && prc=0 || prc=1
	check "protect_add: a failed rename keeps A and B and does not publish C" \
		bash -c "[ $prc = 1 ] && grep -qx A.dump $T/p1/prot/list && grep -qx B.dump $T/p1/prot/list && ! grep -qx C.dump $T/p1/prot/list"
	rm -f "$T/p1/prot/bin/mv" "$T/p1/prot/bin/cp"
	unset SPJ_ROOT SPJ_VAR SPJ_LOG_DIR SPJ_CONFIG_DIR SPJ_SECRETS_DIR SPJ_STATE_DIR SPJ_BACKUP_DIR
fi

# --- Part 1b: rollback.sh staging OID, and spj-ops durable markers --------------------------------
if [[ " $parts " == *" 1 "* ]]; then
	mkdir -p "$T/rb/repo/deploy" "$T/rb/repo/backend/internal/db/migrations" "$T/rb/bin"
	cp "${ROLLBACK_SH:-$repo/deploy/rollback.sh}" "$T/rb/repo/deploy/rollback.sh"
	cp "$rdb" "$T/rb/repo/deploy/restore-db.sh"
	echo "-- synthetic" > "$T/rb/repo/backend/internal/db/migrations/00001_init.sql"
	git -C "$T/rb/repo" init -q
	git -C "$T/rb/repo" add .
	git -C "$T/rb/repo" -c user.email=t@example.test -c user.name=t commit -q -m init
	rbcommit=$(git -C "$T/rb/repo" rev-parse HEAD)
	echo synthetic > "$T/rb/backup.dump"
	cat > "$T/rb/bin/docker" <<SH
#!/bin/bash
echo "\$*" >> "\$LOG"
case "\$*" in
	*"image inspect"*) echo "$rbcommit"; exit 0 ;;
	*"spj-restore-db.sh stage"*) printf 'STAGING=spj_restore_1\nSTAGING_OID=%s\n' "\${STAGE_PRINT-444}"; exit 0 ;;
	*"spj-restore-db.sh oid"*)
		[ -z "\${OID_FAIL:-}" ] || exit 1
		if [ -n "\${OID_PRINT_FAIL:-}" ]; then echo "OID=\${STAGE_OID-444}"; exit 1; fi
		if [ -n "\${OID_DUP:-}" ]; then echo "OID=\${STAGE_OID-444}"; echo "OID=\${STAGE_OID-444}"; exit 0; fi
		if [ -n "\${OID_RAW:-}" ]; then printf '%s\n' "\$OID_RAW"; exit 0; fi
		if [ -n "\${OID_AFTER_MIGRATE:-}" ] && grep -q migrate-only "\$LOG"; then echo "OID=\$OID_AFTER_MIGRATE"; exit 0; fi
		echo "OID=\${STAGE_OID-444}"; exit 0 ;;
	*"spj-restore-db.sh identity"*)
		[ -z "\${LIVE_FAIL:-}" ] || exit 1
		if [ -n "\${LIVE_RAW:-}" ]; then printf '%s\n' "\$LIVE_RAW"; exit 0; fi
		echo "LIVE=\$(cat "\$LIVEF" 2>/dev/null || echo 222)"; exit 0 ;;
	*"spj-restore-db.sh discard"*) echo "DISCARD \$*" >> "\$LOG"; exit 0 ;;
	*"spj-restore-db.sh version"*) echo 1; exit 0 ;;
	*"spj-restore-db.sh swap"*)
		echo "SWAP \$*" >> "\$LOG"
		if [ -n "\${SWAP_LOST:-}" ]; then echo 444 > "\$LIVEF"; exit 1; fi
		if [ -n "\${SWAP_UNCHANGED:-}" ]; then echo "LIVE_UNCHANGED=\$(cat "\$LIVEF")"; exit 1; fi
		if [ -n "\${SWAP_CHANGED:-}" ]; then echo 444 > "\$LIVEF"; echo "swap failed"; exit 1; fi
		echo 111 > "\$LIVEF"
		if [ -n "\${SWAP_OUT+x}" ]; then printf '%b' "\$SWAP_OUT"; exit 0; fi
		printf 'FALLBACK=spj_before_restore_1\nFALLBACK_OID=222\n'; exit 0 ;;
	*"migrate-only"*) echo "MIGRATE \$*" >> "\$LOG"; exit 0 ;;
	*"up -d web caddy"*) [ -z "\${WEB_FAIL:-}" ] || exit 1; exit 0 ;;
esac
exit 0
SH
	chmod +x "$T/rb/bin/docker"
	echo 222 > "$T/rb/live"
	rb() {
		: > "$T/rb/log"
		echo "${LIVE0:-222}" > "$T/rb/live"
		(cd "$T/rb/repo/deploy" && printf 'ROLLBACK\n' | env PATH="$T/rb/bin:$PATH" LOG="$T/rb/log" LIVEF="$T/rb/live" SPJ_WRITERS_STAY_STOPPED="${SPJ_WRITERS_STAY_STOPPED:-}" \
			STAGE_OID="${STAGE_OID-444}" STAGE_PRINT="${STAGE_PRINT-444}" OID_FAIL="${OID_FAIL:-}" \
			OID_AFTER_MIGRATE="${OID_AFTER_MIGRATE:-}" WEB_FAIL="${WEB_FAIL:-}" \
			OID_PRINT_FAIL="${OID_PRINT_FAIL:-}" OID_DUP="${OID_DUP:-}" OID_RAW="${OID_RAW:-}" \
			LIVE_FAIL="${LIVE_FAIL:-}" LIVE_RAW="${LIVE_RAW:-}" \
			SWAP_LOST="${SWAP_LOST:-}" SWAP_UNCHANGED="${SWAP_UNCHANGED:-}" SWAP_CHANGED="${SWAP_CHANGED:-}" \
			${SWAP_OUT+SWAP_OUT="$SWAP_OUT"} \
			sh ./rollback.sh "$T/rb/backup.dump" "${RBREF:-$rbcommit}") > "$T/rb/out" 2>&1
		echo $? > "$T/rb/rc"
		unset STAGE_OID STAGE_PRINT OID_FAIL OID_AFTER_MIGRATE WEB_FAIL OID_PRINT_FAIL OID_DUP OID_RAW LIVE_FAIL LIVE_RAW SWAP_LOST SWAP_UNCHANGED SWAP_CHANGED SWAP_OUT LIVE0 RBREF SPJ_WRITERS_STAY_STOPPED
	}
	STAGE_OID=444 rb
	check "rollback.sh: swap is called with the original staging OID and the bound live identity" \
		bash -c "grep -q 'swap spj_restore_1 444 222' $T/rb/log && [ \$(cat $T/rb/rc) = 0 ]"
	SPJ_WRITERS_STAY_STOPPED=1 rb
	check "rollback.sh: successful rollback while a deploy failure is open does not start writers" \
		bash -c "[ \$(cat $T/rb/rc) = 0 ] && ! grep -q 'up -d api' $T/rb/log && ! grep -q 'up -d web' $T/rb/log && grep -q 'deploy failure is open' $T/rb/out && grep -q 'swap spj_restore_1 444 222' $T/rb/log"
	STAGE_OID=555 rb
	check "rollback.sh: same-name replacement before swap is refused, live database not swapped" \
		bash -c "! grep -q 'swap spj_restore_1' $T/rb/log && [ \$(cat $T/rb/rc) != 0 ]"
	STAGE_OID=444 WEB_FAIL=1 rb
	check "rollback.sh: web/caddy start failure after a healthy rollback is partial, not a safe refusal or unexpected stop" \
		bash -c "[ \$(cat $T/rb/rc) = 4 ] && grep -q 'starting web and caddy failed' $T/rb/out && ! grep -q 'stopped unexpectedly' $T/rb/out"
	STAGE_OID=555 rb
	check "rollback.sh: same-name replacement before migration: no migrate, no swap, no discard" \
		bash -c "! grep -q migrate-only $T/rb/log && ! grep -q 'swap spj_restore_1' $T/rb/log && ! grep -q DISCARD $T/rb/log && [ \$(cat $T/rb/rc) != 0 ]"
	OID_AFTER_MIGRATE=555 rb
	check "rollback.sh: same-name replacement after migration: no swap, replacement kept" \
		bash -c "grep -q migrate-only $T/rb/log && ! grep -q 'swap spj_restore_1' $T/rb/log && ! grep -q DISCARD $T/rb/log && [ \$(cat $T/rb/rc) != 0 ]"
	STAGE_PRINT='' rb
	check "rollback.sh: empty staging identity is refused before migration, staging not dropped by name" \
		bash -c "! grep -q migrate-only $T/rb/log && ! grep -q DISCARD $T/rb/log && [ \$(cat $T/rb/rc) != 0 ]"
	STAGE_PRINT=44x rb
	check "rollback.sh: malformed staging identity is refused before migration, staging not dropped by name" \
		bash -c "! grep -q migrate-only $T/rb/log && ! grep -q DISCARD $T/rb/log && [ \$(cat $T/rb/rc) != 0 ]"
	OID_FAIL=1 rb
	check "rollback.sh: staging identity lookup failure is refused before migration" \
		bash -c "! grep -q migrate-only $T/rb/log && ! grep -q 'swap spj_restore_1' $T/rb/log && [ \$(cat $T/rb/rc) != 0 ]"
	STAGE_OID='' rb
	check "rollback.sh: missing staging database is refused before migration" \
		bash -c "! grep -q migrate-only $T/rb/log && ! grep -q 'swap spj_restore_1' $T/rb/log && [ \$(cat $T/rb/rc) != 0 ]"
	STAGE_OID=444 rb
	check "rollback.sh: control, identity checked before migration, then swap" \
		bash -c "awk '/oid spj_restore_1/ && !o {o=NR} /migrate-only/ && !m {m=NR} /swap spj_restore_1 444/ && !s {s=NR} END{exit !(o && m && s && o<m && m<s)}' $T/rb/log && [ \$(cat $T/rb/rc) = 0 ]"
	OID_PRINT_FAIL=1 rb
	check "rollback.sh: OID printed then exit 1: no migrate, no swap" \
		bash -c "! grep -q migrate-only $T/rb/log && ! grep -q 'swap spj_restore_1' $T/rb/log && [ \$(cat $T/rb/rc) != 0 ]"
	OID_DUP=1 rb
	check "rollback.sh: duplicate OID lines: no migrate, no swap" \
		bash -c "! grep -q migrate-only $T/rb/log && ! grep -q 'swap spj_restore_1' $T/rb/log && [ \$(cat $T/rb/rc) != 0 ]"
	OID_RAW='OID=444x' rb
	check "rollback.sh: malformed OID: no migrate, no swap" \
		bash -c "! grep -q migrate-only $T/rb/log && ! grep -q 'swap spj_restore_1' $T/rb/log && [ \$(cat $T/rb/rc) != 0 ]"
	SWAP_LOST=1 rb
	check "rollback.sh: lost swap reply after the live OID changed: exit 3, not called unchanged" \
		bash -c "[ \$(cat $T/rb/rc) = 3 ] && [ \"\$(cat $T/rb/live)\" = 444 ] && ! grep -q 'database was not changed' $T/rb/out"
	SWAP_CHANGED=1 rb
	check "rollback.sh: swap exit 1 and live identity changed: exit 3, copies kept" \
		bash -c "[ \$(cat $T/rb/rc) = 3 ] && ! grep -q DISCARD $T/rb/log"
	LIVE_FAIL=1 rb
	check "rollback.sh: live identity unreadable before staging: no stage, no swap, refused" \
		bash -c "! grep -q 'stage ' $T/rb/log && ! grep -q 'swap spj_restore_1' $T/rb/log && [ \$(cat $T/rb/rc) = 1 ]"
	LIVE0=none SWAP_UNCHANGED=1 rb
	check "rollback.sh: absent at start, swap proves LIVE_UNCHANGED=none and readback matches: exit 1" \
		bash -c "[ \$(cat $T/rb/rc) = 1 ] && grep -q 'database was not changed' $T/rb/out"
	SWAP_UNCHANGED=1 rb
	check "rollback.sh: genuine unchanged swap with matching readback: exit 1" \
		bash -c "[ \$(cat $T/rb/rc) = 1 ] && grep -q 'database was not changed' $T/rb/out"
	RBREF=HEAD rb
	check "rollback.sh: mutable ref HEAD is refused before any database change" \
		bash -c "[ \$(cat $T/rb/rc) != 0 ] && ! grep -q 'swap spj_restore_1' $T/rb/log && ! grep -q 'stop api' $T/rb/log"
	SWAP_OUT='' rb
	check "rollback.sh: swap success without a fallback pair does not start the API" \
		bash -c "[ \$(cat $T/rb/rc) = 3 ] && ! grep -q 'up -d api' $T/rb/log"
	SWAP_OUT='FALLBACK=spj_before_restore_1\nFALLBACK_OID=999\n' rb
	check "rollback.sh: fallback identity 999 is not the original 222: API not started" \
		bash -c "[ \$(cat $T/rb/rc) = 3 ] && ! grep -q 'up -d api' $T/rb/log"
	SWAP_OUT='FALLBACK=\nFALLBACK_OID=\n' rb
	check "rollback.sh: empty fallback pair with a live original does not start the API" \
		bash -c "[ \$(cat $T/rb/rc) = 3 ] && ! grep -q 'up -d api' $T/rb/log"

	# spj-ops restore with stand-in docker: durable marker before the script, FAILED on uncertainty,
	# existing FAILED kept, writers never inferred as stopped.
	ops=$repo/deploy/production/spj-ops
	mkdir -p "$T/ops/root/deploy/production" "$T/ops/var/state" "$T/ops/var/config" "$T/ops/var/secrets" "$T/ops/var/backups" "$T/ops/log" "$T/ops/bin"
	cp "$ops" "$T/ops/root/deploy/production/spj-ops"
	cp "$repo/deploy/production/lib.sh" "$T/ops/root/deploy/production/lib.sh"
	printf '#!/bin/sh\n[ -f "$SPJ_STATE_DIR/IN_PROGRESS" ] || { echo missing-in-progress; exit 9; }\necho "restore-ran $*" >> "$SPJ_VAR/ran"\nexit ${STUB_RC:-0}\n' > "$T/ops/root/deploy/restore.sh"
	chmod +x "$T/ops/root/deploy/restore.sh"
	printf 'APP_ENV=staging\nDOMAIN=example.test\n' > "$T/ops/var/config/compose.env"
	printf 'x\n' > "$T/ops/var/config/api.env"
	chmod 700 "$T/ops/var/secrets"
	printf 'SPJ_OWNER_PASSWORD=synthetic-owner\n' > "$T/ops/var/secrets/owner.env"
	printf 'POSTGRES_PASSWORD=x\n' > "$T/ops/var/secrets/compose.env"
	printf 'JWT_SECRET=x\n' > "$T/ops/var/secrets/api.env"
	chmod 600 "$T/ops/var/secrets/"*
	echo dump > "$T/ops/var/backups/spj-test.dump"
	sum=$(sha256sum < "$T/ops/var/backups/spj-test.dump" | cut -d' ' -f1)
	mkdir -p "$T/ops/var/backups/meta"
	echo "$sum  spj-test.dump" > "$T/ops/var/backups/meta/spj-test.dump.sha256"
	cat > "$T/ops/bin/docker" <<'SH'
#!/bin/bash
# Minimal compose stand-in for spj-ops restore: copy, checksum record, verify.
case "$*" in
	*"--entrypoint cat backup"*) cat "$SPJ_BACKUP_DIR/spj-test.dump"; exit 0 ;;
	*"meta/"*) printf 'HAVE\n%s  spj-test.dump\n' "$(sha256sum < "$SPJ_BACKUP_DIR/spj-test.dump" | cut -d' ' -f1)"; exit 0 ;;
	*"verify"*) exit 0 ;;
esac
exit 0
SH
	chmod +x "$T/ops/bin/docker"
	opsrun() {
		rm -f "$T/ops/var/ran"
		(cd "$T/ops/root/deploy" && printf 'RESTORE\n' | env PATH="$T/ops/bin:$PATH" \
			SPJ_ROOT="$T/ops/root" SPJ_VAR="$T/ops/var" SPJ_LOG_DIR="$T/ops/log" \
			SPJ_BACKUP_DIR="$T/ops/var/backups" STUB_RC="${STUB_RC:-0}" \
			sh production/spj-ops restore spj-test.dump) > "$T/ops/out" 2>&1
		echo $? > "$T/ops/rc"
	}
	STUB_RC=0 opsrun
	check "spj-ops restore: IN_PROGRESS is written before the restore script, cleared on success" \
		bash -c "[ \$(cat $T/ops/rc) = 0 ] && grep -q restore-ran $T/ops/var/ran && [ ! -e $T/ops/var/state/IN_PROGRESS ] && [ ! -e $T/ops/var/state/FAILED ]"
	STUB_RC=1 opsrun
	check "spj-ops restore: proven refusal (exit 1) clears IN_PROGRESS and writes no FAILED" \
		bash -c "[ \$(cat $T/ops/rc) = 1 ] && [ ! -e $T/ops/var/state/IN_PROGRESS ] && [ ! -e $T/ops/var/state/FAILED ]"
	STUB_RC=3 opsrun
	check "spj-ops restore: uncertain exit writes FAILED with writers=unknown and blocks as unresolved" \
		bash -c "[ \$(cat $T/ops/rc) = 3 ] && grep -qx 'writers=unknown' $T/ops/var/state/FAILED && grep -qx 'kind=restore' $T/ops/var/state/FAILED && [ ! -e $T/ops/var/state/IN_PROGRESS ]"
	printf 'time=old\nkind=deploy\nwriters=stopped\nreason=earlier deploy\n' > "$T/ops/var/state/FAILED"
	STUB_RC=3 opsrun
	check "spj-ops restore: an existing FAILED marker is preserved" \
		bash -c "grep -qx 'reason=earlier deploy' $T/ops/var/state/FAILED && grep -qx 'kind=deploy' $T/ops/var/state/FAILED"
	rm -f "$T/ops/var/state/FAILED"
	# deploy.sh refuses while FAILED or IN_PROGRESS is open.
	mkdir -p "$T/ops/var/state"
	echo blocked > "$T/ops/var/state/FAILED"
	(cd "$repo/deploy/production" && env SPJ_ROOT="$T/ops/root" SPJ_VAR="$T/ops/var" SPJ_LOG_DIR="$T/ops/log" \
		sh ./deploy.sh deploy 0123456789abcdef0123456789abcdef01234567 1 manual) > "$T/ops/dep.out" 2>&1 || true
	check "deploy is refused while a restore failure marker is open" grep -q 'not resolved' "$T/ops/dep.out"
	rm -f "$T/ops/var/state/FAILED"
	echo interrupted > "$T/ops/var/state/IN_PROGRESS"
	(cd "$repo/deploy/production" && env SPJ_ROOT="$T/ops/root" SPJ_VAR="$T/ops/var" SPJ_LOG_DIR="$T/ops/log" \
		sh ./deploy.sh deploy 0123456789abcdef0123456789abcdef01234567 1 manual) > "$T/ops/dep.out" 2>&1 || true
	check "deploy is refused while a restore is still in progress" grep -q 'interrupted or left unresolved' "$T/ops/dep.out"
	# Interrupted spj-ops restore: resolve must clear the marker, then a restore can run again.
	printf 'time=2026-12-20T16:00:00Z\nkind=restore\ncommit=none\nreason=spj-ops restore of spj-test.dump started\n' > "$T/ops/var/state/IN_PROGRESS"
	STUB_RC=0 opsrun
	check "restore is refused while a restore marker is open" \
		bash -c "[ \$(cat $T/ops/rc) = 1 ] && grep -q 'still in progress' $T/ops/out && [ -e $T/ops/var/state/IN_PROGRESS ] && [ ! -e $T/ops/var/ran ]"
	printf 'RESOLVED\n' | script -qc "env SPJ_ROOT=$T/ops/root SPJ_VAR=$T/ops/var SPJ_LOG_DIR=$T/ops/log sh $repo/deploy/production/deploy.sh resolve" /dev/null > "$T/ops/res.out" 2>&1 || true
	check "resolve clears an interrupted restore marker" bash -c "[ ! -e $T/ops/var/state/IN_PROGRESS ] && grep -q resolved $T/ops/res.out"
	STUB_RC=0 opsrun
	check "after that resolve, a restore runs again" bash -c "[ \$(cat $T/ops/rc) = 0 ] && grep -q restore-ran $T/ops/var/ran"
	printf 'time=2026-12-20T16:00:00Z\nkind=rollback\ncommit=none\nreason=spj-ops rollback of spj-test.dump started\n' > "$T/ops/var/state/IN_PROGRESS"
	printf 'RESOLVED\n' | script -qc "env SPJ_ROOT=$T/ops/root SPJ_VAR=$T/ops/var SPJ_LOG_DIR=$T/ops/log sh $repo/deploy/production/deploy.sh resolve" /dev/null > "$T/ops/res.out" 2>&1 || true
	check "resolve clears an interrupted rollback marker" bash -c "[ ! -e $T/ops/var/state/IN_PROGRESS ] && grep -q resolved $T/ops/res.out"
	# A deploy's own interrupted marker still allows restore and rollback; the deploy marker stays.
	printf '2026-12-20T16:00:00Z 0123456789abcdef0123456789abcdef01234567\n' > "$T/ops/var/state/IN_PROGRESS"
	STUB_RC=0 opsrun
	check "restore is allowed while a deploy marker is open, and that marker stays" \
		bash -c "[ \$(cat $T/ops/rc) = 0 ] && grep -q '0123456789abcdef0123456789abcdef01234567' $T/ops/var/state/IN_PROGRESS"
	printf '#!/bin/sh\n[ -f "$SPJ_STATE_DIR/IN_PROGRESS" ] || { echo missing-in-progress; exit 9; }\necho "rollback-ran $*" >> "$SPJ_VAR/ran"\nexit ${STUB_RC:-0}\n' > "$T/ops/root/deploy/rollback.sh"
	chmod +x "$T/ops/root/deploy/rollback.sh"
	git -C "$T/ops/root" init -q
	git -C "$T/ops/root" add .
	git -C "$T/ops/root" -c user.email=t@example.test -c user.name=t commit -q -m init
	opsc=$(git -C "$T/ops/root" rev-parse HEAD)
	printf '%s\n' "$opsc" > "$T/ops/var/state/current_commit"
	rm -f "$T/ops/var/ran"
	(cd "$T/ops/root/deploy" && printf 'ROLLBACK\n' | env PATH="$T/ops/bin:$PATH" \
		SPJ_ROOT="$T/ops/root" SPJ_VAR="$T/ops/var" SPJ_LOG_DIR="$T/ops/log" \
		SPJ_BACKUP_DIR="$T/ops/var/backups" STUB_RC=0 \
		sh production/spj-ops rollback spj-test.dump "$opsc") > "$T/ops/rb.out" 2>&1
	echo $? > "$T/ops/rb.rc"
	check "rollback is allowed while a deploy marker is open, and that marker stays" \
		bash -c "[ \$(cat $T/ops/rb.rc) = 0 ] && grep -q rollback-ran $T/ops/var/ran && grep -q '0123456789abcdef0123456789abcdef01234567' $T/ops/var/state/IN_PROGRESS"
	rm -f "$T/ops/var/state/IN_PROGRESS" "$T/ops/var/state/current_commit" "$T/ops/var/state/rolled-back-commits"
	# Durable rollback outcomes through the outer wrapper.
	printf '%s\n' "$opsc" > "$T/ops/var/state/current_commit"
	opsrb() {
		rm -f "$T/ops/var/ran"
		(cd "$T/ops/root/deploy" && printf 'ROLLBACK\n' | env PATH="$T/ops/bin:$PATH" \
			SPJ_ROOT="$T/ops/root" SPJ_VAR="$T/ops/var" SPJ_LOG_DIR="$T/ops/log" \
			SPJ_BACKUP_DIR="$T/ops/var/backups" STUB_RC="${STUB_RC:-0}" TARGET_GONE="${TARGET_GONE:-}" \
			sh production/spj-ops rollback spj-test.dump "$opsc") > "$T/ops/rb.out" 2>&1
		echo $? > "$T/ops/rb.rc"
	}
	printf '#!/bin/sh\n[ -f "$SPJ_STATE_DIR/IN_PROGRESS" ] || { echo missing-in-progress; exit 9; }\necho "rollback-ran $*" >> "$SPJ_VAR/ran"\n[ -z "${TARGET_GONE:-}" ] || rm -rf "$SPJ_ROOT/.git"\necho "Rolled back to stub"\nexit ${STUB_RC:-0}\n' > "$T/ops/root/deploy/rollback.sh"
	chmod +x "$T/ops/root/deploy/rollback.sh"
	STUB_RC=0 opsrb
	check "spj-ops rollback: verified success writes and reads back the original target" \
		bash -c "[ \$(cat $T/ops/rb.rc) = 0 ] && [ \"\$(cat $T/ops/var/state/current_commit)\" = $opsc ] && [ ! -e $T/ops/var/state/IN_PROGRESS ] && [ ! -e $T/ops/var/state/FAILED ] && grep -q 'manual-rollback' $T/ops/log/deploy.log"
	STUB_RC=1 opsrb
	check "spj-ops rollback: genuine refusal leaves the commit record and writes no FAILED" \
		bash -c "[ \$(cat $T/ops/rb.rc) = 1 ] && [ \"\$(cat $T/ops/var/state/current_commit)\" = $opsc ] && [ ! -e $T/ops/var/state/FAILED ] && [ ! -e $T/ops/var/state/IN_PROGRESS ]"
	STUB_RC=4 opsrb
	check "spj-ops rollback: partial web/caddy start stays blocked, not treated as a safe refusal" \
		bash -c "[ \$(cat $T/ops/rb.rc) != 0 ] && [ \$(cat $T/ops/rb.rc) != 1 ] && grep -qx 'kind=rollback' $T/ops/var/state/FAILED && [ ! -e $T/ops/var/state/IN_PROGRESS ]"
	(cd "$repo/deploy/production" && env SPJ_ROOT="$T/ops/root" SPJ_VAR="$T/ops/var" SPJ_LOG_DIR="$T/ops/log" \
		sh ./deploy.sh deploy 0123456789abcdef0123456789abcdef01234567 1 manual) > "$T/ops/dep.out" 2>&1 || true
	check "deploy is refused while a partial rollback is unresolved" grep -q 'not resolved' "$T/ops/dep.out"
	printf 'RESOLVED\n' | script -qc "env SPJ_ROOT=$T/ops/root SPJ_VAR=$T/ops/var SPJ_LOG_DIR=$T/ops/log sh $repo/deploy/production/deploy.sh resolve" /dev/null > "$T/ops/res.out" 2>&1 || true
	check "operator resolve clears a partial rollback marker" bash -c "[ ! -e $T/ops/var/state/FAILED ] && grep -q resolved $T/ops/res.out"
	rm -f "$T/ops/var/state/current_commit"
	mkdir "$T/ops/var/state/current_commit"
	printf '%s\n' "$opsc" > "$T/ops/var/state/previous_commit"
	# current_check refuses a folder, so plant a file then replace it after the script starts: use a directory only for the write.
	rmdir "$T/ops/var/state/current_commit"
	printf '%s\n' "$opsc" > "$T/ops/var/state/current_commit"
	printf '#!/bin/sh\n[ -f "$SPJ_STATE_DIR/IN_PROGRESS" ] || exit 9\necho rollback-ran >> "$SPJ_VAR/ran"\nrm -f "$SPJ_STATE_DIR/current_commit"\nmkdir "$SPJ_STATE_DIR/current_commit"\necho "Rolled back to stub"\nexit 0\n' > "$T/ops/root/deploy/rollback.sh"
	chmod +x "$T/ops/root/deploy/rollback.sh"
	STUB_RC=0 opsrb
	check "spj-ops rollback: current_commit write failure stays blocked and does not claim the next deploy runs normally" \
		bash -c "[ \$(cat $T/ops/rb.rc) != 0 ] && [ \$(cat $T/ops/rb.rc) != 1 ] && [ -e $T/ops/var/state/FAILED ] && ! grep -q 'the next deploy runs normally' $T/ops/rb.out && [ \$(grep -c 'Rolled back to stub' $T/ops/rb.out) -le 1 ]"
	rm -rf "$T/ops/var/state/current_commit" "$T/ops/var/state/FAILED"
	printf '%s\n' "$opsc" > "$T/ops/var/state/current_commit"
	git -C "$T/ops/root" rev-parse HEAD >/dev/null
	printf '#!/bin/sh\n[ -f "$SPJ_STATE_DIR/IN_PROGRESS" ] || exit 9\necho rollback-ran >> "$SPJ_VAR/ran"\n[ -z "${TARGET_GONE:-}" ] || rm -rf "$SPJ_ROOT/.git"\necho "Rolled back to stub"\nexit 0\n' > "$T/ops/root/deploy/rollback.sh"
	chmod +x "$T/ops/root/deploy/rollback.sh"
	TARGET_GONE=1 opsrb
	check "spj-ops rollback: missing target after a reported success stays blocked" \
		bash -c "[ \$(cat $T/ops/rb.rc) != 0 ] && [ \$(cat $T/ops/rb.rc) != 1 ] && [ -e $T/ops/var/state/FAILED ]"
	git -C "$T/ops/root" init -q
	git -C "$T/ops/root" add .
	git -C "$T/ops/root" -c user.email=t@example.test -c user.name=t commit -q -m init2
	opsc=$(git -C "$T/ops/root" rev-parse HEAD)
	printf '%s\n' "$opsc" > "$T/ops/var/state/current_commit"
	rm -f "$T/ops/var/state/FAILED" "$T/ops/var/state/IN_PROGRESS"
	printf '#!/bin/sh\n[ -f "$SPJ_STATE_DIR/IN_PROGRESS" ] || exit 9\necho rollback-ran >> "$SPJ_VAR/ran"\nexit 0\n' > "$T/ops/root/deploy/rollback.sh"
	chmod +x "$T/ops/root/deploy/rollback.sh"
	STUB_RC=0 opsrb
	check "spj-ops rollback: after recovery a verified rollback succeeds again" \
		bash -c "[ \$(cat $T/ops/rb.rc) = 0 ] && [ \"\$(cat $T/ops/var/state/current_commit)\" = $opsc ] && [ ! -e $T/ops/var/state/FAILED ]"

	# Real wrapper and real rollback.sh together: lost swap reply, protection list, moving ref.
	mkdir -p "$T/real/root/deploy/production" "$T/real/root/backend/internal/db/migrations" "$T/real/var/state" "$T/real/var/config" "$T/real/var/secrets" "$T/real/var/backups/meta" "$T/real/log" "$T/real/bin"
	cp "$repo/deploy/production/spj-ops" "$repo/deploy/production/lib.sh" "$T/real/root/deploy/production/"
	cp "${ROLLBACK_SH:-$repo/deploy/rollback.sh}" "$rdb" "$T/real/root/deploy/"
	printf '#!/bin/sh\nexit 0\n' > "$T/real/root/deploy/migrate.sh"
	echo "-- a" > "$T/real/root/backend/internal/db/migrations/00001_init.sql"
	git -C "$T/real/root" init -q && git -C "$T/real/root" add . && git -C "$T/real/root" -c user.email=t@example.test -c user.name=t commit -q -m a
	realA=$(git -C "$T/real/root" rev-parse HEAD)
	echo "-- b" > "$T/real/root/backend/internal/db/migrations/00002_next.sql"
	git -C "$T/real/root" add . && git -C "$T/real/root" -c user.email=t@example.test -c user.name=t commit -q -m b
	realB=$(git -C "$T/real/root" rev-parse HEAD)
	printf 'APP_ENV=staging\nDOMAIN=example.test\n' > "$T/real/var/config/compose.env"
	printf 'x\n' > "$T/real/var/config/api.env"
	chmod 700 "$T/real/var/secrets"
	printf 'SPJ_OWNER_PASSWORD=x\n' > "$T/real/var/secrets/owner.env"
	printf 'POSTGRES_PASSWORD=x\n' > "$T/real/var/secrets/compose.env"
	printf 'JWT_SECRET=x\n' > "$T/real/var/secrets/api.env"
	chmod 600 "$T/real/var/secrets/"*
	echo dump > "$T/real/var/backups/spj-test.dump"
	realsum=$(sha256sum < "$T/real/var/backups/spj-test.dump" | cut -d' ' -f1)
	echo "$realsum  spj-test.dump" > "$T/real/var/backups/meta/spj-test.dump.sha256"
	cat > "$T/real/bin/docker" <<'SH'
#!/bin/bash
case "$*" in
	*"verify"*) exit 0 ;;
	*"--entrypoint cat backup"*)
		n=$(basename "${@: -1}"); cat "$SPJ_BACKUP_DIR/$n"; exit 0 ;;
	*"meta/"*)
		n=${@: -1}
		printf 'HAVE\n%s  %s\n' "$(sha256sum < "$SPJ_BACKUP_DIR/$n" | cut -d' ' -f1)" "$n"; exit 0 ;;
	*"image inspect"*) echo "${IMAGE_COMMIT}"; exit 0 ;;
	*"spj-restore-db.sh stage"*) printf 'STAGING=spj_restore_1\nSTAGING_OID=444\n'; exit 0 ;;
	*"spj-restore-db.sh oid"*) echo OID=444; exit 0 ;;
	*"spj-restore-db.sh identity"*) echo "LIVE=$(cat "$LIVEF")"; exit 0 ;;
	*"spj-restore-db.sh version"*) echo "${SCHEMA:-1}"; exit 0 ;;
	*"spj-restore-db.sh swap"*)
		if [ -n "${SWAP_LOST:-}" ]; then echo 444 > "$LIVEF"; exit 1; fi
		echo 444 > "$LIVEF"
		printf 'FALLBACK=spj_before_restore_1\nFALLBACK_OID=222\n'; exit 0 ;;
	*"compose"*"ps"*) exit 0 ;;
esac
exit 0
SH
	chmod +x "$T/real/bin/docker"
	realrb() {
		echo "${LIVE0:-222}" > "$T/real/live"
		rm -f "$T/real/var/state/FAILED"
		[ -n "${KEEP_MARK:-}" ] || rm -f "$T/real/var/state/IN_PROGRESS"
		printf '%s\n' "${CUR:-$realB}" > "$T/real/var/state/current_commit"
		(cd "$T/real/root/deploy" && printf 'ROLLBACK\n' | env PATH="$T/real/bin:$PATH" \
			SPJ_ROOT="$T/real/root" SPJ_VAR="$T/real/var" SPJ_LOG_DIR="$T/real/log" \
			SPJ_BACKUP_DIR="$T/real/var/backups" LIVEF="$T/real/live" \
			IMAGE_COMMIT="${IMAGE_COMMIT:-$realA}" SCHEMA="${SCHEMA:-1}" SWAP_LOST="${SWAP_LOST:-}" \
			sh production/spj-ops rollback spj-test.dump "${TARGET:-$realA}") > "$T/real/out" 2>&1
		echo $? > "$T/real/rc"
		unset SWAP_LOST IMAGE_COMMIT SCHEMA TARGET CUR LIVE0
	}
	SWAP_LOST=1 realrb
	check "wrapper and child: lost swap reply after live OID 222 became 444 is unresolved, FAILED kept" \
		bash -c "[ \$(cat $T/real/rc) = 3 ] && [ \"\$(cat $T/real/live)\" = 444 ] && [ -e $T/real/var/state/FAILED ] && [ ! -e $T/real/var/state/IN_PROGRESS ] && ! grep -q 'database was not changed' $T/real/out"
	realrb
	check "wrapper and child: unchanged target control rolls back to A and records A" \
		bash -c "[ \$(cat $T/real/rc) = 0 ] && [ \"\$(cat $T/real/var/state/current_commit)\" = $realA ] && grep -q 'Rolled back to $realA' $T/real/out"
	# Moving branch: wrapper resolves A, then the branch becomes B before the child looks it up.
	git -C "$T/real/root" branch -f moving "$realA"
	cat > "$T/real/bin/git" <<SH
#!/bin/bash
real=/usr/bin/git
if [ "\$1" = "-C" ] && [ "\$3" = "rev-parse" ] && [ "\$4" = "--verify" ]; then
	out=\$("\$real" "\$@"); st=\$?
	n=\$(cat "$T/real/gitn" 2>/dev/null || echo 0); n=\$((n+1)); echo "\$n" > "$T/real/gitn"
	if [ "\$n" -eq 1 ]; then "\$real" -C "$T/real/root" branch -f moving "$realB" >/dev/null; fi
	printf '%s\n' "\$out"; exit \$st
fi
exec "\$real" "\$@"
SH
	chmod +x "$T/real/bin/git"
	rm -f "$T/real/gitn"
	IMAGE_COMMIT=$realB SCHEMA=2 TARGET=moving CUR=$realB realrb
	check "wrapper and child: a branch that moves from A to B does not roll back to B while the record stays A" \
		bash -c "! grep -q 'Rolled back to $realB' $T/real/out && [ \"\$(cat $T/real/var/state/current_commit)\" != $realA ]"
	rm -f "$T/real/bin/git"
	IMAGE_COMMIT=$realA SCHEMA=1 TARGET=$realA CUR=$realB realrb
	check "A5: unchanged target control agrees on image, child, release and current_commit" \
		bash -c "[ \$(cat $T/real/rc) = 0 ] && [ \"\$(cat $T/real/var/state/current_commit)\" = $realA ] && grep -q 'Rolled back to $realA' $T/real/out && grep -q '\"commit\":\"$realA\"' $T/real/log/deploy.log"
	IMAGE_COMMIT=$realB SCHEMA=2 TARGET=$realA CUR=$realB realrb
	check "A5: mismatched images refuse before the database changes" \
		bash -c "[ \$(cat $T/real/rc) != 0 ] && ! grep -q 'swap ' $T/real/out && [ \"\$(cat $T/real/live)\" = 222 ]"
	TARGET=0000000000000000000000000000000000000000 CUR=$realB realrb
	check "A5: a missing target does not change the deployed commit" \
		bash -c "[ \$(cat $T/real/rc) != 0 ] && [ \"\$(cat $T/real/var/state/current_commit)\" = $realB ]"
	# Protection list without a final newline, then a partial rollback of a second name.
	N2=spj-predeploy-2026-12-02_100000-bbbbbbbbbbbb.dump
	echo dump2 > "$T/real/var/backups/$N2"
	echo "$(sha256sum < "$T/real/var/backups/$N2" | cut -d' ' -f1)  $N2" > "$T/real/var/backups/meta/$N2.sha256"
	printf 'spj-predeploy-2026-12-01_100000-aaaaaaaaaaaa.dump' > "$T/real/var/state/protected-backups"
	printf '#!/bin/sh\necho partial\nexit 4\n' > "$T/real/root/deploy/rollback.sh"
	chmod +x "$T/real/root/deploy/rollback.sh"
	printf '%s\n' "$realA" > "$T/real/var/state/current_commit"
	rm -f "$T/real/var/state/FAILED" "$T/real/var/state/IN_PROGRESS"
	(cd "$T/real/root/deploy" && printf 'ROLLBACK\n' | env PATH="$T/real/bin:$PATH" \
		SPJ_ROOT="$T/real/root" SPJ_VAR="$T/real/var" SPJ_LOG_DIR="$T/real/log" \
		SPJ_BACKUP_DIR="$T/real/var/backups" \
		sh production/spj-ops rollback "$N2" "$realA") > "$T/real/prot.out" 2>&1
	echo $? > "$T/real/prot.rc"
	check "protection list without a final newline keeps both names as exact lines" \
		bash -c "grep -qxF spj-predeploy-2026-12-01_100000-aaaaaaaaaaaa.dump $T/real/var/state/protected-backups && grep -qxF $N2 $T/real/var/state/protected-backups"
	check "protection failure is not reported as backups_protected=yes" \
		bash -c "grep -qxF spj-predeploy-2026-12-01_100000-aaaaaaaaaaaa.dump $T/real/var/state/protected-backups && grep -qxF $N2 $T/real/var/state/protected-backups && grep -qx 'backups_protected=yes' $T/real/var/state/FAILED"
	# duplicate name is not appended twice; unwritable list reports protection failure
	printf 'spj-predeploy-2026-12-01_100000-aaaaaaaaaaaa.dump\n%s\n' "$N2" > "$T/real/var/state/protected-backups"
	rm -f "$T/real/var/state/FAILED"
	(cd "$T/real/root/deploy" && printf 'ROLLBACK\n' | env PATH="$T/real/bin:$PATH" \
		SPJ_ROOT="$T/real/root" SPJ_VAR="$T/real/var" SPJ_LOG_DIR="$T/real/log" \
		SPJ_BACKUP_DIR="$T/real/var/backups" \
		sh production/spj-ops rollback "$N2" "$realA") > "$T/real/dup.out" 2>&1 || true
	check "duplicate protected name stays one exact line" \
		bash -c "[ \$(grep -cxF $N2 $T/real/var/state/protected-backups) = 1 ]"
	rm -f "$T/real/var/state/protected-backups" "$T/real/var/state/FAILED"
	mkdir "$T/real/var/state/protected-backups"
	(cd "$T/real/root/deploy" && printf 'ROLLBACK\n' | env PATH="$T/real/bin:$PATH" \
		SPJ_ROOT="$T/real/root" SPJ_VAR="$T/real/var" SPJ_LOG_DIR="$T/real/log" \
		SPJ_BACKUP_DIR="$T/real/var/backups" \
		sh production/spj-ops rollback "$N2" "$realA") > "$T/real/bad.out" 2>&1 || true
	check "unwritable protection list records backups_protected=NO" \
		bash -c "grep -q 'backups_protected=NO' $T/real/var/state/FAILED"
	rmdir "$T/real/var/state/protected-backups"
	printf 'spj-predeploy-2026-12-01_100000-aaaaaaaaaaaa.dump\n' > "$T/real/var/state/protected-backups"
	rm -f "$T/real/var/state/FAILED"
	(cd "$T/real/root/deploy" && printf 'ROLLBACK\n' | env PATH="$T/real/bin:$PATH" \
		SPJ_ROOT="$T/real/root" SPJ_VAR="$T/real/var" SPJ_LOG_DIR="$T/real/log" \
		SPJ_BACKUP_DIR="$T/real/var/backups" \
		sh production/spj-ops rollback "$N2" "$realA") > "$T/real/ok.out" 2>&1 || true
	check "verified protection recovery lists the new name and records backups_protected=yes" \
		bash -c "grep -qxF $N2 $T/real/var/state/protected-backups && grep -qx 'backups_protected=yes' $T/real/var/state/FAILED"
	printf 'RESOLVED\n' | script -qc "env SPJ_ROOT=$T/real/root SPJ_VAR=$T/real/var SPJ_LOG_DIR=$T/real/log sh $repo/deploy/production/deploy.sh resolve" /dev/null > "$T/real/res.out" 2>&1 || true
	check "resolve leaves the protected names listed" \
		bash -c "grep -qxF $N2 $T/real/var/state/protected-backups && grep -qxF spj-predeploy-2026-12-01_100000-aaaaaaaaaaaa.dump $T/real/var/state/protected-backups"
	# An earlier deploy marker stays open: success must not say the next deploy runs normally.
	cp "${ROLLBACK_SH:-$repo/deploy/rollback.sh}" "$T/real/root/deploy/rollback.sh"
	printf '2026-12-20T16:00:00Z 0123456789abcdef0123456789abcdef01234567\n' > "$T/real/var/state/IN_PROGRESS"
	KEEP_MARK=1 IMAGE_COMMIT=$realA SCHEMA=1 TARGET=$realA CUR=$realB realrb
	check "rollback while a deploy marker stays open does not say the next deploy runs normally" \
		bash -c "[ -e $T/real/var/state/IN_PROGRESS ] && ! grep -q 'the next deploy runs normally' $T/real/out"

	# B2: resolve must not close an incident while a required backup is missing from the list.
	rm -f "$T/real/var/state/IN_PROGRESS" "$T/real/var/state/FAILED"
	printf 'spj-predeploy-2026-12-01_100000-aaaaaaaaaaaa.dump\n' > "$T/real/var/state/protected-backups"
	printf '#!/bin/sh\necho partial\nexit 4\n' > "$T/real/root/deploy/rollback.sh"
	chmod +x "$T/real/root/deploy/rollback.sh"
	printf '%s\n' "$realA" > "$T/real/var/state/current_commit"
	(cd "$T/real/root/deploy" && printf 'ROLLBACK\n' | env PATH="$T/real/bin:$PATH" \
		SPJ_ROOT="$T/real/root" SPJ_VAR="$T/real/var" SPJ_LOG_DIR="$T/real/log" \
		SPJ_BACKUP_DIR="$T/real/var/backups" \
		sh production/spj-ops rollback "$N2" "$realA") > "$T/real/b2a.out" 2>&1 || true
	check "B2 setup: unresolved rollback records protection yes and lists the backup" \
		bash -c "grep -qx 'backups_protected=yes' $T/real/var/state/FAILED && grep -qxF $N2 $T/real/var/state/protected-backups"
	printf 'spj-predeploy-2026-12-01_100000-aaaaaaaaaaaa.dump\n' > "$T/real/var/state/protected-backups"
	printf 'RESOLVED\n' | script -qc "env SPJ_ROOT=$T/real/root SPJ_VAR=$T/real/var SPJ_LOG_DIR=$T/real/log sh $repo/deploy/production/deploy.sh resolve" /dev/null > "$T/real/b2a.res" 2>&1 || true
	check "B2: resolve refuses when the required backup name is missing from a valid list" \
		bash -c "[ -e $T/real/var/state/FAILED ] && ! grep -qxF $N2 $T/real/var/state/protected-backups"
	# Repair the list, then resolve may clear the marker. The required name stays.
	{ printf 'spj-predeploy-2026-12-01_100000-aaaaaaaaaaaa.dump\n%s\n' "$N2"; cat "$T/real/var/state/required-backups" 2>/dev/null || true; } | awk 'NF && !seen[$0]++' > "$T/real/var/state/protected-backups"
	printf 'RESOLVED\n' | script -qc "env SPJ_ROOT=$T/real/root SPJ_VAR=$T/real/var SPJ_LOG_DIR=$T/real/log sh $repo/deploy/production/deploy.sh resolve" /dev/null > "$T/real/b2a.ok" 2>&1 || true
	check "B2: after the required name is restored, resolve clears FAILED and keeps the name" \
		bash -c "[ ! -e $T/real/var/state/FAILED ] && grep -qxF $N2 $T/real/var/state/protected-backups"

	# B2: deploy IN_PROGRESS stays; protection write failure must be recorded durably.
	rm -f "$T/real/var/state/FAILED" "$T/real/var/state/protected-backups" "$T/real/var/state/required-backups"
	printf '2026-12-20T16:00:00Z 0123456789abcdef0123456789abcdef01234567\n' > "$T/real/var/state/IN_PROGRESS"
	printf '#!/bin/sh\necho lost\nexit 3\n' > "$T/real/root/deploy/rollback.sh"
	chmod +x "$T/real/root/deploy/rollback.sh"
	mkdir -p "$T/real/bin"
	cat > "$T/real/bin/mktemp" <<'SH'
#!/bin/sh
case "$*" in
	*protected-backups*) echo "mktemp: simulated failure" >&2; exit 1 ;;
esac
exec /usr/bin/mktemp "$@"
SH
	chmod +x "$T/real/bin/mktemp"
	(cd "$T/real/root/deploy" && printf 'ROLLBACK\n' | env PATH="$T/real/bin:$PATH" \
		SPJ_ROOT="$T/real/root" SPJ_VAR="$T/real/var" SPJ_LOG_DIR="$T/real/log" \
		SPJ_BACKUP_DIR="$T/real/var/backups" \
		sh production/spj-ops rollback "$N2" "$realA") > "$T/real/b2b.out" 2>&1 || true
	rm -f "$T/real/bin/mktemp"
	check "B2: protection write failure during an open deploy marker is recorded durably" \
		bash -c "grep -q '0123456789abcdef0123456789abcdef01234567' $T/real/var/state/IN_PROGRESS && { [ -e $T/real/var/state/FAILED ] || [ -e $T/real/var/state/PROTECT_FAILED ] || grep -q 'backups_protected=NO' $T/real/var/state/IN_PROGRESS; }"
	printf 'RESOLVED\n' | script -qc "env SPJ_ROOT=$T/real/root SPJ_VAR=$T/real/var SPJ_LOG_DIR=$T/real/log sh $repo/deploy/production/deploy.sh resolve" /dev/null > "$T/real/b2b.res" 2>&1 || true
	check "B2: resolve does not clear the incident while the required backup is unprotected" \
		bash -c "[ -e $T/real/var/state/IN_PROGRESS ] || [ -e $T/real/var/state/FAILED ]"

	# Both lists missed the same append. The obligation is the independent proof.
	rm -f "$T/real/var/state/IN_PROGRESS" "$T/real/var/state/FAILED" "$T/real/var/state/required-backups" "$T/real/var/state/PROTECT_FAILED" "$T/real/var/state/protect-obligation"
	printf 'time=2026-12-22T00:00:00Z\ncommit=0123456789abcdef0123456789abcdef01234567\nbackups_protected=yes\nreason=both lists missed\n' > "$T/real/var/state/FAILED"
	printf 'spj-predeploy-2026-12-01_100000-aaaaaaaaaaaa.dump\n' > "$T/real/var/state/protected-backups"
	printf '%s\n' "$N2" > "$T/real/var/state/protect-obligation"
	printf 'RESOLVED\n' | script -qc "env SPJ_ROOT=$T/real/root SPJ_VAR=$T/real/var SPJ_LOG_DIR=$T/real/log sh $repo/deploy/production/deploy.sh resolve" /dev/null > "$T/real/ob.res" 2>&1 || true
	check "resolve refuses when both lists missed the obligated backup" \
		bash -c "[ -e $T/real/var/state/FAILED ] && grep -qxF $N2 $T/real/var/state/protect-obligation"
	printf '%s\n' "$N2" >> "$T/real/var/state/protected-backups"
	printf 'RESOLVED\n' | script -qc "env SPJ_ROOT=$T/real/root SPJ_VAR=$T/real/var SPJ_LOG_DIR=$T/real/log sh $repo/deploy/production/deploy.sh resolve" /dev/null > "$T/real/ob.ok" 2>&1 || true
	check "resolve clears the incident after the obligated name is listed, and keeps the protection" \
		bash -c "[ ! -e $T/real/var/state/FAILED ] && [ ! -e $T/real/var/state/protect-obligation ] && grep -qxF $N2 $T/real/var/state/protected-backups"
	# Nested obligation: one of two names missing.
	printf 'time=2026-12-22T00:00:00Z\ncommit=0123456789abcdef0123456789abcdef01234567\nbackups_protected=yes\nreason=nested\n' > "$T/real/var/state/FAILED"
	printf '%s\n%s\n' "$N2" "spj-predeploy-2026-12-04_100000-dddddddddddd.dump" > "$T/real/var/state/protect-obligation"
	printf 'RESOLVED\n' | script -qc "env -u SPJ_STATE_DIR SPJ_ROOT=$T/real/root SPJ_VAR=$T/real/var SPJ_LOG_DIR=$T/real/log sh $repo/deploy/production/deploy.sh resolve" /dev/null > "$T/real/ob.nest" 2>&1 || true
	check "resolve refuses a nested obligation while one name is missing" \
		bash -c "[ -e $T/real/var/state/FAILED ] || { cat $T/real/ob.nest; exit 1; }"
	# Crash: interrupted marker and an obligation, neither list written.
	rm -f "$T/real/var/state/FAILED" "$T/real/var/state/protected-backups" "$T/real/var/state/required-backups"
	printf '2026-12-22T00:00:00Z 0123456789abcdef0123456789abcdef01234567\n' > "$T/real/var/state/IN_PROGRESS"
	printf '%s\n' "$N2" > "$T/real/var/state/protect-obligation"
	printf 'RESOLVED\n' | script -qc "env SPJ_ROOT=$T/real/root SPJ_VAR=$T/real/var SPJ_LOG_DIR=$T/real/log sh $repo/deploy/production/deploy.sh resolve" /dev/null > "$T/real/ob.crash" 2>&1 || true
	check "resolve refuses a crash that left an obligation and no protection list" \
		bash -c "[ -e $T/real/var/state/IN_PROGRESS ]"
	# Zero-obligation control.
	rm -f "$T/real/var/state/IN_PROGRESS" "$T/real/var/state/protect-obligation" "$T/real/var/state/required-backups" "$T/real/var/state/PROTECT_FAILED"
	printf 'time=2026-12-22T00:00:00Z\ncommit=0123456789abcdef0123456789abcdef01234567\nbackups_protected=yes\nreason=none\n' > "$T/real/var/state/FAILED"
	printf 'spj-predeploy-2026-12-01_100000-aaaaaaaaaaaa.dump\n' > "$T/real/var/state/protected-backups"
	printf 'RESOLVED\n' | script -qc "env SPJ_ROOT=$T/real/root SPJ_VAR=$T/real/var SPJ_LOG_DIR=$T/real/log sh $repo/deploy/production/deploy.sh resolve" /dev/null > "$T/real/ob.zero" 2>&1 || true
	check "resolve accepts a valid zero-obligation incident" \
		bash -c "[ ! -e $T/real/var/state/FAILED ] && grep -q resolved $T/real/ob.zero"
	# Temporary hold release keeps a permanent name and drops only this operation's hold.
	. "$repo/deploy/production/lib.sh"
	SPJ_STATE_DIR=$T/real/var/state
	printf 'permanent.dump\nhold.dump\n' > "$SPJ_STATE_DIR/protected-backups"
	printf 'hold.dump\n' > "$SPJ_STATE_DIR/protect-hold"
	hold_release
	check "clean close releases only this operation's temporary hold" \
		bash -c "grep -qx permanent.dump $T/real/var/state/protected-backups && ! grep -qx hold.dump $T/real/var/state/protected-backups && [ ! -e $T/real/var/state/protect-hold ]"
	# Cleanup must fail when a required state file cannot be removed, and a retry must finish.
	printf 'hold.dump\n' > "$SPJ_STATE_DIR/protect-hold"
	printf 'permanent.dump\nhold.dump\n' > "$SPJ_STATE_DIR/protected-backups"
	mkdir "$SPJ_STATE_DIR/protect-obligation"
	crc=0; clean_close || crc=$?
	check "clean_close fails when the obligation cannot be removed and leaves it in place" \
		bash -c "[ $crc != 0 ] && [ -d $T/real/var/state/protect-obligation ] && grep -qx permanent.dump $T/real/var/state/protected-backups"
	rmdir "$SPJ_STATE_DIR/protect-obligation"
	crc=0; clean_close || crc=$?
	check "clean_close retry removes the obligation and keeps the permanent protection" \
		bash -c "[ $crc = 0 ] && [ ! -e $T/real/var/state/protect-obligation ] && grep -qx permanent.dump $T/real/var/state/protected-backups"
	printf 'hold.dump\n' > "$SPJ_STATE_DIR/protect-hold"
	printf 'permanent.dump\nhold.dump\n' > "$SPJ_STATE_DIR/protected-backups"
	mkdir -p "$T/real/rmbin"
	printf '#!/bin/sh\nexit 1\n' > "$T/real/rmbin/rm"
	chmod +x "$T/real/rmbin/rm"
	hrc=0; PATH="$T/real/rmbin:$PATH" hold_release || hrc=$?
	check "hold_release fails when the hold file cannot be removed" \
		bash -c "[ $hrc != 0 ] && [ -e $T/real/var/state/protect-hold ] && grep -qx permanent.dump $T/real/var/state/protected-backups && ! grep -qx hold.dump $T/real/var/state/protected-backups"
	hrc=0; hold_release || hrc=$?
	check "hold_release retry removes the hold and keeps the permanent protection" \
		bash -c "[ $hrc = 0 ] && [ ! -e $T/real/var/state/protect-hold ] && grep -qx permanent.dump $T/real/var/state/protected-backups"
	unset SPJ_ROOT SPJ_VAR SPJ_LOG_DIR SPJ_CONFIG_DIR SPJ_SECRETS_DIR SPJ_STATE_DIR SPJ_BACKUP_DIR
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
	rdbx "catalog create roles" 20300101000000 prepare /tmp/good.dump "$o0"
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
	rdbx "" 0 discard spj_restore_20300101000006
	check "discard with no identity: refused, the staging database stays" bash -c "[ \$(cat $T/rc) != 0 ] && echo '$(dbs)' | grep -q 20300101000006"
	rdbx "" 0 discard spj_restore_20300101000006 44x
	check "discard with a malformed identity: refused, the staging database stays" bash -c "[ \$(cat $T/rc) != 0 ] && echo '$(dbs)' | grep -q 20300101000006"
	rdbx "" 0 discard spj_restore_20300101000006 "$soid"
	check "discard with its own identity: dropped" bash -c "[ \$(cat $T/rc) = 0 ] && ! echo '$(dbs)' | grep -q 20300101000006"

	# prepare: proven-unchanged ends (exit 10) and the unresolved one (exit 3).
	rdbx "" 20300101000007 prepare /tmp/bad.dump "$o0"
	check "prepare: a file that is not a backup: exit 10 with the live identity proven the same" \
		bash -c "[ \$(cat $T/rc) = 10 ] && grep -qx 'LIVE_UNCHANGED=$o0' $T/o && [ '$(liveoid)' = '$o0' ]"
	rdbx catalog 20300101000008 prepare /tmp/good.dump "$o0"
	check "prepare: catalog lookup fails: exit 10 (refused, live database proven), nothing dropped" \
		bash -c "[ \$(cat $T/rc) = 10 ] && [ '$(dropped)' = 0 ]"
	docker exec -d -u postgres "$C" psql -X -U spj -d spj -c "SELECT pg_sleep(20)"
	sleep 2
	rdbx "" 20300101000009 prepare /tmp/good.dump "$o0"
	check "prepare: the live database is in use: exit 10, this run's staging database dropped, live database the same" \
		bash -c "[ \$(cat $T/rc) = 10 ] && ! echo '$(dbs)' | grep -q 20300101000009 && [ '$(liveoid)' = '$o0' ]"
	ps_ "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = 'spj' AND pid <> pg_backend_pid()" >/dev/null
	sleep 1
	rdbx renameback 20300101000010 prepare /tmp/good.dump "$o0"
	check "prepare: the restored copy cannot take the live name and the original cannot be renamed back: exit 3, every copy kept" \
		bash -c "[ \$(cat $T/rc) = 3 ] && echo '$(dbs)' | grep -q spj_restore_20300101000010 && echo '$(dbs)' | grep -q spj_before_restore_20300101000010"
	# Put the synthetic live database back by hand for the control.
	ps_ "ALTER DATABASE spj_before_restore_20300101000010 RENAME TO spj" >/dev/null
	rdbx "" 20300101000011 prepare /tmp/good.dump "$o0"
	check "prepare: control, a good dump is swapped in (exit 0) and the old database kept aside" \
		bash -c "[ \$(cat $T/rc) = 0 ] && grep -q '^FALLBACK=spj_before_restore_20300101000011' $T/o && grep -q '^FALLBACK_OID=$o0' $T/o"
	# Identity bound by the outer operation. A replacement must be refused before mutation.
	foid=$(ps_ "SELECT oid FROM pg_database WHERE datname = 'spj_before_restore_20300101000011'")
	ps_ "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = 'spj' AND pid <> pg_backend_pid()" >/dev/null
	rdbx "" 0 rollback spj_before_restore_20300101000011 "$foid"
	o0=$(liveoid)
	rdbx "" 20300101000015 prepare /tmp/good.dump 1
	check "prepare: an unexpected live identity is refused before staging" \
		bash -c "[ \$(cat $T/rc) = 3 ] && [ '$(liveoid)' = '$o0' ] && ! echo '$(dbs)' | grep -q 20300101000015"
	rdbx "" 20300101000016 stage /tmp/good.dump
	soid=$(sed -n 's/^STAGING_OID=//p' "$T/o")
	ps_ "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = 'spj' AND pid <> pg_backend_pid()" >/dev/null
	ps_ "DROP DATABASE spj" >/dev/null
	ps_ "CREATE DATABASE spj" >/dev/null
	repl=$(liveoid)
	rdbx "" 20300101000016 swap spj_restore_20300101000016 "$soid" "$o0"
	check "swap: a concurrent replacement of the live database is refused before mutation" \
		bash -c "[ \$(cat $T/rc) = 3 ] && [ '$(liveoid)' = '$repl' ] && [ '$repl' != '$o0' ] && echo '$(dbs)' | grep -q 20300101000016"
	ps_ "DROP DATABASE spj" >/dev/null
	ps_ "ALTER DATABASE spj_restore_20300101000016 RENAME TO spj" >/dev/null || true
	# The replacement is not the original. Recreate a live database for the remaining controls.
	if [ "$(ps_ "SELECT count(*) FROM pg_database WHERE datname = 'spj'")" = 0 ]; then
		ps_ "CREATE DATABASE spj" >/dev/null
		ps_ "CREATE TABLE goose_db_version (id serial, version_id bigint, is_applied bool); INSERT INTO goose_db_version (version_id, is_applied) VALUES (1, true)" spj >/dev/null
	fi
	o0=$(liveoid)
	# Replace a staging name before swap.
	rdbx "" 20300101000012 stage /tmp/good.dump
	soid=$(sed -n 's/^STAGING_OID=//p' "$T/o")
	ps_ "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = 'spj_restore_20300101000012' AND pid <> pg_backend_pid()" >/dev/null
	ps_ "DROP DATABASE spj_restore_20300101000012" >/dev/null
	ps_ "CREATE DATABASE spj_restore_20300101000012" >/dev/null
	ps_ "CREATE TABLE replaced (x int); INSERT INTO replaced VALUES (555)" spj_restore_20300101000012 >/dev/null
	noid=$(ps_ "SELECT oid FROM pg_database WHERE datname = 'spj_restore_20300101000012'")
	rdbx "" 0 swap spj_restore_20300101000012 "$soid" "$o0"
	check "swap: same-name replacement is refused before the live database is touched" \
		bash -c "[ \$(cat $T/rc) != 0 ] && [ '$(liveoid)' = '$o0' ] && [ '$noid' != '$soid' ] && [ \"\$(docker exec -u postgres $C psql -X -U spj -d spj_restore_20300101000012 -Atc 'SELECT x FROM replaced')\" = 555 ]"
	rdbx "" 0 swap spj_restore_20300101000012 "" "$o0"
	check "swap: missing recorded identity is refused, live database unchanged" \
		bash -c "[ \$(cat $T/rc) != 0 ] && [ '$(liveoid)' = '$o0' ]"
	ps_ "DROP DATABASE spj_restore_20300101000012" >/dev/null
	rdbx "" 20300101000013 stage /tmp/good.dump
	soid=$(sed -n 's/^STAGING_OID=//p' "$T/o")
	rdbx "" 0 swap spj_restore_20300101000013 "$soid" "$o0"
	check "swap: control, the recorded staging identity is promoted and the old live database kept" \
		bash -c "[ \$(cat $T/rc) = 0 ] && [ '$(liveoid)' = '$soid' ] && grep -q '^FALLBACK_OID=$o0' $T/o"
	# Put the original live database back, then occupy the fallback name before the swap.
	foid=$(ps_ "SELECT oid FROM pg_database WHERE datname = 'spj_before_restore_20300101000013'")
	ps_ "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = 'spj' AND pid <> pg_backend_pid()" >/dev/null
	rdbx "" 0 rollback spj_before_restore_20300101000013 "$foid"
	o0=$(liveoid)
	rdbx "" 20300101000014 stage /tmp/good.dump
	soid=$(sed -n 's/^STAGING_OID=//p' "$T/o")
	ps_ "CREATE DATABASE spj_before_restore_20300101000014" >/dev/null
	rdbx "" 20300101000014 swap spj_restore_20300101000014 "$soid" "$o0"
	check "swap: an occupied fallback name is refused before the live database is renamed" \
		bash -c "[ \$(cat $T/rc) != 0 ] && [ '$(liveoid)' = '$o0' ]"
	ps_ "DROP DATABASE spj_before_restore_20300101000014" >/dev/null
	# Race: another session creates the fallback name while the swap is starting.
	( ps_ "CREATE DATABASE spj_before_restore_20300101000014" >/dev/null ) &
	race=$!
	rdbx "" 20300101000014 swap spj_restore_20300101000014 "$soid" "$o0"
	wait "$race" || true
	live_now=$(liveoid)
	check "swap race on the fallback name: the original database is not lost" \
		bash -c "[ '$live_now' = '$o0' ] || [ \"\$(docker exec -u postgres $C psql -X -U spj -d postgres -Atc \"SELECT oid FROM pg_database WHERE datname='spj_before_restore_20300101000014'\")\" = '$o0' ]"
fi

echo
echo "== restore tests: $pass passed, $failn failed"
[ "$failn" = 0 ]
