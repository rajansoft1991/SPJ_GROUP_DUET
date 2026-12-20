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
# On a failure the API and web are started again only when they were running before, the database
# is proven as it was, and SPJ_WRITERS_STAY_STOPPED is not set (deploy/production/spj-ops sets it
# while a deploy failure is open). Otherwise they stay stopped (INFRA-01, Correction Round 8).
set -eu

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
# No writer may run while the backup replaces the data: stop the API and web first, noting which ran.
was=$(docker compose ps --status running --services 2>/dev/null | grep -xE 'api|web' | tr '\n' ' ' || true)
# writers_back WHY: after a failure, start again only what ran before, and only when allowed.
writers_back() {
	if [ -n "${SPJ_WRITERS_STAY_STOPPED:-}" ]; then
		echo "The API and web stay stopped: a deploy failure is open (deploy.sh status)." >&2
	elif [ -z "$(printf '%s' "$was" | tr -d ' ')" ]; then
		echo "The API and web stay stopped, as they were before this restore." >&2
	else
		# shellcheck disable=SC2086 # was is a list of service names
		docker compose up -d $was
	fi
}
docker compose stop api web
docker compose exec -T db sh -c 'until pg_isready -U spj -d postgres >/dev/null; do sleep 1; done'
docker compose cp restore-db.sh db:/tmp/spj-restore-db.sh
docker compose cp "$file" db:/tmp/spj-restore.dump
cleanup() { docker compose exec -T db rm -f /tmp/spj-restore.dump /tmp/spj-restore-db.sh >/dev/null 2>&1 || true; }

prc=0
out=$(db sh /tmp/spj-restore-db.sh prepare /tmp/spj-restore.dump) || prc=$?
if [ "$prc" != 0 ]; then
	echo "$out"
	cleanup
	if [ "$prc" = 3 ]; then
		# restore-db.sh could not put the names back: the live database is not as it was.
		echo "Restore stopped and the database is NOT as it was (see above). The API and web stay stopped; see docs/RECOVERY.md." >&2
		exit 1
	fi
	writers_back
	echo "Restore stopped; the database was not changed." >&2
	exit 1
fi
cleanup
echo "$out"
fallback=$(printf '%s\n' "$out" | sed -n 's/^FALLBACK=//p')

# A backup from an earlier version gets this version's migrations and historical updates; the API
# itself never changes the database when it starts (docs/RELEASE.md).
if ! docker compose run --rm $release_env api -release; then
	if [ -z "$fallback" ]; then
		# There was no database before this restore, so there is nothing to put back. The API and web
		# stay stopped: the restored database has not been released for this version.
		echo "The release failed on the restored data. There was no earlier database, so nothing was put back." >&2
		echo "The API and web stay stopped. Fix the cause and run: docker compose run --rm api -release, then docker compose up -d (docs/RECOVERY.md)." >&2
		exit 1
	fi
	docker compose cp restore-db.sh db:/tmp/spj-restore-db.sh
	db sh /tmp/spj-restore-db.sh rollback "$fallback" || {
		echo "Could not put $fallback back automatically. Keep the API stopped and see docs/RECOVERY.md." >&2
		exit 1
	}
	cleanup
	writers_back
	echo "The release failed on the restored data, so the database was put back as it was. See the messages above." >&2
	exit 1
fi
docker compose up -d api web
echo "Restored $file."
if [ -n "$fallback" ]; then
	echo "The database as it was before is kept as $fallback. Once you have checked the restored data, remove it with:"
	echo "  docker compose exec db dropdb -U spj $fallback"
fi
