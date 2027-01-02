#!/usr/bin/env bash
# Tests for deploy/production/offsite-backup.sh (INFRA-01, Correction Rounds 5, 8 and 9) with a
# stand-in age and a stand-in rclone (a local folder as the remote, with injected faults), and, with
# REAL_RCLONE=1, the real rclone on a disposable local-folder remote (the cases without faults). No
# Docker, no network, no cloud remote, no real key.
#   every pre-deploy backup is sent, a failed encryption or upload is retried without stopping the
#   others, the sent list is only a hint (a removed remote copy is sent again), an upload is read back
#   and compared by digest (also after an ambiguous result), a retry sends the same encrypted copy,
#   an object that already exists is never overwritten or removed, only this run's temporary uploads
#   are cleaned up, and pruning touches only exact backup names, keeps the newest of each kind and
#   every protected copy (also on a last line without a newline), and is refused on any uncertainty.
# Usage: deploy/production/tests/offsite-tests.sh   (OFFSITE_SCRIPT=... to test another copy)
set -uo pipefail
repo=$(git rev-parse --show-toplevel)
script=${OFFSITE_SCRIPT:-$repo/deploy/production/offsite-backup.sh}
real=${REAL_RCLONE:-}
T=$(mktemp -d)
trap 'rm -rf -- "${T:?}"' EXIT
pass=0 failn=0
ok() { pass=$((pass + 1)); echo "PASS: $1"; }
bad() { failn=$((failn + 1)); echo "FAIL: $1"; }
check() { local _cn=$1; shift; if "$@"; then ok "$_cn"; else bad "$_cn"; fi; }

mkdir -p "$T/bin" "$T/rbin" "$T/var/backups/plain" "$T/var/backups/meta" "$T/var/config" "$T/var/state" "$T/remote"
cat > "$T/bin/age" <<'SH'
#!/bin/sh
# stand-in: age -r RECIPIENT -o OUT IN (adds a random line, like age's own random file key)
out= in=
while [ $# -gt 0 ]; do case "$1" in -r) shift ;; -o) out=$2; shift ;; *) in=$1 ;; esac; shift; done
case " ${FAIL_AGE:-} " in *" $(basename "$in") "*) echo "age: failed" >&2; exit 1 ;; esac
{ echo "AGE-STANDIN $(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')"; cat "$in"; } > "$out"
SH
cat > "$T/rbin/rclone" <<'SH'
#!/bin/bash
# Stand-in rclone on a local folder (REMOTE_DIR): lsf --format sp --separator ';' R | copyto SRC R/O |
# cat R/O | moveto R/A R/B | deletefile R/O. Faults name the backup (object name without .age or the
# temporary suffix): FAIL_UPLOAD (nothing copied, exit 1), PARTIAL_UPLOAD (half copied, exit 1),
# AMBIGUOUS_UPLOAD (all copied, exit 1), BAD_VERIFY (same size, other bytes, exit 0), FAIL_MOVE (no
# move, exit 1), AMBIGUOUS_MOVE (moved, exit 1); UNAVAILABLE: every call fails.
R=$REMOTE_DIR
[ -z "${UNAVAILABLE:-}" ] || { echo "rclone: remote unavailable" >&2; exit 1; }
base() { local b; b=$(basename "$1"); b=${b%%.part-*}; echo "${b%.age}"; }
infault() { case " ${2:-} " in *" $1 "*) return 0 ;; esac; return 1; }
case "$1" in
lsf) for f in "$R"/*; do [ -f "$f" ] && printf '%s;%s\n' "$(stat -c %s "$f")" "$(basename "$f")"; done; exit 0 ;;
copyto) src=$2 dst=$R/$(basename "$3") b=$(base "$3")
	if infault "$b" "${FAIL_UPLOAD:-}"; then echo "rclone: upload failed" >&2; exit 1; fi
	if infault "$b" "${PARTIAL_UPLOAD:-}"; then head -c $(( $(stat -c %s "$src") / 2 )) "$src" > "$dst"; exit 1; fi
	if infault "$b" "${BAD_VERIFY:-}"; then tr 'A-Za-z' 'N-ZA-Mn-za-m' < "$src" > "$dst"; exit 0; fi
	cp "$src" "$dst"
	if infault "$b" "${AMBIGUOUS_UPLOAD:-}"; then echo "rclone: timeout" >&2; exit 1; fi ;;
cat) f=$R/$(basename "$2"); [ -f "$f" ] || exit 3; cat "$f" ;;
moveto) s=$R/$(basename "$2") d=$R/$(basename "$3") b=$(base "$3")
	if infault "$b" "${FAIL_MOVE:-}"; then echo "rclone: move failed" >&2; exit 1; fi
	[ -f "$s" ] || exit 3
	mv "$s" "$d"
	if infault "$b" "${AMBIGUOUS_MOVE:-}"; then echo "rclone: timeout" >&2; exit 1; fi ;;
deletefile) rm -f "$R/$(basename "$2")" ;;
*) exit 2 ;;
esac
SH
chmod +x "$T/bin/age" "$T/rbin/rclone"
B=$T/var/backups
if [ -n "$real" ]; then
	command -v rclone >/dev/null || { echo "REAL_RCLONE=1 needs rclone"; exit 1; }
	REMOTE="$T/remote" RPATH="$T/bin"
	export RCLONE_CONFIG="$T/rclone.conf"; : > "$RCLONE_CONFIG"
	echo "using the real $(rclone version 2>/dev/null | head -n 1) on a local-folder remote"
else
	REMOTE="standin:spj" RPATH="$T/bin:$T/rbin"
fi
conf() { printf 'OFFSITE_AGE_RECIPIENT=age1standin\nOFFSITE_REMOTE=%s\n%s' "$REMOTE" "${1:-}" > "$T/var/config/offsite.env"; }
# Fixture names are fixed in December 2026. Retention reads the date in the name, so from a later
# calendar day the default 30-day window would prune those remote copies. The early checks are
# about sending and local rotation, not retention: keep that window open until those checks finish.
conf "OFFSITE_KEEP_DAYS=4000
"
# Each file gets its checksum record in meta/ as backup.sh writes it.
sum() { (cd "$(dirname "$1")" && sha256sum "$(basename "$1")") > "$B/meta/$(basename "$1").sha256"; }
mk() { echo "dump $1" > "$B/$1"; touch -d "$2" "$B/$1"; sum "$B/$1"; }
mkp() { echo "plain $1" > "$B/plain/$1"; touch -d "$2" "$B/plain/$1"; sum "$B/plain/$1"; }
run() { PATH="$RPATH:$PATH" REMOTE_DIR=$T/remote SPJ_VAR=$T/var sh "$script" > "$T/out" 2>&1; echo $?; }
nobj() { find "$T/remote" -maxdepth 1 -type f | wc -l; }
fault() { [ -z "$real" ] || { echo "SKIP (real rclone, no fault injection): $1"; return 1; }; }

for i in 1 2 3 4 5 6; do mk "spj-predeploy-2026-12-0${i}_100000-aaaaaaaaaaa$i.dump" "2026-12-0$i 10:00"; done
# The daily dump is recent (a cycle without one from the last 26 hours never prunes).
mk spj-2026-12-07_023000.dump "now"; mkp spj-2026-12-07_023000.sql.gz "now"

rc=$(run)
check "run 1: all six pre-deploy backups, the daily and the plain dump are sent (8 objects), exit 0" bash -c "[ $rc = 0 ] && [ $(nobj) = 8 ]"
check "  each is recorded with its size and digest" bash -c "[ \$(grep -c '^spj-.* [0-9]* [0-9a-f]\{64\}\$' $T/var/state/offsite-sent) = 8 ]"
rc=$(run)
check "run 2: nothing new, nothing sent again, exit 0" bash -c "[ $rc = 0 ] && [ $(nobj) = 8 ] && ! grep -q ' sent ' $T/out"
mk spj-predeploy-2026-12-08_100000-bbbbbbbbbbb7.dump "2026-12-08 10:00"
mk spj-predeploy-2026-12-08_110000-bbbbbbbbbbb8.dump "2026-12-08 11:00"
if fault "failed upload"; then
	rc=$(FAIL_UPLOAD=spj-predeploy-2026-12-08_100000-bbbbbbbbbbb7.dump run)
	check "a failed upload: exit 1, the other new backup still sent, the failed one not recorded" \
		bash -c "[ $rc = 1 ] && [ -e $T/remote/spj-predeploy-2026-12-08_110000-bbbbbbbbbbb8.dump.age ] && ! grep -q '^spj-predeploy-2026-12-08_100000' $T/var/state/offsite-sent"
fi
rc=$(run)
check "  the next run sends it" bash -c "[ $rc = 0 ] && [ -e $T/remote/spj-predeploy-2026-12-08_100000-bbbbbbbbbbb7.dump.age ]"
mk spj-predeploy-2026-12-09_100000-ccccccccccc9.dump "2026-12-09 10:00"
mk spj-predeploy-2026-12-09_110000-cccccccccc10.dump "2026-12-09 11:00"
for failing in spj-predeploy-2026-12-09_100000-ccccccccccc9.dump spj-predeploy-2026-12-09_110000-cccccccccc10.dump; do
	other=spj-predeploy-2026-12-09_100000-ccccccccccc9.dump; [ "$failing" = "$other" ] && other=spj-predeploy-2026-12-09_110000-cccccccccc10.dump
	rm -f "$T/remote/$failing.age" "$T/remote/$other.age"; sed -i '/cccccc/d' "$T/var/state/offsite-sent"
	rc=$(FAIL_AGE=$failing run)
	check "a failed encryption ($failing): exit 1, the other backup is still sent" bash -c "[ $rc = 1 ] && [ -e $T/remote/$other.age ] && [ ! -e $T/remote/$failing.age ]"
	rc=$(run)
	check "  the next run sends it" bash -c "[ $rc = 0 ] && [ -e $T/remote/$failing.age ]"
done
rm -f "$B/spj-predeploy-2026-12-01_100000-aaaaaaaaaaa1.dump"
rc=$(run)
check "a locally rotated file keeps its remote confirmation while the remote copy is still present" \
	bash -c "[ $rc = 0 ] && [ -e $T/remote/spj-predeploy-2026-12-01_100000-aaaaaaaaaaa1.dump.age ] && grep -q aaaaaaaaaaa1 $T/var/state/offsite-sent && grep -q aaaaaaaaaaa2 $T/var/state/offsite-sent"
conf

# Correction Rounds 8 and 9: only a file whose own bytes match its own checksum record is sent.
mk spj-predeploy-2026-12-10_100000-ddddddddddd1.dump "2026-12-10 10:00"
mk spj-predeploy-2026-12-10_110000-ddddddddddd2.dump "2026-12-10 11:00"
mk spj-predeploy-2026-12-10_120000-ddddddddddd3.dump "2026-12-10 12:00"
mk spj-predeploy-2026-12-10_130000-ddddddddddd4.dump "2026-12-10 13:00"
echo "cut" > "$B/spj-predeploy-2026-12-10_100000-ddddddddddd1.dump"
rm -f "$B/meta/spj-predeploy-2026-12-10_120000-ddddddddddd3.dump.sha256"
# ddd4's bytes are now ddd2's, and ddd4's checksum file holds ddd2's valid record.
cp "$B/spj-predeploy-2026-12-10_110000-ddddddddddd2.dump" "$B/spj-predeploy-2026-12-10_130000-ddddddddddd4.dump"
cp "$B/meta/spj-predeploy-2026-12-10_110000-ddddddddddd2.dump.sha256" "$B/meta/spj-predeploy-2026-12-10_130000-ddddddddddd4.dump.sha256"
rc=$(run)
check "a dump that no longer matches its checksum is not sent (exit 1), nor recorded" \
	bash -c "[ $rc = 1 ] && [ ! -e $T/remote/spj-predeploy-2026-12-10_100000-ddddddddddd1.dump.age ] && ! grep -q ddddddddddd1 $T/var/state/offsite-sent"
check "  a dump without a checksum is not sent either" bash -c "[ ! -e $T/remote/spj-predeploy-2026-12-10_120000-ddddddddddd3.dump.age ]"
check "  a dump whose checksum file holds another backup's valid record is not sent" bash -c "[ ! -e $T/remote/spj-predeploy-2026-12-10_130000-ddddddddddd4.dump.age ]"
check "  the sound one beside them is sent" test -e "$T/remote/spj-predeploy-2026-12-10_110000-ddddddddddd2.dump.age"

# --- Correction Round 9: the destination is reconciled every run -----------------------------------
fresh() { # fresh [CONF]: a new empty backup folder, state and remote, with a recent daily dump
	rm -rf -- "${T:?}/remote" "${T:?}/var/backups" "${T:?}/var/state"; mkdir -p "$T/remote" "$B/plain" "$B/meta" "$T/var/state"
	conf "${1:-}"
	mk spj-2026-12-20_023000.dump now
}
D=spj-2026-12-20_023000.dump
oldremote() { echo "old $1" > "$T/remote/$1"; touch -d "${2:-2000-01-01}" "$T/remote/$1"; }
# A planted remote copy that this server has confirmed (sent list matches the object size).
oldconfirmed() {
	oldremote "$1" "${2:-}"
	sz=$(stat -c %s "$T/remote/$1")
	dg=$(sha256sum < "$T/remote/$1" | cut -d' ' -f1)
	echo "${1%.age} $sz $dg" >> "$T/var/state/offsite-sent"
}
fresh; rc=$(run)
rm -f "$T/remote/$D.age"
rc=$(run)
check "a recorded copy removed at the remote: the next run sends it again (exit 0, copy present, recorded)" \
	bash -c "[ $rc = 0 ] && [ -s $T/remote/$D.age ] && grep -q '^$D ' $T/var/state/offsite-sent && grep -q 'missing at the remote' $T/out"
if true; then
	fresh
	want=$(( $(stat -c %s "$B/$D") + 21 ))
	head -c "$want" /dev/zero | tr '\0' 'x' > "$T/remote/$D.age"; s0=$(sha256sum < "$T/remote/$D.age")
	rc=$(run)
	check "an existing object of the same size, other bytes, no record: exit 1, not recorded, left byte for byte" \
		bash -c "[ $rc = 1 ] && ! grep -q '^$D ' $T/var/state/offsite-sent && [ \"\$(sha256sum < $T/remote/$D.age)\" = '$s0' ] && [ \$(ls $T/remote | wc -l) = 1 ]"
fi
fresh
echo "someone else's bytes" > "$T/remote/$D.age"; s0=$(sha256sum < "$T/remote/$D.age")
touch "$T/var/state/FAILED"; echo spj-predeploy-2026-12-01_100000-aaaaaaaaaaa1.dump > "$T/var/state/protected-backups"
rc=$(run)
check "an existing object of another size, with FAILED and a protection list: never removed or replaced" \
	bash -c "[ $rc = 1 ] && [ \"\$(sha256sum < $T/remote/$D.age)\" = '$s0' ] && ! grep -q '^$D ' $T/var/state/offsite-sent"
rm -f "$T/var/state/FAILED"
fresh; rc=$(run)
printf 'x' >> "$T/remote/$D.age"; s0=$(sha256sum < "$T/remote/$D.age")
rc=$(run)
check "a recorded copy now of another size: exit 1, reported, left untouched" \
	bash -c "[ $rc = 1 ] && [ \"\$(sha256sum < $T/remote/$D.age)\" = '$s0' ] && grep -q 'left untouched' $T/out"
if fault "upload faults"; then
	fresh
	rc=$(BAD_VERIFY=$D run)
	pd=$(sha256sum < "$T/var/state/offsite-pending/$D.age" 2>/dev/null | cut -d' ' -f1)
	check "an upload that reads back with other bytes (same size): exit 1, nothing at the final name, temporary upload removed, not recorded" \
		bash -c "[ $rc = 1 ] && [ ! -e $T/remote/$D.age ] && [ \$(ls $T/remote | wc -l) = 0 ] && ! grep -q '^$D ' $T/var/state/offsite-sent && [ -n '$pd' ]"
	rc=$(run)
	check "  the retry sends the same encrypted copy (age is random; the pending copy is reused) and records it" \
		bash -c "[ $rc = 0 ] && [ \"\$(sha256sum < $T/remote/$D.age | cut -d' ' -f1)\" = '$pd' ] && grep -q '^$D [0-9]* $pd\$' $T/var/state/offsite-sent && [ -z \"\$(ls $T/var/state/offsite-pending)\" ]"
	fresh
	rc=$(AMBIGUOUS_UPLOAD=$D run)
	check "an upload that reported a failure but read back as sent: recorded, exit 0" \
		bash -c "[ $rc = 0 ] && grep -q '^$D ' $T/var/state/offsite-sent && [ -s $T/remote/$D.age ] && [ \$(ls $T/remote | wc -l) = 1 ]"
	fresh
	rc=$(AMBIGUOUS_MOVE=$D run)
	check "a move that reported a failure but happened: confirmed by reading back, recorded, exit 0" \
		bash -c "[ $rc = 0 ] && grep -q '^$D ' $T/var/state/offsite-sent && [ \$(ls $T/remote | wc -l) = 1 ]"
	fresh
	rc=$(FAIL_MOVE=$D run)
	part=$(ls "$T/remote")
	check "a failed move: exit 1, the checked temporary upload stays recorded as pending, nothing at the final name" \
		bash -c "[ $rc = 1 ] && [ ! -e $T/remote/$D.age ] && case '$part' in $D.age.part-*) true ;; *) false ;; esac && [ -s $T/var/state/offsite-pending/$D.rec ]"
	rc=$(run)
	check "  the next run moves that same upload (no second upload), records it, no temporary object left" \
		bash -c "[ $rc = 0 ] && [ -s $T/remote/$D.age ] && [ \$(ls $T/remote | wc -l) = 1 ] && grep -q '^$D ' $T/var/state/offsite-sent"
	fresh; oldremote spj-2000-01-01_023000.dump.age
	rc=$(PARTIAL_UPLOAD=$D run)
	check "an interrupted upload (half a temporary copy): exit 1, this run's temporary upload removed, nothing pruned" \
		bash -c "[ $rc = 1 ] && [ \"\$(ls $T/remote)\" = spj-2000-01-01_023000.dump.age ] && ! grep -q '^$D ' $T/var/state/offsite-sent"
	rc=$(run)
	check "  the next run sends it, exit 0" bash -c "[ $rc = 0 ] && [ -s $T/remote/$D.age ] && grep -q '^$D ' $T/var/state/offsite-sent"
	fresh
	rc=$(FAIL_MOVE=$D run)
	echo "lookalike" > "$T/remote/$D.age.part-000000000000"
	rm -f "$B/$D" "$B/meta/$D.sha256"; mk spj-2026-12-19_023000.dump now
	rc=$(run)
	check "a pending upload of a backup no longer on disk: only its own recorded temporary upload is removed" \
		bash -c "[ ! -e $T/var/state/offsite-pending/$D.rec ] && [ -e $T/remote/$D.age.part-000000000000 ] && [ \$(ls $T/remote | grep -c '\.part-') = 1 ]"
	fresh; oldremote spj-2000-01-01_023000.dump.age
	rc=$(UNAVAILABLE=1 run)
	check "remote unavailable: exit 1, nothing recorded, nothing pruned" \
		bash -c "[ $rc = 1 ] && [ ! -s $T/var/state/offsite-sent ] && [ -e $T/remote/spj-2000-01-01_023000.dump.age ]"
	fresh; oldremote spj-2000-01-01_023000.dump.age
	rc=$(FAIL_UPLOAD=$D run)
	check "an upload still pending (failed this run): no pruning" bash -c "[ $rc = 1 ] && [ -e $T/remote/spj-2000-01-01_023000.dump.age ]"
fi

# --- Retention: exact names only (Correction Round 9) ----------------------------------------------
genuine() { find "$T/remote" -maxdepth 1 -type f -printf '%f\n' | grep -Ec '^spj-[0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{6}(-[2-9])?\.dump\.age$'; }
lookalikes() { for i in 1 2 3 4 5 6 7; do oldconfirmed "spj-2000-01-0${i}_023000.dump.age" "2000-01-0$i"; done; oldremote spj-2019-manual.dump.age; oldremote spj-2099-manual.dump.age; }
fresh; rc=$(run); lookalikes
rc=$(run)
check "lookalike manual names: kept and not counted (7 genuine daily copies at the minimum of 7)" \
	bash -c "[ $rc = 0 ] && [ -e $T/remote/spj-2019-manual.dump.age ] && [ -e $T/remote/spj-2099-manual.dump.age ] && [ $(genuine) = 7 ] && [ ! -e $T/remote/spj-2000-01-01_023000.dump.age ]"
fresh "OFFSITE_KEEP_MIN=2
"
rc=$(run); lookalikes
rc=$(run)
check "  with OFFSITE_KEEP_MIN=2: 2 genuine daily copies, both lookalikes kept" \
	bash -c "[ $rc = 0 ] && [ $(genuine) = 2 ] && [ -e $T/remote/spj-2019-manual.dump.age ] && [ -e $T/remote/spj-2099-manual.dump.age ]"
fresh; rc=$(run); for i in 1 2 3 4 5 6 7; do oldconfirmed "spj-2000-01-0${i}_023000.dump.age" "2000-01-0$i"; done
rc=$(run)
check "  control without lookalikes: 7 genuine daily copies kept" bash -c "[ $rc = 0 ] && [ $(genuine) = 7 ]"
fresh
mkp spj-2026-12-20_023000.sql.gz now
rc=$(run)
for i in 1 2 3 4 5 6 7 8; do
	oldconfirmed "spj-2000-01-0${i}_023000.sql.gz.age" "2000-01-0$i"
	oldconfirmed "spj-predeploy-2000-01-0${i}_100000-eeeeeeeeee0$i.dump.age" "2000-01-0$i"
done
oldconfirmed spj-2000-01-09_023000-2.sql.gz.age
oldremote spj-2019-manual.sql.gz.age; oldremote spj-predeploy-manual.dump.age; oldremote spj-predeploy-2000-01-01_100000-short.dump.age
oldremote notes.txt; oldremote other-system-backup.dump.age; mkdir -p "$T/remote/sub"; oldremote sub/spj-2000-01-01_023000.dump.age
oldremote "$D.age.part-123456789abc"
printf 'spj-predeploy-2000-01-01_100000-eeeeeeeeee01.dump' > "$T/var/state/protected-backups"   # no final newline
rc=$(run)
check "plain and pre-deploy sets: 7 genuine plain copies kept (a same-second -2 name counts), older ones removed" \
	bash -c "[ $rc = 0 ] && [ \$(ls $T/remote | grep -Ec '^spj-[0-9-]{10}_[0-9]{6}(-[2-9])?\.sql\.gz\.age\$') = 7 ] && [ -e $T/remote/spj-2000-01-09_023000-2.sql.gz.age ] && [ ! -e $T/remote/spj-2000-01-01_023000.sql.gz.age ]"
check "  the protected pre-deploy copy on a last line without a newline is kept, however old" \
	test -e "$T/remote/spj-predeploy-2000-01-01_100000-eeeeeeeeee01.dump.age"
check "  pre-deploy: the newest 7 plus the protected one remain" bash -c "[ \$(ls $T/remote | grep -Ec '^spj-predeploy-[0-9-]{10}_[0-9]{6}-[0-9a-f]{12}\.dump\.age\$') = 8 ]"
check "  lookalike, unrelated, foreign temporary and nested objects are untouched" \
	bash -c "for o in spj-2019-manual.sql.gz.age spj-predeploy-manual.dump.age spj-predeploy-2000-01-01_100000-short.dump.age notes.txt other-system-backup.dump.age sub/spj-2000-01-01_023000.dump.age $D.age.part-123456789abc; do [ -e $T/remote/\$o ] || exit 1; done"
fresh; rc=$(run)
for i in 1 2 3 4 5 6 7 8; do oldconfirmed "spj-2000-01-0${i}_023000.dump.age" "2000-01-0$i"; done
printf 'spj-2000-01-01_023000.dump\n' > "$T/var/state/protect-obligation"
rc=$(run)
check "remote prune while a protection obligation is open: paused, the old copies stay" \
	bash -c "[ -e $T/remote/spj-2000-01-01_023000.dump.age ] && grep -q 'protection obligation' $T/out"
rm -f "$T/var/state/protect-obligation"
fresh; rc=$(run)
for i in 1 2 3 4 5 6 7 8; do oldconfirmed "spj-2000-01-0${i}_023000.dump.age" "2000-01-0$i"; done
printf 'spj-2000-01-01_023000.dump\nnot a backup name' > "$T/var/state/protected-backups"
rc=$(run)
check "a protection list with a line that is not a backup name: pruning refused (exit 1), nothing removed" \
	bash -c "[ $rc = 1 ] && [ -e $T/remote/spj-2000-01-01_023000.dump.age ] && [ \$(ls $T/remote | wc -l) = 9 ]"
fresh; oldremote spj-2000-01-01_023000.dump.age
rm -f "$B/$D" "$B/meta/$D.sha256"; mk spj-2026-12-01_023000.dump "2026-12-01"
rc=$(run)
check "no daily dump from the last 26 hours: exit 1, nothing pruned" bash -c "[ $rc = 1 ] && [ -e $T/remote/spj-2000-01-01_023000.dump.age ] && grep -q 'no daily dump from the last 26 hours' $T/out"
fresh; oldremote spj-2000-01-01_023000.dump.age; mkdir -p "$T/var/state/protected-backups"
rc=$(run)
check "protection list unreadable as a list: nothing pruned" bash -c "[ $rc = 1 ] && [ -e $T/remote/spj-2000-01-01_023000.dump.age ]"
rmdir "$T/var/state/protected-backups"
# Correction Round 10: empty or unverified objects do not fill the confirmed minimum.
empty_case() { # empty_case KIND MIN
	fresh "OFFSITE_KEEP_MIN=$2
OFFSITE_KEEP_DAYS=1
"
	[ "$1" != plain ] || mkp spj-2026-12-20_023000.sql.gz now
	rc=$(run)
	# Daily and plain also have the current copy of this kind, so KEEP_MIN-1 old confirmed copies
	# plus that current copy fill the minimum. Pre-deploy has no current copy here, so KEEP_MIN old
	# confirmed copies are planted. One empty managed name is newer than the oldest good copy.
	i=1
	oldest=
	need=$2
	[ "$1" = predeploy ] || need=$(($2 - 1))
	while [ "$i" -le "$need" ]; do
		case "$1" in
			daily) n=$(printf 'spj-2000-01-%02d_023000.dump.age' "$i") ;;
			plain) n=$(printf 'spj-2000-01-%02d_023000.sql.gz.age' "$i") ;;
			predeploy) n=$(printf 'spj-predeploy-2000-01-%02d_100000-eeeeeeeeee%02d.dump.age' "$i" "$i") ;;
		esac
		oldconfirmed "$n" "2000-01-$(printf '%02d' "$i")"
		[ -n "$oldest" ] || oldest=$n
		i=$((i + 1))
	done
	case "$1" in
		daily) empty=spj-2000-01-20_023000.dump.age ;;
		plain) empty=spj-2000-01-20_023000.sql.gz.age ;;
		predeploy) empty=spj-predeploy-2000-01-20_100000-eeeeeeeeee20.dump.age ;;
	esac
	: > "$T/remote/$empty"
	rc=$(run)
	check "  $1 minimum $2: empty object is not counted, a good copy it would displace is kept" \
		test -e "$T/remote/$oldest"
}
empty_case daily 2
empty_case daily 7
empty_case plain 2
empty_case predeploy 2
fresh "OFFSITE_KEEP_MIN=2
OFFSITE_KEEP_DAYS=1
"
rc=$(run)
oldconfirmed spj-2000-01-01_023000.dump.age 2000-01-01
oldremote spj-2000-01-20_023000.dump.age 2000-01-20
rc=$(run)
check "an unverified remote object is not counted toward the confirmed minimum" \
	test -e "$T/remote/spj-2000-01-01_023000.dump.age"
fresh "OFFSITE_KEEP_MIN=2
"
rc=$(run)
oldremote spj-2000-01-01_023000.dump.age
# local rotation of the current daily must not drop a still-present remote confirmation
rm -f "$B/$D" "$B/meta/$D.sha256"
mk spj-2026-12-21_023000.dump now
rc=$(run)
check "local rotation keeps the remote confirmation of the copy still present" \
	bash -c "grep -q '^$D ' $T/var/state/offsite-sent && [ -s $T/remote/$D.age ]"

# Ambiguous or malformed confirmations are not evidence (send and retention).
fresh "OFFSITE_KEEP_MIN=2
OFFSITE_KEEP_DAYS=1
"
rc=$(run)
oldconfirmed spj-2000-01-01_023000.dump.age 2000-01-01
oldremote spj-2000-01-08_023000.dump.age 2000-01-08
sz=$(stat -c %s "$T/remote/spj-2000-01-08_023000.dump.age")
dg=$(sha256sum < "$T/remote/spj-2000-01-08_023000.dump.age" | cut -d' ' -f1)
printf 'spj-2000-01-08_023000.dump %s %s\nspj-2000-01-08_023000.dump %s %s\n' "$sz" "$dg" "$sz" "$dg" >> "$T/var/state/offsite-sent"
rc=$(run)
check "duplicate identical confirmation is not counted; a good copy it would displace is kept" \
	bash -c "[ -e $T/remote/spj-2000-01-01_023000.dump.age ] && [ -e $T/remote/spj-2000-01-08_023000.dump.age ]"
fresh "OFFSITE_KEEP_MIN=7
OFFSITE_KEEP_DAYS=1
"
rc=$(run)
for i in 1 2 3 4 5 6; do oldconfirmed "spj-2000-01-0${i}_023000.dump.age" "2000-01-0$i"; done
oldremote spj-2000-01-08_023000.dump.age 2000-01-08
sz=$(stat -c %s "$T/remote/spj-2000-01-08_023000.dump.age")
printf 'spj-2000-01-08_023000.dump %s %s\nspj-2000-01-08_023000.dump %s %s\n' "$sz" "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" "$sz" "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" >> "$T/var/state/offsite-sent"
rc=$(run)
check "conflicting duplicate confirmation at minimum 7 is not counted; oldest good copy kept" \
	bash -c "[ -e $T/remote/spj-2000-01-01_023000.dump.age ] && [ -e $T/remote/spj-2000-01-08_023000.dump.age ]"
fresh "OFFSITE_KEEP_MIN=2
OFFSITE_KEEP_DAYS=1
"
rc=$(run)
oldconfirmed spj-2000-01-01_023000.dump.age 2000-01-01
oldremote spj-2000-01-08_023000.dump.age 2000-01-08
sz=$(stat -c %s "$T/remote/spj-2000-01-08_023000.dump.age")
printf 'spj-2000-01-08_023000.dump %s not-a-digest\n' "$sz" >> "$T/var/state/offsite-sent"
rc=$(run)
check "malformed digest is not a confirmation; object kept and not counted" \
	bash -c "[ -e $T/remote/spj-2000-01-01_023000.dump.age ] && [ -e $T/remote/spj-2000-01-08_023000.dump.age ] && grep -q 'not-a-digest' $T/var/state/offsite-sent"
fresh "OFFSITE_KEEP_MIN=2
OFFSITE_KEEP_DAYS=1
"
rc=$(run)
oldconfirmed spj-2000-01-01_023000.sql.gz.age 2000-01-01
oldremote spj-2000-01-08_023000.sql.gz.age 2000-01-08
printf 'spj-2000-01-08_023000.sql.gz 0 %s\n' "$(sha256sum < "$T/remote/spj-2000-01-08_023000.sql.gz.age" | cut -d' ' -f1)" >> "$T/var/state/offsite-sent"
rc=$(run)
check "plain size 0 is not a confirmation; object kept" \
	bash -c "[ -e $T/remote/spj-2000-01-08_023000.sql.gz.age ]"
fresh "OFFSITE_KEEP_MIN=2
OFFSITE_KEEP_DAYS=1
"
rc=$(run)
oldconfirmed spj-predeploy-2000-01-01_100000-eeeeeeeeee01.dump.age 2000-01-01
oldconfirmed spj-predeploy-2000-01-02_100000-eeeeeeeeee02.dump.age 2000-01-02
oldremote spj-predeploy-2000-01-08_100000-eeeeeeeeee08.dump.age 2000-01-08
sz=$(stat -c %s "$T/remote/spj-predeploy-2000-01-08_100000-eeeeeeeeee08.dump.age")
printf 'spj-predeploy-2000-01-08_100000-eeeeeeeeee08.dump %s %s\n' "$((sz + 9))" "$(sha256sum < "$T/remote/spj-predeploy-2000-01-08_100000-eeeeeeeeee08.dump.age" | cut -d' ' -f1)" >> "$T/var/state/offsite-sent"
printf 'spj-predeploy-2000-01-01_100000-eeeeeeeeee01.dump\n' > "$T/var/state/protected-backups"
rc=$(run)
check "predeploy size mismatch is not counted; protected name kept" \
	bash -c "[ -e $T/remote/spj-predeploy-2000-01-01_100000-eeeeeeeeee01.dump.age ] && [ -e $T/remote/spj-predeploy-2000-01-08_100000-eeeeeeeeee08.dump.age ]"
fresh
rc=$(run)
# send path: a malformed record for the current daily must not count as already sent
sz=$(stat -c %s "$T/remote/$D.age")
printf '%s %s not-a-digest\n' "$D" "$sz" > "$T/var/state/offsite-sent"
rc=$(run)
check "send path rejects a malformed confirmation and leaves the remote object" \
	bash -c "[ $rc = 1 ] && [ -s $T/remote/$D.age ] && grep -q 'not-a-digest' $T/var/state/offsite-sent"
fresh
rc=$(run)
check "positive control: a single well-formed confirmation is accepted, exit 0" \
	bash -c "[ $rc = 0 ] && grep -q '^$D [0-9][0-9]* [0-9a-f]\\{64\\}\$' $T/var/state/offsite-sent"

# Ambiguous confirmation must stay ambiguous across a second cycle, including after compaction.
ambig() { # ambig KIND MIN NAME OLD
	fresh "OFFSITE_KEEP_MIN=$2
OFFSITE_KEEP_DAYS=1
"
	rc=$(run)
	case "$1" in
		plain) mkp spj-2026-12-20_023000.sql.gz now; oldconfirmed "$4" 2000-01-01; oldremote "$3" 2000-01-08 ;;
		predeploy) oldconfirmed "$4" 2000-01-01; oldremote "$3" 2000-01-08 ;;
		*) oldconfirmed "$4" 2000-01-01; oldremote "$3" 2000-01-08 ;;
	esac
	sz=$(stat -c %s "$T/remote/$3")
	dg=$(sha256sum < "$T/remote/$3" | cut -d' ' -f1)
	base=${3%.age}
	printf '%s %s %s\n%s %s %s\n' "$base" "$sz" "$dg" "$base" "$((sz + 3))" "$dg" >> "$T/var/state/offsite-sent"
	rc=$(run)
	check "  $1 minimum $2 cycle 1: conflicting confirmation warned, oldest good copy kept, both rows kept" \
		bash -c "[ -e $T/remote/$4 ] && grep -q 'malformed or duplicated' $T/out && [ \$(grep -c '^$base ' $T/var/state/offsite-sent) = 2 ]"
	rc=$(run)
	check "  $1 minimum $2 cycle 2: still not counted, oldest good copy kept, evidence kept" \
		bash -c "[ -e $T/remote/$4 ] && grep -q 'malformed or duplicated' $T/out && [ \$(grep -c '^$base ' $T/var/state/offsite-sent) = 2 ]"
}
ambig daily 2 spj-2000-01-08_023000.dump.age spj-2000-01-01_023000.dump.age
ambig daily 7 spj-2000-01-08_023000.dump.age spj-2000-01-01_023000.dump.age
ambig plain 2 spj-2000-01-08_023000.sql.gz.age spj-2000-01-01_023000.sql.gz.age
ambig predeploy 2 spj-predeploy-2000-01-08_100000-eeeeeeeeee08.dump.age spj-predeploy-2000-01-01_100000-eeeeeeeeee01.dump.age
fresh "OFFSITE_KEEP_MIN=2
OFFSITE_KEEP_DAYS=1
"
rc=$(run)
oldconfirmed spj-2000-01-01_023000.dump.age 2000-01-01
oldremote spj-2000-01-08_023000.dump.age 2000-01-08
sz=$(stat -c %s "$T/remote/spj-2000-01-08_023000.dump.age")
dg=$(sha256sum < "$T/remote/spj-2000-01-08_023000.dump.age" | cut -d' ' -f1)
printf 'spj-2000-01-08_023000.dump %s %s\nnot a confirmation\n' "$sz" "$dg" >> "$T/var/state/offsite-sent"
rc=$(run)
rc=$(run)
check "extra malformed row stays across two cycles and the oldest good copy is kept" \
	bash -c "[ -e $T/remote/spj-2000-01-01_023000.dump.age ] && grep -q 'not a confirmation' $T/var/state/offsite-sent"
fresh "OFFSITE_KEEP_MIN=2
OFFSITE_KEEP_DAYS=1
"
rc=$(run)
oldconfirmed spj-2000-01-01_023000.dump.age 2000-01-01
oldconfirmed spj-2000-01-08_023000.dump.age 2000-01-08
oldconfirmed spj-2000-01-20_023000.dump.age 2000-01-20
rc=$(run)
check "valid rotation control: oldest confirmed copy beyond the minimum is removed" \
	bash -c "[ ! -e $T/remote/spj-2000-01-01_023000.dump.age ] && [ -e $T/remote/spj-2000-01-20_023000.dump.age ]"

# Minimum 7 with enough confirmed copies that counting the ambiguous object would delete the oldest.
fresh "OFFSITE_KEEP_MIN=7
OFFSITE_KEEP_DAYS=1
"
rc=$(run)
for i in 1 2 3 4 5 6; do oldconfirmed "spj-2000-01-0${i}_023000.dump.age" "2000-01-0$i"; done
oldremote spj-2000-01-08_023000.dump.age 2000-01-08
sz=$(stat -c %s "$T/remote/spj-2000-01-08_023000.dump.age")
dg=$(sha256sum < "$T/remote/spj-2000-01-08_023000.dump.age" | cut -d' ' -f1)
printf 'spj-2000-01-08_023000.dump %s %s\nspj-2000-01-08_023000.dump %s %s\n' "$sz" "$dg" "$((sz + 3))" "$dg" >> "$T/var/state/offsite-sent"
rc=$(run); rc=$(run)
check "minimum 7 with six older confirmed copies: ambiguous object is not counted and the oldest stays" \
	bash -c "[ -e $T/remote/spj-2000-01-01_023000.dump.age ] && [ \$(grep -c '^spj-2000-01-08_023000.dump ' $T/var/state/offsite-sent) = 2 ]"

# B1: a partial compaction read must not publish a shorter ledger.
if [ -z "$real" ]; then
	fresh "OFFSITE_KEEP_MIN=7
OFFSITE_KEEP_DAYS=1
"
	rc=$(run)
	for i in 1 2 3 4 5 6; do oldconfirmed "spj-2000-01-0${i}_023000.dump.age" "2000-01-0$i"; done
	oldremote spj-2000-01-08_023000.dump.age 2000-01-08
	sz=$(stat -c %s "$T/remote/spj-2000-01-08_023000.dump.age")
	dg=$(sha256sum < "$T/remote/spj-2000-01-08_023000.dump.age" | cut -d' ' -f1)
	printf 'spj-2000-01-08_023000.dump %s %s\nspj-2000-01-08_023000.dump %s %s\n' "$sz" "$dg" "$((sz + 3))" "$dg" >> "$T/var/state/offsite-sent"
	rc=$(run); rc=$(run)
	cp "$T/var/state/offsite-sent" "$T/sent.before"
	mkdir -p "$T/awkbin"
	cat > "$T/awkbin/awk" <<'SH'
#!/bin/bash
if [ "$1" = "{print}" ] && [ -n "${COMPACT_FAIL:-}" ]; then
	/usr/bin/awk '{print}' | head -n 8
	exit 1
fi
exec /usr/bin/awk "$@"
SH
	chmod +x "$T/awkbin/awk"
	PATH="$T/awkbin:$RPATH:$PATH" REMOTE_DIR=$T/remote SPJ_VAR=$T/var COMPACT_FAIL=1 sh "$script" > "$T/out" 2>&1; rc=$?
	check "B1: compaction read failure exits nonzero and keeps the previous ledger" \
		bash -c "[ $rc != 0 ] && cmp -s $T/sent.before $T/var/state/offsite-sent && [ \$(grep -c '^spj-2000-01-08_023000.dump ' $T/var/state/offsite-sent) = 2 ]"
	rc=$(run)
	check "B1: the next cycle still keeps both conflicting rows and the oldest good copy" \
		bash -c "[ -e $T/remote/spj-2000-01-01_023000.dump.age ] && [ \$(grep -c '^spj-2000-01-08_023000.dump ' $T/var/state/offsite-sent) = 2 ]"
	# failed rename must also keep the ledger
	cp "$T/var/state/offsite-sent" "$T/sent.before"
	chmod a-w "$T/var/state"
	rc=$(run) || true
	chmod u+w "$T/var/state"
	check "B1: a failed ledger publish keeps the previous ledger" \
		bash -c "cmp -s $T/sent.before $T/var/state/offsite-sent"
else
	echo "SKIP (real rclone): B1 compaction fault injection"
fi
# three ordinary cycles keep ambiguous evidence
rc=$(run)
check "B1: a third ordinary cycle still keeps the oldest good copy" \
	bash -c "[ -e $T/remote/spj-2000-01-01_023000.dump.age ]"
if [ -z "$real" ]; then
	fresh
	rc=$(run)
	printf 'not a confirmation\n' >> "$T/var/state/offsite-sent"
	mk spj-2026-12-21_023000.dump now
	rc=$(run)
	check "B1: one malformed record stops a fresh unrelated backup from being confirmed" \
		bash -c "[ $rc != 0 ] && grep -q 'not a confirmation' $T/var/state/offsite-sent && [ ! -e $T/remote/spj-2026-12-21_023000.dump.age ]"
	fresh
	rc=$(run)
	exec 8>"$T/var/state/offsite.lock"
	flock -n 8
	rc=$(run) || true
	flock -u 8
	check "B1: a concurrent offsite run is refused and changes nothing" \
		bash -c "[ $rc != 0 ] && grep -q 'another offsite copy is running' $T/out"
fi

for m in FAILED IN_PROGRESS; do
	fresh; oldremote spj-2000-01-01_023000.dump.age; touch "$T/var/state/$m"
	rc=$(run)
	check "a deploy $m marker open: sends, prunes nothing" bash -c "[ $rc = 0 ] && [ -e $T/remote/spj-2000-01-01_023000.dump.age ] && [ -s $T/remote/$D.age ]"
done

# Recovery from an encrypted copy with the real age tool (where installed): the remote copy decrypts
# with the private key to exactly the original backup.
if command -v age-keygen >/dev/null && command -v age >/dev/null; then
	fresh
	age-keygen -o "$T/key.txt" 2>/dev/null
	pub=$(age-keygen -y "$T/key.txt")
	printf 'OFFSITE_AGE_RECIPIENT=%s\nOFFSITE_REMOTE=%s\n' "$pub" "$REMOTE" > "$T/var/config/offsite.env"
	rp=$T/rbin; [ -z "$real" ] || rp=/nonexistent
	PATH="$rp:$PATH" REMOTE_DIR=$T/remote SPJ_VAR=$T/var sh "$script" > "$T/out" 2>&1; rc=$?
	age -d -i "$T/key.txt" -o "$T/restored.dump" "$T/remote/$D.age" 2>/dev/null
	check "real age: the encrypted remote copy decrypts with the private key to exactly the original" \
		bash -c "[ $rc = 0 ] && ! grep -q AGE-STANDIN $T/remote/$D.age && cmp -s $T/restored.dump $B/$D"
	conf
else
	if [ -n "${SPJ_REQUIRE_AGE:-}" ]; then check "real age round trip (age must be installed)" false
	else echo "SKIP: real age round trip (age is not installed)"; fi
fi

echo
echo "== offsite tests${real:+ (real rclone)}: $pass passed, $failn failed"
[ "$failn" = 0 ]
