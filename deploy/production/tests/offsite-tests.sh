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

mkdir -p "$T/bin" "$T/var/backups/plain" "$T/var/backups/meta" "$T/var/config" "$T/var/state" "$T/remote"
cat > "$T/bin/age" <<'SH'
#!/bin/sh
# stand-in: age -r RECIPIENT -o OUT IN
out= in=
while [ $# -gt 0 ]; do case "$1" in -r) shift ;; -o) out=$2; shift ;; *) in=$1 ;; esac; shift; done
case " ${FAIL_AGE:-} " in *" $(basename "$in") "*) echo "age: failed" >&2; exit 1 ;; esac
{ echo "AGE-STANDIN"; cat "$in"; } > "$out"
SH
cat > "$T/bin/rclone" <<'SH'
#!/bin/bash
# stand-in rclone on a local folder: copyto --immutable SRC R/NAME | size --json R/NAME |
# lsf --files-only --max-depth 1 R | deletefile R/NAME | delete --min-age Nd --max-depth 1 --filter-from F R
# Faults: UNAVAILABLE (every call fails), FAIL_UPLOAD names (nothing copied, exit 1), PARTIAL_UPLOAD
# names (half copied, exit 1: an interrupted upload), AMBIGUOUS_UPLOAD names (all copied, exit 1),
# BAD_VERIFY names (half copied, exit 0).
R=$REMOTE_DIR
[ -z "${UNAVAILABLE:-}" ] || { echo "rclone: remote unavailable" >&2; exit 1; }
infault() { case " ${2:-} " in *" $1 "*) return 0 ;; esac; return 1; }
case "$1" in
copyto) src=$3 n=$(basename "$4") b=${n%.age}
	[ ! -e "$R/$n" ] || { echo "rclone: exists (immutable)" >&2; exit 1; }
	if infault "$b" "${FAIL_UPLOAD:-}"; then echo "rclone: upload failed" >&2; exit 1; fi
	if infault "$b" "${PARTIAL_UPLOAD:-}"; then head -c $(( $(stat -c %s "$src") / 2 )) "$src" > "$R/$n"; exit 1; fi
	if infault "$b" "${BAD_VERIFY:-}"; then head -c $(( $(stat -c %s "$src") / 2 )) "$src" > "$R/$n"; exit 0; fi
	cp "$src" "$R/$n"
	if infault "$b" "${AMBIGUOUS_UPLOAD:-}"; then echo "rclone: timeout" >&2; exit 1; fi ;;
size) n=$(basename "$3"); [ -e "$R/$n" ] || exit 1; printf '{"count":1,"bytes":%s}\n' "$(stat -c %s "$R/$n")" ;;
lsf) for f in "$R"/*; do [ -f "$f" ] && basename "$f"; done; exit 0 ;;
deletefile) rm -f "$R/$(basename "$2")" ;;
delete) shift; age= rules=
	while [ $# -gt 0 ]; do case "$1" in --min-age) age=${2%d}; shift ;; --filter-from) rules=$2; shift ;; --max-depth) shift ;; *) ;; esac; shift; done
	[ -n "$rules" ] && [ -n "$age" ] || { echo "stand-in: delete needs --min-age and --filter-from" >&2; exit 2; }
	for f in "$R"/*; do
		[ -f "$f" ] || continue; n=$(basename "$f"); verdict=-
		while read -r sign pat; do
			# shellcheck disable=SC2053
			if [[ "$n" == $pat ]]; then verdict=$sign; break; fi
		done < "$rules"
		[ "$verdict" = + ] || continue
		[ -n "$(find "$f" -mtime +"$age")" ] && rm -f "$f"
	done ;;
*) exit 2 ;;
esac
SH
chmod +x "$T/bin/age" "$T/bin/rclone"
printf 'OFFSITE_AGE_RECIPIENT=age1standin\nOFFSITE_REMOTE=standin:spj\n' > "$T/var/config/offsite.env"
B=$T/var/backups
# Each file gets its checksum in meta/ as backup.sh writes it.
sum() { (cd "$(dirname "$1")" && sha256sum "$(basename "$1")") > "$B/meta/$(basename "$1").sha256"; }
mk() { echo "dump $1" > "$B/$1"; touch -d "$2" "$B/$1"; sum "$B/$1"; }
for i in 1 2 3 4 5 6; do mk "spj-predeploy-2026-12-0${i}_100000-aaaaaaaaaaa$i.dump" "2026-12-0$i 10:00"; done
# The daily dump is recent (a cycle without one from the last 26 hours never prunes).
mk spj-2026-12-07_023000.dump "now"; echo plain > "$B/plain/spj-2026-12-07_023000.sql.gz"; sum "$B/plain/spj-2026-12-07_023000.sql.gz"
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
# Correction Round 8: a file that does not match its checksum (changed or cut after it was written)
# or has none is never sent, and is retried next run.
mk spj-predeploy-2026-12-10_100000-ddddddddddd1.dump "2026-12-10 10:00"
mk spj-predeploy-2026-12-10_110000-ddddddddddd2.dump "2026-12-10 11:00"
mk spj-predeploy-2026-12-10_120000-ddddddddddd3.dump "2026-12-10 12:00"
echo "cut" > "$B/spj-predeploy-2026-12-10_100000-ddddddddddd1.dump"
rm -f "$B/meta/spj-predeploy-2026-12-10_120000-ddddddddddd3.dump.sha256"
rc=$(run)
check "a dump that no longer matches its checksum is not sent (exit 1), nor marked sent" \
	bash -c "[ $rc = 1 ] && [ ! -e $T/remote/spj-predeploy-2026-12-10_100000-ddddddddddd1.dump.age ] && ! grep -q ddddddddddd1 $T/var/state/offsite-sent"
check "  a dump without a checksum is not sent either" bash -c "[ ! -e $T/remote/spj-predeploy-2026-12-10_120000-ddddddddddd3.dump.age ] && ! grep -q ddddddddddd3 $T/var/state/offsite-sent"
check "  the sound one beside them is sent" test -e "$T/remote/spj-predeploy-2026-12-10_110000-ddddddddddd2.dump.age"

# --- Correction Round 8: remote retention and upload failures --------------------------------------
fresh() { # fresh: a new empty backup folder and remote with a recent daily dump
	rm -rf "$T/remote" "$B" "$T/var/state"; mkdir -p "$T/remote" "$B/plain" "$B/meta" "$T/var/state"
	mk spj-2026-12-20_023000.dump now
}
oldremote() { echo "old $1" > "$T/remote/$1"; touch -d "${2:-2000-01-01}" "$T/remote/$1"; }
fresh
for i in 01 02 03 04 05 06 07 08 09 10; do oldremote "spj-2000-01-${i}_023000.dump.age" "2000-01-$i"; oldremote "spj-predeploy-2000-01-${i}_100000-eeeeeeeeeee$i.dump.age" "2000-01-$i"; done
oldremote notes.txt; oldremote other-system-backup.dump.age; mkdir -p "$T/remote/sub"; oldremote sub/spj-2000-01-01_023000.dump.age
echo "spj-predeploy-2000-01-01_100000-eeeeeeeeeee01.dump" > "$T/var/state/protected-backups"
rc=$(run)
check "successful cycle: exit 0 and old copies of this application pruned" bash -c "[ $rc = 0 ] && [ ! -e $T/remote/spj-2000-01-01_023000.dump.age ]"
check "  the newest 7 copies of each kind are kept, the new one counted (minimum copies)" bash -c "[ \$(ls $T/remote | grep -c '^spj-2000-01-.*dump.age') = 6 ] && [ -e $T/remote/spj-2026-12-20_023000.dump.age ] && [ \$(ls $T/remote | grep -c '^spj-predeploy-2000') = 8 ]"
check "  a protected pre-deploy copy is kept, however old" test -e "$T/remote/spj-predeploy-2000-01-01_100000-eeeeeeeeeee01.dump.age"
check "  unrelated remote files and folders are untouched" bash -c "[ -e $T/remote/notes.txt ] && [ -e $T/remote/other-system-backup.dump.age ] && [ -e $T/remote/sub/spj-2000-01-01_023000.dump.age ]"
fresh; oldremote spj-2000-01-01_023000.dump.age
rm -f "$B/spj-2026-12-20_023000.dump" "$B/meta/spj-2026-12-20_023000.dump.sha256"; mk spj-2026-12-01_023000.dump "2026-12-01"
rc=$(run)
check "no daily dump from the last 26 hours: exit 1, nothing pruned" bash -c "[ $rc = 1 ] && [ -e $T/remote/spj-2000-01-01_023000.dump.age ] && grep -q 'no daily dump from the last 26 hours' $T/out"
fresh; oldremote spj-2000-01-01_023000.dump.age
rc=$(UNAVAILABLE=1 run)
check "remote unavailable: exit 1, nothing marked sent" bash -c "[ $rc = 1 ] && [ ! -s $T/var/state/offsite-sent ]"
check "  and nothing pruned (the old copy is still there)" test -e "$T/remote/spj-2000-01-01_023000.dump.age"
fresh; oldremote spj-2000-01-01_023000.dump.age
rc=$(PARTIAL_UPLOAD=spj-2026-12-20_023000.dump run)
check "interrupted upload (half a copy): exit 1, the incomplete copy removed, not marked sent, nothing pruned" \
	bash -c "[ $rc = 1 ] && [ ! -e $T/remote/spj-2026-12-20_023000.dump.age ] && ! grep -q 2026-12-20 $T/var/state/offsite-sent && [ -e $T/remote/spj-2000-01-01_023000.dump.age ]"
rc=$(run)
check "  the next run sends it complete, exit 0" bash -c "[ $rc = 0 ] && [ -s $T/remote/spj-2026-12-20_023000.dump.age ] && grep -qx spj-2026-12-20_023000.dump $T/var/state/offsite-sent"
fresh
rc=$(AMBIGUOUS_UPLOAD=spj-2026-12-20_023000.dump run)
check "upload reported a failure but the copy is complete: counted as sent (no endless retry)" \
	bash -c "[ $rc = 0 ] && grep -qx spj-2026-12-20_023000.dump $T/var/state/offsite-sent && grep -q 'remote copy is complete' $T/out"
fresh; oldremote spj-2000-01-01_023000.dump.age
rc=$(BAD_VERIFY=spj-2026-12-20_023000.dump run)
check "remote check fails (copy smaller than sent): exit 1, copy removed, not marked sent, nothing pruned" \
	bash -c "[ $rc = 1 ] && [ ! -e $T/remote/spj-2026-12-20_023000.dump.age ] && [ ! -s $T/var/state/offsite-sent ] && [ -e $T/remote/spj-2000-01-01_023000.dump.age ]"
fresh; oldremote spj-2000-01-01_023000.dump.age; mkdir -p "$T/var/state/protected-backups"
rc=$(run)
check "protection list unreadable as a list: nothing pruned" bash -c "[ $rc = 1 ] && [ -e $T/remote/spj-2000-01-01_023000.dump.age ]"
rmdir "$T/var/state/protected-backups"
fresh; oldremote spj-2000-01-01_023000.dump.age; touch "$T/var/state/FAILED"
rc=$(run)
check "a deploy failure open: sends, but prunes nothing" bash -c "[ $rc = 0 ] && [ -e $T/remote/spj-2000-01-01_023000.dump.age ] && [ -s $T/remote/spj-2026-12-20_023000.dump.age ]"
rm -f "$T/var/state/FAILED"

# Recovery from an encrypted copy with the real age tool (where installed): the remote copy decrypts
# with the private key to exactly the original backup.
if command -v age-keygen >/dev/null && [ -x "$(command -v age)" ] && [ "$(sed -n 1p "$(command -v age)" 2>/dev/null)" != "#!/bin/sh" ]; then
	fresh
	age-keygen -o "$T/key.txt" 2>/dev/null
	pub=$(age-keygen -y "$T/key.txt")
	printf 'OFFSITE_AGE_RECIPIENT=%s\nOFFSITE_REMOTE=standin:spj\n' "$pub" > "$T/var/config/offsite.env"
	rbin=$(mktemp -d); cp "$T/bin/rclone" "$rbin/"
	PATH="$rbin:$PATH" REMOTE_DIR=$T/remote SPJ_VAR=$T/var sh "$script" > "$T/out" 2>&1; rc=$?
	age -d -i "$T/key.txt" -o "$T/restored.dump" "$T/remote/spj-2026-12-20_023000.dump.age" 2>/dev/null
	check "real age: the encrypted remote copy decrypts with the private key to exactly the original" \
		bash -c "[ $rc = 0 ] && ! grep -q AGE-STANDIN $T/remote/spj-2026-12-20_023000.dump.age && cmp -s $T/restored.dump $B/spj-2026-12-20_023000.dump"
	rm -rf "$rbin"
	printf 'OFFSITE_AGE_RECIPIENT=age1standin\nOFFSITE_REMOTE=standin:spj\n' > "$T/var/config/offsite.env"
else
	if [ -n "${SPJ_REQUIRE_AGE:-}" ]; then check "real age round trip (age must be installed)" false
	else echo "SKIP: real age round trip (age is not installed)"; fi
fi

echo
echo "== offsite tests: $pass passed, $failn failed"
[ "$failn" = 0 ]
