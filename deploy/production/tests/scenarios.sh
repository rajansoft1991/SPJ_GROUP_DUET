#!/usr/bin/env bash
# Failure and rollback scenarios for deploy/production (INFRA-01, Phase 19), on a real Docker engine
# with a throwaway "server" tree. Synthetic data only. Every Docker resource it makes is named with
# its own prefix (SPJ_TEST_PREFIX, default spjtest<random>): compose project, containers, volumes,
# network and images. It refuses to run with the production names, when its prefix is already in
# use, or on a server that has the production state folder; and it proves at the end that
# production-like "spj" sentinel resources were not touched. Run from a clean checkout:
#
#   deploy/production/tests/scenarios.sh            # all scenarios
#   SCENARIOS="first second build" deploy/production/tests/scenarios.sh
#
# It needs docker with compose, git, flock, curl and about 10 GB of free disk. The GitHub workflow
# "Production deploy scripts (INFRA-01)" runs it on every pull request that changes deploy/.
set -uo pipefail
repo=$(git rev-parse --show-toplevel)

# --- inherited settings (Correction Round 6) ------------------------------------------------------
# Nothing from the caller's environment may point the tests at real state, backups, settings,
# secrets or a real Compose project: every SPJ_* and COMPOSE_* variable is dropped except these
# test knobs, and every path below is set from the test's own folder.
for v in $(compgen -e); do
	case "$v" in
		SPJ_TEST_PREFIX | SPJ_TEST_DIR | SPJ_TEST_KEEP | SPJ_TEST_ALLOW_ON_SERVER | SPJ_TEST_INJECT_FAILURE | SPJ_TEST_PAUSE_AFTER_SETUP | SPJ_MIN_FREE_GB | SPJ_HEALTH_WAIT) ;;
		SPJ_* | COMPOSE_*) unset "$v" ;;
	esac
done
# Compose reads APP_ENV from the shell before compose.env. A caller value must not change the test release.
unset APP_ENV REQUIRE_SERVER_PROFILE

# --- isolation (Correction Round 5) -------------------------------------------------------------
SPJT=${SPJ_TEST_PREFIX:-spjtest$(od -An -N4 -tx4 /dev/urandom | tr -d ' \n')}
case "$SPJT" in spj | "" | *[!a-z0-9-]* | -* ) echo "REFUSED: test prefix '$SPJT' must be lower-case letters, digits or '-' and not the production name 'spj'" >&2; exit 2 ;; esac
for d in /var/lib/spj-group-duet /opt/spj-group-duet; do
	[ ! -e "$d" ] || [ -n "${SPJ_TEST_ALLOW_ON_SERVER:-}" ] || { echo "REFUSED: $d exists: this looks like a production server; run the scenarios elsewhere" >&2; exit 2; }
done
if [ -n "$(docker ps -aq --filter "label=com.docker.compose.project=$SPJT")$(docker volume ls -q --filter "name=^${SPJT}_")$(docker image ls -q "$SPJT-api")$(docker image ls -q "$SPJT-web")" ]; then
	echo "REFUSED: Docker resources named $SPJT already exist; choose another SPJ_TEST_PREFIX" >&2; exit 2
fi
export SPJT SPJ_COMPOSE_PROJECT=$SPJT SPJ_IMAGE_PREFIX=$SPJT

# The test folder is always a new folder this run makes and marks as its own (SPJ_TEST_DIR, if set,
# is only the existing place to make it in). Cleanup deletes that folder only, after checking the mark,
# never SPJ_TEST_DIR itself or anything else the caller owns.
parent=${SPJ_TEST_DIR:-${TMPDIR:-/tmp}}
case "$parent" in /var/lib/spj-group-duet* | /opt/spj-group-duet* | /var/log/spj-group-duet*) echo "REFUSED: test folder $parent is a production path" >&2; exit 2 ;; esac
[ -d "$parent" ] && [ -w "$parent" ] || { echo "REFUSED: SPJ_TEST_DIR $parent is not an existing writable folder" >&2; exit 2; }
T=$(mktemp -d "$parent/spj-infra-XXXXXX") || { echo "REFUSED: cannot make a test folder in $parent" >&2; exit 2; }
T=$(cd "$T" && pwd -P)
own=$(od -An -N8 -tx8 /dev/urandom | tr -d ' \n')
printf '%s\n' "$own" > "$T/.spj-infra-owned"
# remove_test_tree: only a folder named spj-infra-*, made by this run (mark matches), never "/".
remove_test_tree() {
	[ -z "${SPJ_TEST_KEEP:-}" ] || return 0
	case "$T" in */spj-infra-?*) ;; *) return 0 ;; esac
	[ "$(cat "$T/.spj-infra-owned" 2>/dev/null)" = "$own" ] || return 0
	rm -rf -- "$T" 2>/dev/null && return 0
	# Containers write some files with their own user (the API user owns backups), which the test user
	# cannot delete: only inside this marked folder, a throwaway container gives them back first.
	docker run --rm --user 0 -v "$T:/t" postgres:17-alpine chown -R "$(id -u):$(id -g)" /t >/dev/null 2>&1
	rm -rf -- "$T" 2>/dev/null || echo "WARNING: the test folder $T could not be removed completely" >&2
}
trap remove_test_tree EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
export SPJ_ROOT=$T/opt SPJ_VAR=$T/var SPJ_LOG_DIR=$T/log SPJ_MIN_FREE_GB=${SPJ_MIN_FREE_GB:-3} SPJ_HEALTH_WAIT=${SPJ_HEALTH_WAIT:-150}
export SPJ_CONFIG_DIR=$SPJ_VAR/config SPJ_SECRETS_DIR=$SPJ_VAR/secrets SPJ_STATE_DIR=$SPJ_VAR/state SPJ_BACKUP_DIR=$SPJ_VAR/backups
export SPJ_OFFSITE_CONF=$SPJ_VAR/config/offsite.env
P=$SPJ_ROOT/deploy/production
# Fault injection (tests/fault-bin): docker and git pass straight through unless a fault file exists.
export SPJ_FAULT_DIR=$T/faults
export PATH="$repo/deploy/production/tests/fault-bin:$PATH"
fault() { mkdir -p "$SPJ_FAULT_DIR"; printf '%s' "${2:-}" > "$SPJ_FAULT_DIR/$1"; }
nofault() { rm -rf "$SPJ_FAULT_DIR"; }

# Production-like sentinels: the real names (project "spj", volume spj_pgdata, network spj_default,
# container spj-db-1; images spj-api:latest and spj-web:latest are recorded, never made). Made only
# where missing (and removed again at the end); whatever exists is recorded, and must be exactly the
# same after the run.
# Each one is listed BEFORE it is made: a signal handled between making and listing would leak it.
# Each carries this run's owner label, and cleanup removes
# only what still carries it (Correction Round 7): a resource someone else made or took over by the
# same name meanwhile (a real "spj" project started on this engine) is left alone.
sentinel_made=()
OWNL=org.spj-group-duet.test-owner
owned_by_run() { # owned_by_run KIND NAME (container labels sit under .Config)
	local l=.Labels; [ "$1" = container ] && l=.Config.Labels
	[ "$(docker "$1" inspect -f "{{ index $l \"$OWNL\" }}" "$2" 2>/dev/null)" = "$own" ]
}
sentinel_state() {
	{
		docker ps -a --filter label=com.docker.compose.project=spj --format '{{.ID}} {{.Names}} {{.Image}} {{.CreatedAt}}' | sort
		docker volume ls -q --filter name=^spj_ | sort
		docker network ls -q --filter name=^spj_default$ | sort
		for i in spj-api:latest spj-web:latest; do echo "$i $(docker image inspect -f '{{.Id}}' "$i" 2>/dev/null)"; done
		docker run --rm -v spj_pgdata:/d:ro postgres:17-alpine cat /d/SENTINEL 2>/dev/null
	} 2>/dev/null
}
sentinel_setup() {
	if [ -n "$(docker ps -q --filter label=com.docker.compose.project=spj)" ]; then
		echo "REFUSED: running containers of the production project 'spj' exist on this Docker engine" >&2; exit 2
	fi
	docker image inspect postgres:17-alpine >/dev/null 2>&1 || docker pull -q postgres:17-alpine >/dev/null
	# Ownership is checked BEFORE anything is written to a sentinel (Correction Round 8): "docker volume
	# create" on a name that appeared meanwhile succeeds silently without our label, so the file goes
	# into the volume only once it carries this run's label; the container is made only on a volume
	# and network this run made. No image tags are made: "docker tag" would overwrite a tag that
	# appeared meanwhile; the images are only recorded (absent before must be absent after).
	if ! docker volume inspect spj_pgdata >/dev/null 2>&1; then
		sentinel_made+=(volume:spj_pgdata); docker volume create --label com.docker.compose.project=spj --label "$OWNL=$own" spj_pgdata >/dev/null
		if owned_by_run volume spj_pgdata; then
			docker run --rm -v spj_pgdata:/d postgres:17-alpine sh -c 'echo "production sentinel $(date -u)" > /d/SENTINEL' >/dev/null
		else
			echo "REFUSED: a volume spj_pgdata that is not this run's appeared while the test started" >&2; exit 2
		fi
	fi
	if ! docker network inspect spj_default >/dev/null 2>&1; then
		sentinel_made+=(network:spj_default); docker network create --label com.docker.compose.project=spj --label "$OWNL=$own" spj_default >/dev/null
	fi
	if ! docker container inspect spj-db-1 >/dev/null 2>&1 && owned_by_run volume spj_pgdata && owned_by_run network spj_default; then
		sentinel_made+=(container:spj-db-1)
		docker create --name spj-db-1 --label com.docker.compose.project=spj --label com.docker.compose.service=db --label "$OWNL=$own" \
			--network spj_default -v spj_pgdata:/var/lib/postgresql/data postgres:17-alpine sleep 1d >/dev/null
	fi
	sentinel_state > "$T/sentinel.before"
}
sentinel_remove() {
	# Newest first: the container before the volume and network it uses.
	local i r n
	for ((i = ${#sentinel_made[@]} - 1; i >= 0; i--)); do
		r=${sentinel_made[$i]}
		n=${r#*:}
		case "$r" in
			container:*)
				if owned_by_run container "$n"; then docker rm -f "$(docker container inspect -f '{{.Id}}' "$n")" >/dev/null 2>&1
				elif docker container inspect "$n" >/dev/null 2>&1; then echo "left alone: container $n is not this run's any more" >&2; fi ;;
			network:*)
				if owned_by_run network "$n" && [ "$(docker network inspect -f '{{len .Containers}}' "$n" 2>/dev/null)" = 0 ]; then docker network rm "$n" >/dev/null 2>&1
				elif docker network inspect "$n" >/dev/null 2>&1; then echo "left alone: network $n is not this run's any more or is in use" >&2; fi ;;
			volume:*)
				# A just-ended "docker run --rm" can hold the volume for a moment; a container of
				# someone else using it keeps it.
				for _ in 1 2 3 4 5 6 7 8 9 10; do
					owned_by_run volume "$n" || break
					[ -z "$(docker ps -aq --filter volume="$n")" ] && docker volume rm "$n" >/dev/null 2>&1 && break
					sleep 1
				done
				! docker volume inspect "$n" >/dev/null 2>&1 || echo "left alone: volume $n is not this run's any more or is in use" >&2 ;;
		esac
	done
	sentinel_made=()
}
# The test project's own resources only: its compose project (with its volumes), then its images.
test_cleanup() {
	(cd "$SPJ_ROOT/deploy" 2>/dev/null && . "$P/lib.sh" && spj_env && [ "$COMPOSE_PROJECT_NAME" = "$SPJT" ] && docker compose down -v --remove-orphans) >/dev/null 2>&1 || true
	docker ps -aq --filter "label=com.docker.compose.project=$SPJT" | xargs -r docker rm -f >/dev/null 2>&1 || true
	docker volume ls -q --filter "name=^${SPJT}_" | xargs -r docker volume rm >/dev/null 2>&1 || true
	docker image ls --format '{{.Repository}}:{{.Tag}}' | grep -E "^${SPJT}-(api|web):" | xargs -r docker image rm -f >/dev/null 2>&1 || true
}
pass=0 failn=0
results=()

ok() { pass=$((pass+1)); results+=("PASS $1"); echo "PASS: $1"; }
bad() { failn=$((failn+1)); results+=("FAIL $1"); echo "FAIL: $1"; }
check() {
	local name=$1; shift
	if "$@"; then ok "$name"; else
		bad "$name"
		# The deploy prints only its last lines. A failed check needs the reason deploy.sh wrote.
		if [ -f "$T/last.log" ]; then echo "---- last deploy log ----"; cat "$T/last.log"; echo "---- end last deploy log ----"; fi
		if [ -f "${SPJ_VAR:-}/state/FAILED" ]; then echo "---- FAILED ----"; cat "$SPJ_VAR/state/FAILED"; echo "---- end FAILED ----"; fi
	fi
}

dcp() { (cd "$SPJ_ROOT/deploy" && . "$P/lib.sh" && spj_env && docker compose "$@"); }
state() { docker inspect -f '{{.State.Status}}' "${SPJT}-$1-1" 2>/dev/null || echo none; }
health() { docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{end}}' "${SPJT}-$1-1" 2>/dev/null || echo none; }
schema() { dcp exec -T db psql -X -U spj -d spj -Atc "SELECT coalesce(max(version_id),0) FROM goose_db_version WHERE is_applied"; }
current() { cat "$SPJ_VAR/state/current_commit" 2>/dev/null; }
last_result() { tail -n 1 "$SPJ_LOG_DIR/deploy.log" | sed -n 's/.*"result":"\([^"]*\)".*/\1/p'; }
deploy() { sh "$P/deploy.sh" deploy "$@" > "$T/last.log" 2>&1; local rc=$?; tail -n 3 "$T/last.log"; return $rc; }
# deploy.sh resolve wants a terminal (an operator at the server); script(1) gives it one.
resolve_tty() { printf 'RESOLVED\n' | script -q -e -c "sh $P/deploy.sh resolve" /dev/null >/dev/null 2>&1; }
serving() { [ "$(health api)" = healthy ] && [ "$(health web)" = healthy ]; }
wait_serving() { for _ in $(seq 60); do serving && return 0; sleep 3; done; return 1; }
last_detail() { tail -n 1 "$SPJ_LOG_DIR/deploy.log" | sed -n 's/.*"detail":"\([^"]*\)".*/\1/p'; }
# maint_page [no]: the production Caddyfile, run in a one-off Caddy container on the compose network
# as a plain-HTTP site, answers / and /api/ with 503 and Retry-After (the maintenance handler). With
# "no", it must NOT answer 503 (api and web serving), which shows the probe can tell the difference.
maint_page() {
	# Busybox wget hides headers and body of an error answer, so the probe speaks HTTP through nc.
	dcp run --rm --no-deps -T -e DOMAIN=:8099 --entrypoint sh caddy -c \
		'caddy start --config /etc/caddy/Caddyfile --adapter caddyfile >/dev/null 2>&1 || exit 9; sleep 2
		for u in / /api/v1/health/ready; do echo "== $u"
			{ printf "GET %s HTTP/1.0\r\nHost: probe\r\n\r\n" "$u"; sleep 3; } | nc -w 5 127.0.0.1 8099; echo; done' \
		< /dev/null > "$T/maint.out" 2>&1
	n503=$(grep -c '^HTTP/1.[01] 503 ' "$T/maint.out"); nra=$(grep -c '^Retry-After: 120' "$T/maint.out")
	nbody=$(grep -c 'SPJ GROUP ERP is being updated' "$T/maint.out"); nsrv=$(grep -ci '^Server:' "$T/maint.out")
	if [ "${1:-}" = no ]; then [ "$n503" = 0 ] && [ "$(grep -c '^HTTP/' "$T/maint.out")" = 2 ]
	else [ "$n503" = 2 ] && [ "$nra" = 2 ] && [ "$nbody" = 2 ] && [ "$nsrv" = 0 ]; fi
}
verified_back_out() { [ "$(last_result)" = "$1" ] && grep -q 'verified serving' <<< "$(last_detail)" && [ ! -f "$SPJ_VAR/state/IN_PROGRESS" ] && [ ! -f "$SPJ_VAR/state/FAILED" ]; }
unresolved_now() { [ "$(last_result)" = unresolved ] && [ -f "$SPJ_VAR/state/FAILED" ] && [ ! -f "$SPJ_VAR/state/IN_PROGRESS" ] && [ "$(state api)" != running ] && [ "$(state web)" != running ]; }
# The operator's way back after an unresolved back-out in these tests: the deployed release, started
# by hand, then "deploy.sh resolve".
manual_recover() {
	nofault
	git -C "$SPJ_ROOT" checkout -q --detach "$(current)"
	lbl() { docker image inspect -f '{{ index .Config.Labels "org.spj-group-duet.commit" }}' "$1" 2>/dev/null; }
	for i in api web; do
		if [ "$(lbl ${SPJT}-$i:previous)" = "$(current)" ]; then docker tag ${SPJT}-$i:previous ${SPJT}-$i:latest; fi
	done
	dcp up -d --no-build >/dev/null 2>&1
	wait_serving && resolve_tty
}

# The operator's way forward when a failed deploy did apply its migrations: that commit's images.
move_on() { # move_on TIP
	nofault
	git -C "$SPJ_ROOT" checkout -q --detach "$1"
	for i in api web; do docker tag "${SPJT}-$i:$1" "${SPJT}-$i:latest"; done
	dcp up -d --no-build >/dev/null 2>&1
	wait_serving && resolve_tty && echo "$1" > "$SPJ_VAR/state/current_commit"
}
failed_has() { grep -q "$1" "$SPJ_VAR/state/FAILED" 2>/dev/null; }

# A commit on origin/main made in the work clone; prints the new tip.
work=$T/work
commit() { # commit MESSAGE (changes already made in $work)
	git -C "$work" add -A && git -C "$work" -c user.name=test -c user.email=test@example.invalid commit -qm "$1" &&
		git -C "$work" push -q origin HEAD:main && git -C "$work" rev-parse HEAD
}
mig() { ls "$work/backend/internal/db/migrations" | sed -n 's/^0*\([0-9][0-9]*\)_.*/\1/p' | sort -n | tail -1; }
add_mig() { # add_mig NAME SQL
	n=$(( $(mig) + 1 ))
	f=$(printf '%s/backend/internal/db/migrations/%05d_%s.sql' "$work" "$n" "$1")
	printf -- '-- +goose Up\n%s\n\n-- +goose Down\nSELECT 1;\n' "$2" > "$f"
}

setup_tree() {
	rm -rf "$T/origin.git" "$SPJ_ROOT" "$work" "$SPJ_VAR" "$SPJ_LOG_DIR"
	git clone -q --bare "$repo" "$T/origin.git"
	git -C "$T/origin.git" branch -f main "$(git -C "$repo" rev-parse HEAD)"
	git clone -q -b main "$T/origin.git" "$SPJ_ROOT"
	git clone -q -b main "$T/origin.git" "$work"
	mkdir -p "$SPJ_VAR/config" "$SPJ_VAR/state" "$SPJ_LOG_DIR"
	install -d -m 700 "$SPJ_VAR/secrets"
	mkdir -p "$SPJ_VAR/backups"
	sh "$P/spj-ops" init-config spj-ci.example.com staging >/dev/null
	# Runners may already use 80 and 443.
	printf 'SPJ_HTTP_PORT=18080\nSPJ_HTTPS_PORT=18443\n' >> "$SPJ_VAR/config/compose.env"
	sh "$P/spj-ops" gen-secrets >/dev/null
}

cleanup() {
	[ -z "${pause_pid:-}" ] || kill "$pause_pid" 2>/dev/null || true
	test_cleanup
	sentinel_remove
	remove_test_tree
}
trap cleanup EXIT

want() { [ -z "${SCENARIOS:-}" ] || [[ " $SCENARIOS " == *" $1 "* ]]; }

echo "test tree: $T (Docker prefix $SPJT)"
sentinel_setup
setup_tree
# For the safety tests (scenario-safety-tests.sh): a failure part-way, with everything set up.
if [ -n "${SPJ_TEST_INJECT_FAILURE:-}" ]; then echo "injected failure after setup" >&2; exit 1; fi
# ... and a pause after setup, so an interruption lands at a known point (wait is interruptible).
if [ -n "${SPJ_TEST_PAUSE_AFTER_SETUP:-}" ]; then echo "paused after setup"; sleep "$SPJ_TEST_PAUSE_AFTER_SETUP" & pause_pid=$!; wait "$pause_pid"; fi
check "secrets: files 600 in a 700 folder outside the checkout" sh "$P/spj-ops" check
check "secrets: gen-secrets never replaces a key" bash -c "a=\$(sha256sum $SPJ_VAR/secrets/api.env); sh $P/spj-ops gen-secrets >/dev/null; [ \"\$a\" = \"\$(sha256sum $SPJ_VAR/secrets/api.env)\" ]"
check "compose: only caddy publishes ports" bash -c "cd $SPJ_ROOT/deploy && . $P/lib.sh && spj_env && docker compose config --format json | python3 -c 'import json,sys; s=json.load(sys.stdin)[\"services\"]; sys.exit(0 if [n for n,v in s.items() if v.get(\"ports\")]==[\"caddy\"] else 1)'"
check "compose: the API gets neither the superuser nor the owner login" bash -c "cd $SPJ_ROOT/deploy && . $P/lib.sh && spj_env && ! docker compose config --format json | python3 -c 'import json,sys; e=json.load(sys.stdin)[\"services\"][\"api\"][\"environment\"]; print(e)' | grep -qE \"postgres://spj:|spj_owner:|POSTGRES_PASSWORD\""

# --- gate (no SSH needed: the forced command reads SSH_ORIGINAL_COMMAND) ---
if want gate; then
	g() { SSH_ORIGINAL_COMMAND="$2" SPJ_ROOT=/nonexistent SPJ_LOG_DIR=$T/gatelog sh "$P/ssh-gate.sh" $1 >/dev/null 2>&1; echo $?; }
	h40=$(printf 'a%.0s' {1..40})
	for c in "" "bash" "deploy" "deploy abc" "deploy $(printf 'a%.0s' {1..39})" "deploy $(printf 'A%.0s' {1..40})" \
		"deploy $h40; id" "deploy \$(id)" "check; id" "check extra" "status x" "deploy $h40 12x" \
		"scp -t /tmp" "git-upload-pack x" "rm -rf /"; do
		check "gate (deploy key) refuses: '$c'" test "$(g deploy-key "$c")" = 126
	done
	for c in "deploy $h40" "deploy $h40 123" "status" "check x" "sh -s" ""; do
		check "gate (check key) refuses: '$c'" test "$(g check-key "$c")" = 126
	done
	check "gate (deploy key) refuses: 'check'" test "$(g deploy-key check)" = 126
	for c in "check" "status" "deploy $h40"; do
		check "gate (key without a mode) refuses: '$c'" test "$(g "" "$c")" = 126
	done
	# Allowed commands reach the script (which does not exist under /nonexistent, so sh exits 127 or 2).
	check "gate (deploy key) passes 'deploy <40 hex> 123'" test "$(g deploy-key "deploy $h40 123")" != 126
	check "gate (deploy key) passes 'status'" test "$(g deploy-key status)" != 126
	check "gate (check key) passes 'check'" test "$(g check-key check)" != 126
	check "gate log keeps only safe characters" bash -c "! grep -q '[;\$()]' $T/gatelog/ssh-gate.log"
fi

if want first; then
	tip=$(git -C "$work" rev-parse HEAD)
	git -C "$SPJ_ROOT" checkout -q --detach "$tip"
	# Partial logins on an empty database: refused before anything stops or changes.
	dcp up -d db >/dev/null 2>&1
	for _ in $(seq 30); do dcp exec -T db pg_isready -U spj -d spj >/dev/null 2>&1 && break; sleep 2; done
	dcp exec -T db psql -X -q -U spj -d spj -c "CREATE ROLE spj_owner LOGIN" >/dev/null
	deploy "$tip" 0
	check "partial logins on an empty database refused before any change" bash -c "[ \"$(last_result)\" = refused ] && grep -q 'only some of the three database logins' $T/last.log && [ ! -f $SPJ_VAR/state/IN_PROGRESS ] && [ \"\$(cd $SPJ_ROOT/deploy && . $P/lib.sh && spj_env && docker compose exec -T db psql -X -U spj -d spj -Atc \"SELECT count(*) FROM pg_roles WHERE rolname LIKE 'spj\\_%'\")\" = 1 ]"
	dcp exec -T db psql -X -q -U spj -d spj -c "DROP ROLE spj_owner" >/dev/null
	fault roles-read
	deploy "$tip" 0
	check "role query error refused before any change" bash -c "[ \"$(last_result)\" = refused ] && grep -q 'could not be read' $T/last.log && [ ! -f $SPJ_VAR/state/IN_PROGRESS ]"
	nofault
	check "first deploy on a fresh database" deploy "$tip" 1
	check "first deploy: api, web, caddy, db healthy" bash -c '[ "$(docker inspect -f "{{.State.Health.Status}}" ${SPJT}-api-1)" = healthy ] && [ "$(docker inspect -f "{{.State.Health.Status}}" ${SPJT}-web-1)" = healthy ] && [ "$(docker inspect -f "{{.State.Health.Status}}" ${SPJT}-caddy-1)" = healthy ]'
	check "first deploy: the API serves with the runtime login" bash -c "docker logs ${SPJT}-api-1 2>&1 | grep -q 'serves with a runtime login.*login=spj_runtime'"
	check "first deploy: runtime is not superuser, cannot bypass RLS, owns nothing" bash -c "cd $SPJ_ROOT/deploy && . $P/lib.sh && spj_env && [ \"\$(docker compose exec -T db psql -X -U spj -d spj -Atc \"SELECT rolsuper::text||rolbypassrls::text||rolcreaterole::text FROM pg_roles WHERE rolname='spj_runtime'\")\" = falsefalsefalse ] && [ \"\$(docker compose exec -T db psql -X -U spj -d spj -Atc \"SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND pg_get_userbyid(c.relowner) <> 'spj_owner'\")\" = 0 ]"
	check "first deploy: no secret in the logs; no superuser or owner password in the API" bash -c "
		for k in \$(sed -n 's/^[A-Z_]*=\\([0-9a-f]\\{64\\}\\)\$/\\1/p' $SPJ_VAR/secrets/*.env); do grep -rqF \"\$k\" $SPJ_LOG_DIR $T/last.log && exit 1; done
		for k in \$(sed -n 's/^POSTGRES_PASSWORD=//p;s/^SPJ_OWNER_PASSWORD=//p' $SPJ_VAR/secrets/*.env); do docker inspect ${SPJT}-api-1 ${SPJT}-web-1 | grep -qF \"\$k\" && exit 1; done; exit 0"
	check "first deploy: recorded" test "$(current)" = "$tip"
	check "first deploy: schema verified equal to the build" bash -c "tail -n 1 $SPJ_LOG_DIR/deploy.log | grep -q '\"result\":\"deployed\"' && [ \"$(schema)\" = \"\$(docker run --rm --no-healthcheck ${SPJT}-api:latest -schema-version)\" ]"
fi

if want backup; then
	check "backup: daily custom + plain SQL written and verified" bash -c "cd $SPJ_ROOT/deploy && . $P/lib.sh && spj_env && docker compose exec -T backup /bin/sh /backup.sh now | grep -c 'written and checked' | grep -qx 2"
	check "backup: a damaged file is refused" bash -c "cd $SPJ_ROOT/deploy && . $P/lib.sh && spj_env && docker compose exec -T backup sh -c 'f=\$(ls /backups/spj-2*.dump | head -1); [ -s \"\$f\" ] || exit 1; head -c 2000 \$f > /backups/broken.dump; ! /bin/sh /backup.sh verify /backups/broken.dump; r=\$?; rm -f /backups/broken.dump; exit \$r'"
	check "backup: retention keeps the newest 3 and protected files, removes old ones" bash -c "cd $SPJ_ROOT/deploy && . $P/lib.sh && spj_env && echo spj-predeploy-2026-01-02_000000-aaaaaaaaaaaa.dump > $SPJ_VAR/state/protected-backups && docker compose exec -T backup sh -c '
		for d in 01 02 03 04 05 06; do f=/backups/spj-predeploy-2026-01-\${d}_000000-aaaaaaaaaaaa.dump; cp \$(ls /backups/spj-2*.dump|head -1) \$f; touch -d 2026-01-\$d \$f; done
		for d in 01 02 03 04 05; do f=/backups/spj-2026-01-\${d}_000000.dump; cp \$(ls /backups/spj-2*.dump|head -1) \$f; touch -d 2026-01-\$d \$f; done
		/bin/sh /backup.sh prune >/dev/null
		ls /backups/spj-predeploy-2026-01-02_000000-aaaaaaaaaaaa.dump && ! ls /backups/spj-predeploy-2026-01-01_000000-aaaaaaaaaaaa.dump 2>/dev/null && ! ls /backups/spj-2026-01-01_000000.dump 2>/dev/null' >/dev/null"
	rm -f "$SPJ_VAR/state/protected-backups"
fi

if want second; then
	echo "INFRA-01 test $(date +%s)" >> "$work/docs/ENVIRONMENTS.md"
	tip=$(commit "test: second release, no migration")
	# Through the SSH gate, as GitHub Actions calls it (output streamed, run detached from the session).
	SSH_ORIGINAL_COMMAND="deploy $tip 2" sh "$P/ssh-gate.sh" deploy-key > "$T/last.log" 2>&1
	check "second deploy through the SSH gate (verified backup first)" test "$(current)" = "$tip"
	check "second deploy: the gate streamed the deploy output and kept a log" bash -c "grep -q 'deployed $tip' $T/last.log && ls $SPJ_LOG_DIR/deploy-*.log >/dev/null"
	check "second deploy: gate status works" bash -c "SSH_ORIGINAL_COMMAND=status sh $P/ssh-gate.sh deploy-key | grep -q 'current commit:  $tip'"
	check "second deploy: predeploy backup recorded" bash -c "tail -n 1 $SPJ_LOG_DIR/deploy.log | grep -q '\"backup\":\"spj-predeploy-'"
	check "second deploy: serving" serving
	pre=$(sed -n 's/.*"backup":"\([^"]*\)".*/\1/p' "$SPJ_LOG_DIR/deploy.log" | tail -n 1)
	check "second deploy: this operation's temporary predeploy hold is released" \
		bash -c "! grep -qxF '$pre' $SPJ_VAR/state/protected-backups 2>/dev/null && [ ! -e $SPJ_VAR/state/protect-hold ] && [ ! -e $SPJ_VAR/state/protect-obligation ]"
fi

if want stale; then
	old=$(git -C "$work" rev-parse HEAD~1)
	deploy "$old" 3; check "stale commit refused" test "$(last_result)" = refused
	check "stale commit: production untouched" serving
fi

if want concurrent; then
	echo "x $(date +%s)" >> "$work/docs/ENVIRONMENTS.md"; tip=$(commit "test: concurrent")
	( deploy "$tip" 4 >/dev/null 2>&1 ) & p1=$!
	sleep 2
	deploy "$tip" 5; rc=$?
	check "concurrent deploy refused while one runs (exit 75, retried by the workflow)" bash -c "[ $rc = 75 ] && grep -q 'deploy BUSY: another deploy' $T/last.log"
	wait $p1
	check "concurrent: the first one finished" test "$(current)" = "$tip"
fi

if want disk; then
	echo "x $(date +%s)" >> "$work/docs/ENVIRONMENTS.md"; tip=$(commit "test: disk")
	SPJ_MIN_FREE_GB=999999 deploy "$tip" 6
	check "low disk refused before any change" bash -c "grep -q 'GB free' $T/last.log && [ \"$(current)\" != $tip ]"
	check "low disk: serving" serving
fi

if want build; then
	cp "$work/frontend/Dockerfile" "$T/Dockerfile.web"
	echo 'RUN false' >> "$work/frontend/Dockerfile"
	tip=$(commit "test: broken web build")
	before=$(current)
	deploy "$tip" 7
	check "build failure: production unchanged" bash -c "[ \"$(last_result)\" = build-failed ] && [ \"$(current)\" = $before ]"
	check "build failure: still serving" serving
	cp "$T/Dockerfile.web" "$work/frontend/Dockerfile"
	tip=$(commit "test: web build fixed"); deploy "$tip" 8
	check "fixed build deploys" test "$(current)" = "$tip"
fi

if want backupfail; then
	echo "x $(date +%s)" >> "$work/docs/ENVIRONMENTS.md"; tip=$(commit "test: backup failure")
	before=$(current)
	sed -i 's/^BACKUP_MIN_FREE_MB=.*/BACKUP_MIN_FREE_MB=99999999/' "$SPJ_VAR/config/compose.env"
	deploy "$tip" 9
	check "backup failure: previous release verified serving" bash -c "$(declare -f last_result last_detail verified_back_out); SPJ_LOG_DIR=$SPJ_LOG_DIR SPJ_VAR=$SPJ_VAR verified_back_out backup-failed && [ \"$(current)\" = $before ]"
	sleep 5; check "backup failure: serving again" bash -c "for i in \$(seq 40); do [ \"\$(docker inspect -f '{{.State.Health.Status}}' ${SPJT}-api-1)\" = healthy ] && exit 0; sleep 3; done; exit 1"
	sed -i 's/^BACKUP_MIN_FREE_MB=.*/BACKUP_MIN_FREE_MB=1024/' "$SPJ_VAR/config/compose.env"
	deploy "$tip" 10; check "after the backup failure is fixed, deploy works" test "$(current)" = "$tip"
fi

if want migfail; then
	s0=$(schema)
	add_mig infra01_bad "SELECT * FROM table_that_does_not_exist_infra01;"
	tip=$(commit "test: failing migration")
	before=$(current)
	deploy "$tip" 11
	check "migration failure (nothing applied): previous release verified serving" bash -c "$(declare -f last_result last_detail verified_back_out); SPJ_LOG_DIR=$SPJ_LOG_DIR SPJ_VAR=$SPJ_VAR verified_back_out release-failed && [ \"$(schema)\" = $s0 ] && [ \"$(current)\" = $before ]"
	sleep 5; check "migration failure: serving again" bash -c "for i in \$(seq 40); do [ \"\$(docker inspect -f '{{.State.Health.Status}}' ${SPJT}-api-1)\" = healthy ] && exit 0; sleep 3; done; exit 1"
	git -C "$work" rm -q "$(ls "$work"/backend/internal/db/migrations/*infra01_bad.sql)"
	tip=$(commit "test: failing migration removed"); deploy "$tip" 12
	check "after removing the bad migration, deploy works" test "$(current)" = "$tip"
fi

if want partial; then
	s0=$(schema)
	add_mig infra01_ok "CREATE TABLE infra01_probe (id int);"
	add_mig infra01_bad2 "SELECT * FROM table_that_does_not_exist_infra01;"
	tip=$(commit "test: partial migration")
	deploy "$tip" 13
	check "partial migration: fail closed (api and web stopped, FAILED recorded)" bash -c "[ \"$(last_result)\" = unresolved ] && [ -f $SPJ_VAR/state/FAILED ] && [ \"$(state api)\" != running ] && [ \"$(state web)\" != running ] && [ \"$(schema)\" -gt $s0 ]"
	check "partial migration: Caddy is running" test "$(state caddy)" = running
	check "partial migration: the production Caddyfile answers 503 with the maintenance page" maint_page
	check "partial migration: its backup is protected" bash -c "grep -q '^spj-predeploy-' $SPJ_VAR/state/protected-backups"
	echo "x" >> "$work/docs/ENVIRONMENTS.md"; tip2=$(commit "test: next after failure")
	deploy "$tip2" 14
	check "after a failure, new deploys are refused until resolved" bash -c "[ \"$(last_result)\" = refused ] && grep -q 'not resolved' $T/last.log"
	# Recovery by the operator: restore the protected backup (separate logins), then resolve.
	b=$(head -n 1 "$SPJ_VAR/state/protected-backups")
	printf 'RESTORE\n' | (cd "$SPJ_ROOT/deploy" && sh "$P/spj-ops" restore "$b") > "$T/restore.log" 2>&1
	check "restore of the protected backup with separate logins" bash -c "grep -q 'Restored ' $T/restore.log && [ \"$(schema)\" = $s0 ]"
	grep -q 'Restored ' "$T/restore.log" || { echo "--- restore output:"; tail -n 40 "$T/restore.log"; }
	check "after the restore: writers stay stopped while the deploy failure is open" bash -c "[ \"\$(docker inspect -f '{{.State.Status}}' ${SPJT}-api-1 2>/dev/null)\" != running ] && [ -f $SPJ_VAR/state/FAILED ]"
	resolve_tty
	check "resolve clears the failure" test ! -f "$SPJ_VAR/state/FAILED"
	dcp up -d api web >/dev/null 2>&1
	check "after resolve: serving" bash -c "for i in \$(seq 50); do [ \"\$(docker inspect -f '{{.State.Health.Status}}' ${SPJT}-api-1 2>/dev/null)\" = healthy ] && exit 0; sleep 3; done; exit 1"
	check "after the restore: objects still owned by the schema owner" bash -c "cd $SPJ_ROOT/deploy && . $P/lib.sh && spj_env && [ \"\$(docker compose exec -T db psql -X -U spj -d spj -Atc \"SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND pg_get_userbyid(c.relowner) <> 'spj_owner'\")\" = 0 ]"
	for f in "$work"/backend/internal/db/migrations/*infra01_*.sql; do git -C "$work" rm -q "$f"; done
	tip=$(commit "test: partial migration removed")
	deploy "$tip" 15; check "deploy after recovery" test "$(current)" = "$tip"
fi

# --- Correction Round 1: truthful back-outs (each recovery step can fail) ---
if want recover; then
	# Backup failure, then checking out the previous release fails: unresolved, not "recovered".
	echo "x $(date +%s)" >> "$work/docs/ENVIRONMENTS.md"; tip=$(commit "test: backup failure, checkout fails")
	sed -i 's/^BACKUP_MIN_FREE_MB=.*/BACKUP_MIN_FREE_MB=99999999/' "$SPJ_VAR/config/compose.env"
	fault checkout-previous "$(current)"
	deploy "$tip" 30
	check "backup failure + failed checkout of the previous release: unresolved, writers stopped" unresolved_now
	check "  FAILED names the failed checkout" grep -q 'reason=.*checking out .* failed' "$SPJ_VAR/state/FAILED"
	echo "x" >> "$work/docs/ENVIRONMENTS.md"; tip2=$(commit "test: next after unresolved")
	deploy "$tip2" 31
	check "  later deploys refused until resolved" bash -c "[ \"$(last_result)\" = refused ] && grep -q 'not resolved' $T/last.log"
	sed -i 's/^BACKUP_MIN_FREE_MB=.*/BACKUP_MIN_FREE_MB=1024/' "$SPJ_VAR/config/compose.env"
	check "  operator recovery and resolve" manual_recover

	# Failing migration (nothing applied), then "compose up" of the previous release fails.
	add_mig infra01_bad3 "SELECT * FROM table_that_does_not_exist_infra01;"
	tip=$(commit "test: failing migration, compose up fails")
	fault up-recovery
	deploy "$tip" 32
	check "release failure + failed compose up of the previous release: unresolved" unresolved_now
	check "  FAILED names compose up and keeps the backup protected" bash -c "grep -q 'reason=.*docker compose up failed' $SPJ_VAR/state/FAILED && grep -q '^spj-predeploy-' $SPJ_VAR/state/protected-backups"
	check "  operator recovery and resolve" manual_recover
	git -C "$work" rm -q "$(ls "$work"/backend/internal/db/migrations/*infra01_bad3.sql)"
	tip=$(commit "test: bad migration 3 removed"); deploy "$tip" 33
	check "  deploy after recovery" test "$(current)" = "$tip"

	# New web never healthy, then the previous web is not healthy either.
	printf 'FROM %s-web:latest\nCMD ["node", "-e", "setTimeout(()=>{},1e9)"]\n' "$SPJT" | docker build -q -t "$SPJT-web:brokenprev" - >/dev/null
	cp "$work/frontend/Dockerfile" "$T/Dockerfile.web"
	sed -i 's#^CMD \["node", "server.js"\]#CMD ["node", "-e", "setTimeout(()=>{},1e9)"]#' "$work/frontend/Dockerfile"
	tip=$(commit "test: web never healthy, recovery unhealthy")
	fault recover-web-broken
	SPJ_HEALTH_WAIT=60 deploy "$tip" 34
	check "health failure + unhealthy previous release: unresolved" unresolved_now
	check "  FAILED names the unhealthy service" grep -q 'reason=.*web is not healthy' "$SPJ_VAR/state/FAILED"
	check "  operator recovery and resolve" manual_recover
	cp "$T/Dockerfile.web" "$work/frontend/Dockerfile"
	tip=$(commit "test: web fixed again"); deploy "$tip" 35
	check "  deploy after recovery" test "$(current)" = "$tip"
fi

# --- Correction Round 1: uncertain database state is refused before writers stop ---
if want dbstate; then
	echo "x $(date +%s)" >> "$work/docs/ENVIRONMENTS.md"; tip=$(commit "test: db state")
	before=$(current)
	fault history-read
	deploy "$tip" 40
	check "unreadable schema history refused; writers never stopped" bash -c "[ \"$(last_result)\" = refused ] && grep -q 'could not be read' $T/last.log && [ \"$(current)\" = $before ] && [ \"$(health api)\" = healthy ] && [ ! -f $SPJ_VAR/state/IN_PROGRESS ]"
	nofault
	dcp exec -T db psql -X -q -U spj -d spj -c "ALTER TABLE goose_db_version RENAME TO goose_db_version_hidden" >/dev/null
	deploy "$tip" 41
	check "tables without schema history refused; writers never stopped" bash -c "[ \"$(last_result)\" = refused ] && grep -q 'no schema history' $T/last.log && [ \"$(health api)\" = healthy ]"
	dcp exec -T db psql -X -q -U spj -d spj -c "ALTER TABLE goose_db_version_hidden RENAME TO goose_db_version" >/dev/null
	dcp exec -T db psql -X -q -U spj -d spj -c "ALTER ROLE spj_maintenance RENAME TO spj_maint_hidden" >/dev/null
	deploy "$tip" 42
	check "partial logins on a versioned database refused" bash -c "[ \"$(last_result)\" = refused ] && grep -q 'only some of the three' $T/last.log && [ \"$(health api)\" = healthy ]"
	dcp exec -T db psql -X -q -U spj -d spj -c "ALTER ROLE spj_maint_hidden RENAME TO spj_maintenance" >/dev/null
	s0=$(schema)
	add_mig infra01_up "CREATE TABLE infra01_upgrade_probe (id int);"
	tip=$(commit "test: real upgrade with one migration")
	deploy "$tip" 43
	check "upgrade with a migration: schema verified at the build's version" bash -c "[ \"$(last_result)\" = deployed ] && [ \"$(schema)\" = $((s0 + 1)) ] && [ \"$(current)\" = $tip ]"
	add_mig infra01_up2 "CREATE TABLE infra01_upgrade_probe2 (id int);"
	tip=$(commit "test: schema read after release disagrees")
	fault schema-off 1
	deploy "$tip" 44
	check "release reports success but the schema read disagrees: unresolved" bash -c "$(declare -f last_result state unresolved_now); SPJ_LOG_DIR=$SPJ_LOG_DIR SPJ_VAR=$SPJ_VAR unresolved_now && grep -q 'reason=the release reported success but the schema is' $SPJ_VAR/state/FAILED"
	nofault
	# The release did apply its migration, so the operator moves on by deploying that commit's images.
	for i in api web; do docker tag ${SPJT}-$i:"$tip" ${SPJT}-$i:latest; done
	git -C "$SPJ_ROOT" checkout -q --detach "$tip"; dcp up -d --no-build >/dev/null 2>&1; wait_serving; resolve_tty
	echo "$tip" > "$SPJ_VAR/state/current_commit"
fi

# --- Correction Round 2 ---
if want cr2; then
	check "maintenance probe: serving production does not answer 503" maint_page no
	# Already deployed: success, nothing changed.
	before=$(current); s0=$(schema)
	deploy "$before" 50; rc=$?
	check "the deployed commit again: success, nothing changed" bash -c "[ $rc = 0 ] && [ \"$(last_result)\" = already-deployed ] && [ \"$(current)\" = $before ] && [ \"$(health api)\" = healthy ]"

	# F2: the database is ahead of the deployed release but behind the new build (as after a partial
	# release): refused before writers stop.
	add_mig infra01_ahead1 "CREATE TABLE infra01_ahead1 (id int);"
	add_mig infra01_ahead2 "CREATE TABLE infra01_ahead2 (id int);"
	tip=$(commit "test: database ahead of the deployed release")
	dcp exec -T db psql -X -q -U spj -d spj -c "INSERT INTO goose_db_version (version_id, is_applied) VALUES ($((s0 + 1)), true)" >/dev/null
	deploy "$tip" 51
	check "database ahead of the deployed release refused; writers never stopped" bash -c "[ \"$(last_result)\" = refused ] && grep -q 'schema $((s0 + 1)) but the deployed release .* is built for schema $s0' $T/last.log && [ \"$(state api)\" = running ] && [ \"$(state web)\" = running ] && [ ! -f $SPJ_VAR/state/IN_PROGRESS ] && [ \"$(current)\" = $before ] && [ \"$(schema)\" = $((s0 + 1)) ]"
	dcp exec -T db psql -X -q -U spj -d spj -c "DELETE FROM goose_db_version WHERE version_id = $((s0 + 1))" >/dev/null
	for f in "$work"/backend/internal/db/migrations/*infra01_ahead*.sql; do git -C "$work" rm -q "$f"; done
	tip=$(commit "test: ahead migrations removed")

	# F1 (before): an unwritable failure-record path is refused before writers stop.
	mkdir "$SPJ_VAR/state/FAILED.tmp"
	deploy "$tip" 52
	check "unwritable failure record refused before writers stop" bash -c "[ \"$(last_result)\" = refused ] && grep -q 'not writable' $T/last.log && [ \"$(health api)\" = healthy ] && [ ! -f $SPJ_VAR/state/IN_PROGRESS ]"
	rmdir "$SPJ_VAR/state/FAILED.tmp"

	# F1 (during): the failure record cannot be written when the deploy fails unresolved; the
	# in-progress marker stays and refuses the next deploy, which never reaches the release.
	add_mig infra01_bad4 "SELECT * FROM table_that_does_not_exist_infra01;"
	tip=$(commit "test: unresolved with the failure record blocked")
	fault record-blocked "$SPJ_VAR/state/FAILED.tmp"; fault up-recovery
	deploy "$tip" 53
	check "unresolved with FAILED unwritable: IN_PROGRESS kept with the reason, writers stopped" bash -c "[ \"$(last_result)\" = unresolved ] && grep -q 'marker: IN_PROGRESS' $SPJ_LOG_DIR/deploy.log && [ ! -f $SPJ_VAR/state/FAILED ] && grep -q '^unresolved: ' $SPJ_VAR/state/IN_PROGRESS && [ \"$(state api)\" != running ] && [ \"$(state web)\" != running ]"
	nofault
	echo "x" >> "$work/docs/ENVIRONMENTS.md"; tip2=$(commit "test: next after a blocked record")
	deploy "$tip2" 54
	check "  the next deploy is refused and never starts a release" bash -c "[ \"$(last_result)\" = refused ] && grep -q 'left unresolved' $T/last.log && ! grep -q 'release: migrations' $T/last.log && [ \"$(schema)\" = $s0 ]"
	check "  status shows the unresolved reason" bash -c "sh $P/deploy.sh status | grep -q 'unresolved: '"
	rmdir "$SPJ_VAR/state/FAILED.tmp"
	check "  operator recovery and resolve" manual_recover
	check "  resolve clears IN_PROGRESS" test ! -f "$SPJ_VAR/state/IN_PROGRESS"
	git -C "$work" rm -q "$(ls "$work"/backend/internal/db/migrations/*infra01_bad4.sql)"
	tip=$(commit "test: bad migration 4 removed"); deploy "$tip" 55
	check "  deploy after recovery" test "$(current)" = "$tip"
fi

# --- Correction Round 3 ---
if want cr3; then
	S=$SPJ_VAR/state
	# 3. resolve, restore and rollback take the deploy lock.
	echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) $(current)" > "$S/IN_PROGRESS"
	# The holder is one process (exec), so killing it releases the lock.
	( exec 9>"$S/deploy.lock"; flock 9; exec sleep 60 ) & holder=$!
	sleep 1
	printf 'RESOLVED\n' | script -qc "sh $P/deploy.sh resolve" /dev/null > "$T/res.log" 2>&1
	check "resolve while a deploy holds the lock: refused, marker kept" bash -c "grep -q 'a deploy is running' $T/res.log && [ -f $S/IN_PROGRESS ]"
	(cd "$SPJ_ROOT/deploy" && sh "$P/spj-ops" restore some-file.dump) > "$T/res2.log" 2>&1
	check "restore while a deploy holds the lock: refused" grep -q 'a deploy is running' "$T/res2.log"
	kill "$holder" 2>/dev/null; wait "$holder" 2>/dev/null
	cp "$S/IN_PROGRESS" "$T/inprogress.bak"; echo "damaged marker" > "$S/IN_PROGRESS"
	printf 'RESOLVED\n' | script -qc "sh $P/deploy.sh resolve" /dev/null > "$T/res3.log" 2>&1
	check "resolve of a marker without a readable commit: refused, marker kept (Correction Round 6)" bash -c "grep -q 'cannot be read from the marker' $T/res3.log && [ -f $S/IN_PROGRESS ]"
	cp "$T/inprogress.bak" "$S/IN_PROGRESS"
	resolve_tty
	check "resolve after the lock is free clears the marker" test ! -f "$S/IN_PROGRESS"

	# 4. "already deployed" only when the recorded release is verified serving.
	cur0=$(current)
	dcp stop web >/dev/null 2>&1
	SPJ_VERIFY_WAIT=10 deploy "$cur0" 60; rc=$?
	check "deployed commit with web stopped: refused, nothing started" bash -c "[ $rc != 0 ] && [ \"$(last_result)\" = refused ] && grep -q 'not verified serving (web is not healthy)' $T/last.log && [ \"$(state web)\" != running ]"
	dcp start web >/dev/null 2>&1; wait_serving
	api_id=$(docker image inspect -f '{{.Id}}' ${SPJT}-api:latest)
	printf 'FROM postgres:17-alpine\nLABEL org.spj-group-duet.commit=0000000000000000000000000000000000000000\n' | docker build -q -t ${SPJT}-api:latest - >/dev/null
	SPJ_VERIFY_WAIT=10 deploy "$cur0" 61
	check "deployed commit whose latest image is another commit's: refused" bash -c "[ \"$(last_result)\" = refused ] && grep -q '${SPJT}-api:latest is not the image of' $T/last.log"
	docker tag "$api_id" ${SPJT}-api:latest
	web_id=$(docker image inspect -f '{{.Id}}' ${SPJT}-web:latest)
	printf 'FROM %s-web:latest\nLABEL org.spj-group-duet.test=other\n' "$SPJT" | docker build -q -t "$SPJT-web:latest" - >/dev/null
	SPJ_VERIFY_WAIT=10 deploy "$cur0" 62
	check "deployed commit whose running web container is not the latest image: refused" bash -c "[ \"$(last_result)\" = refused ] && grep -q 'running web container is not ${SPJT}-web:latest' $T/last.log"
	docker tag "$web_id" ${SPJT}-web:latest
	deploy "$cur0" 63; rc=$?
	check "deployed commit verified serving: success, nothing changed" bash -c "[ $rc = 0 ] && [ \"$(last_result)\" = already-deployed ] && [ \"$(current)\" = $cur0 ]"

	# 1. Writers that cannot be stopped at the start of the window: verified back-out, nothing changed.
	echo "x $(date +%s)" >> "$work/docs/ENVIRONMENTS.md"; tip=$(commit "test: writers cannot be stopped")
	fault stop-fails 0; fault kill-fails 0
	deploy "$tip" 64
	nofault
	check "writers not stoppable at the window start: previous release verified serving" bash -c "$(declare -f last_result last_detail verified_back_out); SPJ_LOG_DIR=$SPJ_LOG_DIR SPJ_VAR=$SPJ_VAR verified_back_out stop-failed && [ \"$(current)\" = $cur0 ]"

	# 5a. A failed release that changed something with the schema version unchanged: unresolved.
	s0=$(schema)
	add_mig infra01_bad5 "SELECT * FROM table_that_does_not_exist_infra01;"
	tip=$(commit "test: failed release with a committed change")
	fault commit-in-release
	deploy "$tip" 65
	check "failed release, schema version unchanged but a transaction committed: unresolved" bash -c "$(declare -f last_result state unresolved_now); SPJ_LOG_DIR=$SPJ_LOG_DIR SPJ_VAR=$SPJ_VAR unresolved_now && grep -q 'reason=the release failed with the schema version unchanged, but the database changed' $S/FAILED && [ \"$(schema)\" = $s0 ]"
	check "  FAILED records writers stopped and backups protected" bash -c "grep -qx 'writers=stopped' $S/FAILED && grep -qx 'backups_protected=yes' $S/FAILED"
	dcp exec -T db psql -X -q -U spj -d spj -c "DROP TABLE IF EXISTS infra01_sneak" >/dev/null
	check "  operator recovery and resolve" manual_recover

	# 2. Protection cannot be written: recorded as failed, and pruning pauses while the failure is open.
	b_old=spj-predeploy-2000-01-01_000000-aaaaaaaaaaaa.dump
	dcp run --rm --no-deps -T --entrypoint sh backup -c "f=\$(ls -1t /backups/spj-predeploy-*.dump | head -n 1); cp \"\$f\" /backups/$b_old && touch -d '2000-01-01 00:00' /backups/$b_old" < /dev/null >/dev/null 2>&1
	mv "$S/protected-backups" "$S/protected-backups.saved"; mkdir "$S/protected-backups"
	fault up-recovery
	# The same commit again, by hand: after resolve it is in the rollback guard (Correction Round 6).
	deploy "$tip" 66 manual
	nofault
	check "unresolved with the protection list unwritable: recorded as NOT protected" bash -c "[ \"$(last_result)\" = unresolved ] && grep -q '^backups_protected=NO: ' $S/FAILED && grep -q 'backups protected: NO' $SPJ_LOG_DIR/deploy.log && grep -q 'PROTECTION FAILED' $T/last.log"
	dcp run --rm --no-deps -T backup prune < /dev/null > "$T/prune1.log" 2>&1
	kept=$(dcp run --rm --no-deps -T --entrypoint sh backup -c "test -f /backups/$b_old && echo kept" < /dev/null 2>/dev/null)
	check "  pruning paused while the failure is open; the old backup stays" bash -c "grep -q 'pruning paused' $T/prune1.log && ! grep -q 'removed after' $T/prune1.log && [ '$kept' = kept ]"
	rmdir "$S/protected-backups"; mv "$S/protected-backups.saved" "$S/protected-backups"
	# Resolve checks the required names. Repair lists them; the failure flag is not edited by hand.
	if [ -f "$S/required-backups" ]; then cat "$S/required-backups" >> "$S/protected-backups"; fi
	check "  operator recovery and resolve" manual_recover
	dcp run --rm --no-deps -T backup prune < /dev/null > "$T/prune2.log" 2>&1
	check "  after resolve, pruning runs again (the old unprotected backup goes)" grep -q "removed after .*: $b_old" "$T/prune2.log"
	git -C "$work" rm -q "$(ls "$work"/backend/internal/db/migrations/*infra01_bad5.sql)"
	tip=$(commit "test: bad migration 5 removed"); deploy "$tip" 67
	check "  deploy after recovery" test "$(current)" = "$tip"

	# 1. Unresolved with api and web running: a failed stop is followed by a kill, and proven.
	add_mig infra01_w1 "CREATE TABLE infra01_w1 (id int);"
	tip=$(commit "test: unresolved, stop fails, kill works")
	fault ready-fails; fault stop-fails 1
	deploy "$tip" 68
	check "unresolved, stop failed: killed and proven stopped" bash -c "[ \"$(last_result)\" = unresolved ] && grep -qx 'writers=stopped' $S/FAILED && [ \"$(state api)\" != running ] && [ \"$(state web)\" != running ]"
	check "  operator moves on to the new release and resolves" move_on "$tip"
	add_mig infra01_w2 "CREATE TABLE infra01_w2 (id int);"
	tip=$(commit "test: unresolved, stop and kill fail")
	fault ready-fails; fault stop-fails 1; fault kill-fails 0
	deploy "$tip" 69
	check "unresolved, stop and kill failed: NOT reported as fail closed" bash -c "[ \"$(last_result)\" = unresolved-writers-running ] && grep -qx 'writers=running' $S/FAILED && grep -q 'NOT FAIL CLOSED' $T/last.log && [ \"$(state api)\" = running ]"
	check "  deploys refused while it is open" bash -c "echo y >> $work/docs/ENVIRONMENTS.md; t=\$(cd $work && git add -A && git -c user.name=t -c user.email=t@e.invalid commit -qm next && git push -q origin HEAD:main && git rev-parse HEAD); sh $P/deploy.sh deploy \$t 70 2>&1 | grep -q 'not resolved'"
	check "  operator moves on and resolves" move_on "$tip"

	# 5b. The new version is not verified and wrote to the database while it ran: unresolved.
	echo "x $(date +%s)" >> "$work/docs/ENVIRONMENTS.md"; tip=$(commit "test: new version writes, not verified")
	before=$(current)
	fault ready-fails; fault commit-after-start
	deploy "$tip" 71
	check "unverified new version that wrote to the database: unresolved, not backed out" bash -c "[ \"$(last_result)\" = unresolved ] && grep -q 'reason=the new version was not verified (the API does not report ready) and changed the database while it ran or it could not be proven unchanged' $S/FAILED"
	dcp exec -T db psql -X -q -U spj -d spj -c "DROP TABLE IF EXISTS infra01_sneak" >/dev/null
	check "  operator recovery and resolve" manual_recover

	# 5c. F09: a build that raises BackfillVersion records it; the previous build refuses that database.
	sed -i 's/^const BackfillVersion = 1$/const BackfillVersion = 2/' "$work/backend/internal/release/release.go"
	tip=$(commit "test: BackfillVersion raised, new version not verified")
	fault ready-fails
	SPJ_HEALTH_WAIT=45 deploy "$tip" 72
	nofault
	bv=$(dcp exec -T db psql -X -U spj -d spj -Atc "SELECT version FROM release_state WHERE step = 'backfills'" < /dev/null)
	check "raised BackfillVersion, new version not verified: unresolved (the previous build is never verified on it)" bash -c "[ \"$(last_result)\" = unresolved ] && ! grep -q 'verified serving' <<< \"$(last_detail)\" && [ '$bv' = 2 ]"
	grep -q '^reason=' "$S/FAILED" && sed -n 's/^reason=/  (reason: /p' "$S/FAILED"
	check "  operator moves on to the new release and resolves" move_on "$tip"
fi

# --- Correction Round 4 ---
if want cr4; then
	S=$SPJ_VAR/state
	# 1. Proof of "unchanged" uses no statistics: a counter reset alone still backs out; a sequence
	# change (no transaction id) does not.
	s0=$(schema); before=$(current)
	dcp exec -T db psql -X -q -U spj -d spj -c "CREATE SEQUENCE IF NOT EXISTS infra01_seq; ALTER SEQUENCE infra01_seq OWNER TO spj_owner" >/dev/null
	add_mig infra01_bad6 "SELECT * FROM table_that_does_not_exist_infra01;"
	tip=$(commit "test: failed release, statistics reset")
	fault stats-reset-in-release
	deploy "$tip" 80
	nofault
	check "failed release with only a statistics reset: previous release verified serving" bash -c "$(declare -f last_result last_detail verified_back_out); SPJ_LOG_DIR=$SPJ_LOG_DIR SPJ_VAR=$SPJ_VAR verified_back_out release-failed && [ \"$(current)\" = $before ]"
	fault nextval-in-release
	deploy "$tip" 81
	nofault
	check "failed release that advanced a sequence: unresolved, not backed out" bash -c "$(declare -f last_result state unresolved_now); SPJ_LOG_DIR=$SPJ_LOG_DIR SPJ_VAR=$SPJ_VAR unresolved_now && grep -q 'reason=the release failed with the schema version unchanged, but the database changed' $S/FAILED"
	check "  operator recovery and resolve" manual_recover
	git -C "$work" rm -q "$(ls "$work"/backend/internal/db/migrations/*infra01_bad6.sql)"
	dcp exec -T db psql -X -q -U spj -d spj -c "DROP SEQUENCE IF EXISTS infra01_seq" >/dev/null
	tip=$(commit "test: bad migration 6 removed"); deploy "$tip" 82
	check "  deploy after recovery" test "$(current)" = "$tip"

	# 2. A deploy that meets a held lock gets exit 75 (the workflow waits and retries), changes nothing.
	echo "x $(date +%s)" >> "$work/docs/ENVIRONMENTS.md"; tip=$(commit "test: busy server")
	( exec 9>"$S/deploy.lock"; flock 9; exec sleep 60 ) & holder=$!
	sleep 1
	SSH_ORIGINAL_COMMAND="deploy $tip 83" sh "$P/ssh-gate.sh" deploy-key > "$T/last.log" 2>&1; rc=$?
	check "deploy through the gate while the lock is held: exit 75, nothing changed" bash -c "[ $rc = 75 ] && grep -q 'deploy BUSY' $T/last.log && [ \"$(current)\" != $tip ] && [ \"$(health api)\" = healthy ]"
	kill "$holder" 2>/dev/null; wait "$holder" 2>/dev/null
	SSH_ORIGINAL_COMMAND="deploy $tip 84" sh "$P/ssh-gate.sh" deploy-key > "$T/last.log" 2>&1
	check "  the retry after the lock is free deploys" test "$(current)" = "$tip"

	# 3. After a manual rollback the record follows production, and a durable server-side guard
	# (Correction Round 5) refuses every automatic deploy of the rolled-back-from commit, whatever
	# GitHub's deploy status says (missing, unreadable, or a queued retry). A manual deploy of it, or a
	# newer commit, runs a full, verified deploy and clears the guard.
	c0=$(current)
	add_mig infra01_rb "CREATE TABLE infra01_rollback_probe (id int);"
	x=$(commit "test: release to roll back from"); deploy "$x" 85
	check "release with a migration deployed" test "$(current)" = "$x"
	br=$(dcp run --rm --no-deps -T --entrypoint sh backup -c 'ls -1t /backups/before-release-*.dump | head -n 1' < /dev/null | xargs -n1 basename)
	for i in api web; do docker tag "${SPJT}-$i:previous" "${SPJT}-$i:latest"; done
	printf 'ROLLBACK\n' | (cd "$SPJ_ROOT/deploy" && sh "$P/spj-ops" rollback "$br" "$c0") > "$T/rollback.log" 2>&1; rrc=$?
	check "manual rollback with spj-ops: the record follows (current commit = the rolled-back-to one)" bash -c "[ $rrc = 0 ] && [ \"$(current)\" = $c0 ] && [ \"$(last_result)\" = manual-rollback ] && grep -q 'Rolled back to' $T/rollback.log"
	[ "$rrc" = 0 ] || tail -n 30 "$T/rollback.log"
	check "  the rollback guard records the rolled-back-from commit" grep -q "^$x rolled back by hand to $c0 " "$S/rolled-back-commits"
	wait_serving
	# GitHub's status missing or unreadable means the workflow's own check lets an automatic run
	# through: the server refuses it (exit 1, not the busy 75 that would be retried), twice, as a
	# queued retry would. Through the gate, exactly as the workflow calls it.
	for r in 86 87; do
		SSH_ORIGINAL_COMMAND="deploy $x $r" sh "$P/ssh-gate.sh" deploy-key > "$T/last.log" 2>&1; arc=$?
		check "  automatic deploy of the rolled-back-from commit (run $r): refused, exit 1, nothing changed" bash -c "[ $arc = 1 ] && grep -q 'must not come back automatically' $T/last.log && [ \"$(current)\" = $c0 ] && [ \"$(last_result)\" = refused ]"
	done
	check "  still serving the rolled-back-to release" serving
	# Fail closed: a guard file that cannot be read refuses an automatic deploy too.
	chmod 000 "$S/rolled-back-commits"
	SSH_ORIGINAL_COMMAND="deploy $x 88" sh "$P/ssh-gate.sh" deploy-key > "$T/last.log" 2>&1; arc=$?
	chmod 600 "$S/rolled-back-commits"
	check "  unreadable rollback guard: automatic deploy refused" bash -c "[ $arc = 1 ] && grep -q 'cannot be read' $T/last.log && [ \"$(current)\" = $c0 ]"
	SSH_ORIGINAL_COMMAND="deploy $x 89 manual" sh "$P/ssh-gate.sh" deploy-key > "$T/last.log" 2>&1
	check "  manual redeploy of the rolled-back-from commit runs a full, verified deploy and clears the guard" bash -c "[ \"$(last_result)\" = deployed ] && [ \"$(current)\" = $x ] && grep -q 'release: migrations' $T/last.log && [ ! -e $S/rolled-back-commits ]"
	check "  serving" serving
	# Roll back again, then a newer commit deploys automatically (the owner's new decision).
	for i in api web; do docker tag "${SPJT}-$i:previous" "${SPJT}-$i:latest"; done
	br=$(dcp run --rm --no-deps -T --entrypoint sh backup -c 'ls -1t /backups/before-release-*.dump | head -n 1' < /dev/null | xargs -n1 basename)
	printf 'ROLLBACK\n' | (cd "$SPJ_ROOT/deploy" && sh "$P/spj-ops" rollback "$br" "$c0") > "$T/rollback.log" 2>&1; rrc=$?
	wait_serving
	check "  second manual rollback guarded" bash -c "[ $rrc = 0 ] && [ \"$(current)\" = $c0 ] && grep -q '^$x ' $S/rolled-back-commits"
	echo "y $(date +%s)" >> "$work/docs/ENVIRONMENTS.md"; y=$(commit "test: newer commit after the rollback")
	SSH_ORIGINAL_COMMAND="deploy $y 90" sh "$P/ssh-gate.sh" deploy-key > "$T/last.log" 2>&1
	check "  a newer commit deploys automatically and clears the guard" bash -c "[ \"$(last_result)\" = deployed ] && [ \"$(current)\" = $y ] && [ ! -e $S/rolled-back-commits ]"
	check "  serving" serving
fi

# --- Correction Round 6: a failed or interrupted deploy is never retried automatically ---
if want cr6; then
	S=$SPJ_VAR/state G=$SPJ_VAR/state/rolled-back-commits
	gate_deploy() { SSH_ORIGINAL_COMMAND="deploy $*" sh "$P/ssh-gate.sh" deploy-key > "$T/last.log" 2>&1; }
	newest_br() { dcp run --rm --no-deps -T --entrypoint sh backup -c 'ls -1t /backups/before-release-*.dump | head -n 1' < /dev/null | xargs -n1 basename; }
	# 1. A serving; B applies a migration, then fails its checks: unresolved, FAILED records B, current A.
	a=$(current); s0=$(schema)
	add_mig infra01_cr6 "CREATE TABLE infra01_cr6_probe (id int);"
	b=$(commit "test: release with a migration that then fails its checks")
	fault ready-fails
	SPJ_HEALTH_WAIT=45 deploy "$b" 91
	nofault
	check "B migrated, then failed its checks: unresolved, FAILED records B, current stays A" bash -c "[ \"$(last_result)\" = unresolved ] && grep -qx 'commit=$b' $S/FAILED && [ \"$(current)\" = $a ] && [ \"$(schema)\" -gt $s0 ]"
	# 2. Manual rollback to A (the record already names A), then resolve.
	br=$(newest_br)
	for i in api web; do docker tag "${SPJT}-$i:previous" "${SPJT}-$i:latest"; done
	printf 'ROLLBACK\n' | (cd "$SPJ_ROOT/deploy" && sh "$P/spj-ops" rollback "$br" "$a") > "$T/rollback.log" 2>&1; rrc=$?
	[ "$rrc" = 0 ] || tail -n 30 "$T/rollback.log"
	check "  manual rollback to A while the deploy failure is open: writers stay stopped, schema back, B guarded" bash -c "[ $rrc = 0 ] && [ \"$(current)\" = $a ] && [ \"$(schema)\" = $s0 ] && grep -q '^$b ' $G && [ -f $S/FAILED ] && [ \"$(state api)\" != running ]"
	resolve_tty
	check "  resolve keeps B guarded" bash -c "[ ! -f $S/FAILED ] && grep -q '^$b ' $G"
	dcp up -d api web caddy >/dev/null 2>&1
	wait_serving
	check "  after resolve: serving A" serving
	# 3. GitHub retries B automatically (its status is a failure): refused before any change.
	for r in 92 93; do
		gate_deploy "$b" "$r"; arc=$?
		check "  automatic retry of B (run $r): refused, exit 1, no release, no migration" bash -c "[ $arc = 1 ] && grep -q 'deploy FAILED: $b' $T/last.log && ! grep -q 'release: migrations' $T/last.log && [ \"$(schema)\" = $s0 ] && [ \"$(current)\" = $a ]"
	done
	check "  still serving A" serving
	# 4. A malformed guard refuses every automatic deploy (it cannot prove anything).
	cp "$G" "$T/guard.bak"; echo "not a commit line" >> "$G"
	gate_deploy "$b" 94; arc=$?
	check "  malformed guard: automatic deploy refused" bash -c "[ $arc = 1 ] && grep -q 'malformed' $T/last.log && [ \"$(current)\" = $a ]"
	cp "$T/guard.bak" "$G"
	# 5. Manual redeploy of B is still possible; it clears the guard.
	gate_deploy "$b" 95 manual
	check "  manual redeploy of B: full verified deploy, guard cleared" bash -c "[ \"$(last_result)\" = deployed ] && [ \"$(current)\" = $b ] && [ ! -e $G ]"
	# 6. The guard cannot be written: the rollback is refused before anything changes, and the
	# unwritable guard path also refuses automatic deploys.
	mkdir "$G"
	br=$(newest_br)
	printf 'ROLLBACK\n' | (cd "$SPJ_ROOT/deploy" && sh "$P/spj-ops" rollback "$br" "$a") > "$T/rollback.log" 2>&1; rrc=$?
	check "  guard cannot be written: rollback refused, nothing changed" bash -c "[ $rrc != 0 ] && grep -q 'rollback guard' $T/rollback.log && ! grep -q 'Rolled back to' $T/rollback.log && [ \"$(current)\" = $b ] && [ \"$(schema)\" -gt $s0 ]"
	check "  still serving B" serving
	echo "c $(date +%s)" >> "$work/docs/ENVIRONMENTS.md"; c=$(commit "test: newer commit, guard path broken")
	gate_deploy "$c" 96; arc=$?
	check "  guard path not a file: automatic deploy refused" bash -c "[ $arc = 1 ] && grep -q 'malformed' $T/last.log && [ \"$(current)\" = $b ]"
	rmdir "$G"
	gate_deploy "$c" 97
	check "  newer commit deploys automatically once the guard is sound" bash -c "[ \"$(last_result)\" = deployed ] && [ \"$(current)\" = $c ]"
	# 7. An interrupted deploy: resolve guards its commit; a manual deploy of it still works.
	add_mig infra01_cr6slow "SELECT pg_sleep(30);"
	d=$(commit "test: slow migration, interrupted")
	setsid sh "$P/deploy.sh" deploy "$d" 98 > "$T/int.log" 2>&1 & pid=$!
	# Image builds can take longer than the old 120 s wait; kill only after the migration starts.
	for _ in $(seq 300); do grep -q 'release: migrations' "$T/int.log" && break; sleep 1; done
	sleep 3
	kill -9 -- -"$pid" 2>/dev/null; docker ps -q --filter name=${SPJT}-api-run | xargs -r docker kill >/dev/null
	sleep 2
	check "  interrupted deploy of D: IN_PROGRESS names D" grep -q " $d" "$S/IN_PROGRESS"
	resolve_tty
	check "  resolve guards the interrupted commit D" bash -c "[ ! -f $S/IN_PROGRESS ] && grep -q '^$d ' $G"
	gate_deploy "$d" 99; arc=$?
	check "  automatic retry of D refused" bash -c "[ $arc = 1 ] && grep -q 'deploy FAILED: $d' $T/last.log && ! grep -q 'release: migrations' $T/last.log"
	git -C "$work" rm -q "$(ls "$work"/backend/internal/db/migrations/*infra01_cr6slow.sql)"
	e=$(commit "test: slow migration removed")
	gate_deploy "$e" 100
	check "  newer commit after the interrupted one deploys and clears the guard" bash -c "[ \"$(last_result)\" = deployed ] && [ \"$(current)\" = $e ] && [ ! -e $G ]"
	check "  serving" serving
fi

# --- Correction Round 7: an untrusted deployed-commit record or a guard link never lets a deploy through ---
if want cr7; then
	S=$SPJ_VAR/state CC=$SPJ_VAR/state/current_commit G=$SPJ_VAR/state/rolled-back-commits
	gate_deploy() { SSH_ORIGINAL_COMMAND="deploy $*" sh "$P/ssh-gate.sh" deploy-key > "$T/last.log" 2>&1; }
	newest_br() { dcp run --rm --no-deps -T --entrypoint sh backup -c 'ls -1t /backups/before-release-*.dump | head -n 1' < /dev/null | xargs -n1 basename; }
	a=$(current); s0=$(schema)
	echo "f $(date +%s)" >> "$work/docs/ENVIRONMENTS.md"; t=$(commit "test: deploy over an untrusted deployed-commit record")
	cp "$CC" "$T/cc.bak"
	cc_restore() { rm -f "$CC" "$CC.real"; cp "$T/cc.bak" "$CC"; chmod 644 "$CC"; }
	r=100
	for c in empty garbage unreadable symlink missing; do
		cc_restore
		case $c in
			empty) : > "$CC" ;;
			garbage) echo "not a commit" > "$CC" ;;
			unreadable) [ "$(id -u)" != 0 ] || continue; chmod 000 "$CC" ;;
			symlink) mv "$CC" "$CC.real"; ln -s "$CC.real" "$CC" ;;
			missing) rm -f "$CC" ;;
		esac
		r=$((r + 1))
		gate_deploy "$t" "$r"; arc=$?
		check "deployed-commit record $c (database versioned): automatic deploy refused before any change" bash -c "[ $arc = 1 ] && grep -qE 'deployed-commit record|no deployed commit is recorded' $T/last.log && ! grep -q 'maintenance window' $T/last.log && [ \"$(schema)\" = $s0 ] && [ \"$(health api)\" = healthy ]"
	done
	cc_restore
	# The same records refuse a manual rollback (it could not tell which commit to guard).
	: > "$CC"
	br=$(newest_br)
	printf 'ROLLBACK\n' | (cd "$SPJ_ROOT/deploy" && sh "$P/spj-ops" rollback "$br" "$a") > "$T/rollback.log" 2>&1; rrc=$?
	check "deployed-commit record empty: manual rollback refused, nothing changed" bash -c "[ $rrc != 0 ] && grep -q 'deployed-commit record' $T/rollback.log && ! grep -q 'Rolled back to' $T/rollback.log && [ ! -s $CC ] && [ \"$(health api)\" = healthy ]"
	cc_restore
	gate_deploy "$t" 110
	check "with the record sound again the deploy runs" bash -c "[ \"$(last_result)\" = deployed ] && [ \"$(current)\" = $t ]"
	# The guard path is a link: the rollback writes nothing through it and is refused before any change.
	echo "outside file $RANDOM" > "$T/outside-guard"; cp "$T/outside-guard" "$T/outside-guard.bak"
	rm -f "$G"; ln -s "$T/outside-guard" "$G"
	br=$(newest_br)
	printf 'ROLLBACK\n' | (cd "$SPJ_ROOT/deploy" && sh "$P/spj-ops" rollback "$br" "$a") > "$T/rollback.log" 2>&1; rrc=$?
	check "guard is a link to another file: rollback refused, the other file unchanged" bash -c "[ $rrc != 0 ] && ! grep -q 'Rolled back to' $T/rollback.log && cmp -s $T/outside-guard $T/outside-guard.bak && [ \"$(current)\" = $t ]"
	rm -f "$G"; ln -s "$T/made-through-guard-link" "$G"
	printf 'ROLLBACK\n' | (cd "$SPJ_ROOT/deploy" && sh "$P/spj-ops" rollback "$br" "$a") > "$T/rollback.log" 2>&1; rrc=$?
	check "guard is a dangling link: rollback refused, nothing made at the link's target" bash -c "[ $rrc != 0 ] && ! grep -q 'Rolled back to' $T/rollback.log && [ ! -e $T/made-through-guard-link ] && [ \"$(current)\" = $t ]"
	rm -f "$G"
	check "  serving" serving
fi

# --- Correction Round 8: damaged backups are refused before anything stops; a failed restore keeps
# writers stopped while a deploy failure is open; a rollback needs a recorded deployed commit ---
if want cr8; then
	S=$SPJ_VAR/state CC=$SPJ_VAR/state/current_commit
	newest_pre() { dcp run --rm --no-deps -T --entrypoint sh backup -c 'cd /backups && ls -1t spj-predeploy-*.dump | head -n 1' < /dev/null; }
	newest_br() { dcp run --rm --no-deps -T --entrypoint sh backup -c 'ls -1t /backups/before-release-*.dump | head -n 1' < /dev/null | xargs -n1 basename; }
	restore() { printf 'RESTORE\n' | (cd "$SPJ_ROOT/deploy" && sh "$P/spj-ops" restore "$1") > "$T/restore.log" 2>&1; }
	running() { [ "$(state api)" = running ] || [ "$(state web)" = running ]; }
	a=$(current); s0=$(schema)
	# 1. A truncated copy (its checksum copied from the original) and a changed one: refused before
	# any stop, production serving throughout.
	p=$(newest_pre)
	dcp run --rm --no-deps -T --entrypoint sh backup -c "cd /backups && s=\$(stat -c %s $p) && head -c \$((s - 64)) $p > cut-$p && sed 's/ $p\$/ cut-$p/' meta/$p.sha256 > meta/cut-$p.sha256 && cp $p chg-$p && printf X | dd of=chg-$p bs=1 seek=\$((s / 2)) conv=notrunc 2>/dev/null && sed 's/ $p\$/ chg-$p/' meta/$p.sha256 > meta/chg-$p.sha256" < /dev/null
	for k in cut chg; do
		restore "$k-$p"; rrc=$?
		check "restore of a damaged backup ($k): refused before anything stops" bash -c "[ $rrc != 0 ] && grep -q 'failed the backup check' $T/restore.log && [ \"$(health api)\" = healthy ] && [ \"$(schema)\" = $s0 ]"
	done
	dcp run --rm --no-deps -T --entrypoint sh backup -c "cd /backups && rm -f cut-$p chg-$p meta/cut-$p.sha256 meta/chg-$p.sha256" < /dev/null
	# 2. No deploy failure open, writers running: a restore refused with the live database proven the
	# same (exit 10, identity read again) starts them again.
	fault restore-prepare-refused
	restore "$p"; rrc=$?
	nofault
	wait_serving
	check "refused restore with the database proven the same (no deploy failure open): API and web started again" bash -c "[ $rrc != 0 ] && grep -q 'same database as before (checked)' $T/restore.log && [ \"$(health api)\" = healthy ] && [ ! -e $S/FAILED ]"
	# 2b. An unexpected prepare exit (Correction Round 9): not proven, so writers stay stopped, the
	# restore is recorded as unresolved (FAILED, kind=restore) and deploys are refused until resolved.
	fault restore-prepare-fails
	restore "$p"; rrc=$?
	nofault
	sleep 3
	check "unexpected prepare exit (no deploy failure open): API and web stay stopped, recorded unresolved (exit 3)" bash -c "[ $rrc = 3 ] && grep -q 'RESTORE UNRESOLVED' $T/restore.log && ! { [ \"$(state api)\" = running ] || [ \"$(state web)\" = running ]; } && grep -qx kind=restore $S/FAILED"
	SSH_ORIGINAL_COMMAND="deploy $(git -C "$work" rev-parse HEAD) 124" sh "$P/ssh-gate.sh" deploy-key > "$T/last.log" 2>&1
	check "  a deploy is refused while that restore is unresolved" grep -q 'not resolved' "$T/last.log"
	resolve_tty
	check "  resolve clears it without guarding the deployed commit" bash -c "[ ! -e $S/FAILED ] && ! grep -q '^$a ' $S/rolled-back-commits 2>/dev/null"
	dcp up -d api web >/dev/null 2>&1; wait_serving
	# 3. A rollback with no deployed commit recorded is refused (it could not guard the commit).
	mv "$CC" "$T/cc.saved"
	br=$(newest_br)
	printf 'ROLLBACK\n' | (cd "$SPJ_ROOT/deploy" && sh "$P/spj-ops" rollback "$br" "$a") > "$T/rollback.log" 2>&1; rrc=$?
	check "rollback with no deployed commit recorded: refused, nothing changed" bash -c "[ $rrc != 0 ] && grep -q 'no deployed commit is recorded' $T/rollback.log && ! grep -q 'Rolled back to' $T/rollback.log && [ ! -e $CC ] && [ \"$(health api)\" = healthy ]"
	mv "$T/cc.saved" "$CC"
	# 3b. A state file that is a link is never read or written through: a dangling IN_PROGRESS link
	# (which "-f" does not see) and a linked protection list refuse the deploy before any change.
	echo "s $(date +%s)" >> "$work/docs/ENVIRONMENTS.md"; t=$(commit "test: deploy with a linked state file")
	for n in IN_PROGRESS protected-backups; do
		[ ! -e "$S/$n" ] || mv "$S/$n" "$T/$n.saved"
		ln -s "$T/made-through-$n" "$S/$n"
		SSH_ORIGINAL_COMMAND="deploy $t 122" sh "$P/ssh-gate.sh" deploy-key > "$T/last.log" 2>&1; arc=$?
		check "state file $n is a dangling link: deploy refused, nothing made at the link's target" bash -c "[ $arc != 0 ] && grep -q 'are links, which are never read or written through' $T/last.log && [ ! -e $T/made-through-$n ] && [ \"$(current)\" = $a ]"
		rm -f "$S/$n"; [ ! -e "$T/$n.saved" ] || mv "$T/$n.saved" "$S/$n"
	done
	SSH_ORIGINAL_COMMAND="deploy $t 123" sh "$P/ssh-gate.sh" deploy-key > "$T/last.log" 2>&1
	check "  with the links gone the deploy runs" bash -c "[ \"$(last_result)\" = deployed ] && [ \"$(current)\" = $t ]"
	# 4. A deploy failure open (writers stopped): a failed restore, at either step, keeps them stopped.
	add_mig infra01_cr8 "CREATE TABLE infra01_cr8_probe (id int);"
	b=$(commit "test: release with a migration that then fails its checks (cr8)")
	fault ready-fails
	SPJ_HEALTH_WAIT=45 deploy "$b" 120
	nofault
	check "unresolved deploy for the restore tests: writers stopped, FAILED open" unresolved_now
	pb=$(head -n 1 "$S/protected-backups")
	for f in restore-prepare-fails restore-release-fails; do
		fault "$f"
		restore "$pb"; rrc=$?
		nofault
		sleep 3
		check "failed restore ($f) while a deploy failure is open: API and web stay stopped, FAILED kept" bash -c "[ $rrc != 0 ] && grep -q 'stay stopped' $T/restore.log && ! { [ \"$(state api)\" = running ] || [ \"$(state web)\" = running ]; } && [ -f $S/FAILED ]"
	done
	# B's migration is in the database (the failed restore put it back as it was): move on to B.
	check "  operator moves on to B and resolves" move_on "$b"
	echo "c $(date +%s)" >> "$work/docs/ENVIRONMENTS.md"; c=$(commit "test: after the cr8 restore tests"); deploy "$c" 121
	check "  deploy after recovery" test "$(current)" = "$c"
fi

if want health; then
	# A new version that writes while it runs is never backed out (Correction Round 4). The API sends
	# pending security notifications once a minute (it marks them notified: a write), so the
	# no-write back-out is tested with none pending; the case with a write is scenario cr3 (5b).
	pend=$(dcp exec -T db psql -X -U spj -d spj -Atc "UPDATE security_incidents SET notified_at = now() WHERE notified_at IS NULL" < /dev/null 2>/dev/null)
	echo "pending security notifications marked sent before the test: ${pend:-none}"
	# Autovacuum's own transactions (in any database of the server) also count as a change, which
	# makes this result depend on timing in a young test server (some local runs ended unresolved:
	# safe, but not what this test checks). Autovacuum is paused for this one deploy only.
	dcp exec -T db psql -X -q -U spj -d spj -c "ALTER SYSTEM SET autovacuum = off" -c "SELECT pg_reload_conf()" < /dev/null >/dev/null
	cp "$work/frontend/Dockerfile" "$T/Dockerfile.web"
	sed -i 's#^CMD \["node", "server.js"\]#CMD ["node", "-e", "setTimeout(()=>{},1e9)"]#' "$work/frontend/Dockerfile"
	tip=$(commit "test: web never healthy")
	before=$(current)
	SPJ_HEALTH_WAIT=60 deploy "$tip" 16
	check "health failure (no migration): previous release verified serving" bash -c "$(declare -f last_result last_detail verified_back_out); SPJ_LOG_DIR=$SPJ_LOG_DIR SPJ_VAR=$SPJ_VAR verified_back_out health-failed && [ \"$(current)\" = $before ]"
	dcp exec -T db psql -X -q -U spj -d spj -c "ALTER SYSTEM RESET autovacuum" -c "SELECT pg_reload_conf()" < /dev/null >/dev/null
	check "health failure: serving again" bash -c "for i in \$(seq 40); do [ \"\$(docker inspect -f '{{.State.Health.Status}}' ${SPJT}-web-1)\" = healthy ] && exit 0; sleep 3; done; exit 1"
	cp "$T/Dockerfile.web" "$work/frontend/Dockerfile"
	tip=$(commit "test: web fixed"); deploy "$tip" 17; check "fixed web deploys" test "$(current)" = "$tip"
fi

if want interrupt; then
	add_mig infra01_slow "SELECT pg_sleep(40);"
	tip=$(commit "test: slow migration")
	setsid sh "$P/deploy.sh" deploy "$tip" 18 > "$T/int.log" 2>&1 & pid=$!
	# Image builds can take longer than the old 120 s wait; kill only after the migration starts.
	for _ in $(seq 300); do grep -q 'release: migrations' "$T/int.log" && break; sleep 1; done
	sleep 3
	kill -9 -- -"$pid" 2>/dev/null; docker ps -q --filter name=${SPJT}-api-run | xargs -r docker kill >/dev/null
	sleep 2
	check "interrupted deploy: api and web stay stopped" bash -c "[ \"$(state api)\" != running ] && [ \"$(state web)\" != running ]"
	check "  the killed deploy leaves the autovacuum pause recorded" grep -qx 'previous=on' "$SPJ_VAR/state/autovacuum-paused"
	check "  autovacuum stays off after the kill" test "$(dcp exec -T db psql -X -U spj -d spj -Atc 'SHOW autovacuum' < /dev/null)" = off
	echo "x" >> "$work/docs/ENVIRONMENTS.md"; tip2=$(commit "test: after interrupt")
	deploy "$tip2" 19
	check "after an interrupted deploy, new deploys are refused until resolved" grep -q 'interrupted' "$T/last.log"
	resolve_tty
	check "  resolve turns autovacuum back on" test "$(dcp exec -T db psql -X -U spj -d spj -Atc 'SHOW autovacuum' < /dev/null)" = on
	check "  resolve removes the pause record" test ! -e "$SPJ_VAR/state/autovacuum-paused"
	git -C "$work" rm -q "$(ls "$work"/backend/internal/db/migrations/*infra01_slow.sql)"
	tip=$(commit "test: slow migration removed")
	deploy "$tip" 20; check "deploy after the interrupted one is resolved" test "$(current)" = "$tip"
fi

if want reboot; then
	# Docker restarts every service by its restart policy; a fail-closed stop survives the restart.
	docker restart ${SPJT}-db-1 ${SPJT}-api-1 ${SPJT}-web-1 ${SPJT}-caddy-1 ${SPJT}-backup-1 >/dev/null
	check "restart: all services healthy again" bash -c "for i in \$(seq 60); do [ \"\$(docker inspect -f '{{.State.Health.Status}}' ${SPJT}-api-1)\" = healthy ] && [ \"\$(docker inspect -f '{{.State.Health.Status}}' ${SPJT}-web-1)\" = healthy ] && exit 0; sleep 3; done; exit 1"
fi

if want promote; then
	# Staging -> production (Correction Round 8, C4), on this run's own project only: the settings,
	# secrets, records and backups of staging are archived, never deleted; the staging database is
	# removed only by the operator (here: this run's own volume) and production starts empty.
	tip=$(current)
	if [ -z "$tip" ]; then tip=$(git -C "$work" rev-parse HEAD); git -C "$SPJ_ROOT" checkout -q --detach "$tip"; deploy "$tip" 140; tip=$(current); fi
	wait_serving
	dcp exec -T db psql -X -q -U spj -d spj -c "CREATE TABLE public.zz_staging_marker (x int); INSERT INTO public.zz_staging_marker VALUES (1)" >/dev/null
	sh "$P/spj-ops" backup-now >/dev/null 2>&1
	stg_api=$(sha256sum < "$SPJ_VAR/secrets/api.env"); stg_guard=$(sha256sum < "$SPJ_VAR/state/rolled-back-commits" 2>/dev/null || echo none)
	logn=$(wc -l < "$SPJ_LOG_DIR/deploy.log")
	ndumps=$(dcp run --rm --no-deps -T --entrypoint sh backup -c 'ls /backups/*.dump 2>/dev/null | wc -l' < /dev/null)
	promote() { printf '%s\n' "$1" | script -qc "sh $P/spj-ops promote-production app.example.test" /dev/null > "$T/promote.log" 2>&1; }
	rc=0; sh "$P/spj-ops" init-config app.example.test production > "$T/ic.log" 2>&1 || rc=$?
	check "promote: init-config production over staging settings refused, staging kept" \
		bash -c "[ $rc = 1 ] && grep -qx APP_ENV=staging $SPJ_VAR/config/compose.env && grep -q promote-production $T/ic.log"
	promote PRODUCTION
	check "promote: refused while the staging services exist, nothing changed" \
		bash -c "grep -q 'still exist' $T/promote.log && grep -qx APP_ENV=staging $SPJ_VAR/config/compose.env && [ \"$(current)\" = $tip ]"
	dcp down >/dev/null 2>&1
	promote PRODUCTION
	check "promote: refused while the staging database volume exists (never deleted by the tool)" \
		bash -c "grep -q 'database volume still exists' $T/promote.log && [ -n \"\$(docker volume ls -q --filter name=^${SPJT}_db-data\$)\" ] && grep -qx APP_ENV=staging $SPJ_VAR/config/compose.env"
	# The operator's step, done here on this run's own volume only.
	rmvol() { local v; v=$(docker volume ls -q --filter "label=com.docker.compose.project=$SPJT" --filter label=com.docker.compose.volume=db-data)
		[ "$v" = "${SPJT}_db-data" ] && docker volume rm "$v" >/dev/null; }
	rmvol
	echo "p $(date +%s)" >> "$work/docs/ENVIRONMENTS.md"; ptip=$(commit "test: first production commit")
	deploy "$ptip" 141
	check "promote: a new empty database with the staging record is refused, pointing to promote-production" \
		bash -c "[ \"$(last_result)\" = refused ] && grep -q 'is empty but .* promote-production' $T/last.log && [ \"$(current)\" = $tip ]"
	dcp down >/dev/null 2>&1; rmvol
	promote no
	check "promote: not confirmed (typed no): nothing changed" bash -c "grep -q 'not confirmed' $T/promote.log && grep -qx APP_ENV=staging $SPJ_VAR/config/compose.env && [ \"$(current)\" = $tip ]"
	promote PRODUCTION
	arch=$(cd "$SPJ_VAR/state" && ls -d staging-* 2>/dev/null | head -n 1)
	check "promote: production settings written, staging settings archived" \
		bash -c "grep -qx APP_ENV=production $SPJ_VAR/config/compose.env && grep -qx DOMAIN=app.example.test $SPJ_VAR/config/compose.env && grep -qx APP_ENV=staging $SPJ_VAR/config/$arch/compose.env"
	check "promote: new production secrets, staging secrets archived in a private folder" \
		bash -c "[ \"\$(sha256sum < $SPJ_VAR/secrets/api.env)\" != '$stg_api' ] && [ \"\$(sha256sum < $SPJ_VAR/secrets/$arch/api.env)\" = '$stg_api' ] && [ \$(stat -c %a $SPJ_VAR/secrets/$arch) = 700 ] && [ \$(stat -c %a $SPJ_VAR/secrets/api.env) = 600 ]"
	check "promote: deploy records archived (never deployed now), rollback guard still in force" \
		bash -c "[ ! -e $SPJ_VAR/state/current_commit ] && [ \"\$(cat $SPJ_VAR/state/$arch/current_commit)\" = $tip ] && [ \"\$(sha256sum < $SPJ_VAR/state/rolled-back-commits 2>/dev/null || echo none)\" = '$stg_guard' ]"
	printf 'SPJ_HTTP_PORT=18080\nSPJ_HTTPS_PORT=18443\n' >> "$SPJ_VAR/config/compose.env"
	nprod=$(dcp run --rm --no-deps -T --entrypoint sh backup -c "ls /backups/*.dump 2>/dev/null | wc -l; ls /backups/$arch/*.dump 2>/dev/null | wc -l" < /dev/null | tr '\n' ' ')
	check "promote: staging backups archived ($ndumps dumps), none left among production's" test "$nprod" = "0 $ndumps "
	check "promote: deploy history kept, promotion recorded" bash -c "[ \$(wc -l < $SPJ_LOG_DIR/deploy.log) -gt $logn ] && [ \"$(last_result)\" = promote-production ]"
	deploy "$ptip" 142
	check "promote: first production deploy on the new empty database works" bash -c "[ \"$(current)\" = $ptip ] && [ \"$(last_result)\" = deployed ]"
	check "promote: no staging data in the production database" \
		bash -c "[ \"\$(cd $SPJ_ROOT/deploy && . $P/lib.sh && spj_env && docker compose exec -T db psql -X -U spj -d spj -Atc \"SELECT to_regclass('public.zz_staging_marker') IS NULL\")\" = t ]"
fi

# The test project's resources go; every production-like sentinel must be exactly as before.
test_cleanup
sentinel_state > "$T/sentinel.after"
check "isolation: production-like 'spj' resources untouched (containers, volumes, network, images, volume data)" \
	bash -c "[ -s $T/sentinel.before ] && cmp -s $T/sentinel.before $T/sentinel.after"
check "isolation: nothing of the test project is left" bash -c "[ -z \"\$(docker ps -aq --filter label=com.docker.compose.project=$SPJT)\$(docker volume ls -q --filter name=^${SPJT}_)\$(docker image ls -q $SPJT-api)\" ]"
cmp -s "$T/sentinel.before" "$T/sentinel.after" || diff "$T/sentinel.before" "$T/sentinel.after" | head -n 20

echo
echo "== INFRA-01 scenarios: $pass passed, $failn failed"
printf '%s\n' "${results[@]}"
[ "$failn" = 0 ]
