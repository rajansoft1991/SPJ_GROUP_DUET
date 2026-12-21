#!/usr/bin/env bash
# A migration that already exists on the base branch must keep the same path, type and bytes.
# New migrations may be added. This script does not rewrite history and is not wired into CI:
# PR #45 also changes .github/workflows/ci.yml, so the workflow step needs that coordination.
#
# The check walks every migration path on the base, not the paths that still exist on the
# candidate. A committed deletion or rename therefore fails. Missing or unreadable refs, and
# any Git error, fail closed.
#
# Usage: scripts/ci/migration-history.sh [base-ref]
# Default base-ref is origin/main.
set -euo pipefail

base=${1:-origin/main}
if ! root=$(git rev-parse --show-toplevel); then
  echo "not a git checkout" >&2
  exit 2
fi
cd "$root"

if ! git rev-parse --verify --quiet "$base^{commit}" >/dev/null; then
  echo "base ref $base is missing or unreadable" >&2
  exit 2
fi

if ! base_list=$(git ls-tree -r --name-only "$base" -- backend/internal/db/migrations); then
  echo "cannot list migrations on $base" >&2
  exit 2
fi

changed=0
while IFS= read -r file; do
  [ -n "$file" ] || continue
  case "$file" in
    *.sql) ;;
    *) continue ;;
  esac

  if ! base_entry=$(git ls-tree "$base" -- "$file"); then
    echo "cannot read $file on $base" >&2
    exit 2
  fi
  base_mode=${base_entry%% *}
  if [ "$base_mode" != "100644" ] && [ "$base_mode" != "100755" ]; then
    echo "historical migration is not a regular file on $base: $file"
    changed=1
    continue
  fi

  if [ ! -e "$file" ] && [ ! -L "$file" ]; then
    echo "historical migration missing: $file"
    changed=1
    continue
  fi
  if [ -L "$file" ] || [ ! -f "$file" ]; then
    echo "historical migration type changed: $file"
    changed=1
    continue
  fi
  if [ ! -r "$file" ]; then
    echo "historical migration unreadable: $file" >&2
    exit 2
  fi
  if ! git ls-files --error-unmatch -- "$file" >/dev/null 2>&1; then
    echo "historical migration missing: $file"
    changed=1
    continue
  fi
  if ! git diff --no-renames --quiet "$base" -- "$file"; then
    echo "historical migration changed: $file"
    changed=1
  fi
done <<< "$base_list"

if [ "$changed" -ne 0 ]; then
  echo "A migration already on $base was edited, removed, renamed or replaced. Add a new migration instead."
  exit 1
fi
echo "migration history matches $base"
