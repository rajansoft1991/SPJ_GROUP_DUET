#!/bin/sh
# Restores a SPJ_GROUP_DUET backup in place of the current database. Run from the deploy folder:
#   ./restore.sh backups/spj-2026-12-13_0230.dump
# Everything entered after that backup is not in it, so take a fresh backup first if unsure.
#
# The current database is never dropped. The backup is checked and restored into a separate staging
# database while the API and web are stopped; only when that worked is the current database renamed to
# spj_before_restore_<time> and the restored one put in its place. The release (this version's
# migrations and historical updates) then runs on it. If the release fails, the database as it was is
# put back and the restored copy is kept as spj_failed_restore_<time>. After a successful restore the
# old database stays as spj_before_restore_<time> until you drop it (the command is printed).
#
# This script is for this version's images only. To go back to an earlier version with the safety
# backup taken before an upgrade, use ./rollback.sh (docs/RELEASE.md); this script refuses an image
# that has no release command, before anything is changed.
#
# On a failure the API and web are started again only when the live database is positively proven
# to be the database it was before (restore-db.sh prepare exit 10 and the same identity read again
# here; after a failed release, the set-aside database put back and checked by identity) and
# SPJ_WRITERS_STAY_STOPPED is not set (deploy/production/spj-ops sets it while a deploy failure is
# open). Anything else (an unexpected exit, a killed command, a lost reply, an identity that differs
# or cannot be read) is unresolved: they stay stopped, every database copy is kept, and the script
# exits 3 (INFRA-01, Correction Rounds 8 and 9). Exit 1: refused or failed with the database as it was.
# After the live database may have changed, any unexpected stop is unresolved (exit 3), including a
# failed helper copy (Correction Round 10).
set -eu
phase=start
on_exit() {
	erc=$?
	if [ "$erc" != 0 ] && [ "$erc" != 3 ] && [ "$phase" = risky ]; then
		echo "RESTORE UNRESOLVED: restore stopped unexpectedly (exit $erc)" >&2
		stop_writers || true
		report_writers
		echo "Every database copy is kept." >&2
		exit 3
	fi
}
trap on_exit EXIT

file="${1:-}"
if [ -z "$file" ] || [ ! -f "$file" ]; then
	echo "usage: ./restore.sh backups/spj-YYYY-MM-DD_HHMM.dump" >&2
	exit 1
fi
printf 'This replaces ALL data in the database with %s. Type RESTORE to go on: ' "$file"
read -r answer
[ "$answer" = "RESTORE" ] || { echo "Stopped; nothing changed."; exit 1; }

# SPJ_DB_OWNER and MIGRATION_DATABASE_URL are passed by name, and only when set (separate logins, F10;
# deploy/production/spj-ops restore sets them), so no password appears on a command line.
owner_env=; [ -z "${SPJ_DB_OWNER:-}" ] || owner_env="-e SPJ_DB_OWNER"
release_env=; [ -z "${MIGRATION_DATABASE_URL:-}" ] || release_env="-e MIGRATION_DATABASE_URL"
# shellcheck disable=SC2086 # owner_env is empty or one fixed option
db() { docker compose exec -T -e SPJ_DB=spj -e PGUSER=spj $owner_env db "$@"; }

docker compose up -d db
# The API image must be this version: the restore ends with its release command. An earlier
# version's image has none, and starting it on this version's database would be wrong.
schema=$(docker compose run --rm --no-deps -T api -schema-version 2>/dev/null || true)
case "$schema" in
	"" | *[!0-9]*)
		echo "The ${SPJ_IMAGE_PREFIX:-spj}-api image is not this version of SPJ_GROUP_DUET (it has no release command)." >&2
		echo "To go back to an earlier version use ./rollback.sh (docs/RELEASE.md). Nothing was changed." >&2
		exit 1 ;;
esac
# writers_stopped succeeds only when Docker answers and lists no running api or web container.
writers_stopped() {
	_api=$(docker compose ps --status running -q api 2>/dev/null) || return 1
	_web=$(docker compose ps --status running -q web 2>/dev/null) || return 1
	[ -z "$_api" ] && [ -z "$_web" ]
}
# stop_writers stops the API and web, then checks the actual state. A failed stop is not ignored.
stop_writers() {
	docker compose stop api web || true
	writers_stopped
}
# report_writers says the verified state. It never claims stopped when a service is running or unknown.
report_writers() {
	if writers_stopped; then
		echo "The API and web stay stopped." >&2
	elif docker compose ps --status running -q api >/dev/null 2>&1 && docker compose ps --status running -q web >/dev/null 2>&1; then
		echo "The API or web is still running. Stop them and check: docker compose ps --status running api web" >&2
	else
		echo "The API and web state is unknown. Do not treat them as stopped." >&2
	fi
}
# writers_back: after a failure with the database proven as it was, start them again, unless a
# deploy failure is open.
writers_back() {
	if [ -n "${SPJ_WRITERS_STAY_STOPPED:-}" ]; then
		echo "The API and web stay stopped: a deploy failure is open (deploy.sh status)." >&2
	else
		docker compose up -d api web || unresolved "the API and web could not be started again"
	fi
}
# unresolved WHY: the database is not proven as it was. Stop writers, verify the state, keep copies.
unresolved() {
	echo "RESTORE UNRESOLVED: $1" >&2
	stop_writers || true
	report_writers
	echo "Every database copy is kept (restore-db.sh list shows them); check them by hand (docs/RECOVERY.md)." >&2
	exit 3
}
cleanup() { docker compose exec -T db rm -f /tmp/spj-restore.dump /tmp/spj-restore-db.sh >/dev/null 2>&1 || true; }
# identity succeeds only when the command exits 0 and prints exactly one LIVE= value.
# "none" is the absence sentinel; any other value must be digits only.
identity() {
	_rc=0
	_out=$(db sh /tmp/spj-restore-db.sh identity 2>/dev/null) || _rc=$?
	[ "$_rc" = 0 ] || return 1
	_n=$(printf '%s\n' "$_out" | grep -c '^LIVE=' || true)
	[ "$_n" = 1 ] || return 1
	_id=$(printf '%s\n' "$_out" | sed -n 's/^LIVE=//p')
	case "$_id" in none) echo none ;; "" | *[!0-9]*) return 1 ;; *) echo "$_id" ;; esac
}
docker compose exec -T db sh -c 'until pg_isready -U spj -d postgres >/dev/null; do sleep 1; done'
docker compose cp restore-db.sh db:/tmp/spj-restore-db.sh
# The live database's identity before anything changes (its oid, or "none").
id0=$(identity) || { cleanup; echo "The live database cannot be read; nothing was changed." >&2; exit 1; }
# No writer may run while the backup replaces the data: stop the API and web first.
docker compose stop api web
docker compose cp "$file" db:/tmp/spj-restore.dump

phase=risky
prc=0
out=$(db sh /tmp/spj-restore-db.sh prepare /tmp/spj-restore.dump "$id0") || prc=$?
if [ "$prc" != 0 ]; then
	echo "$out"
	if [ "$prc" = 10 ]; then
		id1=$(identity) || id1=
		# Every LIVE_UNCHANGED line must name the bound identity. Nested swap and prepare may
		# both print that same line; a second, different line is not proof.
		_proofs=$(printf '%s\n' "$out" | grep -c '^LIVE_UNCHANGED=' || true)
		_bad=$(printf '%s\n' "$out" | grep '^LIVE_UNCHANGED=' | grep -vc "^LIVE_UNCHANGED=$id0$" || true)
		if [ -n "$id1" ] && [ "$id1" = "$id0" ] && [ "$_proofs" -ge 1 ] && [ "$_bad" = 0 ]; then
			cleanup
			writers_back
			phase=safe
			echo "Restore stopped; the database is the same database as before (checked)." >&2
			exit 1
		fi
		unresolved "the restore was refused, but the live database could not be proven to be the one it was (before: $id0, now: ${id1:-unreadable})"
	fi
	unresolved "the restore stopped with exit $prc, so the live database is not proven as it was"
fi
# prepare succeeded: the live name is the restored copy until a proven put-back.
cleanup
echo "$out"
_fn=$(printf '%s\n' "$out" | grep -c '^FALLBACK=' || true)
_fo=$(printf '%s\n' "$out" | grep -c '^FALLBACK_OID=' || true)
fallback=$(printf '%s\n' "$out" | sed -n 's/^FALLBACK=//p')
foid=$(printf '%s\n' "$out" | sed -n 's/^FALLBACK_OID=//p')
if [ "$_fn" != 1 ] || [ "$_fo" != 1 ]; then
	unresolved "the restore helper did not print exactly one fallback name and one fallback identity"
fi
# An empty pair is allowed only when this restore started with no live database. Any other missing,
# malformed or mismatched pair keeps writers stopped and does not run the release.
if [ "$id0" = none ]; then
	if [ -n "$fallback" ] || [ -n "$foid" ]; then
		unresolved "the restore helper printed a fallback although the live database was proven absent"
	fi
else
	case "$fallback" in "" | *[!A-Za-z0-9_]*) unresolved "the fallback database name is missing or malformed" ;; esac
	case "$foid" in "" | *[!0-9]*) unresolved "the fallback database identity is missing or malformed" ;; esac
	[ "$foid" = "$id0" ] || unresolved "the fallback identity $foid is not the database this restore started from ($id0)"
fi

# A backup from an earlier version gets this version's migrations and historical updates; the API
# itself never changes the database when it starts (docs/RELEASE.md).
if ! docker compose run --rm $release_env api -release; then
	if [ -z "$fallback" ]; then
		# There was no database before this restore, so there is nothing to put back. The API and web
		# stay stopped: the restored database has not been released for this version.
		echo "The release failed on the restored data. There was no earlier database, so nothing was put back." >&2
		stop_writers || true
		report_writers
		echo "Fix the cause and run: docker compose run --rm api -release, then docker compose up -d (docs/RECOVERY.md)." >&2
		exit 3
	fi
	docker compose cp restore-db.sh db:/tmp/spj-restore-db.sh || unresolved "the helper script could not be copied after the release failed"
	# Put back by identity: rollback refuses unless $fallback is still the set-aside database and
	# checks after the renames that the live name is it; the identity is read again here.
	case "$foid" in "" | *[!0-9]*) unresolved "the set-aside database's identity is unknown, so $fallback was not put back automatically" ;; esac
	[ "$foid" = "$id0" ] || unresolved "the set-aside database identity $foid is not the database this restore started from ($id0), so it was not put back automatically"
	_rrc=0
	db sh /tmp/spj-restore-db.sh rollback "$fallback" "$foid" || _rrc=$?
	[ "$_rrc" = 0 ] || unresolved "could not put $fallback back automatically"
	_back=$(identity) || _back=
	[ "$_back" = "$id0" ] || unresolved "after putting $fallback back, the live database is not proven to be the one this restore started from"
	cleanup
	writers_back
	phase=safe
	echo "The release failed on the restored data, so the database was put back as it was. See the messages above." >&2
	exit 1
fi
if [ -n "${SPJ_WRITERS_STAY_STOPPED:-}" ]; then
	phase=safe
	echo "Restored $file."
	echo "The API and web stay stopped: a deploy failure is open."
	echo "After deploy.sh resolve, start them and check health:"
	echo "  docker compose up -d api web"
	echo "  docker compose exec -T api wget -qO- http://127.0.0.1:8080/api/v1/health"
else
	docker compose up -d api web || unresolved "the API and web could not be started after the restore"
	healthy=""
	# SPJ_RESTORE_WAIT: seconds to wait for the API and web health checks (default 120).
	for _ in $(seq $(( ${SPJ_RESTORE_WAIT:-120} / 2 ))); do
		if docker compose exec -T api wget -qO- http://127.0.0.1:8080/api/v1/health >/dev/null 2>&1 &&
			docker compose exec -T web wget -qO- http://127.0.0.1:3000/login >/dev/null 2>&1; then
			healthy=yes
			break
		fi
		sleep 2
	done
	if [ -z "$healthy" ]; then
		unresolved "the API or web health check did not pass after the restore"
	fi
	phase=safe
	echo "Restored $file."
fi
if [ -n "$fallback" ]; then
	echo "The database as it was before is kept as $fallback. Once you have checked the restored data, remove it with:"
	echo "  docker compose exec db dropdb -U spj $fallback"
fi
