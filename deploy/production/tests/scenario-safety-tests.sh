#!/usr/bin/env bash
# Safety of the scenario script itself (INFRA-01, Correction Round 6), on a real Docker engine. The
# scenario script must never delete or change anything it did not make: not the folder given as
# SPJ_TEST_DIR, not files beside it, and not the paths of inherited SPJ_* settings. Each case points
# SPJ_TEST_DIR at a caller-owned folder that holds sentinel files, and every inherited setting at
# caller-owned folders with sentinel files, then checks after the run that all of it is unchanged and
# that no test folder or test Docker resource is left:
#   - normal completion (SCENARIOS=none: setup, the basic checks and the isolation checks)
#   - refusal: a running container of the production project "spj" (the reported case)
#   - failure part-way (SPJ_TEST_INJECT_FAILURE, after the whole test tree and stack are set up)
#   - interruption (SIGTERM and SIGINT after setup, at a pause the script offers for this test)
#   - files in the test folder owned by another user (as the API container writes backups)
#   - Docker ownership: a production-like sentinel the run made but someone else took over by name
# Usage: deploy/production/tests/scenario-safety-tests.sh   (SCENARIO_SCRIPT=FILE tests another copy;
#   SAFETY_CASES="foreign takeover ..." runs only those cases; SAFETY_PAUSE_WAIT seconds to wait for
#   the scenario script's pause, default 120)
set -uo pipefail
repo=$(git rev-parse --show-toplevel)
S=${SCENARIO_SCRIPT:-$repo/deploy/production/tests/scenarios.sh}
W=$(mktemp -d)
pass=0 failn=0
ok() { pass=$((pass + 1)); echo "PASS: $1"; }
bad() { failn=$((failn + 1)); echo "FAIL: $1"; }
check() { local _cn=$1; shift; if "$@"; then ok "$_cn"; else bad "$_cn"; fi; }
blocker=
cleanup() { [ -z "$blocker" ] || docker rm -f "$blocker" >/dev/null 2>&1; rm -rf "$W"; }
trap cleanup EXIT
docker info >/dev/null 2>&1 || { echo "no Docker engine"; exit 1; }
SAFETY_CASES=${SAFETY_CASES:-all}
want_case() { [ "$SAFETY_CASES" = all ] || [[ " $SAFETY_CASES " == *" $1 "* ]]; }
wait_rounds=$(( ${SAFETY_PAUSE_WAIT:-120} * 2 ))

# A caller-owned folder with sentinel files, and caller-owned folders for every inherited setting.
mkcaller() { # mkcaller DIR
	mkdir -p "$1/keep/sub" "$1/state" "$1/var" "$1/backups" "$1/secrets" "$1/config" "$1/log"
	for f in keep/SENTINEL keep/sub/SENTINEL state/current_commit state/rolled-back-commits backups/spj-predeploy-x.dump \
		secrets/api.env config/compose.env log/deploy.log var/SENTINEL; do
		echo "caller-owned $f $RANDOM" > "$1/$f"
	done
}
# The folder's own time is left out: making and removing the test's subfolder changes it.
snapshot() { (cd "$1" && find . -mindepth 1 -path './spj-infra-*' -prune -o -print0 | sort -z | xargs -0 ls -ld --time-style=+%s | awk '{print $1, $5, $6, $7}'; find . -path './spj-infra-*' -prune -o -type f -print0 | sort -z | xargs -0 sha256sum); }
leftovers() { # leftovers DIR PREFIX: test folders or Docker resources left behind
	ls -d "$1"/spj-infra-* 2>/dev/null
	docker ps -aq --filter "label=com.docker.compose.project=$2"
	docker volume ls -q --filter "name=^${2}_"
	docker image ls -q "$2-api"; docker image ls -q "$2-web"
}
# A background job of a non-interactive shell starts with SIGINT ignored, and an ignored signal cannot
# be trapped; this starts the scenario script with SIGINT and SIGTERM at their defaults, as from a terminal.
sigdefault() { exec python3 -c 'import os, signal, sys; signal.signal(signal.SIGINT, signal.SIG_DFL); signal.signal(signal.SIGTERM, signal.SIG_DFL); os.execvp(sys.argv[1], sys.argv[1:])' "$@"; }
# Production-like resources present before this script started; anything new afterwards was left by a run.
sent0=$(docker volume ls -q --filter name=^spj_; docker network ls -q --filter name=^spj_default$; docker ps -aq --filter label=com.docker.compose.project=spj)
sentinels_new() { comm -13 <(sort <<< "$sent0") <(sort < <(docker volume ls -q --filter name=^spj_; docker network ls -q --filter name=^spj_default$; docker ps -aq --filter label=com.docker.compose.project=spj)) | grep -v '^$'; }
# run_case NAME [ENV...] : runs the scenario script with SPJ_TEST_DIR=$W/NAME and inherited settings
# pointing at $W/NAME; prints its exit code (output in $W/NAME.log).
inherit() {
	echo "SPJ_STATE_DIR=$1/state SPJ_VAR=$1/var SPJ_BACKUP_DIR=$1/backups SPJ_SECRETS_DIR=$1/secrets SPJ_CONFIG_DIR=$1/config SPJ_LOG_DIR=$1/log SPJ_ROOT=$1/keep COMPOSE_PROJECT_NAME=spj SPJ_COMPOSE_PROJECT=spj SPJ_IMAGE_PREFIX=spj"
}

for c in normal refusal failure sigterm sigint; do
	want_case "$c" || continue
	D=$W/$c; mkcaller "$D"; snapshot "$D" > "$W/$c.before"
	pfx=spjsafe$(od -An -N3 -tx1 /dev/urandom | tr -d ' \n')
	# shellcheck disable=SC2046 # the inherited settings, word by word on purpose
	set -- env $(inherit "$D") SPJ_TEST_DIR="$D" SPJ_TEST_PREFIX="$pfx" SCENARIOS=none
	case $c in
		normal) "$@" bash "$S" > "$W/$c.log" 2>&1; rc=$? ;;
		refusal)
			blocker=$(docker run -d --label com.docker.compose.project=spj postgres:17-alpine sleep 600)
			"$@" bash "$S" > "$W/$c.log" 2>&1; rc=$?
			docker rm -f "$blocker" >/dev/null 2>&1; blocker= ;;
		failure) "$@" SPJ_TEST_INJECT_FAILURE=1 bash "$S" > "$W/$c.log" 2>&1; rc=$? ;;
		sigterm | sigint)
			# Interrupted after the whole test tree, secrets and sentinels exist (the script pauses there).
			sigdefault "$@" SPJ_TEST_PAUSE_AFTER_SETUP=300 bash "$S" > "$W/$c.log" 2>&1 & pid=$!
			for _ in $(seq "$wait_rounds"); do grep -q 'paused after setup' "$W/$c.log" 2>/dev/null && break; sleep 0.5; done
			if [ $c = sigterm ]; then kill -TERM "$pid"; else kill -INT "$pid"; fi
			# An old script that ignores the signal would run on: give it 120 s, then stop it.
			for _ in $(seq 120); do kill -0 "$pid" 2>/dev/null || break; sleep 1; done
			kill -0 "$pid" 2>/dev/null && { echo "  (still running 120 s after the signal: stopped)"; kill -KILL "$pid"; }
			wait "$pid"; rc=$? ;;
	esac
	snapshot "$D" > "$W/$c.after"
	case $c in
		normal) check "normal completion: exit 0" test "$rc" = 0 ;;
		refusal) check "refusal (running 'spj' container): exit 2 with REFUSED" bash -c "[ $rc = 2 ] && grep -q REFUSED $W/$c.log" ;;
		failure) check "failure part-way: exit 1 after setup" bash -c "[ $rc = 1 ] && grep -q 'injected failure' $W/$c.log" ;;
		sigterm) check "SIGTERM after setup: the run ended through its cleanup (exit 143)" bash -c "[ $rc = 143 ] && grep -q 'paused after setup' $W/$c.log" ;;
		sigint) check "SIGINT after setup: the run ended through its cleanup (exit 130)" bash -c "[ $rc = 130 ] && grep -q 'paused after setup' $W/$c.log" ;;
	esac
	check "  $c: SPJ_TEST_DIR and every sentinel file in it unchanged" bash -c "[ -d $D ] && cmp -s $W/$c.before $W/$c.after"
	check "  $c: the test used its own new folder inside SPJ_TEST_DIR" grep -q "test tree: $D/spj-infra-" "$W/$c.log"
	check "  $c: no test folder and no test Docker resource left" test -z "$(leftovers "$D" "$pfx")"
	cmp -s "$W/$c.before" "$W/$c.after" || { diff "$W/$c.before" "$W/$c.after" | head -n 10; tail -n 15 "$W/$c.log"; }
	l=$(leftovers "$D" "$pfx"); [ -z "$l" ] || echo "  left: $l"
	# The production-like sentinels this run made (if any) must be gone again.
	check "  $c: no production-like sentinel left behind by the run" test -z "$(sentinels_new)"
done

# paused_run NAME: starts the scenario script with a pause after setup; sets pid, D and TT (its test folder).
paused_run() {
	D=$W/$1; mkcaller "$D"; snapshot "$D" > "$W/$1.before"
	pfx=spjsafe$(od -An -N3 -tx1 /dev/urandom | tr -d ' \n')
	sigdefault env SPJ_TEST_DIR="$D" SPJ_TEST_PREFIX="$pfx" SCENARIOS=none SPJ_TEST_PAUSE_AFTER_SETUP=300 bash "$S" > "$W/$1.log" 2>&1 & pid=$!
	for _ in $(seq "$wait_rounds"); do grep -q 'paused after setup' "$W/$1.log" 2>/dev/null && break; sleep 0.5; done
	TT=$(sed -n 's/^test tree: \([^ ]*\) .*/\1/p' "$W/$1.log" | head -n 1)
}
# safe_tt: TT is proven to be the run's own test folder before anything mounts or deletes it
# (Correction Round 8): an empty TT would mount the host's /var, and remove inside the caller's folder.
safe_tt() {
	case "$TT" in "$D"/spj-infra-?*) ;; *) return 1 ;; esac
	case "$TT" in *..* | *" "* | */) return 1 ;; esac
	[ -d "$TT" ] && [ ! -L "$TT" ] && [ -s "$TT/.spj-infra-owned" ]
}
stop_run() { kill -TERM "$pid"; for _ in $(seq 120); do kill -0 "$pid" 2>/dev/null || break; sleep 1; done; kill -0 "$pid" 2>/dev/null && kill -KILL "$pid"; wait "$pid"; }

# Files the containers wrote with another owner (the API user 10001 owns backups): cleanup still removes
# the whole test folder, and nothing of the caller's.
if ! want_case foreign; then :
elif [ "$(id -u)" != 0 ]; then
	paused_run foreign
	check "the scenario run's own test folder is identified before anything is mounted" safe_tt
	safe_tt && docker run --rm --user 0 -v "$TT/var:/v" postgres:17-alpine sh -c 'mkdir -p /v/backups/meta && echo dump > /v/backups/spj-x.dump && echo sum > /v/backups/meta/spj-x.dump.sha256 && chown -R 10001:10001 /v/backups && chmod 700 /v/backups/meta' >/dev/null 2>&1
	foreign_owned=$(find "$TT" ! -user "$(id -u)" 2>/dev/null | wc -l)
	stop_run; snapshot "$D" > "$W/foreign.after"
	check "files owned by another user (as the API container writes backups) were in the test folder" test "$foreign_owned" -gt 0
	check "  foreign-owned files: the whole test folder is removed" bash -c "[ ! -e '$TT' ] && [ -z \"\$(ls -d $D/spj-infra-* 2>/dev/null)\" ]"
	check "  foreign-owned files: SPJ_TEST_DIR and its sentinel files unchanged" cmp -s "$W/foreign.before" "$W/foreign.after"
	if [ -e "$TT" ] && safe_tt; then echo "  left: $TT"; docker run --rm --user 0 -v "$D:/d" postgres:17-alpine sh -c "rm -rf /d/$(basename "$TT")" >/dev/null 2>&1; fi
else
	echo "SKIP: foreign-owned files (running as root, which can delete anything)"
fi

# Docker ownership: a production-like resource the run made, then taken over by someone else (same
# name, another object) before cleanup, is not the run's any more: cleanup leaves it alone.
if ! want_case takeover; then :
elif docker container inspect spj-db-1 >/dev/null 2>&1 || docker volume inspect spj_pgdata >/dev/null 2>&1 || docker network inspect spj_default >/dev/null 2>&1; then
	echo "SKIP: takeover (a production-like spj-db-1, spj_pgdata or spj_default exists here already, so the run makes no container)"
else
	# The image part only where no spj-api:latest exists: the test never moves a real tag.
	img_test=; docker image inspect spj-api:latest >/dev/null 2>&1 || img_test=yes
	paused_run takeover
	made=$(docker container inspect -f '{{.Id}}' spj-db-1 2>/dev/null)
	docker rm -f spj-db-1 >/dev/null 2>&1
	other_c=$(docker create --name spj-db-1 --label com.docker.compose.project=spj --label com.docker.compose.service=db postgres:17-alpine sleep 1d)
	other_i=; [ -z "$img_test" ] || other_i=$(printf 'FROM postgres:17-alpine\nLABEL org.spj-group-duet.safety-test=takeover\n' | docker build -q -t spj-api:latest - 2>/dev/null)
	stop_run
	check "the run had made the production-like sentinel container" test -n "$made"
	check "  container taken over by another project before cleanup: left alone" bash -c "[ \"\$(docker container inspect -f '{{.Id}}' spj-db-1 2>/dev/null)\" = '$other_c' ]"
	if [ -n "$img_test" ]; then
		check "  an image tagged spj-api:latest by someone else during the run: left alone" bash -c "[ \"\$(docker image inspect -f '{{.Id}}' spj-api:latest 2>/dev/null)\" = '$other_i' ]"
	fi
	check "  the sentinels still its own are removed (volume, network)" bash -c "! docker volume inspect spj_pgdata >/dev/null 2>&1 && ! docker network inspect spj_default >/dev/null 2>&1"
	# Only what this test itself made (none of these existed before it began).
	docker rm -f "$other_c" >/dev/null 2>&1
	[ -z "$other_i" ] || docker image rm "$other_i" >/dev/null 2>&1 || docker image rm spj-api:latest >/dev/null 2>&1
	docker volume rm spj_pgdata >/dev/null 2>&1; docker network rm spj_default >/dev/null 2>&1
fi

# The script refuses a SPJ_TEST_DIR that does not exist (it never creates or adopts one).
if want_case missing; then
	SPJ_TEST_DIR="$W/missing" SPJ_TEST_PREFIX=spjsafemissing SCENARIOS=none timeout 300 bash "$S" >/dev/null 2>&1; rc=$?
	check "a missing SPJ_TEST_DIR is refused, not created" bash -c "[ $rc = 2 ] && [ ! -e $W/missing ]"
fi

echo
echo "== scenario safety tests: $pass passed, $failn failed"
[ "$failn" = 0 ]
