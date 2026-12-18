#!/usr/bin/env bash
# Exercise the scheduler and manual path with fixture tools and an isolated output directory.
set -euo pipefail
api=$1
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
sed 's|/backups|./backups|g' deploy/backup.sh > "$tmp/job.sh"
cd "$tmp"
mkdir backups bin
export PATH="$PWD/bin:$PATH" BACKUP_TIME=02:30
cat > bin/pg_dump <<'SH'
#!/bin/sh
printf 'fixture' > "$3"
if [ "$CASE" = dump ]; then echo "private-stderr" >&2; exit 1; fi
SH
cat > bin/date <<'SH'
#!/bin/sh
case "$1" in
  -u) echo 2026-12-18T09:20:00Z ;;
  +%H:%M) echo 02:30 ;;
  *) echo 2026-12-18_02-30 ;;
esac
SH
cat > bin/chown <<'SH'
#!/bin/sh
case "$2" in
  *.part) [ "$CASE" != ownership ] ;;
  *) [ "$CASE" != directory ] ;;
esac
SH
printf '#!/bin/sh\nexit 7\n' > bin/sleep
printf '#!/bin/sh\n[ "$CASE" != retention ]\n' > bin/find
printf '#!/bin/sh\n[ "$CASE" != publish ] && exec /bin/mv "$@"\n' > bin/mv
chmod +x bin/*
for source in scheduled manual; do
  args=()
  if [[ $source == manual ]]; then args=(now); fi
  for CASE in directory dump ownership publish retention ok; do
    export CASE
    rc=0
    sh job.sh "${args[@]}" >out 2>err || rc=$?
    if [[ $source == scheduled && $CASE != directory ]]; then
      [[ $rc == 7 ]] # reached sleep after the attempt, stop after this cycle
    elif [[ $CASE == ok ]]; then
      [[ $rc == 0 ]]
    else
      [[ $rc == 1 ]]
    fi
    [[ ! -e backups/spj-2026-12-18_02-30.dump.part ]]
    if [[ $CASE == ok ]]; then
      [[ ! -s err && -s backups/spj-2026-12-18_02-30.dump ]]
      grep -q 'backup written' out
      continue
    fi
    "$api" -support <err >bundle 2>receiver
    cmp bundle receiver
    [[ $(wc -l < receiver) == 1 ]]
    grep -Fq '"kind":"backup_failed"' receiver
    grep -Fq "\"source\":\"$source\"" receiver
    grep -Fq "\"stage\":\"$CASE\"" receiver
    if grep -q private receiver; then exit 1; fi
  done
done
echo "F31 scheduled and manual backup alerts passed"
