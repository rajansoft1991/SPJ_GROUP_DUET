#!/bin/sh
# Database half of restore.sh and rollback.sh. It runs inside the database container (psql,
# pg_restore and createdb are there) and is copied in by those scripts; it is not meant to be run by
# hand.
#
#   restore-db.sh prepare DUMP           stage DUMP, mark it unfinished (restore_pending), then
#                                        swap it in (restore.sh); the release clears the mark.
#   restore-db.sh stage DUMP [SCHEMA]    check DUMP and restore it into a new staging database
#                                        <db>_restore_<time>; with SCHEMA, refuse unless its highest
#                                        applied migration is exactly SCHEMA. Prints STAGING=<name>.
#                                        The live database is not touched.
#   restore-db.sh version NAME           print the highest applied migration of database NAME.
#   restore-db.sh swap STAGING           the live database becomes <db>_before_restore_<time>
#                                        (kept, unchanged) and STAGING takes the live name. Prints
#                                        FALLBACK=<name> (empty when there was no live database).
#   restore-db.sh discard STAGING        drop a staging database that was never swapped in.
#   restore-db.sh rollback NAME          put NAME (the kept database) back under the live name; the
#                                        restored one is kept as <db>_failed_restore_<time>.
#
# Nothing is dropped except a staging database that never took the live name. The live database is
# only ever renamed, so until a restore is accepted the database as it was stays whole. Connection
# settings come from the PG* environment; SPJ_DB names the live database.
set -eu

DB="${SPJ_DB:-spj}"
case "$DB" in *[!a-z0-9_]* | "" | [0-9]*) echo "database name $DB is not a plain name" >&2; exit 2 ;; esac
ts=$(date -u +%Y%m%d%H%M%S)

q() { psql -X -q -v ON_ERROR_STOP=1 -d postgres -Atc "$1"; }
exists() { [ "$(q "SELECT count(*) FROM pg_database WHERE datname = '$1'")" = 1 ]; }
in_use() { q "SELECT count(*) FROM pg_stat_activity WHERE datname = '$1' AND pid <> pg_backend_pid()"; }

plain() { case "$1" in *[!a-z0-9_]* | "" | [0-9]*) echo "$1 is not a plain database name" >&2; exit 2 ;; esac; }
version() { psql -X -d "$1" -Atc "SELECT coalesce(max(version_id), 0) FROM goose_db_version WHERE is_applied" 2>/dev/null || echo 0; }

stage() {
	dump="$1"
	expect="${2:-}"
	case "$expect" in *[!0-9]*) echo "schema $expect is not a number" >&2; exit 2 ;; esac
	if [ ! -s "$dump" ] || ! pg_restore --list "$dump" >/dev/null 2>&1; then
		echo "$dump is not a readable backup; nothing was changed." >&2
		exit 1
	fi
	staging="${DB}_restore_${ts}"
	exists "$staging" && { echo "$staging already exists; nothing was changed." >&2; exit 1; }
	createdb "$staging"
	discard_now() { dropdb --if-exists "$staging" >/dev/null 2>&1 || true; }
	# The role the API switches to for row-level security lives outside the database, so a backup does
	# not carry it; create it first so its grants come back.
	if ! psql -X -q -v ON_ERROR_STOP=1 -d "$staging" -c \
		"DO \$\$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'erp_app') THEN CREATE ROLE erp_app NOLOGIN NOBYPASSRLS; END IF; END \$\$;"; then
		discard_now; echo "could not prepare role erp_app; nothing was changed." >&2; exit 1
	fi
	if ! pg_restore -d "$staging" --exit-on-error "$dump"; then
		discard_now; echo "the backup could not be restored; the live database was not changed." >&2; exit 1
	fi
	# A usable backup of this application has its schema history with at least one migration.
	v=$(version "$staging")
	if [ "${v:-0}" -le 0 ]; then
		discard_now; echo "the backup has no schema history of this application; nothing was changed." >&2; exit 1
	fi
	if [ -n "$expect" ] && [ "$v" != "$expect" ]; then
		discard_now
		echo "the backup is at schema $v but the release it should go with is at schema $expect; nothing was changed." >&2
		exit 1
	fi
	echo "restored into staging database $staging (schema $v)"
	echo "STAGING=$staging"
}

swap() {
	staging="$1"
	plain "$staging"
	case "$staging" in "${DB}"_restore_*) ;; *) echo "$staging is not a staging database of a restore" >&2; exit 2 ;; esac
	exists "$staging" || { echo "$staging does not exist" >&2; exit 1; }
	fallback=""
	if exists "$DB"; then
		n=$(in_use "$DB")
		if [ "$n" != 0 ]; then
			echo "$n connection(s) still use database $DB (API, web or a backup job); stop them and try again. Nothing was changed." >&2
			exit 1
		fi
		fallback="${DB}_before_restore_${ts}"
		if ! q "ALTER DATABASE \"$DB\" RENAME TO \"$fallback\""; then
			echo "database $DB could not be set aside; nothing was changed." >&2; exit 1
		fi
	fi
	if ! q "ALTER DATABASE \"$staging\" RENAME TO \"$DB\""; then
		[ -n "$fallback" ] && q "ALTER DATABASE \"$fallback\" RENAME TO \"$DB\""
		echo "the restored database could not take the live name; database $DB is as it was." >&2; exit 1
	fi
	echo "restored into $DB (schema version $(version "$DB"))"
	echo "FALLBACK=$fallback"
}

discard() {
	staging="$1"
	plain "$staging"
	case "$staging" in "${DB}"_restore_*) ;; *) echo "$staging is not a staging database of a restore" >&2; exit 2 ;; esac
	dropdb --if-exists --force "$staging"
}

# pending records the restore in the staging copy (table restore_pending, migration 00043), so
# this version's API does not start on it until the release after the restore has finished, even if
# that release fails or is never run (R2-3). Not used by rollback.sh: an earlier version does not
# read it.
pending() {
	if ! psql -X -q -v ON_ERROR_STOP=1 -d "$1" -c "CREATE TABLE IF NOT EXISTS public.restore_pending (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  backup      text NOT NULL,
  restored_at timestamptz NOT NULL DEFAULT now()
); INSERT INTO public.restore_pending (backup) VALUES ('restore.sh');"; then
		return 1
	fi
}

prepare() {
	out=$(stage "$1") || exit 1
	echo "$out" | grep -v '^STAGING='
	staging=$(printf '%s\n' "$out" | sed -n 's/^STAGING=//p')
	if ! pending "$staging"; then
		discard "$staging" >/dev/null 2>&1 || true
		echo "could not mark the restored copy as unfinished; the live database was not changed." >&2
		exit 1
	fi
	if ! (swap "$staging"); then
		discard "$staging" >/dev/null 2>&1 || true
		exit 1
	fi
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
	stage) stage "${2:?usage: restore-db.sh stage DUMP [SCHEMA]}" "${3:-}" ;;
	version) plain "${2:?usage: restore-db.sh version NAME}"; version "$2" ;;
	swap) swap "${2:?usage: restore-db.sh swap STAGING}" ;;
	discard) discard "${2:?usage: restore-db.sh discard STAGING}" ;;
	rollback) rollback "${2:?usage: restore-db.sh rollback NAME}" ;;
	*) echo "usage: restore-db.sh prepare DUMP | stage DUMP [SCHEMA] | version NAME | swap STAGING | discard STAGING | rollback NAME" >&2; exit 2 ;;
esac
