#!/bin/sh
# shellcheck disable=SC2034 # UNCHANGED_WHY and QUIESCE_WHY are read by deploy.sh
# Proof that the SPJ_GROUP_DUET database did not change (INFRA-01, Correction Rounds 4 and 5). Sourced
# by deploy.sh, and by tests/dbproof-tests.sh against a real PostgreSQL. The caller provides q (one
# query as the superuser, non-zero on any error) and dc (docker compose), and sets SPJ_RUNTIME_USER
# and SPJ_OWNER_USER.
#
# Proving that a failed release, or a new version that failed its checks, changed nothing before
# going back. Exact sources only, no statistics counters (they are reported late and can be reset):
#   - transactions: every transaction that writes anything gets a transaction id; mark_db records
#     the next id while no writing transaction is open, and unchanged_since requires that every id
#     assigned since then is ABORTED (pg_xact_status). Committed or still-running ids count as a
#     change. Autovacuum's ANALYZE or VACUUM also commits an id, in any database of the cluster, and
#     would turn a safe back-out into an unresolved stop. hold_autovacuum pauses autovacuum for the
#     proof window and waits until no worker is left; release_autovacuum puts the previous setting
#     back. The pause is written to state/autovacuum-paused before ALTER SYSTEM, so a kill or a
#     reboot can be repaired by resolve or by the next deploy. Putting it back uses ALTER SYSTEM
#     RESET, not a permanent SET on. A database already at the wraparound freeze age is refused,
#     because that vacuum still runs while autovacuum is off. mark_db also analyzes every database
#     itself just before marking, so pending statistics work does not commit in the window.
#   - sequences: nextval and setval change a sequence without a transaction id, so every sequence's
#     last value is compared.
#   - definitions and rights: a hash of tables, columns, constraints, functions, schemas, triggers,
#     policies, rights, default rights, role memberships and logins (also covered by the ids; kept as
#     a second, independent check).
# Anything that cannot be read, or a writing transaction still open when marking, means "not proven".
CAT_SQL=$(cat <<'SQL'
SELECT md5(concat_ws('|',
 (SELECT string_agg(concat_ws(',', c.oid, n.nspname, c.relname, c.relkind, c.relfilenode, c.relowner, c.relacl::text, c.reloptions::text), ';' ORDER BY c.oid)
    FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
   WHERE n.nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast') AND n.nspname NOT LIKE 'pg\_%temp%'),
 (SELECT string_agg(concat_ws(',', a.attrelid, a.attnum, a.attname, a.atttypid, a.attnotnull, a.attisdropped, a.attacl::text), ';' ORDER BY a.attrelid, a.attnum)
    FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid JOIN pg_namespace n ON n.oid = c.relnamespace
   WHERE n.nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast') AND n.nspname NOT LIKE 'pg\_%temp%' AND a.attnum > 0),
 (SELECT string_agg(concat_ws(',', oid, conname, md5(pg_get_constraintdef(oid))), ';' ORDER BY oid)
    FROM pg_constraint WHERE connamespace NOT IN ('pg_catalog'::regnamespace, 'information_schema'::regnamespace)),
 (SELECT string_agg(concat_ws(',', oid, proname, md5(prosrc), proacl::text), ';' ORDER BY oid)
    FROM pg_proc WHERE pronamespace NOT IN ('pg_catalog'::regnamespace, 'information_schema'::regnamespace)),
 (SELECT string_agg(concat_ws(',', oid, nspname, nspacl::text), ';' ORDER BY oid) FROM pg_namespace),
 (SELECT string_agg(concat_ws(',', oid, tgname, tgenabled), ';' ORDER BY oid) FROM pg_trigger WHERE NOT tgisinternal),
 (SELECT string_agg(concat_ws(',', oid, polname, md5(coalesce(pg_get_expr(polqual, polrelid), '') || coalesce(pg_get_expr(polwithcheck, polrelid), ''))), ';' ORDER BY oid) FROM pg_policy),
 (SELECT string_agg(concat_ws(',', oid, defaclacl::text), ';' ORDER BY oid) FROM pg_default_acl),
 (SELECT string_agg(concat_ws(',', roleid, member), ';' ORDER BY roleid, member) FROM pg_auth_members),
 (SELECT string_agg(concat_ws(',', oid, rolname, rolsuper, rolinherit, rolcreaterole, rolcreatedb, rolcanlogin, rolbypassrls), ';' ORDER BY oid) FROM pg_roles),
 (SELECT datacl::text FROM pg_database WHERE datname = current_database())))
SQL
)
SEQ_SQL="SELECT md5(coalesce(string_agg(schemaname || '.' || sequencename || '=' || coalesce(last_value::text, 'null'), ',' ORDER BY schemaname, sequencename), '')) FROM pg_sequences"
# OPEN_SQL counts transactions that hold an id and are not finished: in the snapshot's list, held by a
# session (autovacuum included) or prepared. The snapshot's xmin = xmax alone is not enough: an open
# transaction with the newest id leaves both equal, because xmax is one past the newest finished id.
OPEN_SQL="SELECT (SELECT count(*) FROM pg_snapshot_xip(pg_current_snapshot())) + (SELECT count(*) FROM pg_stat_activity WHERE backend_xid IS NOT NULL AND pid <> pg_backend_pid()) + (SELECT count(*) FROM pg_prepared_xacts)"
XMAX_SQL="SELECT pg_snapshot_xmax(pg_current_snapshot())"
# settled: prints the next transaction id when no transaction with an id is open, read so that no id
# can slip between the reads (xmax, open count, xmax again: equal and 0, or it fails).
settled() {
	a=$(q "$XMAX_SQL") || return 1
	o=$(q "$OPEN_SQL") || return 1
	b=$(q "$XMAX_SQL") || return 1
	case "$a$o$b" in *[!0-9]* | "") return 1 ;; esac
	[ "$o" = 0 ] && [ "$a" = "$b" ] && echo "$a"
}
# autovacuum_hold_file: the record written before this deploy pauses autovacuum.
autovacuum_hold_file() {
	[ -n "${SPJ_STATE_DIR:-}" ] || return 1
	printf '%s\n' "$SPJ_STATE_DIR/autovacuum-paused"
}
# restore_autovacuum_on: RESET the pause this deploy wrote, then prove SHOW autovacuum is on.
# RESET drops our override. If postgresql.conf itself leaves autovacuum off, SET on so the
# pause we made is undone. The record is removed only after that proof.
restore_autovacuum_on() {
	q "ALTER SYSTEM RESET autovacuum" > /dev/null || return 1
	q "SELECT pg_reload_conf()" > /dev/null || return 1
	now=$(q "SHOW autovacuum") || return 1
	if [ "$now" != on ]; then
		q "ALTER SYSTEM SET autovacuum = on" > /dev/null || return 1
		q "SELECT pg_reload_conf()" > /dev/null || return 1
		now=$(q "SHOW autovacuum") || return 1
	fi
	[ "$now" = on ]
}
# restore_paused_autovacuum: repair a pause left by a killed deploy or a reboot. No record: success.
# RESTORE_WHY says why a present record could not be cleared.
restore_paused_autovacuum() {
	RESTORE_WHY=
	f=$(autovacuum_hold_file) || return 0
	[ -e "$f" ] || [ -L "$f" ] || return 0
	[ ! -L "$f" ] || { RESTORE_WHY="the autovacuum pause record is a link"; return 1; }
	prev=$(sed -n 's/^previous=//p' "$f" | head -n 1)
	[ "$prev" = on ] || { RESTORE_WHY="the autovacuum pause record cannot be read"; return 1; }
	restore_autovacuum_on || { RESTORE_WHY="autovacuum could not be turned back on"; return 1; }
	rm -f "$f" || { RESTORE_WHY="the autovacuum pause record could not be removed"; return 1; }
	PROOF_AUTOVACUUM_HELD=
	return 0
}
# hold_autovacuum: pause autovacuum for the proof window. A worker already running is waited out.
# HOLD_WHY says why the pause could not be proven. Safe to call twice.
hold_autovacuum() {
	HOLD_WHY=
	[ "${PROOF_AUTOVACUUM_HELD:-}" = 1 ] && return 0
	f=$(autovacuum_hold_file) || { HOLD_WHY="no state folder for the autovacuum pause record"; return 1; }
	[ ! -L "$f" ] || { HOLD_WHY="the autovacuum pause record is a link"; return 1; }
	if [ -f "$f" ]; then
		restore_paused_autovacuum || { HOLD_WHY=${RESTORE_WHY:-the earlier autovacuum pause could not be cleared}; return 1; }
	fi
	prev=$(q "SHOW autovacuum") || { HOLD_WHY="the autovacuum setting could not be read"; return 1; }
	case "$prev" in on | off) ;; *) HOLD_WHY="the autovacuum setting is not on or off"; return 1 ;; esac
	PROOF_AUTOVACUUM_PREV=$prev
	if [ "$prev" = on ]; then
		printf 'previous=on\n' > "$f" || { HOLD_WHY="the autovacuum pause could not be recorded"; return 1; }
		q "ALTER SYSTEM SET autovacuum = off" > /dev/null || { HOLD_WHY="autovacuum could not be paused"; rm -f "$f"; return 1; }
		q "SELECT pg_reload_conf()" > /dev/null || { HOLD_WHY="the autovacuum pause was not reloaded"; PROOF_AUTOVACUUM_HELD=1; release_autovacuum; return 1; }
	fi
	PROOF_AUTOVACUUM_HELD=1
	end=$(( $(date +%s) + ${SPJ_AUTOVACUUM_WAIT:-30} ))
	while :; do
		n=$(q "SELECT count(*) FROM pg_stat_activity WHERE backend_type = 'autovacuum worker'") || {
			HOLD_WHY="autovacuum workers could not be read"; release_autovacuum; return 1
		}
		case "$n" in "" | *[!0-9]*) HOLD_WHY="autovacuum workers could not be read"; release_autovacuum; return 1 ;; esac
		[ "$n" = 0 ] && break
		if [ "$(date +%s)" -ge "$end" ]; then
			HOLD_WHY="an autovacuum worker was still running after ${SPJ_AUTOVACUUM_WAIT:-30} s"
			release_autovacuum
			return 1
		fi
		sleep 1
	done
	# Wraparound vacuums ignore autovacuum=off. If a database is already at that age, do not start
	# the proof window: the vacuum could commit an id and the deploy would stop unresolved.
	near=$(q "SELECT count(*) FROM pg_database WHERE datallowconn AND (age(datfrozenxid) >= current_setting('autovacuum_freeze_max_age')::bigint OR mxid_age(datminmxid) >= current_setting('autovacuum_multixact_freeze_max_age')::bigint)") || {
		HOLD_WHY="the wraparound age could not be read"; release_autovacuum; return 1
	}
	case "$near" in "" | *[!0-9]*) HOLD_WHY="the wraparound age could not be read"; release_autovacuum; return 1 ;; esac
	if [ "$near" != 0 ]; then
		HOLD_WHY="a database is at the wraparound freeze age, so a vacuum can still run"
		release_autovacuum
		return 1
	fi
	return 0
}
# release_autovacuum: put back the setting hold_autovacuum saved. A no-op when nothing is held.
# The pause record stays until the restore is proven, so a later resolve can finish it.
release_autovacuum() {
	[ "${PROOF_AUTOVACUUM_HELD:-}" = 1 ] || return 0
	if [ "${PROOF_AUTOVACUUM_PREV:-}" = on ]; then
		restore_autovacuum_on || return 1
		f=$(autovacuum_hold_file) || return 1
		rm -f "$f" || return 1
	fi
	PROOF_AUTOVACUUM_HELD=
	return 0
}

# mark_db: prints "XID SEQ CAT", or fails when it cannot be proven that no writing transaction is open.
mark_db() {
	# Statistics for every database of the cluster first (transaction ids are cluster-wide): pending
	# automatic ANALYZE work, also in template1 and postgres, would otherwise commit in the window.
	dc exec -T db vacuumdb -U spj --all --analyze-only -q < /dev/null > /dev/null 2>&1 || return 1
	for _ in 1 2 3 4 5 6 7 8 9 10; do
		if x=$(settled); then
			seqh=$(q "$SEQ_SQL") || return 1
			cath=$(q "$CAT_SQL") || return 1
			case "$seqh$cath" in *[!0-9a-f]* | "") return 1 ;; esac
			echo "$x $seqh $cath"
			return 0
		fi
		sleep 2
	done
	return 1
}
# unchanged_since MARK: 0 only when the database is proven unchanged since mark_db printed MARK.
# UNCHANGED_WHY says what could not be proven.
unchanged_since() {
	UNCHANGED_WHY=
	# shellcheck disable=SC2086 # the mark is three words on purpose
	set -- ${1:-}
	[ $# -eq 3 ] || { UNCHANGED_WHY="no mark (a writing transaction was open or the database could not be read before)"; return 1; }
	x0=$1
	case "$x0" in "" | *[!0-9]*) UNCHANGED_WHY="no mark"; return 1 ;; esac
	# Nothing may still be open: an open transaction could commit after this check.
	x1=$(settled) || {
		who=$(q "SELECT string_agg(DISTINCT backend_type || coalesce(' ' || nullif(application_name, ''), ''), ', ') FROM pg_stat_activity WHERE backend_xid IS NOT NULL AND pid <> pg_backend_pid()" || true)
		UNCHANGED_WHY="a writing transaction is still open (${who:-prepared or not readable}), it could commit later"
		return 1
	}
	n=$(q "SELECT count(*) FROM generate_series($x0::bigint, $x1::bigint - 1) AS x WHERE pg_xact_status(x::text::xid8) IS DISTINCT FROM 'aborted'") || { UNCHANGED_WHY="transaction states could not be read"; return 1; }
	if [ "$n" != 0 ]; then
		who=$(q "SELECT string_agg(DISTINCT backend_type || coalesce(' ' || nullif(application_name, ''), ''), ', ') FROM pg_stat_activity WHERE backend_xid IS NOT NULL" || true)
		UNCHANGED_WHY="$n transaction(s) committed or still running since the mark (of $((x1 - x0)) assigned; writing now: ${who:-none})"
		return 1
	fi
	[ "$(q "$SEQ_SQL")" = "$2" ] || { UNCHANGED_WHY="a sequence changed"; return 1; }
	[ "$(q "$CAT_SQL")" = "$3" ] || { UNCHANGED_WHY="a definition or right changed"; return 1; }
	return 0
}

# quiesce_db: ends every database session of the serving API (its application name, or the runtime
# or owner login) and waits until no such session and no writing transaction is left. Run after the
# api and web containers are proven stopped, so nothing can begin a transaction that commits after
# unchanged_since has looked. Returns 1 with QUIESCE_WHY when that cannot be reached in
# SPJ_QUIESCE_WAIT seconds (default 30).
API_APP=spj_group_duet_api
quiesce_db() {
	QUIESCE_WHY=
	who="pid <> pg_backend_pid() AND backend_type = 'client backend' AND (application_name = '$API_APP' OR usename IN ('$SPJ_RUNTIME_USER', '$SPJ_OWNER_USER'))"
	end=$(( $(date +%s) + ${SPJ_QUIESCE_WAIT:-30} ))
	while :; do
		q "SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity WHERE $who" > /dev/null || { QUIESCE_WHY="sessions could not be ended"; return 1; }
		left=$(q "SELECT count(*) FROM pg_stat_activity WHERE $who") || { QUIESCE_WHY="sessions could not be read"; return 1; }
		if [ "$left" = 0 ] && settled > /dev/null; then return 0; fi
		if [ "$(date +%s)" -ge "$end" ]; then
			QUIESCE_WHY="after ${SPJ_QUIESCE_WAIT:-30} s still $left API session(s) or an open writing transaction"
			return 1
		fi
		sleep 2
	done
}
