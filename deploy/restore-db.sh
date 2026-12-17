#!/bin/sh
# Database half of restore.sh. It runs inside the database container (psql, pg_restore and createdb
# are there) and is copied in by restore.sh; it is not meant to be run by hand.
#
#   restore-db.sh prepare DUMP     check DUMP, restore it into a new staging database, check that,
#                                  then swap: the live database becomes <db>_before_restore_<time>
#                                  (kept, unchanged) and the staging database takes the live name.
#                                  Prints FALLBACK=<name> (empty when there was no live database).
#   restore-db.sh rollback NAME    put NAME (the kept database) back under the live name; the
#                                  restored one is kept as <db>_failed_restore_<time> for inspection.
#
# Nothing is dropped except the staging database of a restore that failed before the swap. The live
# database is only ever renamed, so until the restore is released and accepted the database as it
# was stays whole. Connection settings come from the PG* environment; SPJ_DB names the live database.
set -eu

DB="${SPJ_DB:-spj}"
case "$DB" in *[!a-z0-9_]* | "" | [0-9]*) echo "database name $DB is not a plain name" >&2; exit 2 ;; esac
ts=$(date -u +%Y%m%d%H%M%S)

q() { psql -X -q -v ON_ERROR_STOP=1 -d postgres -Atc "$1"; }
exists() { [ "$(q "SELECT count(*) FROM pg_database WHERE datname = '$1'")" = 1 ]; }
in_use() { q "SELECT count(*) FROM pg_stat_activity WHERE datname = '$1' AND pid <> pg_backend_pid()"; }

prepare() {
	dump="$1"
	if [ ! -s "$dump" ] || ! pg_restore --list "$dump" >/dev/null 2>&1; then
		echo "$dump is not a readable backup; nothing was changed." >&2
		exit 1
	fi
	staging="${DB}_restore_${ts}"
	exists "$staging" && { echo "$staging already exists; nothing was changed." >&2; exit 1; }
	createdb "$staging"
	discard() { dropdb --if-exists "$staging" >/dev/null 2>&1 || true; }
	# The role the API switches to for row-level security lives outside the database, so a backup does
	# not carry it; create it first so its grants come back.
	if ! psql -X -q -v ON_ERROR_STOP=1 -d "$staging" -c \
		"DO \$\$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'erp_app') THEN CREATE ROLE erp_app NOLOGIN NOBYPASSRLS; END IF; END \$\$;"; then
		discard; echo "could not prepare role erp_app; nothing was changed." >&2; exit 1
	fi
	if ! pg_restore -d "$staging" --exit-on-error "$dump"; then
		discard; echo "the backup could not be restored; the live database was not changed." >&2; exit 1
	fi
	# A usable backup of this application has its schema history with at least one migration.
	v=$(psql -X -d "$staging" -Atc "SELECT coalesce(max(version_id), 0) FROM goose_db_version WHERE is_applied" 2>/dev/null || echo 0)
	if [ "${v:-0}" -le 0 ]; then
		discard; echo "the backup has no schema history of this application; nothing was changed." >&2; exit 1
	fi
	fallback=""
	if exists "$DB"; then
		n=$(in_use "$DB")
		if [ "$n" != 0 ]; then
			discard
			echo "$n connection(s) still use database $DB (API, web or a backup job); stop them and try again. Nothing was changed." >&2
			exit 1
		fi
		fallback="${DB}_before_restore_${ts}"
		if ! q "ALTER DATABASE \"$DB\" RENAME TO \"$fallback\""; then
			discard; echo "database $DB could not be set aside; nothing was changed." >&2; exit 1
		fi
	fi
	if ! q "ALTER DATABASE \"$staging\" RENAME TO \"$DB\""; then
		[ -n "$fallback" ] && q "ALTER DATABASE \"$fallback\" RENAME TO \"$DB\""
		discard; echo "the restored database could not take the live name; database $DB is as it was." >&2; exit 1
	fi
	echo "restored into $DB (schema version $v before the release)"
	echo "FALLBACK=$fallback"
}

rollback() {
	fallback="$1"
	case "$fallback" in "${DB}"_before_restore_*) ;; *) echo "$fallback is not a database set aside by a restore" >&2; exit 2 ;; esac
	exists "$fallback" || { echo "$fallback does not exist" >&2; exit 1; }
	n=$(in_use "$DB")
	[ "$n" = 0 ] || { echo "$n connection(s) still use $DB; stop them, then run: restore-db.sh rollback $fallback" >&2; exit 1; }
	failed="${DB}_failed_restore_${ts}"
	q "ALTER DATABASE \"$DB\" RENAME TO \"$failed\""
	q "ALTER DATABASE \"$fallback\" RENAME TO \"$DB\""
	echo "database $DB is back as it was before the restore; the restored copy is kept as $failed"
}

case "${1:-}" in
	prepare) prepare "${2:?usage: restore-db.sh prepare DUMP}" ;;
	rollback) rollback "${2:?usage: restore-db.sh rollback NAME}" ;;
	*) echo "usage: restore-db.sh prepare DUMP | rollback NAME" >&2; exit 2 ;;
esac
