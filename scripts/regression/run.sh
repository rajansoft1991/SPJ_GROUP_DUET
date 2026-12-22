#!/usr/bin/env bash
# F07 regression runner: one test binary, built from the candidate, run against several API builds.
#
#   baseline-clean            PR #40 merged main (b0bbb38) on an empty database
#   baseline-upgrade          b0bbb38 on a database seeded by the release before it (b1378c6)
#   candidate-clean           the checked-out candidate on an empty database
#   candidate-upgrade         the candidate on a database seeded by the pre-B02 baseline (b0bbb38)
#   candidate-upgrade-older   the candidate on a database seeded by an older release (41ac3c5, PR #27)
#   candidate-roles-clean     candidate-clean with separate owner, runtime and maintenance logins (F10)
#   candidate-roles-upgrade   candidate-upgrade with separate logins made after the baseline seeded it
#
# A separate comparison against PR #41 merged main (B03), run only when named, never part of the seven:
#   main41-clean              PR #41 merged main (0fd5b14) on an empty database
#   main41-upgrade            0fd5b14 on a database seeded by the pre-B02 baseline (b0bbb38)
#   candidate-upgrade-main41  the candidate on a database seeded by 0fd5b14 (the next real upgrade)
# summarize.py --main41 compares main41-clean with candidate-clean and main41-upgrade with
# candidate-upgrade-main41. The historical baselines above are unchanged.
# The same comparison against PR #42 merged main (B03, the pre-B04 main), also only when named:
#   main42-clean, main42-upgrade (seeded by b0bbb38), candidate-upgrade-main42 (seeded by 7a8b44a);
# summarize.py --main42 compares them the same way.
#
# Every run creates and drops its own *_test database through REGRESSION_DATABASE_URL, which must
# name a disposable server (the testdb guard refuses anything else). Nothing here touches a real
# database, Docker or the network beyond git objects that are already fetched.
#
# Usage: scripts/regression/run.sh OUT_DIR [run ...]     (no run names = all seven)
# Needs: REGRESSION_DATABASE_URL; optional SPJ_PG_BIN (pg_dump/pg_restore directory).
set -euo pipefail

OUT=${1:?usage: run.sh OUT_DIR [run ...]}
shift || true
RUNS=("$@")
[ ${#RUNS[@]} -eq 0 ] && RUNS=(baseline-clean baseline-upgrade candidate-clean candidate-upgrade candidate-upgrade-older \
  candidate-roles-clean candidate-roles-upgrade)
: "${REGRESSION_DATABASE_URL:?REGRESSION_DATABASE_URL must name a disposable test server}"

BASELINE=b0bbb3862084b7b5503113d5cbd46477f47ca247   # PR #40 merged main, the pre-B02 baseline
PREVIOUS=b1378c6                                    # the release before the baseline (PR #39)
OLDER=41ac3c5                                       # PR #27, first release with its own database
MAIN41=0fd5b14fff470bf1f7a7c96e55ee0c2fd652e22a     # PR #41 merged main (B02), for the separate B03 comparison
MAIN42=7a8b44a8b447589b87a72dcc054fb8eb9872a51d     # PR #42 merged main (B03), the pre-B04 comparison

ROOT=$(git rev-parse --show-toplevel)
mkdir -p "$OUT"
OUT=$(cd "$OUT" && pwd)
WORK=$(mktemp -d "${TMPDIR:-/tmp}/spj-regression-XXXXXX")
TREES=()
cleanup() {
  for t in "${TREES[@]}"; do git -C "$ROOT" worktree remove --force "$t" >/dev/null 2>&1 || true; done
  rm -rf "$WORK"
}
trap cleanup EXIT

# build NAME REF -> $WORK/bin/api-NAME and SRC[NAME] (REF "candidate" = the working tree).
declare -A SRC
build() {
  local name=$1 ref=$2 src
  if [ "$ref" = candidate ]; then
    src=$ROOT
  else
    src=$WORK/src/$name
    git -C "$ROOT" worktree add --quiet --detach "$src" "$ref"
    TREES+=("$src")
  fi
  (cd "$src/backend" && go build -o "$WORK/bin/api-$name" ./cmd/api)
  SRC[$name]=$src
}

mkdir -p "$WORK/bin" "$WORK/src"
build candidate candidate
need() { [ -n "${SRC[$1]:-}" ] || build "$1" "$2"; }

(cd "$ROOT/backend" && go test -c -o "$WORK/bin/regression.test" ./internal/regression)

{
  echo "candidate=$(git -C "$ROOT" rev-parse HEAD)"
  # On a pull request CI checks out a merge of the branch into main; this names the branch head too.
  [ -n "${SPJ_CANDIDATE_HEAD:-}" ] && echo "candidateHead=$SPJ_CANDIDATE_HEAD"
  echo "baseline=$BASELINE"
  echo "previous=$(git -C "$ROOT" rev-parse "$PREVIOUS")"
  echo "older=$(git -C "$ROOT" rev-parse "$OLDER")"
  echo "main41=$MAIN41"
  echo "main42=$MAIN42"
  echo "go=$(go env GOVERSION)"
  echo "postgres=$(psql "$REGRESSION_DATABASE_URL" -Atc 'show server_version' 2>/dev/null || echo unknown)"
  echo "date=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
} > "$OUT/targets.txt"

status=0
for run in "${RUNS[@]}"; do
  roles=; prevrel=; role=candidate
  case $run in
    baseline-clean)          need baseline "$BASELINE"; api=baseline;  mode=clean;   prev=; role=baseline ;;
    baseline-upgrade)        need baseline "$BASELINE"; need previous "$PREVIOUS"; api=baseline; mode=upgrade; prev=previous; role=baseline ;;
    candidate-clean)         api=candidate; mode=clean;   prev= ;;
    candidate-upgrade)       need baseline "$BASELINE"; api=candidate; mode=upgrade; prev=baseline ;;
    candidate-upgrade-older) need older "$OLDER";       api=candidate; mode=upgrade; prev=older ;;
    candidate-roles-clean)   api=candidate; mode=clean;   prev=; roles=1 ;;
    candidate-roles-upgrade) need baseline "$BASELINE"; api=candidate; mode=upgrade; prev=baseline; roles=1 ;;
    main41-clean)            need main41 "$MAIN41";     api=main41;    mode=clean;   prev=; role=baseline ;;
    main41-upgrade)          need main41 "$MAIN41"; need baseline "$BASELINE"; api=main41; mode=upgrade; prev=baseline; role=baseline ;;
    candidate-upgrade-main41) need main41 "$MAIN41";    api=candidate; mode=upgrade; prev=main41; prevrel=1 ;;
    main42-clean)            need main42 "$MAIN42";     api=main42;    mode=clean;   prev=; role=baseline ;;
    main42-upgrade)          need main42 "$MAIN42"; need baseline "$BASELINE"; api=main42; mode=upgrade; prev=baseline; role=baseline ;;
    candidate-upgrade-main42) need main42 "$MAIN42";    api=candidate; mode=upgrade; prev=main42; prevrel=1 ;;
    *) echo "unknown run: $run" >&2; exit 2 ;;
  esac
  echo "== $run"
  # The test binary runs from an empty directory, so it reads repository files only through SPJ_REGRESSION_SRC.
  mkdir -p "$WORK/run/$run"
  if ! (cd "$WORK/run/$run" && \
        SPJ_REQUIRE_DB_TESTS=1 SPJ_REGRESSION_MODE=$mode SPJ_REGRESSION_ROLES=$roles SPJ_REGRESSION_PREVIOUS_RELEASE=$prevrel SPJ_REGRESSION_API="$WORK/bin/api-$api" SPJ_REGRESSION_API_ROLE=$role \
        SPJ_REGRESSION_PREVIOUS_API="${prev:+$WORK/bin/api-$prev}" SPJ_REGRESSION_SRC="${SRC[$api]}" \
        go tool test2json -t -p regression "$WORK/bin/regression.test" -test.v -test.count=1 -test.timeout=20m \
        > "$OUT/$run.json"); then
    status=1
  fi
done
exit $status
