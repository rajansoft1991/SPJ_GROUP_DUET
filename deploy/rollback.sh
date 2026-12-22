#!/bin/sh
# Goes back to an earlier SPJ_GROUP_DUET release with the safety backup taken before an upgrade.
# Run from this (the newer) version's deploy folder, after building the earlier version's images
# (docs/RELEASE.md, "Rollback"):
#   ./rollback.sh backups/before-release-2026-12-17_101500.dump <earlier commit>
#
# Never use the earlier version's own restore.sh for this: before B02 it drops the database first.
# This script never runs a release (no migration forward), never drops the current database and
# admits no writer before the earlier version has been checked against the restored data:
#   1. checks that the spj-api and spj-web images were built from the commit, and finds the schema
#      that commit's migrations end at (git, in this repository);
#   2. stops api, web and caddy, restores the backup into a staging database and refuses unless the
#      backup is at exactly that schema;
#   3. runs the earlier build's own start-up steps (-migrate-only) on the staging copy and refuses
#      unless it succeeds without changing the schema;
#   4. only then renames the current database to spj_before_restore_<time> and puts the staging copy
#      in its place;
#   5. starts the earlier API alone, waits for its health check and checks the schema again; only
#      then starts web and caddy.
# A failure before step 4 changes nothing. Any failure in step 5 (the API not starting or not
# healthy, or a Docker or database command failing) stops the API, checks that it is stopped and
# only then puts the database as it was back. If it cannot be sure (the API not confirmed stopped,
# Docker or the database not answering, the earlier database missing, or putting it back failing),
# it changes nothing more, keeps every copy and prints the state and the steps to finish by hand.
# web and caddy stay stopped on every failure; with no earlier database there is nothing to put
# back, and the script says that too.
set -eu
phase=start
on_exit() {
	erc=$?
	if [ "$erc" != 0 ] && [ "$erc" != 3 ] && [ "$phase" = risky ]; then
		echo "ROLLBACK NOT FINISHED: rollback stopped unexpectedly (exit $erc). Nothing more was changed automatically." >&2
		exit 3
	fi
}
trap on_exit EXIT

file="${1:-}"
ref="${2:-}"
if [ -z "$file" ] || [ ! -f "$file" ] || [ -z "$ref" ]; then
	echo "usage: ./rollback.sh backups/before-release-YYYY-MM-DD_HHMMSS.dump <earlier commit>" >&2
	exit 1
fi
label=org.spj-group-duet.commit
repo=$(cd .. && pwd)
# Only the full commit id is accepted, so a branch or other moving name cannot change under this run.
printf '%s\n' "$ref" | grep -Eqx '[0-9a-f]{40}' || {
	echo "$ref is not a full commit id; nothing was changed." >&2
	exit 1
}
commit=$(git -C "$repo" rev-parse --verify -q "$ref^{commit}" 2>/dev/null) || {
	echo "$ref is not a commit in this repository; nothing was changed." >&2
	exit 1
}
[ "$commit" = "$ref" ] || {
	echo "$ref is not a full commit id; nothing was changed." >&2
	exit 1
}
schema=$(git -C "$repo" ls-tree --name-only "$commit" backend/internal/db/migrations/ |
	sed -n 's#^.*/0*\([0-9][0-9]*\)_[^/]*\.sql$#\1#p' | sort -n | tail -1)
case "$schema" in
	"" | *[!0-9]*) echo "no migrations found in $ref; nothing was changed." >&2; exit 1 ;;
esac
for image in "${SPJ_IMAGE_PREFIX:-spj}-api" "${SPJ_IMAGE_PREFIX:-spj}-web"; do
	built=$(docker image inspect "$image" --format "{{ index .Config.Labels \"$label\" }}" 2>/dev/null || true)
	if [ "$built" != "$commit" ]; then
		echo "The $image image was not built from $commit (its $label label is '${built}')." >&2
		echo "Build the earlier version's images first, as docs/RELEASE.md shows. Nothing was changed." >&2
		exit 1
	fi
done

printf 'This replaces ALL data in the database with %s and goes back to %s (schema %s). Type ROLLBACK to go on: ' "$file" "$commit" "$schema"
read -r answer
[ "$answer" = "ROLLBACK" ] || { echo "Stopped; nothing changed."; exit 1; }

# With separate logins (F10) deploy/production/spj-ops rollback sets SPJ_DB_OWNER and
# MIGRATION_DATABASE_URL; they are passed by name only, so no password is on a command line.
owner_env=; [ -z "${SPJ_DB_OWNER:-}" ] || owner_env="-e SPJ_DB_OWNER"
release_env=; [ -z "${MIGRATION_DATABASE_URL:-}" ] || release_env="-e MIGRATION_DATABASE_URL"
# shellcheck disable=SC2086 # owner_env is empty or one fixed option
db() { docker compose exec -T -e SPJ_DB=spj -e PGUSER=spj $owner_env db "$@"; }
stopped() {
	echo "The API, web and caddy stay stopped. To serve this (newer) version again, rebuild its images with" >&2
	echo "docker compose build and start them with docker compose up -d." >&2
}
cleanup() { docker compose exec -T db rm -f /tmp/spj-restore.dump /tmp/spj-restore-db.sh >/dev/null 2>&1 || true; }

docker compose up -d db
# No writer may run from here until the earlier version has been checked: caddy too, so nothing
# outside reaches the API while it starts.
docker compose stop api web caddy
docker compose exec -T db sh -c 'until pg_isready -U spj -d postgres >/dev/null; do sleep 1; done'
docker compose cp restore-db.sh db:/tmp/spj-restore-db.sh
docker compose cp "$file" db:/tmp/spj-restore.dump
# Only the staging database this run created (by identity) is ever dropped (Correction Round 9).
# A missing or malformed identity is never used to drop by name.
valid_oid() { case "$1" in "" | *[!0-9]*) return 1 ;; esac; }
# one_field TEXT PREFIX: the value only when TEXT holds exactly one PREFIX= line.
one_field() {
	_n=$(printf '%s\n' "$1" | grep -c "^$2=" || true)
	[ "$_n" = 1 ] || return 1
	printf '%s\n' "$1" | sed -n "s/^$2=//p"
}
# live_id: the live database identity, only after a successful command and exactly one valid value.
# "none" is the absence sentinel and is kept separate from a numeric oid.
live_id() {
	_rc=0
	_out=$(db sh /tmp/spj-restore-db.sh identity 2>/dev/null) || _rc=$?
	[ "$_rc" = 0 ] || return 1
	_id=$(one_field "$_out" LIVE) || return 1
	case "$_id" in none) echo none ;; *) valid_oid "$_id" || return 1; echo "$_id" ;; esac
}
# Bind the live identity before staging. Swap receives this value, not a later re-read.
live0=$(live_id) || {
	echo "The live database identity could not be read before staging; nothing was changed." >&2
	cleanup
	stopped
	exit 1
}

if ! out=$(db sh /tmp/spj-restore-db.sh stage /tmp/spj-restore.dump "$schema"); then
	echo "$out"
	cleanup
	echo "Rollback stopped; the database was not changed." >&2
	stopped
	exit 1
fi
echo "$out"
staging=$(printf '%s\n' "$out" | sed -n 's/^STAGING=//p')
staging_oid=$(printf '%s\n' "$out" | sed -n 's/^STAGING_OID=//p')
discard() {
	if ! valid_oid "$staging_oid"; then
		echo "The staging database $staging was left for checking: its identity is missing or malformed." >&2
		cleanup
		return 0
	fi
	db sh /tmp/spj-restore-db.sh discard "$staging" "$staging_oid" >/dev/null 2>&1 || echo "The staging database $staging was left for checking." >&2
	cleanup
}
if ! valid_oid "$staging_oid"; then
	echo "The staging database identity was not recorded; the live database was not changed." >&2
	cleanup
	stopped
	exit 1
fi
# The original staging OID is carried through migration, swap and cleanup (Correction Round 10).
# The identity command must succeed; its output is not trusted when the command failed.
same_stage() {
	_rc=0
	_out=$(db sh /tmp/spj-restore-db.sh oid "$staging" 2>/dev/null) || _rc=$?
	[ "$_rc" = 0 ] || return 1
	_oid=$(one_field "$_out" OID) || return 1
	valid_oid "$_oid" || return 1
	[ "$_oid" = "$staging_oid" ]
}
same_stage || { echo "The staging database is no longer the one this run made; the live database was not changed. Copies are kept." >&2; cleanup; stopped; exit 1; }

# The earlier build's own start-up steps (its migrations, which must find nothing to do, and its
# historical updates) on the staging copy, with the API's settings but pointed at that database.
# The connection string stays inside the container.
if ! docker compose run --rm --no-deps -T $release_env --entrypoint /bin/sh api -c '
	to() { u=$1; q=; case $u in *\?*) q="?${u#*\?}"; u=${u%%\?*} ;; esac; echo "${u%/*}/$2$q"; }
	DATABASE_URL=$(to "$DATABASE_URL" "$1")
	[ -z "${MIGRATION_DATABASE_URL:-}" ] || MIGRATION_DATABASE_URL=$(to "$MIGRATION_DATABASE_URL" "$1")
	export DATABASE_URL MIGRATION_DATABASE_URL
	exec api -migrate-only' sh "$staging"; then
	if same_stage; then discard; else echo "The staging database is no longer the one this run made; copies are kept." >&2; cleanup; fi
	echo "The earlier version could not start on the restored copy; the database was not changed." >&2
	stopped
	exit 1
fi
same_stage || { echo "The staging database is no longer the one this run made; the live database was not changed. Copies are kept." >&2; cleanup; stopped; exit 1; }
v=$(db sh /tmp/spj-restore-db.sh version "$staging")
if [ "$v" != "$schema" ]; then
	if same_stage; then discard; else echo "The staging database is no longer the one this run made; copies are kept." >&2; cleanup; fi
	echo "The earlier version changed the restored copy's schema from $schema to $v; the database was not changed." >&2
	stopped
	exit 1
fi

same_stage || { echo "The staging database is no longer the one this run made; the live database was not changed. Copies are kept." >&2; cleanup; stopped; exit 1; }
# The identity bound before staging must still be the live database. Swap is given that identity.
_live_now=$(live_id) || {
	echo "The live database identity could not be read before the swap; the database is not proven as it was. Copies are kept." >&2
	cleanup
	stopped
	exit 3
}
[ "$_live_now" = "$live0" ] || {
	echo "The live database identity changed during staging (before: $live0, now: $_live_now); the database was not swapped. Copies are kept." >&2
	cleanup
	stopped
	exit 3
}
phase=risky
src=0; out=$(db sh /tmp/spj-restore-db.sh swap "$staging" "$staging_oid" "$live0") || src=$?
if [ "$src" != 0 ]; then
	echo "$out"
	# Exit 1 alone is not proof. A refusal needs the swap's own LIVE_UNCHANGED line for the bound
	# identity, and a separate successful identity read that still matches it.
	_proof=
	_now=
	if [ "$src" = 1 ]; then
		_proof=$(one_field "$out" LIVE_UNCHANGED || true)
		_now=$(live_id || true)
	fi
	if [ "$src" = 1 ] && [ -n "$_proof" ] && [ "$_proof" = "$live0" ] && [ -n "$_now" ] && [ "$_now" = "$live0" ]; then
		if same_stage; then discard; else echo "The staging database is no longer the one this run made; copies are kept." >&2; cleanup; fi
		phase=safe
		echo "Rollback stopped; the database was not changed." >&2
		stopped
		exit 1
	fi
	echo "Rollback stopped and the database is NOT proven as it was; every database copy is kept (restore-db.sh list). Keep the API stopped; see docs/RECOVERY.md." >&2
	stopped
	exit 3
fi
echo "$out"
fallback=$(one_field "$out" FALLBACK) || fallback=
fallback_oid=$(one_field "$out" FALLBACK_OID) || fallback_oid=
# Exactly one name and one identity. An empty pair is allowed only when the live database was
# proven absent before the swap. Anything else keeps writers stopped and does not start the API.
if ! one_field "$out" FALLBACK >/dev/null || ! one_field "$out" FALLBACK_OID >/dev/null; then
	echo "The swap did not print exactly one fallback name and one fallback identity; copies are kept." >&2
	stopped
	exit 3
fi
if [ "$live0" = none ]; then
	if [ -n "$fallback" ] || [ -n "$fallback_oid" ]; then
		echo "The swap printed a fallback although the live database was proven absent; copies are kept." >&2
		stopped
		exit 3
	fi
else
	case "$fallback" in "" | *[!A-Za-z0-9_]*) echo "The fallback database name is missing or malformed; copies are kept." >&2; stopped; exit 3 ;; esac
	case "$fallback_oid" in "" | *[!0-9]*) echo "The fallback database identity is missing or malformed; copies are kept." >&2; stopped; exit 3 ;; esac
	if [ "$fallback_oid" != "$live0" ]; then
		echo "The set-aside database identity is not the database this rollback started from; copies are kept." >&2
		stopped
		exit 3
	fi
fi

# From here the restored copy has the live name. Every command below is checked: under set -e an
# unchecked failure would end the script with the copy live and nothing put back (Correction
# Round 3). Any failure goes to recover, the one way out.

# api_stopped succeeds only when Docker answers and lists no running api container.
api_stopped() {
	ids=$(docker compose ps --status running -q api 2>/dev/null) || return 1
	[ -z "$ids" ]
}
# manual ends the script without changing anything more, when it cannot be sure that a step is
# safe: it says what state things are in and how to finish by hand. Nothing is dropped.
manual() {
	echo "ROLLBACK NOT FINISHED: $1. Nothing more was changed automatically." >&2
	if state=$(db sh /tmp/spj-restore-db.sh list 2>/dev/null) && [ -n "$state" ]; then
		echo "Databases now: $(printf '%s\n' "$state" | tr '\n' ' ')" >&2
	else
		echo "The databases could not be listed (Docker or the database is not answering)." >&2
	fi
	echo "Database spj should be the restored backup (schema $schema) and may not be usable by this version." >&2
	if [ -n "$fallback" ]; then
		echo "The database as it was before the rollback is kept, unchanged, as $fallback (oid ${fallback_oid:-unknown})." >&2
		echo "Keep web and caddy stopped. To put it back by hand:" >&2
		echo "  1. sudo docker compose stop api, then check that sudo docker compose ps --status running api lists nothing" >&2
		echo "  2. sudo docker compose cp restore-db.sh db:/tmp/spj-restore-db.sh" >&2
		echo "  3. sudo docker compose exec -T -e SPJ_DB=spj -e PGUSER=spj db sh /tmp/spj-restore-db.sh rollback $fallback ${fallback_oid}" >&2
		echo "  4. rebuild this (newer) version's images and start them, as docs/RELEASE.md (Rollback) says" >&2
	else
		echo "There was no earlier database, so there is nothing to put back. Keep web and caddy stopped." >&2
	fi
	echo "Nothing has been dropped. See docs/RELEASE.md, Rollback." >&2
	exit 3
}
# recover handles every failure after the swap, the same way: stop the API, make sure it is stopped
# (so nothing writes to either database), and only then put the earlier database back by name.
# web and caddy are never started.
recover() {
	echo "The earlier version did not start on the restored database: $1." >&2
	docker compose stop api || true
	api_stopped || manual "the API could not be confirmed stopped, so the database was not put back"
	if [ -z "$fallback" ]; then
		cleanup
		echo "There was no earlier database, so nothing was put back." >&2
		stopped
		exit 3
	fi
	[ "$fallback_oid" = "$live0" ] || manual "the set-aside database is not the one this rollback started from"
	if ! back=$(db sh /tmp/spj-restore-db.sh rollback "$fallback" "$fallback_oid"); then
		manual "putting $fallback back failed (see the message above)"
	fi
	_back=$(live_id) || _back=
	[ "$_back" = "$live0" ] || manual "after putting $fallback back, the live database is not proven to be the one this rollback started from"
	echo "$back" | grep -v '^FAILED='
	cleanup
	echo "So the database was put back as it was. Nothing was dropped." >&2
	phase=safe
	stopped
	exit 1
}

if [ -n "${SPJ_WRITERS_STAY_STOPPED:-}" ]; then
	rc=0
	v=$(db sh /tmp/spj-restore-db.sh version spj) || rc=$?
	[ "$rc" = 0 ] || recover "the schema check failed (exit $rc)"
	[ "$v" = "$schema" ] || recover "the database is at schema $v, not $schema"
	cleanup
	echo "Rolled back to $commit (schema $schema) with $file."
	echo "The API, web and caddy stay stopped: a deploy failure is open."
	echo "After deploy.sh resolve, start the earlier version and check health:"
	echo "  docker compose up -d api"
	echo "  docker compose exec -T api wget -qO- http://127.0.0.1:8080/api/v1/health"
	echo "  docker compose up -d web caddy"
	if [ -n "$fallback" ]; then
		echo "The database as it was before is kept as $fallback. Once you have checked the earlier version, remove it with:"
		echo "  docker compose exec db dropdb -U spj $fallback"
	fi
	exit 0
fi

rc=0
docker compose up -d api || rc=$?
[ "$rc" = 0 ] || recover "starting the API failed (docker compose up exited $rc)"
healthy=""
# SPJ_ROLLBACK_WAIT: seconds to wait for the earlier API's health check (default 120).
for _ in $(seq $(( ${SPJ_ROLLBACK_WAIT:-120} / 2 ))); do
	if docker compose exec -T api wget -qO- http://127.0.0.1:8080/api/v1/health >/dev/null 2>&1; then
		healthy=yes
		break
	fi
	sleep 2
done
[ -n "$healthy" ] || recover "its health check did not pass"
rc=0
v=$(db sh /tmp/spj-restore-db.sh version spj) || rc=$?
[ "$rc" = 0 ] || recover "the schema check failed (exit $rc)"
[ "$v" = "$schema" ] || recover "the database is at schema $v, not $schema"
cleanup
# The earlier API is healthy on the restored database. A later web/caddy start failure is
# partial (exit 4): the database and API have already changed, so this is not a safe refusal.
phase=safe
rc=0
docker compose up -d web caddy || rc=$?
if [ "$rc" != 0 ]; then
	echo "The earlier version serves on the restored database, but starting web and caddy failed (exit $rc)." >&2
	echo "Start them with sudo docker compose up -d web caddy. The earlier database is kept as ${fallback:-(none)}." >&2
	exit 4
fi
echo "Rolled back to $commit (schema $schema) with $file."
if [ -n "$fallback" ]; then
	echo "The database as it was before is kept as $fallback. Once you have checked the earlier version, remove it with:"
	echo "  docker compose exec db dropdb -U spj $fallback"
fi
