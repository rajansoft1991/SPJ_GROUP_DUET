#!/bin/sh
# Deploys one tested commit of main to the SPJ_GROUP_DUET production server (INFRA-01).
# Run on the server as the deployment user. GitHub Actions reaches it only through the SSH gate
# (spj-ssh-gate: "deploy <40-hex commit> [run id]").
#
#   deploy.sh deploy SHA [RUN_ID]   deploy SHA, which must be the tip of origin/main
#   deploy.sh status                current commit, last result, unresolved failure
#   deploy.sh resolve               clear an unresolved failure (on the server, in a terminal, after checking)
#
# Order, each step checked before the next:
#   lock -> refuse while an earlier deploy failed unresolved -> commit is origin/main's tip and comes
#   after the deployed one -> settings and disk space -> build both images from "git archive" of the
#   commit (labelled with it) -> schema check (never a database newer than the build) -> maintenance
#   window (api and web stop; Caddy shows a maintenance page) -> verified backup -> roles on a fresh
#   database -> release (migrations, owner login, one-off container) -> start -> health checks ->
#   record (state files and one JSON line per deploy in the deploy log).
#
# Failures:
#   before the maintenance window   nothing changed; production keeps serving.
#   backup failed                   the same version starts again; nothing changed.
#   release failed, schema unchanged    the same version starts again (no migration was applied).
#   release failed, schema changed  FAIL CLOSED: api and web stay stopped, the failure is recorded and
#                                   its backups are protected; nothing is restored automatically.
#   new version unhealthy, schema unchanged   the previous images start again.
#   new version unhealthy, schema changed     FAIL CLOSED, as above.
# A database is never restored, reset or dropped by this script.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
spj_env

LOCK="$SPJ_STATE_DIR/deploy.lock"
FAILED="$SPJ_STATE_DIR/FAILED"
INPROGRESS="$SPJ_STATE_DIR/IN_PROGRESS"
CURRENT="$SPJ_STATE_DIR/current_commit"
PREVIOUS="$SPJ_STATE_DIR/previous_commit"
PROTECT="$SPJ_STATE_DIR/protected-backups"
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

schema_now() { # highest applied migration of the live database; empty when it cannot be read
	dc exec -T db psql -X -U spj -d spj -Atc \
		"SELECT coalesce(max(version_id),0) FROM goose_db_version WHERE is_applied" 2>/dev/null || {
		if dc exec -T db psql -X -U spj -d spj -Atc "SELECT 1" >/dev/null 2>&1; then echo 0; fi
	}
}

healthy() { # healthy SERVICE: waits for Docker's health check to say healthy
	end=$(( $(date +%s) + HEALTH_WAIT ))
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

start_previous() { # the version that served before this deploy starts again (latest still points at it)
	[ -n "${cur:-}" ] || { say "first deploy: there is no previous version to start"; return 0; }
	git -C "$SPJ_ROOT" checkout -q --detach "$cur" 2>/dev/null || true
	SPJ_API_TAG=latest SPJ_WEB_TAG=latest dc up -d --no-build api web caddy backup
}

fail_closed() { # fail_closed REASON: keep writers stopped, record, protect backups, stop
	dc stop web api >/dev/null 2>&1 || true
	{
		echo "time=$(now_utc)"
		echo "commit=$sha"
		echo "previous=${cur:-}"
		echo "schema_before=${schema_before:-}"
		echo "schema_after=${schema_after:-}"
		echo "backup=${backup:-}"
		echo "reason=$1"
	} > "$FAILED"
	# The backup folder belongs to the API user; the backup service lists it.
	last_release=$(dc run --rm --no-deps -T --entrypoint sh backup -c 'ls -1t /backups/before-release-*.dump 2>/dev/null | head -n 1' < /dev/null 2>/dev/null | xargs -r -n1 basename 2>/dev/null || true)
	for f in ${backup:-} $last_release; do
		grep -qxF "$f" "$PROTECT" 2>/dev/null || echo "$f" >> "$PROTECT"
	done
	rm -f "$INPROGRESS"
	audit failed-closed "$1"
	cat >&2 <<EOF
DEPLOY FAILED AND PRODUCTION IS STOPPED (fail closed): $1
Schema before the deploy: ${schema_before:-?}; now: ${schema_after:-unknown}. Nothing was restored.
API and web stay stopped; Caddy shows the maintenance page. New deploys are refused until this is resolved.
Verified backup taken before the release: ${backup:-none} (in $SPJ_BACKUP_DIR, protected from pruning).
Next, on the server: read the release output above, fix the cause and deploy a fixed commit after
"deploy.sh resolve", or restore with "spj-ops restore" / roll back with "spj-ops rollback" (docs/PRODUCTION.md).
EOF
	exit 1
}

cmd=${1:-}
case "$cmd" in
status)
	echo "current commit:  $(cat "$CURRENT" 2>/dev/null || echo none)"
	echo "previous commit: $(cat "$PREVIOUS" 2>/dev/null || echo none)"
	if [ -f "$FAILED" ]; then echo "UNRESOLVED FAILURE:"; sed 's/^/  /' "$FAILED"; else echo "unresolved failure: none"; fi
	[ ! -f "$INPROGRESS" ] || echo "deploy in progress or interrupted since $(cat "$INPROGRESS")"
	echo "last deploys:"; tail -n 5 "$AUDIT" 2>/dev/null | sed 's/^/  /' || true
	exit 0 ;;
resolve)
	[ -t 0 ] || die "resolve only in a terminal on the server"
	[ -f "$FAILED" ] || [ -f "$INPROGRESS" ] || { echo "nothing to resolve"; exit 0; }
	cat "$FAILED" "$INPROGRESS" 2>/dev/null || true
	printf 'Type RESOLVED once production has been checked and is consistent: '
	read -r a
	[ "$a" = RESOLVED ] || die "not resolved"
	mv "$FAILED" "$SPJ_STATE_DIR/FAILED.resolved-$(date -u +%Y%m%d%H%M%S)" 2>/dev/null || true
	rm -f "$INPROGRESS"
	sha=resolve audit resolved "marked resolved on the server"
	echo "resolved; the protected backups stay listed in $PROTECT until you remove them"
	exit 0 ;;
deploy) ;;
*) echo "usage: deploy.sh deploy SHA [RUN_ID] | status | resolve" >&2; exit 2 ;;
esac

sha=${2:-}
run=${3:-}
started=$(date +%s)
printf '%s' "$sha" | grep -Eq '^[0-9a-f]{40}$' || die "the commit must be 40 lower-case hex characters"
case "$run" in *[!0-9]*) die "the run id must be digits" ;; esac
mkdir -p "$SPJ_STATE_DIR" "$SPJ_LOG_DIR"

# One deploy at a time: a second one is refused at once, not queued (GitHub's concurrency group
# queues runs on its side).
exec 9>"$LOCK"
flock -n 9 || { audit refused "another deploy is running"; die "another deploy is running"; }

cur=$(cat "$CURRENT" 2>/dev/null || true)
if [ -f "$FAILED" ]; then audit refused "unresolved earlier failure"; die "an earlier deploy failed and is not resolved (deploy.sh status)"; fi
if [ -f "$INPROGRESS" ]; then
	audit refused "an earlier deploy was interrupted"
	die "an earlier deploy was interrupted at $(cat "$INPROGRESS"); check production, then deploy.sh resolve"
fi

# The commit: exactly origin/main's tip (no stale or unknown commit) and a descendant of the deployed one.
say "deploying $sha (run ${run:-manual})"
git -C "$SPJ_ROOT" fetch -q origin main || die "git fetch failed"
tip=$(git -C "$SPJ_ROOT" rev-parse origin/main)
if [ "$tip" != "$sha" ]; then audit refused "not the tip of main ($tip)"; die "$sha is not the tip of origin/main ($tip): stale or unknown commit"; fi
if [ -n "$cur" ] && [ "$cur" = "$sha" ]; then audit refused "already deployed"; die "$sha is already deployed"; fi
if [ -n "$cur" ] && ! git -C "$SPJ_ROOT" merge-base --is-ancestor "$cur" "$sha"; then
	audit refused "does not follow the deployed commit"; die "$sha does not follow the deployed commit $cur"
fi

# Settings and disk.
check_secret_files || { audit refused "settings incomplete"; die "settings or secret files are not ready"; }
for d in "$(docker info -f '{{.DockerRootDir}}' 2>/dev/null || echo /var/lib/docker)" "$SPJ_BACKUP_DIR"; do
	free=$(df -Pk "$d" 2>/dev/null | awk 'NR==2 {print int($4/1048576)}')
	if [ -z "$free" ] || [ "$free" -lt "$MIN_FREE_GB" ]; then
		audit refused "low disk: ${free:-?} GB free on $d"; die "only ${free:-?} GB free on $d, need $MIN_FREE_GB GB"
	fi
done

# Build from the exact commit, beside the checkout, so a failed build changes nothing.
build=$(mktemp -d "$SPJ_STATE_DIR/build-XXXXXX")
# Any unexpected error inside the maintenance window (a command failing under set -e) ends here and
# is handled like a failed release: writers stay stopped, the failure is recorded, nothing restored.
step=
on_exit() {
	rc=$?
	rm -rf "$build"
	if [ "$rc" != 0 ] && [ -f "$INPROGRESS" ]; then
		trap - EXIT
		schema_after=$(schema_now)
		fail_closed "unexpected error while: ${step:-unknown step}"
	fi
}
trap on_exit EXIT
git -C "$SPJ_ROOT" archive "$sha" | tar -x -C "$build"
say "building images for $sha"
if ! docker build -q --label "$LABEL=$sha" -t "spj-api:$sha" "$build/backend" >/dev/null ||
	! docker build -q --label "$LABEL=$sha" --build-arg API_URL=http://api:8080 -t "spj-web:$sha" "$build/frontend" >/dev/null; then
	audit build-failed "image build failed; production unchanged"
	die "image build failed; production was not changed"
fi
target=$(docker run --rm --no-healthcheck "spj-api:$sha" -schema-version 2>/dev/null || true)
case "$target" in "" | *[!0-9]*) audit build-failed "the new image has no schema version"; die "the new API image did not report its schema version" ;; esac

dc up -d --no-build db >/dev/null
for _ in $(seq 60); do dc exec -T db pg_isready -U spj -d spj >/dev/null 2>&1 && break; sleep 2; done
schema_before=$(schema_now)
[ -n "$schema_before" ] || { audit refused "database not answering"; die "the database does not answer; nothing was changed"; }
if [ "$schema_before" -gt "$target" ]; then
	audit refused "database schema $schema_before is newer than the build ($target)"
	die "the database (schema $schema_before) is newer than $sha (schema $target); refused, nothing was changed"
fi
say "schema $schema_before -> $target"

roles=$(dc exec -T db psql -X -U spj -d spj -Atc "SELECT count(*) FROM pg_roles WHERE rolname = '$SPJ_OWNER_USER'" 2>/dev/null || echo error)
if [ "$roles" != 1 ] && [ "$schema_before" != 0 ]; then
	audit refused "existing database without the separate logins"
	die "the database has data (schema $schema_before) but no $SPJ_OWNER_USER login: take a backup and create the logins by hand (docs/PRODUCTION.md); nothing was changed"
fi

# Maintenance window. From here every failure is handled below.
echo "$(now_utc) $sha" > "$INPROGRESS"
step="stopping web and api"
say "maintenance window: stopping web and api"
dc stop web api >/dev/null

# The code of the commit, for the compose files and scripts the backup, release and services use.
step="checking out the commit"
git -C "$SPJ_ROOT" checkout -q --detach "$sha"
step="backup or database logins"

backup=
if [ "$roles" != 1 ]; then
	# A fresh, empty database (schema 0): it gets the three logins (F10) first. There is nothing to
	# back up yet.
	say "fresh database: creating the logins (owner, runtime, maintenance)"
	op=$(env_value "$SPJ_SECRETS_DIR/owner.env" SPJ_OWNER_PASSWORD)
	rp=$(env_value "$SPJ_SECRETS_DIR/compose.env" SPJ_RUNTIME_PASSWORD)
	mp=$(env_value "$SPJ_SECRETS_DIR/compose.env" SPJ_MAINTENANCE_PASSWORD)
	if ! { printf '\\set owner %s\n\\set runtime %s\n\\set maintenance %s\n' "$SPJ_OWNER_USER" "$SPJ_RUNTIME_USER" "$SPJ_MAINTENANCE_USER"
		printf "\\\\set owner_password '%s'\n\\\\set runtime_password '%s'\n\\\\set maintenance_password '%s'\n" "$op" "$rp" "$mp"
		cat "$SPJ_ROOT/deploy/db-roles.sql"; } | dc exec -T db psql -X -q -U spj -d spj >/dev/null; then
		unset op rp mp
		rm -f "$INPROGRESS"
		audit roles-failed "creating the database logins failed on a fresh database"
		die "creating the database logins failed (db-roles.sql rolled back); the database stays empty"
	fi
	unset op rp mp
	backup=none-fresh-database
else
	if out=$(dc run --rm --no-deps -T backup predeploy "$sha" < /dev/null 2>&1); then
		backup=$(printf '%s\n' "$out" | sed -n 's/^BACKUP=//p')
	fi
	if [ -z "$backup" ]; then
		printf '%s\n' "$out" | tail -n 5 >&2
		start_previous >/dev/null 2>&1 || true
		rm -f "$INPROGRESS"
		audit backup-failed "verified backup failed; previous version started again"
		die "the verified backup failed; the previous version was started again and nothing was changed"
	fi
	say "verified backup: $backup"
fi

step="release"
say "release: migrations and historical updates"
owner_url
rc=0
SPJ_API_TAG=$sha dc run --rm --no-deps -T -e MIGRATION_DATABASE_URL api -release < /dev/null || rc=$?
unset MIGRATION_DATABASE_URL
schema_after=$(schema_now)
if [ "$rc" != 0 ]; then
	if [ "$schema_after" = "$schema_before" ]; then
		start_previous >/dev/null 2>&1 || true
		rm -f "$INPROGRESS"
		audit release-failed "release failed before changing the schema; previous version started again"
		die "the release failed before any migration was applied; the previous version was started again"
	fi
	fail_closed "the release failed after applying migrations ($schema_before -> $schema_after)"
fi

# The new images become latest (what compose, restore.sh and rollback.sh use) and start.
step="starting the new version"
for i in api web; do
	if [ -n "$cur" ] && docker image inspect "spj-$i:latest" >/dev/null 2>&1; then docker tag "spj-$i:latest" "spj-$i:previous"; fi
	docker tag "spj-$i:$sha" "spj-$i:latest"
done
ok=yes
if ! dc up -d --no-build >/dev/null; then ok=; bad="docker compose up"; fi
if [ -n "$ok" ]; then
	for s in api web caddy; do healthy "$s" || { ok=; bad=$s; break; }; done
fi
if [ -z "$ok" ]; then
	say "the new version did not start cleanly: $bad"
	case "$bad" in api | web | caddy) dc logs --no-color --tail 40 "$bad" >&2 || true ;; esac
	if [ "$schema_after" = "$schema_before" ] && [ -n "$cur" ] && docker image inspect spj-api:previous >/dev/null 2>&1; then
		for i in api web; do docker tag "spj-$i:previous" "spj-$i:latest"; done
		start_previous >/dev/null 2>&1 || true
		rm -f "$INPROGRESS"
		audit health-failed "new version unhealthy ($bad); schema unchanged; previous images started again"
		die "the new version was not healthy ($bad); no migration was applied, so the previous version was started again"
	fi
	fail_closed "the new version is not healthy ($bad) and the schema changed or there is no previous version"
fi

step="recording"
[ -z "$cur" ] || echo "$cur" > "$PREVIOUS"
echo "$sha" > "$CURRENT"
rm -f "$INPROGRESS"
# Keep the images of the last three deploys; never a general prune.
for i in api web; do
	docker image ls "spj-$i" --format '{{.Tag}}' | grep -E '^[0-9a-f]{40}$' | while read -r t; do
		[ "$t" = "$sha" ] || [ "$t" = "$cur" ] || echo "$t"
	done | tail -n +2 | while read -r t; do docker image rm "spj-$i:$t" >/dev/null 2>&1 || true; done
done
audit deployed "schema $schema_before -> $schema_after"
say "deployed $sha (schema $schema_after); backup $backup"
