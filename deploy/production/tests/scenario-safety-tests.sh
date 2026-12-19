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
# Usage: deploy/production/tests/scenario-safety-tests.sh   (SCENARIO_SCRIPT=FILE tests another copy)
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
			for _ in $(seq 240); do grep -q 'paused after setup' "$W/$c.log" 2>/dev/null && break; sleep 0.5; done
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

# The script refuses a SPJ_TEST_DIR that does not exist (it never creates or adopts one).
SPJ_TEST_DIR="$W/missing" SPJ_TEST_PREFIX=spjsafemissing SCENARIOS=none timeout 300 bash "$S" >/dev/null 2>&1; rc=$?
check "a missing SPJ_TEST_DIR is refused, not created" bash -c "[ $rc = 2 ] && [ ! -e $W/missing ]"

echo
echo "== scenario safety tests: $pass passed, $failn failed"
[ "$failn" = 0 ]
