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
set -eu

file="${1:-}"
if [ -z "$file" ] || [ ! -f "$file" ]; then
	echo "usage: ./restore.sh backups/spj-YYYY-MM-DD_HHMM.dump" >&2
	exit 1
fi
printf 'This replaces ALL data in the database with %s. Type RESTORE to go on: ' "$file"
read -r answer
[ "$answer" = "RESTORE" ] || { echo "Stopped; nothing changed."; exit 1; }

db() { docker compose exec -T -e SPJ_DB=spj -e PGUSER=spj db "$@"; }

docker compose up -d db
# No writer may run while the backup replaces the data: stop the API and web first.
docker compose stop api web
docker compose exec -T db sh -c 'until pg_isready -U spj -d postgres >/dev/null; do sleep 1; done'
docker compose cp restore-db.sh db:/tmp/spj-restore-db.sh
docker compose cp "$file" db:/tmp/spj-restore.dump
cleanup() { docker compose exec -T db rm -f /tmp/spj-restore.dump /tmp/spj-restore-db.sh >/dev/null 2>&1 || true; }

if ! out=$(db sh /tmp/spj-restore-db.sh prepare /tmp/spj-restore.dump); then
	echo "$out"
	cleanup
	docker compose up -d api web
	echo "Restore stopped; the database was not changed." >&2
	exit 1
fi
cleanup
echo "$out"
fallback=$(printf '%s\n' "$out" | sed -n 's/^FALLBACK=//p')

# A backup from an earlier version gets this version's migrations and historical updates; the API
# itself never changes the database when it starts (docs/RELEASE.md).
if ! docker compose run --rm api -release; then
	if [ -n "$fallback" ]; then
		docker compose cp restore-db.sh db:/tmp/spj-restore-db.sh
		db sh /tmp/spj-restore-db.sh rollback "$fallback" || {
			echo "Could not put $fallback back automatically. Keep the API stopped and see docs/RECOVERY.md." >&2
			exit 1
		}
		cleanup
	fi
	docker compose up -d api web
	echo "The release failed on the restored data, so the database was put back as it was. See the messages above." >&2
	exit 1
fi
docker compose up -d api web
echo "Restored $file."
if [ -n "$fallback" ]; then
	echo "The database as it was before is kept as $fallback. Once you have checked the restored data, remove it with:"
	echo "  docker compose exec db dropdb -U spj $fallback"
fi
