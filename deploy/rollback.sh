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
# A failure before step 4 changes nothing. A failure in step 5 stops the API and puts the database
# as it was back. Either way the services stay stopped and the script says so; with no earlier
# database there is nothing to put back, and the script says that too.
set -eu

file="${1:-}"
ref="${2:-}"
if [ -z "$file" ] || [ ! -f "$file" ] || [ -z "$ref" ]; then
	echo "usage: ./rollback.sh backups/before-release-YYYY-MM-DD_HHMMSS.dump <earlier commit>" >&2
	exit 1
fi
label=org.spj-group-duet.commit
repo=$(cd .. && pwd)
commit=$(git -C "$repo" rev-parse --verify -q "$ref^{commit}" 2>/dev/null) || {
	echo "$ref is not a commit in this repository; nothing was changed." >&2
	exit 1
}
schema=$(git -C "$repo" ls-tree --name-only "$commit" backend/internal/db/migrations/ |
	sed -n 's#^.*/0*\([0-9][0-9]*\)_[^/]*\.sql$#\1#p' | sort -n | tail -1)
case "$schema" in
	"" | *[!0-9]*) echo "no migrations found in $ref; nothing was changed." >&2; exit 1 ;;
esac
for image in spj-api spj-web; do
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

db() { docker compose exec -T -e SPJ_DB=spj -e PGUSER=spj db "$@"; }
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

if ! out=$(db sh /tmp/spj-restore-db.sh stage /tmp/spj-restore.dump "$schema"); then
	echo "$out"
	cleanup
	echo "Rollback stopped; the database was not changed." >&2
	stopped
	exit 1
fi
echo "$out"
staging=$(printf '%s\n' "$out" | sed -n 's/^STAGING=//p')
discard() { db sh /tmp/spj-restore-db.sh discard "$staging" >/dev/null 2>&1 || true; cleanup; }

# The earlier build's own start-up steps (its migrations, which must find nothing to do, and its
# historical updates) on the staging copy, with the API's settings but pointed at that database.
# The connection string stays inside the container.
if ! docker compose run --rm --no-deps -T --entrypoint /bin/sh api -c '
	u=$DATABASE_URL; q=
	case $u in *\?*) q="?${u#*\?}"; u=${u%%\?*} ;; esac
	DATABASE_URL="${u%/*}/$1$q" exec api -migrate-only' sh "$staging"; then
	discard
	echo "The earlier version could not start on the restored copy; the database was not changed." >&2
	stopped
	exit 1
fi
v=$(db sh /tmp/spj-restore-db.sh version "$staging")
if [ "$v" != "$schema" ]; then
	discard
	echo "The earlier version changed the restored copy's schema from $schema to $v; the database was not changed." >&2
	stopped
	exit 1
fi

if ! out=$(db sh /tmp/spj-restore-db.sh swap "$staging"); then
	echo "$out"
	discard
	echo "Rollback stopped; the database was not changed." >&2
	stopped
	exit 1
fi
echo "$out"
fallback=$(printf '%s\n' "$out" | sed -n 's/^FALLBACK=//p')

docker compose up -d api
healthy=""
# SPJ_ROLLBACK_WAIT: seconds to wait for the earlier API's health check (default 120).
for _ in $(seq $(( ${SPJ_ROLLBACK_WAIT:-120} / 2 ))); do
	if docker compose exec -T api wget -qO- http://127.0.0.1:8080/api/v1/health >/dev/null 2>&1; then
		healthy=yes
		break
	fi
	sleep 2
done
v=$(db sh /tmp/spj-restore-db.sh version spj)
if [ -z "$healthy" ] || [ "$v" != "$schema" ]; then
	docker compose stop api
	if [ -z "$fallback" ]; then
		cleanup
		echo "The earlier version did not start on the restored database (health: ${healthy:-no}, schema $v)." >&2
		echo "There was no earlier database, so nothing was put back." >&2
		stopped
		exit 1
	fi
	db sh /tmp/spj-restore-db.sh rollback "$fallback" || {
		cleanup
		echo "Could not put $fallback back automatically. Keep the services stopped and see docs/RECOVERY.md." >&2
		exit 1
	}
	cleanup
	echo "The earlier version did not start on the restored database (health: ${healthy:-no}, schema $v), so the database was put back as it was." >&2
	stopped
	exit 1
fi
cleanup
docker compose up -d web caddy
echo "Rolled back to $commit (schema $schema) with $file."
if [ -n "$fallback" ]; then
	echo "The database as it was before is kept as $fallback. Once you have checked the earlier version, remove it with:"
	echo "  docker compose exec db dropdb -U spj $fallback"
fi
