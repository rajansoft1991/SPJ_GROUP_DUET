#!/bin/sh
# Deploys one tested commit of main to the SPJ_GROUP_DUET production server (INFRA-01).
# Run on the server as the deployment user. GitHub Actions reaches it only through the SSH gate
# (spj-ssh-gate deploy-key: "deploy <40-hex commit> [run id]").
#
#   deploy.sh deploy SHA [RUN_ID [manual]]   deploy SHA, which must be the tip of origin/main;
#                                   "manual" marks a deploy started by hand (workflow_dispatch)
#   deploy.sh status                current commit, last result, unresolved failure
#   deploy.sh resolve               clear an unresolved failure (on the server, in a terminal, after checking)
#
# Order, each step checked before the next:
#   lock -> refuse while an earlier deploy failed unresolved or was interrupted -> commit is
#   origin/main's tip and follows the deployed one -> settings and disk -> the previous release's
#   images are present (so a back-out can be verified) -> build both images from "git archive" of
#   the commit (labelled with it) -> database state proven (see db_state) -> maintenance window (api
#   and web stop; Caddy shows a maintenance page) -> verified backup (or logins on a proven-empty
#   database) -> release (owner login, one-off container) -> schema is exactly the build's -> start ->
#   health checks -> record (state files and one JSON line per attempt in the deploy log).
#
# Failures:
#   before the maintenance window   nothing changed; production keeps serving. This includes any
#                                   database state that cannot be proven: history unreadable, data
#                                   without schema history, partial logins, a query failing, a
#                                   schema other than the deployed release's.
#   api and web cannot be proven stopped; backup failed; release failed with NOTHING committed
#   (schema version unchanged AND proven unchanged: every new transaction id aborted, sequences and
#   definitions the same);
#   new version not verified with no migration applied and nothing written by it
#                                   the previous release is started again and checked by
#                                   verify_release (exact commit, image labels, running containers
#                                   are those images, schema matches its build, db/api/web/caddy
#                                   healthy, API ready). Only then is the deploy closed.
#   that recovery fails; any change made by a failed release; changes by an unverified new
#   version; the schema changed or cannot be read; anything unexpected in the window
#                                   UNRESOLVED: api and web stopped and PROVEN stopped (or the
#                                   record and the message say they are not), state/FAILED holds the
#                                   actual state (IN_PROGRESS stays when FAILED cannot be written),
#                                   backups protected (or the failure to protect them recorded;
#                                   pruning pauses while a failure is open), deploys refused until
#                                   "deploy.sh resolve" on the server (which takes the deploy lock).
#   first deploy (no previous release) failing with the database still proven empty: nothing was
#                                   serving and nothing needs protecting, so a new deploy may run.
#   the deployed commit again       success only when verify_release proves it serving; otherwise
#                                   refused, nothing changed.
# A database is never restored, reset or dropped by this script.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
spj_env

IMGP=$SPJ_IMAGE_PREFIX
LOCK="$SPJ_STATE_DIR/deploy.lock"
FAILED="$SPJ_STATE_DIR/FAILED"
INPROGRESS="$SPJ_STATE_DIR/IN_PROGRESS"
CURRENT="$SPJ_STATE_DIR/current_commit"
PREVIOUS="$SPJ_STATE_DIR/previous_commit"
PROTECT="$SPJ_STATE_DIR/protected-backups"
# Commits taken out by hand (spj-ops rollback): an automatic deploy of one of them is refused, here on
# the server, whatever GitHub's deploy status says; a manual deploy, or a deploy of any other commit,
# is the owner's new decision and clears the list.
GUARD=$SPJ_GUARD
AUDIT="$SPJ_LOG_DIR/deploy.log"
MIN_FREE_GB=${SPJ_MIN_FREE_GB:-8}
HEALTH_WAIT=${SPJ_HEALTH_WAIT:-180}
LABEL=org.spj-group-duet.commit

say() { echo "$(date '+%Y-%m-%d %H:%M:%S %Z') deploy: $*"; }
die() { echo "$(date '+%Y-%m-%d %H:%M:%S %Z') deploy FAILED: $*" >&2; exit 1; }

audit() { # audit RESULT DETAIL: one JSON line per deploy attempt
	mkdir -p "$SPJ_LOG_DIR"
	detail=$(printf '%s' "$2" | tr '"\\\n' "'/ ")
	printf '{"time":"%s","commit":"%s","previous":"%s","run":"%s","result":"%s","schema_before":"%s","schema_after":"%s","backup":"%s","seconds":%s,"detail":"%s"}\n' \
		"$(now_utc)" "${sha:-}" "${cur:-}" "${run:-}" "$1" "${schema_before:-}" "${schema_after:-}" "${backup:-}" \
		"$(( $(date +%s) - ${started:-$(date +%s)} ))" "$detail" >> "$AUDIT"
}
refuse() { audit refused "$1"; die "$1; nothing was changed"; }

# One query as the database superuser inside the db container; non-zero on any error.
q() { dc exec -T db psql -X -q -v ON_ERROR_STOP=1 -U spj -d spj -Atc "$1" < /dev/null 2>/dev/null; }

# schema_now: the highest applied migration. Fails when the schema history cannot be read; a failed
# read is never taken as schema 0.
schema_now() {
	v=$(q "SELECT coalesce(max(version_id),0) FROM goose_db_version WHERE is_applied") || return 1
	case "$v" in "" | *[!0-9]*) return 1 ;; esac
	echo "$v"
}

# db_state: sets DB_STATE (down, unknown, empty, unversioned, versioned), DB_SCHEMA (versioned only)
# and ROLE_STATE (none, all, partial, unknown). "empty" is proven: no relation at all in schema
# public and no schema history table.
db_state() {
	DB_STATE=unknown DB_SCHEMA='' ROLE_STATE=unknown
	if ! q "SELECT 1" >/dev/null; then DB_STATE=down; return 0; fi
	r=$(q "SELECT (SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = 'public' AND c.relkind IN ('r','p','v','m','S','f')) || ' ' || (to_regclass('public.goose_db_version') IS NOT NULL)::text") || r=
	case "$r" in
		"0 false") DB_STATE=empty ;;
		[0-9]*" false") DB_STATE=unversioned ;;
		[0-9]*" true") if DB_SCHEMA=$(schema_now); then DB_STATE=versioned; else DB_SCHEMA=; fi ;;
	esac
	n=$(q "SELECT count(*) FROM pg_roles WHERE rolname IN ('$SPJ_OWNER_USER', '$SPJ_RUNTIME_USER', '$SPJ_MAINTENANCE_USER')") || n=
	case "$n" in 0) ROLE_STATE=none ;; 3) ROLE_STATE=all ;; 1 | 2) ROLE_STATE=partial ;; esac
	return 0
}

healthy() { # healthy SERVICE [SECONDS]: waits for Docker's health check to say healthy
	end=$(( $(date +%s) + ${2:-$HEALTH_WAIT} ))
	while [ "$(date +%s)" -lt "$end" ]; do
		id=$(dc ps -q "$1" 2>/dev/null || true)
		if [ -n "$id" ]; then
			st=$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}' "$id" 2>/dev/null || echo gone)
			[ "$st" = healthy ] && return 0
			[ "$st" = unhealthy ] && return 1
		fi
		sleep 3
	done
	return 1
}

label_of() { docker image inspect -f "{{ index .Config.Labels \"$LABEL\" }}" "$1" 2>/dev/null || true; }

# writers_state: stopped, running (api or web) or unknown (the state could not be read).
writers_state() {
	r=$(dc ps --status running --services 2>/dev/null) || { echo unknown; return 0; }
	if printf '%s\n' "$r" | grep -qxE 'api|web'; then echo running; else echo stopped; fi
}

# stop_writers: stops api and web and proves it; a stop that leaves either running is followed by a
# kill. Returns 0 only when both are proven stopped.
stop_writers() {
	dc stop web api >/dev/null 2>&1 || true
	[ "$(writers_state)" = stopped ] && return 0
	dc kill web api >/dev/null 2>&1 || true
	[ "$(writers_state)" = stopped ]
}

# The proof that the database is unchanged (mark_db, quiesce_db, unchanged_since): dbproof.sh.
. "$here/dbproof.sh"

# verify_release COMMIT [SECONDS]: the one check that a release serves, used after a new deploy, after
# a back-out and before "already deployed": the checkout is exactly COMMIT, both latest images carry
# its label, the running api and web containers ARE those images, the database is at exactly the
# schema the API image reports, db, api, web and caddy are healthy, and the API reports ready.
# Returns 0 only when every check passed; otherwise VERIFY_FAIL says what failed.
verify_release() {
	VERIFY_FAIL='' vc=$1 vw=${2:-$HEALTH_WAIT}
	[ "$(git -C "$SPJ_ROOT" rev-parse HEAD 2>/dev/null)" = "$vc" ] || { VERIFY_FAIL="the checkout is not at $vc"; return 1; }
	for i in api web; do
		[ "$(label_of "$IMGP-$i:latest")" = "$vc" ] || { VERIFY_FAIL="$IMGP-$i:latest is not the image of $vc"; return 1; }
	done
	want=$(docker run --rm --no-healthcheck "$IMGP-api:latest" -schema-version 2>/dev/null) || want=
	case "$want" in "" | *[!0-9]*) VERIFY_FAIL="$IMGP-api:latest did not report its schema version"; return 1 ;; esac
	have=$(schema_now) || { VERIFY_FAIL="the schema history cannot be read"; return 1; }
	[ "$have" = "$want" ] || { VERIFY_FAIL="the database is at schema $have but $vc needs $want"; return 1; }
	for sv in db api web caddy; do healthy "$sv" "$vw" || { VERIFY_FAIL="$sv is not healthy"; return 1; }; done
	for i in api web; do
		img=$(docker inspect -f '{{.Image}}' "$(dc ps -q "$i" 2>/dev/null | head -n 1)" 2>/dev/null || true)
		ref=$(docker image inspect -f '{{.Id}}' "$IMGP-$i:latest" 2>/dev/null || true)
		if [ -z "$img" ] || [ "$img" != "$ref" ]; then VERIFY_FAIL="the running $i container is not $IMGP-$i:latest"; return 1; fi
	done
	if ! dc exec -T api wget -qO- http://127.0.0.1:8080/api/v1/health/ready < /dev/null 2>/dev/null | grep '"status":"ready"' >/dev/null; then
		VERIFY_FAIL="the API does not report ready"; return 1
	fi
	return 0
}

# recover_previous: starts the release that served before this deploy and proves it with
# verify_release. Returns 0 only when every check passed; otherwise RECOVERY_FAIL says what failed.
recover_previous() {
	RECOVERY_FAIL=
	if ! git -C "$SPJ_ROOT" checkout -q --detach "$cur" 2>/dev/null ||
		[ "$(git -C "$SPJ_ROOT" rev-parse HEAD 2>/dev/null)" != "$cur" ]; then
		RECOVERY_FAIL="checking out $cur failed"; return 1
	fi
	for i in api web; do
		if [ "$(label_of "$IMGP-$i:latest")" != "$cur" ] && [ "$(label_of "$IMGP-$i:previous")" = "$cur" ]; then
			docker tag "$IMGP-$i:previous" "$IMGP-$i:latest" || { RECOVERY_FAIL="tagging $IMGP-$i failed"; return 1; }
		fi
		[ "$(label_of "$IMGP-$i:latest")" = "$cur" ] || { RECOVERY_FAIL="no $IMGP-$i image of $cur"; return 1; }
	done
	# The schema is checked before anything starts, so the previous release never runs on a schema
	# it was not built for.
	want=$(docker run --rm --no-healthcheck "$IMGP-api:latest" -schema-version 2>/dev/null) || want=
	have=$(schema_now) || { RECOVERY_FAIL="the schema history cannot be read"; return 1; }
	if [ -z "$want" ] || [ "$have" != "$want" ]; then
		RECOVERY_FAIL="the database is at schema $have but $cur needs ${want:-unknown}"; return 1
	fi
	if ! SPJ_API_TAG=latest SPJ_WEB_TAG=latest dc up -d --no-build db api web caddy backup >/dev/null 2>&1; then
		RECOVERY_FAIL="docker compose up failed"; return 1
	fi
	verify_release "$cur" || { RECOVERY_FAIL=$VERIFY_FAIL; return 1; }
	return 0
}

# protect_backups: lists the backup taken before this deploy and the newest before-release backup in
# state/protected-backups (never pruned). Returns 1, with PROTECT_FAIL, when that cannot be proven.
# Pruning also pauses entirely while FAILED or IN_PROGRESS exists (backup.sh, offsite-backup.sh),
# so a failed protection never lets a recovery backup be removed while a failure is open.
protect_backups() {
	PROTECT_FAIL=
	# The backup folder belongs to the API user; the backup service lists it.
	if ! listing=$(dc run --rm --no-deps -T --entrypoint sh backup -c 'ls -1t /backups/before-release-*.dump 2>/dev/null | head -n 1; echo LISTED' < /dev/null 2>/dev/null) ||
		! printf '%s\n' "$listing" | grep -qx LISTED; then
		PROTECT_FAIL="the backup folder could not be listed"
	fi
	last_release=$(printf '%s\n' "$listing" | grep -v '^LISTED$' | xargs -r -n1 basename 2>/dev/null || true)
	for f in ${backup:-} $last_release; do
		case "$f" in none-* | "") continue ;; esac
		obligation_add "$f" ||
			PROTECT_FAIL="${PROTECT_FAIL:+$PROTECT_FAIL; }$f could not be recorded as an obligation"
		protect_add "$SPJ_STATE_DIR/required-backups" "$f" ||
			PROTECT_FAIL="${PROTECT_FAIL:+$PROTECT_FAIL; }$f could not be recorded as required"
		protect_add "$PROTECT" "$f" ||
			PROTECT_FAIL="${PROTECT_FAIL:+$PROTECT_FAIL; }$f could not be written to $PROTECT"
	done
	[ -z "$PROTECT_FAIL" ]
}

# unresolved REASON: fail closed. Writers stop, the actual state is recorded, backups are protected,
# and only then does FAILED replace IN_PROGRESS, so a deploy never looks finished when it is not.
unresolved() {
	av_fail=
	release_autovacuum || av_fail=1
	trap - EXIT
	if stop_writers; then writers=stopped; else writers=$(writers_state); [ "$writers" = stopped ] && writers=unknown; fi
	running=$(dc ps --status running --services 2>/dev/null | tr '\n' ' ') || running=unknown
	if protect_backups; then protected=yes; else
		protected="NO: $PROTECT_FAIL"
		state_write "$SPJ_STATE_DIR/PROTECT_FAILED" "backup=${backup:-none}
reason=protection could not be proven" || true
	fi
	db_state
	record="time=$(now_utc)
commit=$sha
previous=${cur:-none}
schema_before=${schema_before:-unknown}
schema_now=${DB_SCHEMA:-unknown} database=$DB_STATE logins=$ROLE_STATE
backup=${backup:-none}
services_running=${running:-none}
writers=$writers
backups_protected=$protected
reason=$1${av_fail:+; autovacuum could not be turned back on}"
	# IN_PROGRESS is removed only once FAILED is proven written, so a full disk or an unwritable state
	# folder still leaves a marker that refuses every new deploy.
	marker=FAILED
	rm -f "$FAILED.tmp" 2>/dev/null || true
	if { printf '%s\n' "$record" > "$FAILED.tmp" && mv -f "$FAILED.tmp" "$FAILED"; } 2>/dev/null &&
		[ -f "$FAILED" ] && grep -qxF "reason=$1${av_fail:+; autovacuum could not be turned back on}" "$FAILED" 2>/dev/null; then
		rm -f "$INPROGRESS" 2>/dev/null || true
	else
		marker=IN_PROGRESS
		printf 'unresolved: %s\n' "$1" >> "$INPROGRESS" 2>/dev/null || true
	fi
	schema_after=${DB_SCHEMA:-unknown}
	result=unresolved
	[ "$writers" = stopped ] || result=unresolved-writers-running
	audit "$result" "$1 (marker: $marker; writers: $writers; backups protected: $protected)" 2>/dev/null || true
	if [ ! -f "$FAILED" ] && [ ! -f "$INPROGRESS" ]; then
		echo "WARNING: neither $FAILED nor $INPROGRESS could be kept; do not deploy before checking the server" >&2
	fi
	if [ "$writers" = stopped ]; then
		wl="API and web are stopped (checked); Caddy shows the maintenance page."
	else
		wl="WARNING: API OR WEB COULD NOT BE PROVEN STOPPED ($writers): NOT FAIL CLOSED. Stop them by hand now (docker compose stop api web), then check."
	fi
	if [ "$protected" = yes ]; then pl="protected from pruning"; else pl="PROTECTION FAILED ($PROTECT_FAIL); pruning is paused while this failure is open"; fi
	cat >&2 <<MSG
DEPLOY FAILED, UNRESOLVED: $1${av_fail:+; autovacuum could not be turned back on}
Database: $DB_STATE, schema ${DB_SCHEMA:-unknown} (before the deploy: ${schema_before:-unknown}). Nothing was restored.
$wl
New deploys are refused until this is resolved (state/$marker holds the record).
Backup taken before the release: ${backup:-none} (in $SPJ_BACKUP_DIR, $pl).
On the server: deploy.sh status, read the output above, then fix and run "deploy.sh resolve", or restore
with "spj-ops restore" / roll back with "spj-ops rollback" (docs/PRODUCTION.md).
MSG
	exit 1
}

# back_out RESULT MESSAGE: the deploy stopped with the schema proven unchanged. The previous release
# is started and verified; only a verified recovery closes the deploy. With no previous release and
# the database still proven empty, nothing was serving, so the deploy may simply run again.
back_out() {
	release_autovacuum || unresolved "$2; autovacuum could not be turned back on"
	if [ -z "$cur" ]; then
		db_state
		if [ "$DB_STATE" = empty ] && { [ "$ROLE_STATE" = none ] || [ "$ROLE_STATE" = all ]; } && stop_writers; then
			trap - EXIT
			clean_close || unresolved "first deploy: $2, and this deploy's temporary backup holds could not be released"
			rm -f "$INPROGRESS"
			audit "$1" "first deploy: $2; nothing was serving and the database is still empty"
			die "first deploy: $2. Nothing was serving before and the database is still empty; a new deploy may run."
		fi
		unresolved "first deploy: $2, and the database is no longer proven empty ($DB_STATE, logins $ROLE_STATE) or api and web could not be proven stopped"
	fi
	if recover_previous; then
		trap - EXIT
		clean_close || unresolved "$2; the previous release was verified, but this deploy's temporary backup holds could not be released"
		rm -f "$INPROGRESS"
		audit "$1" "$2; previous release $cur verified serving"
		die "$2. The previous release $cur was started again and verified (checkout, images, schema, health, API ready)."
	fi
	unresolved "$2; starting the previous release failed: $RECOVERY_FAIL"
}

cmd=${1:-}
case "$cmd" in
status)
	if current_check; then echo "current commit:  ${CUR:-none}"; else echo "current commit:  NOT TRUSTED: $CURRENT $CURRENT_WHY (every deploy, restore and rollback is refused)"; fi
	echo "previous commit: $(cat "$PREVIOUS" 2>/dev/null || echo none)"
	if [ -e "$GUARD" ]; then echo "rollback guard (automatic deploys of these are refused):"; sed 's/^/  /' "$GUARD" 2>/dev/null || echo "  (cannot be read: every automatic deploy is refused)"; fi
	if [ -f "$FAILED" ]; then echo "UNRESOLVED FAILURE:"; sed 's/^/  /' "$FAILED"; else echo "unresolved failure: none"; fi
	if [ -f "$INPROGRESS" ]; then echo "DEPLOY IN PROGRESS, INTERRUPTED OR UNRESOLVED:"; sed 's/^/  /' "$INPROGRESS"; fi
	if [ -e "$SPJ_STATE_DIR/autovacuum-paused" ] || [ -L "$SPJ_STATE_DIR/autovacuum-paused" ]; then
		echo "autovacuum pause left by an earlier deploy: resolve, or the next deploy, turns it back on"
	fi
	echo "last deploys:"; tail -n 5 "$AUDIT" 2>/dev/null | sed 's/^/  /' || true
	exit 0 ;;
resolve)
	[ -t 0 ] || die "resolve only in a terminal on the server"
	# The deploy lock: a resolve never removes a marker while a deploy runs.
	mkdir -p "$SPJ_STATE_DIR"
	links=$(state_links)
	[ -z "$links" ] || die "state files (the deployed-commit record, markers or lists) are links, which are never read or written through: $(echo $links); nothing was resolved"
	exec 9>"$LOCK"
	flock -n 9 || die "a deploy is running; resolve only after it has ended (deploy.sh status)"
	[ -f "$FAILED" ] || [ -f "$INPROGRESS" ] || { echo "nothing to resolve"; exit 0; }
	cat "$FAILED" "$INPROGRESS" 2>/dev/null || true
	printf 'Type RESOLVED once production has been checked and is consistent: '
	read -r a
	[ "$a" = RESOLVED ] || die "not resolved"
	# Clearing the marker lets pruning run again. A protection list that cannot be trusted, or a
	# failure that recorded backups_protected=NO, would then expose backups.
	protect_list_ok "$PROTECT" || die "the protected backup list $PROTECT cannot be trusted; fix it before resolve, nothing was resolved"
	# Every backup recorded as required for an open incident must still be listed. A valid subset is
	# not enough. Do not change backups_protected by hand; repair the list, then resolve checks it.
	if [ -e "$SPJ_STATE_DIR/protect-obligation" ] || [ -L "$SPJ_STATE_DIR/protect-obligation" ]; then
		protect_list_ok "$SPJ_STATE_DIR/protect-obligation" || die "the protection obligation cannot be trusted; fix it before resolve, nothing was resolved"
		while IFS= read -r _req || [ -n "$_req" ]; do
			[ -n "$_req" ] || continue
			grep -qxF "$_req" "$PROTECT" 2>/dev/null || die "obligated backup $_req is not listed in $PROTECT; add that exact name, then resolve again; nothing was resolved"
		done < "$SPJ_STATE_DIR/protect-obligation"
	fi
	if [ -e "$SPJ_STATE_DIR/required-backups" ] || [ -L "$SPJ_STATE_DIR/required-backups" ]; then
		protect_list_ok "$SPJ_STATE_DIR/required-backups" || die "the required backup list cannot be trusted; fix it before resolve, nothing was resolved"
		while IFS= read -r _req || [ -n "$_req" ]; do
			[ -n "$_req" ] || continue
			grep -qxF "$_req" "$PROTECT" 2>/dev/null || die "required backup $_req is not listed in $PROTECT; add that exact name, then resolve again; nothing was resolved"
		done < "$SPJ_STATE_DIR/required-backups"
	elif [ -e "$SPJ_STATE_DIR/PROTECT_FAILED" ] || { [ -f "$FAILED" ] && grep -q '^backups_protected=NO' "$FAILED"; }; then
		die "backup protection was not proven; list every required backup in $PROTECT, then resolve again; nothing was resolved"
	fi
	# Both lists can miss the same append. The obligation is the independent proof.
	if obligation_open; then
		die "a protection obligation is still open; list every obligated backup in $PROTECT, then resolve again; nothing was resolved"
	fi
	# A killed deploy cannot run its exit handler. The pause record is what puts autovacuum back.
	if [ -e "$SPJ_STATE_DIR/autovacuum-paused" ] || [ -L "$SPJ_STATE_DIR/autovacuum-paused" ]; then
		restore_paused_autovacuum || die "${RESTORE_WHY:-autovacuum could not be turned back on}; nothing was resolved"
	fi
	# The failed or interrupted commit never comes back automatically (Correction Round 6): it is
	# guarded before the marker goes, and a marker whose commit cannot be read or guarded stays.
	fc=$(open_failed_commit) || die "the failed deploy's commit cannot be read from the marker; check it by hand, nothing was resolved"
	if [ -n "$fc" ] && ! guard_add "$fc" "failed or interrupted deploy, resolved by hand at $(now_utc)"; then
		die "the rollback guard $GUARD could not be written, so $fc could be retried automatically; fix the state folder first, nothing was resolved"
	fi
	[ ! -f "$FAILED" ] || mv "$FAILED" "$SPJ_STATE_DIR/FAILED.resolved-$(date -u +%Y%m%d%H%M%S)"
	rm -f "$INPROGRESS" "$SPJ_STATE_DIR/required-backups" "$SPJ_STATE_DIR/PROTECT_FAILED" "$SPJ_STATE_DIR/protect-obligation" "$SPJ_STATE_DIR/protect-hold"
	sha=resolve audit resolved "marked resolved on the server"
	echo "resolved; the protected backups stay listed in $PROTECT until you remove them"
	exit 0 ;;
deploy) ;;
*) echo "usage: deploy.sh deploy SHA [RUN_ID [manual]] | status | resolve" >&2; exit 2 ;;
esac

sha=${2:-}
run=${3:-}
mode=${4:-auto}
case "$mode" in auto | manual) ;; *) die "the fourth argument may only be \"manual\"" ;; esac
started=$(date +%s)
printf '%s' "$sha" | grep -Eq '^[0-9a-f]{40}$' || die "the commit must be 40 lower-case hex characters"
case "$run" in *[!0-9]*) die "the run id must be digits" ;; esac
mkdir -p "$SPJ_STATE_DIR" "$SPJ_LOG_DIR"
links=$(state_links)
[ -z "$links" ] || die "state files (the deployed-commit record, markers or lists) are links, which are never read or written through: $(echo $links); nothing was changed"

# One deploy at a time: a second one is refused at once with exit 75, not queued here (GitHub's
# concurrency group queues the runs; the deploy job retries on 75).
exec 9>"$LOCK"
# Exit 75 (temporary): the deploy job of the workflow waits and tries again, so a deploy that meets a
# running deploy, restore, rollback or resolve is delayed, not lost.
if ! flock -n 9; then audit refused "another deploy, restore, rollback or resolve is running"; echo "$(date '+%Y-%m-%d %H:%M:%S %Z') deploy BUSY: another deploy, restore, rollback or resolve is running; nothing was changed" >&2; exit 75; fi

# The deployed-commit record (lib.sh, Correction Round 7): an empty value means only "never recorded";
# a record that exists but cannot be trusted refuses the deploy before anything changes.
current_check || refuse "the deployed-commit record $CURRENT cannot be trusted ($CURRENT_WHY); check production and write the deployed commit there by hand (deploy.sh status)"
cur=$CUR
[ ! -f "$FAILED" ] || refuse "an earlier deploy failed and is not resolved (deploy.sh status)"
[ ! -e "$SPJ_STATE_DIR/PROTECT_FAILED" ] || refuse "backup protection is not proven (deploy.sh status)"
obligation_open && refuse "a protection obligation is still open (deploy.sh status)"
[ ! -f "$INPROGRESS" ] || refuse "an earlier deploy was interrupted or left unresolved: $(tr '\n' ' ' < "$INPROGRESS"); check production, then deploy.sh resolve"
# The failure record must be writable before anything stops: both marker paths are tried for real.
for f in "$FAILED.tmp" "$INPROGRESS.tmp"; do
	{ rm -f "$f" && : > "$f" && rm -f "$f"; } 2>/dev/null || refuse "the state folder $SPJ_STATE_DIR is not writable ($(basename "$f")), so a failure could not be recorded"
done

# The commit: exactly origin/main's tip (no stale or unknown commit) and a descendant of the deployed one.
say "deploying $sha (run ${run:-manual})"
git -C "$SPJ_ROOT" fetch -q origin main || refuse "git fetch failed"
tip=$(git -C "$SPJ_ROOT" rev-parse origin/main)
[ "$tip" = "$sha" ] || refuse "$sha is not the tip of origin/main ($tip): stale or unknown commit"
if [ "$cur" = "$sha" ]; then
	# Success only when the recorded release is proven serving; otherwise refused, nothing changed.
	if verify_release "$sha" "${SPJ_VERIFY_WAIT:-30}"; then
		audit already-deployed "verified serving; nothing to do"
		say "$sha is already deployed and verified serving; nothing was changed"
		exit 0
	fi
	refuse "$sha is recorded as deployed but is not verified serving ($VERIFY_FAIL); check production"
fi
if [ -n "$cur" ] && ! git -C "$SPJ_ROOT" merge-base --is-ancestor "$cur" "$sha"; then
	refuse "$sha does not follow the deployed commit $cur"
fi
# The rollback guard (lib.sh) fails closed: an automatic deploy is refused for a guarded commit, and
# whenever the guard cannot be trusted (not a regular file, unreadable, a malformed line).
if [ "$mode" != manual ]; then
	# (set -e: a non-zero result must not end the script before the refusal is recorded)
	g=0; guard_check "$sha" || g=$?
	if [ "$g" = 1 ]; then
		refuse "$sha must not come back automatically ($GUARD_WHY); deploy it by hand (Actions, Run workflow) or push a newer commit"
	elif [ "$g" != 0 ]; then
		refuse "the rollback guard cannot be trusted: $GUARD_WHY; an automatic deploy cannot prove $sha was not rolled back or failed; deploy by hand or fix the file"
	fi
fi

# Settings and disk.
check_secret_files || refuse "settings or secret files are not ready"
for d in "$(docker info -f '{{.DockerRootDir}}' 2>/dev/null || echo /var/lib/docker)" "$SPJ_BACKUP_DIR"; do
	free=$(df -Pk "$d" 2>/dev/null | awk 'NR==2 {print int($4/1048576)}')
	if [ -z "$free" ] || [ "$free" -lt "$MIN_FREE_GB" ]; then refuse "only ${free:-?} GB free on $d, need $MIN_FREE_GB GB"; fi
done
# A back-out can only be verified when the previous release's images are the ones tagged latest.
if [ -n "$cur" ]; then
	for i in api web; do
		[ "$(label_of "$IMGP-$i:latest")" = "$cur" ] || refuse "$IMGP-$i:latest is not the deployed commit $cur, so a back-out could not be verified"
	done
fi

# Build from the exact commit, beside the checkout, so a failed build changes nothing.
build=$(mktemp -d "$SPJ_STATE_DIR/build-XXXXXX")
# Any unexpected error inside the maintenance window (a command failing under set -e) ends here and
# is handled as unresolved: writers stay stopped, the actual state is recorded, nothing restored.
step=
on_exit() {
	rc=$?
	release_autovacuum || true
	rm -rf "$build"
	if [ "$rc" != 0 ] && [ -f "$INPROGRESS" ]; then unresolved "unexpected error while: ${step:-unknown step}"; fi
}
trap on_exit EXIT
# dash does not run the EXIT trap on these signals unless the shell exits through them.
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP
git -C "$SPJ_ROOT" archive "$sha" | tar -x -C "$build"
say "building images for $sha"
if ! docker build -q --label "$LABEL=$sha" -t "$IMGP-api:$sha" "$build/backend" >/dev/null ||
	! docker build -q --label "$LABEL=$sha" --build-arg API_URL=http://api:8080 -t "$IMGP-web:$sha" "$build/frontend" >/dev/null; then
	audit build-failed "image build failed; production unchanged"
	die "image build failed; production was not changed"
fi
target=$(docker run --rm --no-healthcheck "$IMGP-api:$sha" -schema-version 2>/dev/null || true)
case "$target" in "" | *[!0-9]*) audit build-failed "the new image has no schema version"; die "the new API image did not report its schema version" ;; esac

# The database state must be proven before anything stops or changes.
dc up -d --no-build db >/dev/null || refuse "the database container did not start"
for _ in $(seq 60); do dc exec -T db pg_isready -U spj -d spj < /dev/null >/dev/null 2>&1 && break; sleep 2; done
db_state
case "$DB_STATE:$ROLE_STATE" in
	down:*) refuse "the database does not answer" ;;
	unknown:* | *:unknown) refuse "the database state could not be read (database $DB_STATE, logins $ROLE_STATE)" ;;
	unversioned:*) refuse "the database has tables but no schema history: not an SPJ_GROUP_DUET database this script can upgrade" ;;
	*:partial) refuse "only some of the three database logins exist; create them by hand with db-roles.sql (docs/PRODUCTION.md)" ;;
	empty:none | empty:all) [ -z "$cur" ] || refuse "the database is empty but $cur is recorded as deployed; for a new production database after staging use spj-ops promote-production (docs/PRODUCTION.md)" ;;
	# A versioned database with no deployed commit recorded: the record was lost, so the previous
	# release (back-out, ancestry, guard) is unknown. Refused; write the deployed commit by hand.
	versioned:all) [ -n "$cur" ] || refuse "the database has data (schema $DB_SCHEMA) but no deployed commit is recorded in $CURRENT; write the deployed commit there by hand" ;;
	versioned:none) refuse "the database has data (schema $DB_SCHEMA) but not the separate logins; take a backup and create them by hand" ;;
	*) refuse "unexpected database state $DB_STATE with logins $ROLE_STATE" ;;
esac
# An interrupted deploy is refused above until resolve. If the marker was removed by hand, the
# pause record still has to be cleared before this deploy reads the database.
restore_paused_autovacuum || refuse "${RESTORE_WHY:-an earlier deploy left autovacuum paused and it could not be turned back on}"
fresh=
if [ "$DB_STATE" = empty ]; then fresh=yes; schema_before=0; else schema_before=$DB_SCHEMA; fi
if [ "$schema_before" -gt "$target" ]; then refuse "the database (schema $schema_before) is newer than $sha (schema $target)"; fi
# A back-out starts the deployed release on the schema it was built for, so the database must be at
# exactly that schema now; otherwise a failure could only end unresolved.
if [ -n "$cur" ]; then
	deployed_schema=$(docker run --rm --no-healthcheck "$IMGP-api:latest" -schema-version 2>/dev/null || true)
	case "$deployed_schema" in "" | *[!0-9]*) refuse "the deployed release $cur did not report its schema version" ;; esac
	[ "$schema_before" = "$deployed_schema" ] ||
		refuse "the database is at schema $schema_before but the deployed release $cur is built for schema $deployed_schema, so a back-out could not be verified"
fi
[ -n "$cur" ] || say "no previous release: a failure after the maintenance window starts will be left unresolved"
say "schema $schema_before -> $target"

# Maintenance window. From here every failure goes to back_out or unresolved.
if ! { echo "$(now_utc) $sha" > "$INPROGRESS"; } 2>/dev/null; then
	rm -f "$INPROGRESS" 2>/dev/null || true
	trap 'rm -rf "$build"' EXIT
	refuse "could not write $INPROGRESS"
fi
step="stopping web and api"
say "maintenance window: stopping web and api"
# Nothing has changed yet; writers that cannot be proven stopped end the deploy as a back-out.
stop_writers || back_out stop-failed "api and web could not be proven stopped ($(writers_state))"

backup=
if [ -n "$fresh" ]; then
	# A proven-empty database: nothing to back up. It gets the three logins (F10) unless an earlier
	# first deploy already made all three.
	backup=none-empty-database
	if [ "$ROLE_STATE" = none ]; then
		step="creating the database logins"
		say "empty database: creating the logins (owner, runtime, maintenance)"
		op=$(env_value "$SPJ_SECRETS_DIR/owner.env" SPJ_OWNER_PASSWORD)
		rp=$(env_value "$SPJ_SECRETS_DIR/compose.env" SPJ_RUNTIME_PASSWORD)
		mp=$(env_value "$SPJ_SECRETS_DIR/compose.env" SPJ_MAINTENANCE_PASSWORD)
		rc=0
		{ printf '\\set owner %s\n\\set runtime %s\n\\set maintenance %s\n' "$SPJ_OWNER_USER" "$SPJ_RUNTIME_USER" "$SPJ_MAINTENANCE_USER"
			printf "\\\\set owner_password '%s'\n\\\\set runtime_password '%s'\n\\\\set maintenance_password '%s'\n" "$op" "$rp" "$mp"
			cat "$SPJ_ROOT/deploy/db-roles.sql"; } | dc exec -T db psql -X -q -U spj -d spj >/dev/null 2>&1 || rc=$?
		unset op rp mp
		[ "$rc" = 0 ] || back_out roles-failed "creating the database logins failed (db-roles.sql runs in one transaction)"
	fi
else
	step="verified backup"
	out=
	if out=$(dc run --rm --no-deps -T backup predeploy "$sha" < /dev/null 2>&1); then
		backup=$(printf '%s\n' "$out" | sed -n 's/^BACKUP=//p')
	fi
	# Only a dump that the backup service reads back from its final place counts (it prints BACKUP=
	# only after publishing and verifying it; checked here again).
	case "$backup" in spj-predeploy-*.dump) ;; *) backup= ;; esac
	if [ -n "$backup" ] && ! dc run --rm --no-deps -T backup verify "/backups/$backup" < /dev/null > /dev/null 2>&1; then
		out="$out
the published backup $backup could not be read back"; backup=
	fi
	if [ -z "$backup" ]; then
		printf '%s\n' "$out" | tail -n 5 >&2
		back_out backup-failed "the verified backup failed or was not published"
	fi
	say "verified backup: $backup"
	# Name and protect the recovery backup before the release can change the database.
	# An interrupted deploy must leave that exact name listed, or resolve cannot close it.
	obligation_add "$backup" || unresolved "the required backup $backup could not be recorded as an obligation"
	hold_note "$backup" || unresolved "the required backup $backup could not be recorded as a temporary hold"
	protect_add "$SPJ_STATE_DIR/required-backups" "$backup" || unresolved "the required backup $backup could not be recorded"
	protect_add "$PROTECT" "$backup" || unresolved "the required backup $backup could not be protected"
fi

# The code of the commit, for the compose files and scripts the release and the new services use.
step="checking out the commit"
git -C "$SPJ_ROOT" checkout -q --detach "$sha"

step="release"
say "release: migrations and historical updates"
owner_url
# The release may commit more than migrations (grants, historical backfills, release records), and
# a backfill commits per company. mark_db/unchanged_since prove whether anything was written.
# Autovacuum commits a transaction id of its own. Pause it for this proof window, or a failed
# release that changed nothing can look changed and stay unresolved.
if hold_autovacuum; then fp_release=$(mark_db) || fp_release=; else fp_release=; fi
rc=0
SPJ_API_TAG=$sha dc run --rm --no-deps -T -e MIGRATION_DATABASE_URL api -release < /dev/null || rc=$?
unset MIGRATION_DATABASE_URL
step="reading the schema after the release"
db_state
schema_after=${DB_SCHEMA:-}
if [ "$rc" != 0 ]; then
	if [ -n "$fresh" ] && [ "$DB_STATE" = empty ]; then back_out release-failed "the release failed before creating anything"; fi
	if [ -z "$fresh" ] && [ "$DB_STATE" = versioned ] && [ "$schema_after" = "$schema_before" ]; then
		QUIESCE_WHY='' UNCHANGED_WHY=''
		if quiesce_db && unchanged_since "$fp_release"; then
			back_out release-failed "the release failed before changing anything (schema, rows and rights unchanged)"
		fi
		unresolved "the release failed with the schema version unchanged, but the database changed or could not be proven unchanged (${QUIESCE_WHY:-$UNCHANGED_WHY}; for example grants, backfills or a partial change), so going back cannot be proven safe"
	fi
	unresolved "the release failed and the schema changed or cannot be proven unchanged (database $DB_STATE, schema ${schema_after:-unknown})"
fi
if [ "$DB_STATE" != versioned ] || [ "$schema_after" != "$target" ]; then
	unresolved "the release reported success but the schema is ${schema_after:-unknown} ($DB_STATE), not $target"
fi

# The new images become latest (what compose, restore.sh and rollback.sh use) and start.
step="starting the new version"
for i in api web; do
	if [ -n "$cur" ]; then docker tag "$IMGP-$i:latest" "$IMGP-$i:previous"; fi
	docker tag "$IMGP-$i:$sha" "$IMGP-$i:latest"
done
# Writes from here on come from the new version itself.
if hold_autovacuum; then fp_started=$(mark_db) || fp_started=; else fp_started=; fi
bad=''
if ! dc up -d --no-build >/dev/null 2>&1; then bad="docker compose up failed"
elif ! verify_release "$sha"; then bad=$VERIFY_FAIL; fi
if [ -n "$bad" ]; then
	say "the new version did not start cleanly: $bad"
	for sv in api web caddy; do case "$bad" in "$sv "* | *" $sv "*) dc logs --no-color --tail 40 "$sv" >&2 || true ;; esac; done
	if [ "$schema_after" = "$schema_before" ] && [ -n "$cur" ]; then
		# Same schema: the release's own commits follow F09 (BackfillVersion; the previous build
		# refuses a newer one at start, which verify_release would catch). Writes by the new version
		# while it ran are not covered, so they make going back unprovable.
		# The new version's writers are stopped and proven stopped, and its sessions ended, BEFORE the
		# database is compared: otherwise it could commit after the comparison (Correction Round 5).
		QUIESCE_WHY='' UNCHANGED_WHY=''
		if ! stop_writers; then
			QUIESCE_WHY="api and web could not be proven stopped ($(writers_state))"
		elif quiesce_db && unchanged_since "$fp_started"; then
			back_out health-failed "the new version was not verified ($bad), no migration was applied and it changed nothing"
		fi
		unresolved "the new version was not verified ($bad) and changed the database while it ran or it could not be proven unchanged (${QUIESCE_WHY:-$UNCHANGED_WHY}), so going back cannot be proven safe"
	fi
	unresolved "the new version was not verified ($bad) and migrations were applied ($schema_before -> $schema_after)"
fi

step="recording"
# Through a new file and a rename (lib.sh): a link at either path is replaced, never written through.
# Under set -e a failed write ends in the exit handler (unresolved), as any unexpected error here.
[ -z "$cur" ] || state_write "$PREVIOUS" "$cur"
state_write "$CURRENT" "$sha"
# A successful deploy is the owner's current decision: the rollback guard has done its job.
rm -f "$GUARD"
release_autovacuum || unresolved "the deploy succeeded, but autovacuum could not be turned back on"
trap - EXIT
rm -rf "$build"
clean_close || unresolved "the deploy succeeded, but this deploy's temporary backup holds could not be released"
rm -f "$INPROGRESS"
# Keep the images of the last three deploys; never a general prune.
for i in api web; do
	docker image ls "$IMGP-$i" --format '{{.Tag}}' | grep -E '^[0-9a-f]{40}$' | while read -r t; do
		[ "$t" = "$sha" ] || [ "$t" = "$cur" ] || echo "$t"
	done | tail -n +2 | while read -r t; do docker image rm "$IMGP-$i:$t" >/dev/null 2>&1 || true; done
done
audit deployed "schema $schema_before -> $schema_after ($mode)"
say "deployed $sha (schema $schema_after); backup $backup"
