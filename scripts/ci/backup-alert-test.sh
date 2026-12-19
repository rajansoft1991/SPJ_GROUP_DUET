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
printf '%s' "${WRITER:-fixture}" > "$3"
if [ "$CASE" = dump ]; then printf 'private-stderr' >&2; exit 1; fi
if [ "$CASE" = interrupt ]; then
  printf '%s' "$$" > child.pid
  printf '%s' "$3" > active.part
  # Signal only the parent. It must stop and reap the dump before exiting.
  kill -s "$SIGNAL" "$PPID"
  exec /bin/sleep 30
fi
# Both writers must finish writing before either one can publish.
if [ "$CASE" = overlap ]; then
  printf '%s' "$3" > "$WRITER.ready"
  tries=0
  until [ -s manual.ready ] && [ -s scheduled.ready ]; do
    tries=$((tries+1))
    [ "$tries" -lt 200 ] || exit 2
    /bin/sleep 0.02
  done
fi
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
  *.part.*) [ "$CASE" != ownership ] ;;
  *) [ "$CASE" != directory ] ;;
esac
SH
printf '#!/bin/sh\nexit 7\n' > bin/sleep
printf '#!/bin/sh\n[ "$CASE" != retention ]\n' > bin/find
cat > bin/ln <<'SH'
#!/bin/sh
[ "$CASE" != publish ] || exit 1
/bin/ln "$@" || exit 1
if [ "$CASE" = linked ]; then kill -TERM "$PPID"; fi
SH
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
    if compgen -G 'backups/.spj-*.part.*' >/dev/null; then exit 1; fi
    if [[ $CASE == dump ]]; then
      grep -q '^time=.* msg=backup_failed ' err
    fi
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

# Keep the prior same-minute files. A new race starts with an empty backup directory.
mv backups prior
mkdir backups
export CASE=overlap
WRITER=scheduled sh job.sh >scheduled.out 2>scheduled.err &
scheduled=$!
WRITER=manual sh job.sh now >manual.out 2>manual.err &
manual=$!
rc=0
wait "$scheduled" || rc=$?
wait "$manual"
[[ $rc == 7 && ! -s manual.err && ! -s scheduled.err ]]
[[ $(cat manual.ready) != "$(cat scheduled.ready)" ]]
shopt -s nullglob
files=(backups/spj-2026-12-18_02-30*.dump)
[[ ${#files[@]} == 2 && -s backups/spj-2026-12-18_02-30.dump ]]
[[ $(printf '%s\n' "$(cat "${files[0]}")" "$(cat "${files[1]}")" | sort) == $'manual\nscheduled' ]]
# A third immediate manual backup cannot replace either complete file.
sha256sum "${files[@]}" > before
CASE=ok WRITER=third sh job.sh now >third.out 2>third.err
sha256sum --check before
files=(backups/spj-2026-12-18_02-30*.dump)
[[ ${#files[@]} == 3 && ! -s third.err ]]
if compgen -G 'backups/.spj-*.part.*' >/dev/null; then exit 1; fi
echo "F31 concurrent and repeated backup publication passed"

# Keep another writer's part and the three completed archives intact on interruption.
foreign=backups/.spj-2026-12-18_02-30.part.OTHER1
printf 'other writer' > "$foreign"
sha256sum "$foreign" "${files[@]}" > protected
for source in scheduled manual; do
  args=()
  if [[ $source == manual ]]; then args=(now); fi
  for SIGNAL in TERM HUP INT; do
    case "$SIGNAL" in TERM) want=143 ;; HUP) want=129 ;; INT) want=130 ;; esac
    rc=0
    CASE=interrupt SIGNAL="$SIGNAL" timeout -k 2s 8s sh job.sh "${args[@]}" >out 2>err || rc=$?
    [[ $rc == "$want" && ! -e "$(cat active.part)" ]]
    if kill -0 "$(cat child.pid)" 2>/dev/null; then exit 1; fi
    "$api" -support <err >bundle 2>receiver
    cmp bundle receiver
    [[ $(wc -l < receiver) == 1 ]]
    grep -Fq '"kind":"backup_failed"' receiver
    grep -Fq "\"source\":\"$source\"" receiver
    grep -Fq '"stage":"dump"' receiver
    sha256sum --check --quiet protected
    parts=(backups/.spj-*.part.*)
    complete=(backups/*.dump)
    [[ ${#parts[@]} == 1 && ${#complete[@]} == 3 ]]
  done
done

# A signal just after ln must remove only the temporary link.
rc=0
CASE=linked WRITER=published timeout -k 2s 8s sh job.sh now >out 2>err || rc=$?
[[ $rc == 143 ]]
sha256sum --check --quiet protected
parts=(backups/.spj-*.part.*)
complete=(backups/*.dump)
[[ ${#parts[@]} == 1 && ${#complete[@]} == 4 ]]
[[ $(grep -lx published "${complete[@]}" | wc -l) == 1 ]]
echo "F31 signal cleanup, child exit and archive isolation passed"
