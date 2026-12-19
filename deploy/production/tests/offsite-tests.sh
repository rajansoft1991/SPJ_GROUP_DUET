#!/usr/bin/env bash
# Tests for deploy/production/offsite-backup.sh (INFRA-01, Correction Round 5) with stand-in age and
# rclone commands (a local folder as the remote). No Docker, no network, no real key.
#   every unsent pre-deploy backup is sent (not only the newest five), a second run sends nothing,
#   a failed encryption or upload is retried on the next run without stopping the others, and the
#   sent list keeps every name still on disk.
# Usage: deploy/production/tests/offsite-tests.sh   (OFFSITE_SCRIPT=... to test another copy)
set -uo pipefail
repo=$(git rev-parse --show-toplevel)
script=${OFFSITE_SCRIPT:-$repo/deploy/production/offsite-backup.sh}
T=$(mktemp -d)
trap 'rm -rf "$T"' EXIT
pass=0 failn=0
ok() { pass=$((pass + 1)); echo "PASS: $1"; }
bad() { failn=$((failn + 1)); echo "FAIL: $1"; }
check() { local _cn=$1; shift; if "$@"; then ok "$_cn"; else bad "$_cn"; fi; }

mkdir -p "$T/bin" "$T/var/backups/plain" "$T/var/config" "$T/var/state" "$T/remote"
cat > "$T/bin/age" <<'SH'
#!/bin/sh
# stand-in: age -r RECIPIENT -o OUT IN
out= in=
while [ $# -gt 0 ]; do case "$1" in -r) shift ;; -o) out=$2; shift ;; *) in=$1 ;; esac; shift; done
case " ${FAIL_AGE:-} " in *" $(basename "$in") "*) echo "age: failed" >&2; exit 1 ;; esac
{ echo "AGE-STANDIN"; cat "$in"; } > "$out"
SH
cat > "$T/bin/rclone" <<'SH'
#!/bin/sh
# stand-in: copyto --immutable SRC REMOTE:PATH/NAME | size --json REMOTE:PATH/NAME | delete ...
R=$REMOTE_DIR
case "$1" in
copyto) src=$3 n=$(basename "$4")
	case " ${FAIL_UPLOAD:-} " in *" ${n%.age} "*) echo "rclone: upload failed" >&2; exit 1 ;; esac
	[ ! -e "$R/$n" ] || { echo "rclone: exists (immutable)" >&2; exit 1; }
	cp "$src" "$R/$n" ;;
size) n=$(basename "$3"); [ -e "$R/$n" ] || exit 1; printf '{"count":1,"bytes":%s}\n' "$(stat -c %s "$R/$n")" ;;
delete) exit 0 ;;
*) exit 2 ;;
esac
SH
chmod +x "$T/bin/age" "$T/bin/rclone"
printf 'OFFSITE_AGE_RECIPIENT=age1standin\nOFFSITE_REMOTE=standin:spj\n' > "$T/var/config/offsite.env"
B=$T/var/backups
mk() { echo "dump $1" > "$B/$1"; touch -d "$2" "$B/$1"; }
for i in 1 2 3 4 5 6; do mk "spj-predeploy-2026-12-0${i}_100000-aaaaaaaaaaa$i.dump" "2026-12-0$i 10:00"; done
mk spj-2026-12-07_023000.dump "2026-12-07 02:30"; echo plain > "$B/plain/spj-2026-12-07_023000.sql.gz"
run() { PATH="$T/bin:$PATH" REMOTE_DIR=$T/remote SPJ_VAR=$T/var sh "$script" > "$T/out" 2>&1; echo $?; }
sent() { ls "$T/remote" | wc -l; }

rc=$(run)
check "run 1: all six pre-deploy backups, the daily and the plain dump are sent (8 files), exit 0" bash -c "[ $rc = 0 ] && [ $(sent) = 8 ]"
rc=$(run)
check "run 2: nothing new, nothing sent again, exit 0" bash -c "[ $rc = 0 ] && [ $(sent) = 8 ] && ! grep -q '^.* sent ' $T/out"
mk spj-predeploy-2026-12-08_100000-bbbbbbbbbbb7.dump "2026-12-08 10:00"
mk spj-predeploy-2026-12-08_110000-bbbbbbbbbbb8.dump "2026-12-08 11:00"
rc=$(FAIL_UPLOAD=spj-predeploy-2026-12-08_100000-bbbbbbbbbbb7.dump run)
check "a failed upload: exit 1, the other new backup still sent, the failed one not marked sent" \
	bash -c "[ $rc = 1 ] && [ -e $T/remote/spj-predeploy-2026-12-08_110000-bbbbbbbbbbb8.dump.age ] && ! grep -qx spj-predeploy-2026-12-08_100000-bbbbbbbbbbb7.dump $T/var/state/offsite-sent"
rc=$(run)
check "  the next run retries and sends it" bash -c "[ $rc = 0 ] && [ -e $T/remote/spj-predeploy-2026-12-08_100000-bbbbbbbbbbb7.dump.age ]"
mk spj-predeploy-2026-12-09_100000-ccccccccccc9.dump "2026-12-09 10:00"
mk spj-predeploy-2026-12-09_110000-cccccccccc10.dump "2026-12-09 11:00"
# Both orders: whichever is processed first fails, the other must still be sent.
for failing in spj-predeploy-2026-12-09_100000-ccccccccccc9.dump spj-predeploy-2026-12-09_110000-cccccccccc10.dump; do
	other=spj-predeploy-2026-12-09_100000-ccccccccccc9.dump; [ "$failing" = "$other" ] && other=spj-predeploy-2026-12-09_110000-cccccccccc10.dump
	rm -f "$T/remote/$failing.age" "$T/remote/$other.age"; sed -i '/cccccc/d' "$T/var/state/offsite-sent" 2>/dev/null
	rc=$(FAIL_AGE=$failing run)
	check "a failed encryption ($failing): exit 1, the other backup is still sent" bash -c "[ $rc = 1 ] && [ -e $T/remote/$other.age ] && [ ! -e $T/remote/$failing.age ]"
	rc=$(run)
	check "  the next run retries and sends it" bash -c "[ $rc = 0 ] && [ -e $T/remote/$failing.age ]"
done
check "the oldest pre-deploy backup is in the sent list" grep -q aaaaaaaaaaa1 "$T/var/state/offsite-sent"
rm -f "$B/spj-predeploy-2026-12-01_100000-aaaaaaaaaaa1.dump"
rc=$(run)
check "the sent list drops names no longer on disk and keeps the others" \
	bash -c "[ $rc = 0 ] && ! grep -q aaaaaaaaaaa1 $T/var/state/offsite-sent && grep -q aaaaaaaaaaa2 $T/var/state/offsite-sent"
echo
echo "== offsite tests: $pass passed, $failn failed"
[ "$failn" = 0 ]
