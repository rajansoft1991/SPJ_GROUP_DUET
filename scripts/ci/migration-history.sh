#!/usr/bin/env bash
# Propose-only check for Group 02.4. A migration that already exists on the base branch must keep
# the same bytes. New migrations may be added. This script does not rewrite history and is not
# wired into CI: PR #45 also changes .github/workflows/ci.yml, so the workflow step needs that
# coordination before it is added.
#
# Usage: scripts/ci/migration-history.sh [base-ref]
# Default base-ref is origin/main.
set -euo pipefail

base=${1:-origin/main}
root=$(git rev-parse --show-toplevel)
cd "$root"

if ! git rev-parse --verify "$base" >/dev/null 2>&1; then
  echo "base ref $base is missing" >&2
  exit 2
fi

changed=0
while IFS= read -r file; do
  [ -n "$file" ] || continue
  if git cat-file -e "$base:$file" 2>/dev/null; then
    if ! git diff --quiet "$base" -- "$file"; then
      echo "historical migration changed: $file"
      changed=1
    fi
  fi
done < <(git ls-files 'backend/internal/db/migrations/*.sql')

if [ "$changed" -ne 0 ]; then
  echo "A migration already on $base was edited. Add a new migration instead."
  exit 1
fi
echo "migration history matches $base"
