#!/usr/bin/env bash
# Repeatable checks for scripts/ci/migration-history.sh. Uses a throwaway git repository.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
script="$here/migration-history.sh"
fail=0

pass() { echo "PASS $1"; }
bad() { echo "FAIL $1"; fail=1; }

repo=$(mktemp -d)
trap 'rm -rf "$repo"' EXIT
cd "$repo"
git init -q
git config user.email test@example.com
git config user.name test
mkdir -p backend/internal/db/migrations
printf '%s\n' '-- base' > backend/internal/db/migrations/00001_a.sql
git add .
git commit -qm base
base=$(git rev-parse HEAD)

expect_ok() {
  local name=$1
  if "$script" "$base" >/tmp/mig-hist.out 2>/tmp/mig-hist.err; then
    pass "$name"
  else
    bad "$name"
    cat /tmp/mig-hist.out /tmp/mig-hist.err
  fi
}

expect_fail() {
  local name=$1
  local want=$2
  set +e
  "$script" "$base" >/tmp/mig-hist.out 2>/tmp/mig-hist.err
  local code=$?
  set -e
  if [ "$code" -eq "$want" ]; then
    pass "$name"
  else
    bad "$name (exit $code, want $want)"
    cat /tmp/mig-hist.out /tmp/mig-hist.err
  fi
}

expect_ok unchanged

printf '%s\n' '-- added' > backend/internal/db/migrations/00002_b.sql
git add backend/internal/db/migrations/00002_b.sql
git commit -qm addition
expect_ok addition

printf '%s\n' '-- edited' > backend/internal/db/migrations/00001_a.sql
git add backend/internal/db/migrations/00001_a.sql
git commit -qm edit
expect_fail edit 1

git checkout -q "$base"
git rm -q backend/internal/db/migrations/00001_a.sql
git commit -qm deletion
expect_fail deletion 1

git checkout -q "$base"
git mv backend/internal/db/migrations/00001_a.sql backend/internal/db/migrations/00001_renamed.sql
git commit -qm rename
expect_fail rename 1

git checkout -q "$base"
rm backend/internal/db/migrations/00001_a.sql
ln -s /dev/null backend/internal/db/migrations/00001_a.sql
git add backend/internal/db/migrations/00001_a.sql
git commit -qm typechange
expect_fail type-change 1

git checkout -q "$base"
set +e
"$script" refs/heads/does-not-exist >/tmp/mig-hist.out 2>/tmp/mig-hist.err
code=$?
set -e
if [ "$code" -eq 2 ]; then pass missing-ref; else bad "missing-ref (exit $code)"; fi

outside=$(mktemp -d)
set +e
(cd "$outside" && "$script" "$base") >/tmp/mig-hist.out 2>/tmp/mig-hist.err
code=$?
set -e
rm -rf "$outside"
if [ "$code" -eq 2 ]; then pass git-error; else bad "git-error (exit $code)"; fi

if [ "$fail" -ne 0 ]; then
  echo "migration history tests failed"
  exit 1
fi
echo "migration history tests passed"
