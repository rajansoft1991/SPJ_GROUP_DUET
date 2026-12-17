#!/bin/sh
# Restores a SPJ_GROUP_DUET backup over the current database. Run from the deploy folder:
#   ./restore.sh backups/spj-2026-12-13_0230.dump
# Everything entered after that backup is lost, so take a fresh backup first if unsure.
set -eu

file="${1:-}"
if [ -z "$file" ] || [ ! -f "$file" ]; then
	echo "usage: ./restore.sh backups/spj-YYYY-MM-DD_HHMM.dump" >&2
	exit 1
fi
printf 'This replaces ALL data in the database with %s. Type RESTORE to go on: ' "$file"
read -r answer
[ "$answer" = "RESTORE" ] || { echo "Stopped; nothing changed."; exit 1; }

docker compose up -d db
docker compose stop api web
docker compose exec -T db sh -c 'until pg_isready -U spj -d postgres >/dev/null; do sleep 1; done'
docker compose exec -T db dropdb -U spj --force --if-exists spj
docker compose exec -T db createdb -U spj spj
# The role the API switches to for row-level security lives outside the database, so a
# backup does not carry it; create it before the restore so its grants come back.
docker compose exec -T db psql -U spj -d spj -v ON_ERROR_STOP=1 -c \
	"DO \$\$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'erp_app') THEN CREATE ROLE erp_app NOLOGIN NOBYPASSRLS; END IF; END \$\$;"
docker compose exec -T db pg_restore -U spj -d spj --exit-on-error < "$file"
# A backup from an earlier version gets this version's migrations and historical updates; the API
# itself never changes the database when it starts (docs/RELEASE.md).
docker compose run --rm api -release
docker compose up -d api web
echo "Restored $file."
