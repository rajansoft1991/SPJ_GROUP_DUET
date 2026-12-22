#!/bin/sh
# Database half of restore.sh and rollback.sh. It runs inside the database container (psql,
# pg_restore and createdb are there) and is copied in by those scripts; it is not meant to be run by
# hand.
#
#   restore-db.sh prepare DUMP EXPECTED  stage DUMP, mark it unfinished (restore_pending), then
#                                        swap it in (restore.sh); the release clears the mark. EXPECTED
#                                        is the live identity the outer operation bound (an oid, or
#                                        none). A different identity is refused before mutation. Exit 0:
#                                        swapped in. Exit 10: refused or failed with the live database
#                                        proven the same database as before (LIVE_UNCHANGED=<oid|none>).
#                                        Exit 3: the live database is not proven as it was. Any other
#                                        exit (killed, lost reply) means: not proven (INFRA-01 Round 9).
#   restore-db.sh identity               print LIVE=<oid of the live database> or LIVE=none.
#   restore-db.sh stage DUMP [SCHEMA]    check DUMP and restore it into a new staging database
#                                        <db>_restore_<time>; with SCHEMA, refuse unless its highest
#                                        applied migration is exactly SCHEMA. Prints STAGING=<name>.
#                                        The live database is not touched.
#   restore-db.sh version NAME           print the highest applied migration of database NAME.
#   restore-db.sh swap STAGING OID EXPECTED
#                                        the live database becomes <db>_before_restore_<time>
#                                        (kept, unchanged) and STAGING takes the live name, only
#                                        while STAGING is still the database whose OID this run
#                                        recorded. Prints FALLBACK=<name> (empty when there was no
#                                        live database) and FALLBACK_OID=<its database oid>.
#   restore-db.sh discard STAGING OID    drop a staging database that was never swapped in, only
#                                        while it is still that database. The identity is required.
#   restore-db.sh rollback NAME [OID]    put NAME (the kept database) back under the live name; the
#                                        restored one is kept as <db>_failed_restore_<time>. With OID,
#                                        refuse unless NAME is still that database, and check after the
#                                        renames that the live name is it. Refuses while anything is
#                                        connected to the live database.
#   restore-db.sh list                   print the live database and every one set aside beside it.
#
# Nothing is dropped except a staging database that never took the live name. The live database is
# only ever renamed, so until a restore is accepted the database as it was stays whole. Connection
# settings come from the PG* environment; SPJ_DB names the live database. With separate logins (F10),
# SPJ_DB_OWNER names the schema owner: the staging database and every restored object then belong to
# it, so the release that follows (run as the owner) can change them (INFRA-01).
set -eu

DB="${SPJ_DB:-spj}"
case "$DB" in *[!a-z0-9_]* | "" | [0-9]*) echo "database name $DB is not a plain name" >&2; exit 2 ;; esac
ts=${SPJ_RESTORE_TS:-$(date -u +%Y%m%d%H%M%S)}
case "$ts" in *[!0-9]* | "") echo "SPJ_RESTORE_TS must be digits" >&2; exit 2 ;; esac

q() { psql -X -q -v ON_ERROR_STOP=1 -d postgres -Atc "$1"; }
# A catalog lookup that fails is never taken as "absent" (Correction Round 9): dbstate prints present
# or absent and fails when the catalog cannot be read; oid_of fails unless it reads one oid.
dbstate() {
	r=$(q "SELECT count(*) FROM pg_database WHERE datname = '$1'") || return 1
	case "$r" in 0) echo absent ;; 1) echo present ;; *) return 1 ;; esac
}
exists() { [ "$(dbstate "$1")" = present ]; }
oid_of() {
	r=$(q "SELECT oid FROM pg_database WHERE datname = '$1'") || return 1
	case "$r" in "" | *[!0-9]*) return 1 ;; esac
	echo "$r"
}
live_id() { st=$(dbstate "$DB") || return 1; if [ "$st" = absent ]; then echo none; else oid_of "$DB"; fi; }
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
	owner="${SPJ_DB_OWNER:-}"
	case "$owner" in *[!a-z0-9_]* | [0-9]*) echo "owner $owner is not a plain role name" >&2; exit 2 ;; esac
	# This run owns the staging database only once it has proven the name free and created it
	# itself (Correction Round 9). Every step is checked explicitly: stage also runs where "set -e"
	# does not apply (inside "out=$(stage ...) || ...").
	st=$(dbstate "$staging") || { echo "the database catalog could not be read; nothing was changed." >&2; exit 1; }
	[ "$st" = absent ] || { echo "$staging already exists; it is not this run's and was left as it is; nothing was changed." >&2; exit 1; }
	cr=0
	if [ -n "$owner" ]; then createdb --owner="$owner" "$staging" || cr=$?; else createdb "$staging" || cr=$?; fi
	if [ "$cr" != 0 ]; then
		st=$(dbstate "$staging" || echo unknown)
		if [ "$st" = absent ]; then echo "could not create $staging; nothing was changed." >&2
		else echo "creating $staging reported a failure, and it now exists or cannot be checked ($st): it is not proven to be this run's, so it was left as it is for checking; the live database was not changed." >&2; fi
		exit 1
	fi
	soid=$(oid_of "$staging") || { echo "$staging was created but its identity cannot be read; it was left as it is for checking; the live database was not changed." >&2; exit 1; }
	# discard_now: drops the staging database only while it is still the one this run created.
	discard_now() {
		if [ "$(oid_of "$staging" 2>/dev/null)" = "$soid" ] && dropdb --if-exists "$staging" >/dev/null 2>&1; then return 0; fi
		echo "the staging database $staging could not be removed (or is no longer this run's); it was left for checking." >&2
	}
	# The role the API switches to for row-level security lives outside the database, so a backup does
	# not carry it; create it first so its grants come back.
	if ! psql -X -q -v ON_ERROR_STOP=1 -d "$staging" -c \
		"DO \$\$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'erp_app') THEN CREATE ROLE erp_app NOLOGIN NOBYPASSRLS; END IF; END \$\$;"; then
		discard_now; echo "could not prepare role erp_app; nothing was changed." >&2; exit 1
	fi
	set -- -d "$staging" --exit-on-error
	[ -z "$owner" ] || set -- "$@" --no-owner --role="$owner"
	if ! pg_restore "$@" "$dump"; then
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
	echo "STAGING_OID=$soid"
}

# expected_live VALUE: the identity the outer operation bound. "none" or a numeric oid.
expected_live() {
	case "$1" in none) return 0 ;; "" | *[!0-9]*) return 1 ;; *) return 0 ;; esac
}

swap() {
	staging="$1" want="${2:-}" expect="${3:-}"
	plain "$staging"
	case "$staging" in "${DB}"_restore_*) ;; *) echo "$staging is not a staging database of a restore" >&2; exit 2 ;; esac
	case "$want" in "" | *[!0-9]*) echo "swap needs the staging database identity recorded by this run; nothing was changed." >&2; exit 2 ;; esac
	expected_live "$expect" || { echo "swap needs the live database identity bound by the outer operation; nothing was changed." >&2; exit 2; }
	# The outer identity is checked before any rename. A later read must still be that identity.
	live_before=$(live_id) || { echo "the live database identity cannot be read; nothing was changed." >&2; exit 3; }
	[ "$live_before" = "$expect" ] || { echo "the live database identity $live_before is not the identity bound by the outer operation ($expect); nothing was changed." >&2; exit 3; }
	refuse_unchanged() {
		_now=$(live_id 2>/dev/null) || _now=
		if [ -n "$_now" ] && [ "$_now" = "$live_before" ]; then
			echo "$1" >&2
			echo "LIVE_UNCHANGED=$_now"
			exit 1
		fi
		echo "$1" >&2
		echo "the live database is not proven to be the one it was before the swap (before: $live_before, now: ${_now:-unreadable})." >&2
		exit 3
	}
	soid=$(oid_of "$staging") || refuse_unchanged "$staging does not exist or cannot be read; nothing was changed."
	# The OID recorded when this run created the staging database, not a later lookup of the same
	# name (Correction Round 10): a replacement under that name is refused before the live database
	# is touched.
	[ "$soid" = "$want" ] || refuse_unchanged "$staging is not the staging database this run made (oid $soid, want $want); nothing was changed."
	fallback=""
	oid=""
	# Original and fallback identities are bound before any rename. An empty pair is allowed only
	# when the live database is proven absent.
	live_now=$(live_id) || { echo "the live database identity cannot be read; nothing was changed." >&2; exit 3; }
	[ "$live_now" = "$live_before" ] || { echo "the live database identity changed before the swap (before: $live_before, now: $live_now); nothing was changed." >&2; exit 3; }
	ls=$(dbstate "$DB") || { echo "the database catalog could not be read; nothing was changed." >&2; exit 3; }
	if [ "$live_before" = none ]; then
		[ "$ls" = absent ] || { echo "the live database was proven absent, but $DB is now present; nothing was changed." >&2; exit 3; }
	elif [ "$ls" = present ]; then
		n=$(in_use "$DB") || n=unknown
		if [ "$n" != 0 ]; then
			refuse_unchanged "$n connection(s) still use database $DB (API, web or a backup job); stop them and try again. Nothing was changed."
		fi
		oid=$(oid_of "$DB") || { echo "the identity of database $DB cannot be read; nothing was changed." >&2; exit 3; }
		[ "$oid" = "$live_before" ] || { echo "the live database identity $oid is not the identity bound before the swap ($live_before); nothing was changed." >&2; exit 3; }
		fallback="${DB}_before_restore_${ts}"
		fb=$(dbstate "$fallback") || { echo "the fallback name $fallback could not be checked; nothing was changed." >&2; exit 3; }
		[ "$fb" = absent ] || refuse_unchanged "the fallback name $fallback is already in use; nothing was changed."
		if ! q "ALTER DATABASE \"$DB\" RENAME TO \"$fallback\""; then
			# A failed reply is checked, never assumed: the rename may have happened.
			if [ "$(oid_of "$DB" 2>/dev/null)" = "$oid" ]; then refuse_unchanged "database $DB could not be set aside; nothing was changed."; fi
			echo "setting $DB aside reported a failure and $DB is no longer proven to be the same database (it may now be $fallback). Keep the API stopped and check by hand." >&2
			exit 3
		fi
		# The set-aside database must still be the original before the staging copy takes the live name.
		[ "$(oid_of "$fallback" 2>/dev/null)" = "$oid" ] || { echo "after setting $DB aside, $fallback is not the original database (want oid $oid); keep the API stopped and check by hand." >&2; exit 3; }
		[ "$(dbstate "$DB" 2>/dev/null)" = absent ] || { echo "after setting $DB aside, the live name $DB is not proven absent; keep the API stopped and check by hand." >&2; exit 3; }
	else
		echo "the live database identity $live_before is not proven present or absent; nothing was changed." >&2
		exit 3
	fi
	if ! q "ALTER DATABASE \"$staging\" RENAME TO \"$DB\""; then
		if [ "$(oid_of "$DB" 2>/dev/null)" = "$soid" ]; then
			echo "the rename reported a failure, but $DB is the restored copy (checked)."
		else
			# Only a rename back that worked, checked by identity, leaves the database as it was;
			# otherwise exit 3, so the caller keeps every writer stopped (Correction Rounds 8 and 9).
			if [ -z "$fallback" ]; then
				if [ "$(dbstate "$DB" 2>/dev/null)" = absent ]; then refuse_unchanged "the restored database could not take the live name; there was no database $DB before and there is none now."; fi
			else
				q "ALTER DATABASE \"$fallback\" RENAME TO \"$DB\"" >/dev/null 2>&1 || true
				if [ "$(oid_of "$DB" 2>/dev/null)" = "$oid" ]; then refuse_unchanged "the restored database could not take the live name; database $DB is as it was (the same database, checked)."; fi
			fi
			echo "the restored database could not take the live name, and $DB is not proven to be the database it was (set aside as ${fallback:-none}). Rename ${fallback:-it} to $DB by hand after checking; keep the API stopped." >&2
			exit 3
		fi
	fi
	[ "$(oid_of "$DB" 2>/dev/null)" = "$want" ] || { echo "after the swap $DB is not proven to be the restored copy this run made; keep the API stopped and check by hand." >&2; exit 3; }
	if [ "$live_before" = none ]; then
		[ -z "$fallback" ] && [ -z "$oid" ] || { echo "the swap printed a fallback although the live database was proven absent; keep the API stopped and check by hand." >&2; exit 3; }
	else
		[ -n "$fallback" ] && [ "$oid" = "$live_before" ] || { echo "the fallback identity is not the original database; keep the API stopped and check by hand." >&2; exit 3; }
		[ "$(oid_of "$fallback" 2>/dev/null)" = "$oid" ] || { echo "after the swap $fallback is not the original database (want oid $oid); keep the API stopped and check by hand." >&2; exit 3; }
	fi
	echo "restored into $DB (schema version $(version "$DB"))"
	echo "FALLBACK=$fallback"
	echo "FALLBACK_OID=$oid"
}

discard() {
	staging="$1" want="${2:-}"
	plain "$staging"
	case "$staging" in "${DB}"_restore_*) ;; *) echo "$staging is not a staging database of a restore" >&2; exit 2 ;; esac
	case "$want" in "" | *[!0-9]*) echo "discard needs the staging database identity recorded by this run; $staging was left as it is." >&2; exit 2 ;; esac
	if [ "$(oid_of "$staging" 2>/dev/null)" != "$want" ]; then
		echo "$staging is not the staging database this run made (or cannot be read); left as it is." >&2; exit 1
	fi
	dropdb --if-exists --force "$staging"
}

# pending records the restore in the staging copy (table restore_pending, migration 00043), so
# this version's API does not start on it until the release after the restore has finished, even if
# that release fails or is never run (R2-3). Not used by rollback.sh: an earlier version does not
# read it.
pending() {
	# Refuse unless the staging name is still the database this run created.
	[ "$(oid_of "$1" 2>/dev/null)" = "$2" ] || return 1
	if ! psql -X -q -v ON_ERROR_STOP=1 -d "$1" -c "CREATE TABLE IF NOT EXISTS public.restore_pending (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  backup      text NOT NULL,
  restored_at timestamptz NOT NULL DEFAULT now()
); INSERT INTO public.restore_pending (backup) VALUES ('restore.sh');"; then
		return 1
	fi
}

prepare() {
	# The outer operation's live identity is required. prepare refuses before staging when the
	# database it can read is not that identity, and passes the same identity to swap.
	expect="${2:-}"
	expected_live "$expect" || { echo "prepare needs the live database identity bound by the outer operation; nothing was changed." >&2; exit 2; }
	# The live database's identity before anything; every exit that is not a swap ends by proving it
	# again (exit 10) or says it is not proven (exit 3). Correction Round 9.
	id0=$(live_id) || { echo "the live database cannot be read; nothing was changed." >&2; exit 3; }
	[ "$id0" = "$expect" ] || { echo "the live database identity $id0 is not the identity bound by the outer operation ($expect); nothing was changed." >&2; exit 3; }
	unchanged() {
		id1=$(live_id 2>/dev/null) || id1=unreadable
		if [ "$id1" = "$id0" ]; then echo "LIVE_UNCHANGED=$id1"; exit 10; fi
		echo "the live database is not proven to be the one it was before (before: $id0, now: $id1); keep the API stopped." >&2
		exit 3
	}
	src=0; out=$(stage "$1") || src=$?
	echo "$out" | grep -v '^STAGING'
	[ "$src" = 0 ] || unchanged
	staging=$(printf '%s\n' "$out" | sed -n 's/^STAGING=//p')
	soid=$(printf '%s\n' "$out" | sed -n 's/^STAGING_OID=//p')
	if ! pending "$staging" "$soid"; then
		discard "$staging" "$soid" >/dev/null 2>&1 || echo "the staging database $staging was left for checking." >&2
		echo "could not mark the restored copy as unfinished." >&2
		unchanged
	fi
	src=0; (swap "$staging" "$soid" "$expect") || src=$?
	case "$src" in
		0) return 0 ;;
		1) discard "$staging" "$soid" >/dev/null 2>&1 || echo "the staging database $staging was left for checking." >&2
			unchanged ;;
		# After exit 3 (or anything unexpected) the staging copy is kept: it may be the only copy left beside the set-aside one.
		*) exit 3 ;;
	esac
}

rollback() {
	fallback="$1"
	want="${2:-}"
	case "$fallback" in "${DB}"_before_restore_*) ;; *) echo "$fallback is not a database set aside by a restore" >&2; exit 2 ;; esac
	case "$want" in *[!0-9]*) echo "oid $want is not a number" >&2; exit 2 ;; esac
	exists "$fallback" || { echo "$fallback does not exist; nothing was changed." >&2; exit 1; }
	oidof() { q "SELECT oid FROM pg_database WHERE datname = '$1'"; }
	if [ -n "$want" ] && [ "$(oidof "$fallback")" != "$want" ]; then
		echo "$fallback is not the database that was set aside (oid $(oidof "$fallback"), want $want); nothing was changed." >&2
		exit 1
	fi
	# A stopped API's sessions can take a moment to end; wait up to 10 seconds for them.
	n=$(in_use "$DB")
	i=0
	while [ "$n" != 0 ] && [ "$i" -lt 10 ]; do sleep 1; i=$((i + 1)); n=$(in_use "$DB"); done
	[ "$n" = 0 ] || { echo "$n connection(s) still use $DB; stop them, then run: restore-db.sh rollback $fallback; nothing was changed." >&2; exit 1; }
	failed="${DB}_failed_restore_${ts}"
	if exists "$DB"; then
		# PostgreSQL itself refuses this rename while any session is connected to the database.
		if ! q "ALTER DATABASE \"$DB\" RENAME TO \"$failed\""; then
			echo "database $DB could not be set aside; nothing was changed ($fallback is kept)." >&2
			exit 1
		fi
	else
		failed=""
	fi
	if ! q "ALTER DATABASE \"$fallback\" RENAME TO \"$DB\""; then
		if [ -n "$failed" ] && q "ALTER DATABASE \"$failed\" RENAME TO \"$DB\""; then
			echo "$fallback could not take the name $DB; $DB is the restored copy again and $fallback is kept." >&2
		else
			echo "$fallback could not take the name $DB and the restored copy is now named ${failed:-(none)}; no database is named $DB. Rename one of them to $DB by hand." >&2
		fi
		exit 1
	fi
	if [ -n "$want" ] && [ "$(oidof "$DB")" != "$want" ]; then
		echo "after the renames $DB is not the database that was set aside (want oid $want); check by hand before starting anything." >&2
		exit 1
	fi
	echo "database $DB is back as it was before the restore (schema $(version "$DB")${want:+, the same database: oid $want}); the restored copy is kept as ${failed:-(none)}"
	echo "FAILED=$failed"
}

list() { q "SELECT datname FROM pg_database WHERE datname = '$DB' OR datname LIKE '${DB}\\_%' ORDER BY 1"; }

case "${1:-}" in
	prepare) prepare "${2:?usage: restore-db.sh prepare DUMP EXPECTED}" "${3:-}" ;;
	stage) stage "${2:?usage: restore-db.sh stage DUMP [SCHEMA]}" "${3:-}" ;;
	version) plain "${2:?usage: restore-db.sh version NAME}"; version "$2" ;;
	swap) swap "${2:?usage: restore-db.sh swap STAGING OID EXPECTED}" "${3:-}" "${4:-}" ;;
	discard) discard "${2:?usage: restore-db.sh discard STAGING OID}" "${3:-}" ;;
	identity) i=$(live_id) || { echo "the live database cannot be read" >&2; exit 1; }; echo "LIVE=$i" ;;
	oid) plain "${2:?usage: restore-db.sh oid NAME}"; o=$(oid_of "$2") || { echo "$2 cannot be read" >&2; exit 1; }; echo "OID=$o" ;;
	rollback) rollback "${2:?usage: restore-db.sh rollback NAME [OID]}" "${3:-}" ;;
	list) list ;;
	*) echo "usage: restore-db.sh prepare DUMP EXPECTED | identity | stage DUMP [SCHEMA] | version NAME | swap STAGING OID EXPECTED | discard STAGING OID | rollback NAME [OID] | list" >&2; exit 2 ;;
esac
