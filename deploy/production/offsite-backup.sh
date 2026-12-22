#!/bin/sh
# Encrypted off-server copy of the SPJ_GROUP_DUET backups (INFRA-01, Phase 17). Runs on the host as
# root from spj-offsite-backup.timer (systemd), after the daily backup. It needs two tools from
# Ubuntu (apt install age rclone) and settings in /var/lib/spj-group-duet/config/offsite.env:
#
#   OFFSITE_AGE_RECIPIENT=age1...        the PUBLIC key; the private key stays off this server
#   OFFSITE_REMOTE=spjremote:spj-backups rclone remote and folder (rclone config, as root)
#   OFFSITE_KEEP_DAYS=30                 optional: days to keep copies at the remote (default 30)
#   OFFSITE_KEEP_MIN=7                   optional: newest copies of each kind always kept (default 7)
#
# Each run sends the newest daily custom dump, the newest plain SQL dump and EVERY pre-deploy dump
# still on disk, each only after a private copy of it matches its own checksum record in meta/.
# Correction Round 9: the sent list (state/offsite-sent, "NAME SIZE DIGEST" of the encrypted copy) is
# only a hint. Every run lists the remote: a recorded copy that is missing is sent again; one of
# another size is reported and left alone. A new copy is encrypted once into state/offsite-pending
# (kept until it is confirmed, so a retry sends the same bytes: age encrypts differently each time),
# uploaded under a temporary name of its own, read back and compared by SHA-256, then moved to its
# final name (never over an existing object) and read back again. Only then is it recorded. An object
# that already exists under the final name without a matching record is never overwritten or removed;
# the only remote objects this script ever removes on a failure are its own temporary uploads, named
# in its pending record. Nothing is ever decrypted here, and the remote never sees an unencrypted byte.
# Without settings it exits 3 (not configured) and changes nothing.
#
# Remote pruning runs only after a fully successful cycle: every copy confirmed, nothing pending, a
# daily dump from the last 26 hours, the remote listed, no deploy failure open and a protection list
# whose every line is a backup name (the last line counts without a final newline). It considers only
# exact names this application writes (spj-<date>_<time>[-N].dump.age, the same .sql.gz.age, and
# spj-predeploy-<date>_<time>-<commit12>[-N].dump.age, at the top of the remote folder); only those
# count toward the newest OFFSITE_KEEP_MIN of each kind, and only those older than OFFSITE_KEEP_DAYS
# (by the date in the name) are deleted, one exact name at a time. Anything else is never touched.
# An empty, invalid, ambiguous, duplicate or unverified object is not a confirmed copy and does not
# count toward that minimum (Correction Round 10). A confirmation is exactly one sent-list record
# with a positive size and a 64-hex digest; duplicates and malformed records are reported and never
# treated as confirmed. If the confirmed copies of a kind are fewer than the minimum, nothing of
# that kind is pruned. Only a confirmed object is a deletion candidate: an old object with no
# record is kept, so remote storage can grow until that object is confirmed or removed by hand.
# Later runs check a recorded copy by size (metadata). The digest is read back from the remote
# bytes when the copy is sent.
set -eu
SPJ_VAR=${SPJ_VAR:-/var/lib/spj-group-duet}
B=${SPJ_BACKUP_DIR:-$SPJ_VAR/backups}
CONF=${SPJ_OFFSITE_CONF:-$SPJ_VAR/config/offsite.env}
SENT=$SPJ_VAR/state/offsite-sent
PROTECT=$SPJ_VAR/state/protected-backups
PEND=$SPJ_VAR/state/offsite-pending
log() { echo "$(date '+%Y-%m-%d %H:%M:%S %Z') offsite: $*"; }

[ -f "$CONF" ] || { log "NOT CONFIGURED: $CONF is missing"; exit 3; }
rcp=$(sed -n 's/^OFFSITE_AGE_RECIPIENT=//p' "$CONF" | tail -n 1)
remote=$(sed -n 's/^OFFSITE_REMOTE=//p' "$CONF" | tail -n 1)
keep=$(sed -n 's/^OFFSITE_KEEP_DAYS=//p' "$CONF" | tail -n 1)
kmin=$(sed -n 's/^OFFSITE_KEEP_MIN=//p' "$CONF" | tail -n 1)
keep=${keep:-30} kmin=${kmin:-7}
case "$rcp" in age1*) ;; *) log "NOT CONFIGURED: OFFSITE_AGE_RECIPIENT must be an age public key (age1...)"; exit 3 ;; esac
[ -n "$remote" ] || { log "NOT CONFIGURED: OFFSITE_REMOTE is empty"; exit 3; }
case "$keep" in *[!0-9]*) log "NOT CONFIGURED: OFFSITE_KEEP_DAYS must be a number of days"; exit 3 ;; esac
case "$kmin" in *[!0-9]* | 0) log "NOT CONFIGURED: OFFSITE_KEEP_MIN must be a number of copies, at least 1"; exit 3 ;; esac
command -v age >/dev/null && command -v rclone >/dev/null || { log "age and rclone are needed (apt install age rclone)"; exit 3; }
[ ! -L "$SENT" ] || { log "FAILED: $SENT is a link; nothing was done"; exit 1; }
[ ! -L "$PEND" ] || { log "FAILED: $PEND is a link; nothing was done"; exit 1; }
touch "$SENT"
(umask 077; mkdir -p "$PEND")
# One offsite cycle at a time, so two runs cannot publish the ledger over each other.
exec 8>"$SPJ_VAR/state/offsite.lock"
flock -n 8 || { log "FAILED: another offsite copy is running; nothing was sent or pruned"; exit 1; }

# managed KIND NAME: exact backup names of this application (see the header and backup.sh).
managed() {
	case "$1" in
		daily) printf '%s\n' "$2" | grep -Eqx 'spj-[0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{6}(-[2-9])?\.dump' ;;
		plain) printf '%s\n' "$2" | grep -Eqx 'spj-[0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{6}(-[2-9])?\.sql\.gz' ;;
		predeploy) printf '%s\n' "$2" | grep -Eqx 'spj-predeploy-[0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{6}-[0-9a-f]{12}(-[2-9])?\.dump' ;;
		release) printf '%s\n' "$2" | grep -Eqx 'before-release-[0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{6}(-[A-Z2-7]{26})?\.dump' ;;
		*) return 1 ;;
	esac
}
# sum_record META NAME: the digest of META's one checksum record for NAME, or failure (as backup.sh).
sum_record() {
	[ -f "$1" ] && [ ! -L "$1" ] || return 1
	rec=$(cat "$1") || return 1
	[ "$(wc -c < "$1")" -le $(( ${#rec} + 1 )) ] || return 1
	case "$rec" in *"
"*) return 1 ;; esac
	[ "${rec#*  }" = "$2" ] || return 1
	d=${rec%%  *}
	printf '%s\n' "$d" | grep -Eqx '[0-9a-f]{64}' || return 1
	echo "$d"
}
newest() { # newest KIND DIR: the newest file of KIND in DIR, by name (names carry their time)
	for f in "$2"/*; do [ -f "$f" ] && [ ! -L "$f" ] && managed "$1" "$(basename "$f")" && basename "$f"; done | sort | tail -n 1
}

daily=$(newest daily "$B")
plainf=$(newest plain "$B/plain")
files=""
[ -z "$daily" ] || files="$B/$daily"
[ -z "$plainf" ] || files="$files $B/plain/$plainf"
for f in "$B"/spj-predeploy-*.dump; do
	[ -f "$f" ] && [ ! -L "$f" ] && managed predeploy "$(basename "$f")" && files="$files $f"
done

work=$(mktemp -d)
trap 'rm -rf -- "${work:?}"' EXIT
rc=0
# A cycle with no daily dump from the last 26 hours is not a successful one: the remote is not pruned.
if [ -z "$daily" ] || [ -z "$(find "$B/$daily" -mmin -1560 2>/dev/null)" ]; then
	log "FAILED: no daily dump from the last 26 hours in $B; remote pruning is skipped"
	rc=1
fi

# The remote, listed: "SIZE;NAME" per object at the top of the folder.
listing() { rclone lsf --files-only --max-depth 1 --format sp --separator ';' "$remote" > "$work/list" 2>/dev/null; }
rsize() { awk -F';' -v n="$1" '$2 == n {print $1; f=1} END {exit !f}' "$work/list"; }
rdigest() { rclone cat "$remote/$1" 2>/dev/null | sha256sum | cut -d' ' -f1; }
# rec_of NAME: prints "SIZE DIGEST" only when SENT holds exactly one well-formed confirmation:
# positive numeric size and a 64-hex SHA-256. 1 if there is none; 2 if the evidence is malformed
# or duplicated. Size is metadata; the digest is checked by format here. Byte readback happens
# when a copy is sent, not on every later size check.
# sent_clean: every line is one well-formed confirmation. A malformed line anywhere makes the
# list ambiguous until it is reconciled by hand.
sent_clean() {
	while IFS= read -r _sl || [ -n "$_sl" ]; do
		[ -n "$_sl" ] || return 1
		_sn=${_sl%% *}
		_srest=${_sl#* }
		[ "$_srest" != "$_sl" ] || return 1
		_ssz=${_srest%% *}
		_sdg=${_srest#* }
		[ "$_sdg" != "$_srest" ] || return 1
		case "$_sdg" in *" "*) return 1 ;; esac
		case "$_ssz" in "" | *[!0-9]* | 0) return 1 ;; esac
		printf '%s\n' "$_sdg" | grep -Eqx '[0-9a-f]{64}' || return 1
		[ -n "$_sn" ] || return 1
	done < "$SENT"
	return 0
}
rec_of() {
	_n=$1
	sent_clean || return 2
	_lines=$(awk -v n="$_n" '$1 == n {print}' "$SENT") || return 2
	_count=$(printf '%s\n' "$_lines" | awk 'NF {c++} END {print c+0}')
	[ "$_count" != 0 ] || return 1
	[ "$_count" = 1 ] || return 2
	_nf=$(printf '%s\n' "$_lines" | awk '{print NF}')
	[ "$_nf" = 3 ] || return 2
	_size=$(printf '%s\n' "$_lines" | awk '{print $2}')
	_digest=$(printf '%s\n' "$_lines" | awk '{print $3}')
	case "$_size" in "" | *[!0-9]* | 0) return 2 ;; esac
	printf '%s\n' "$_digest" | grep -Eqx '[0-9a-f]{64}' || return 2
	echo "$_size $_digest"
}
# publish_sent TMP: replace the ledger only after TMP is a complete readable file.
publish_sent() {
	[ -f "$1" ] && [ ! -L "$1" ] || return 1
	cat "$1" >/dev/null || return 1
	mv "$1" "$SENT" || return 1
	cat "$SENT" >/dev/null || return 1
}
record() {
	awk -v n="$1" '$1 != n' "$SENT" > "$SENT.new" || { rm -f "$SENT.new"; return 1; }
	echo "$1 $2 $3" >> "$SENT.new" || { rm -f "$SENT.new"; return 1; }
	publish_sent "$SENT.new"
}
forget() {
	awk -v n="$1" '$1 != n' "$SENT" > "$SENT.new" || { rm -f "$SENT.new"; return 1; }
	publish_sent "$SENT.new"
}
pend_rm() { rm -f -- "$PEND/${1:?}.age" "$PEND/${1:?}.rec"; }
pval() { sed -n "s/^$2=//p" "$PEND/$1.rec" 2>/dev/null | head -n 1; }

if ! listing; then
	log "FAILED: the remote could not be listed; nothing was sent or pruned"
	exit 1
fi

# send NAME FILE: one backup, as described in the header. 0 when the remote holds a confirmed copy.
send() {
	n=$1 f=$2 o=$1.age
	# One private copy at a time (the folder is emptied for each backup).
	rm -rf -- "${work:?}/p"; mkdir "$work/p"
	copy="$work/p/$n"
	# A private copy, checked against the backup's own checksum record, is what gets encrypted.
	cp "$f" "$copy" 2>/dev/null || { log "FAILED: cannot read $n (retried next run)"; return 1; }
	if ! sd=$(sum_record "$B/meta/$n.sha256" "$n") || [ "$(sha256sum < "$copy" | cut -d' ' -f1)" != "$sd" ]; then
		log "FAILED: $n does not match a valid checksum record of its own in meta/; not sent (retried next run)"; return 1
	fi
	rsz=; rrc=0
	rec=$(rec_of "$n") || rrc=$?
	if [ "$rrc" = 2 ]; then
		log "FAILED: the confirmation of $n is malformed or duplicated; left untouched, check it by hand"; return 1
	fi
	[ "$rrc" = 0 ] && rsz=${rec%% *}
	have=$(rsize "$o" || true)
	if [ -n "$rsz" ]; then
		if [ -z "$have" ]; then
			log "$o is recorded as sent but missing at the remote; sending it again"
			forget "$n" || { log "FAILED: the sent list could not be updated for $n"; return 1; }
		elif [ "$have" = "$rsz" ]; then
			return 0
		else
			log "FAILED: the remote $o is $have bytes, not the $rsz recorded; left untouched, check it by hand"; return 1
		fi
	elif [ -n "$have" ]; then
		# Not recorded: only a pending upload of this very ciphertext (a lost reply) makes it ours.
		if [ -s "$PEND/$n.rec" ] && [ "$(rdigest "$o")" = "$(pval "$n" digest)" ]; then
			record "$n" "$(pval "$n" size)" "$(pval "$n" digest)" && pend_rm "$n"
			log "confirmed $o from an earlier run"; return 0
		fi
		log "FAILED: an object $o already exists at the remote and is not a confirmed copy of this backup; left untouched"; return 1
	fi
	# The ciphertext: the pending one of an earlier run (same bytes on a retry), or a new one.
	if [ -s "$PEND/$n.rec" ] && [ -s "$PEND/$n.age" ] && [ "$(pval "$n" source)" = "$sd" ] &&
		[ "$(sha256sum < "$PEND/$n.age" | cut -d' ' -f1)" = "$(pval "$n" digest)" ]; then
		d=$(pval "$n" digest) size=$(pval "$n" size) part=$(pval "$n" tmpobj)
	else
		old=$(pval "$n" tmpobj)
		if [ -n "$old" ] && rsize "$old" >/dev/null; then rclone deletefile "$remote/$old" >/dev/null 2>&1 || true; fi
		pend_rm "$n"
		age -r "$rcp" -o "$PEND/$n.age" "$copy" || { pend_rm "$n"; log "FAILED to encrypt $n (retried next run)"; return 1; }
		d=$(sha256sum < "$PEND/$n.age" | cut -d' ' -f1) size=$(stat -c %s "$PEND/$n.age")
		part="$o.part-$(od -An -N6 -tx1 /dev/urandom | tr -d ' \n')"
		if ! { printf 'source=%s\ndigest=%s\nsize=%s\ntmpobj=%s\n' "$sd" "$d" "$size" "$part" > "$PEND/$n.rec.new" &&
			mv "$PEND/$n.rec.new" "$PEND/$n.rec"; }; then
			pend_rm "$n"; log "FAILED: cannot write the pending record for $n"; return 1
		fi
	fi
	# Upload under the temporary name of the pending record (unless an earlier run left it complete),
	# then read it back.
	if ! rsize "$part" >/dev/null || [ "$(rdigest "$part")" != "$d" ]; then
		rclone copyto "$PEND/$n.age" "$remote/$part" >/dev/null 2>&1 || log "the upload of $o reported a failure; checking the remote"
		listing || { log "FAILED: the remote could not be listed after uploading $o (retried next run)"; return 1; }
	fi
	if [ "$(rdigest "$part")" != "$d" ]; then
		if rsize "$part" >/dev/null; then rclone deletefile "$remote/$part" >/dev/null 2>&1 || log "could not remove this run's temporary upload $part"; fi
		log "FAILED: the uploaded copy of $o did not read back as sent; its temporary upload was removed (retried next run with the same encrypted copy)"
		return 1
	fi
	listing || { log "FAILED: the remote could not be listed (retried next run)"; return 1; }
	if rsize "$o" >/dev/null; then
		log "FAILED: an object $o appeared at the remote meanwhile; not overwritten (the temporary upload $part stays recorded)"; return 1
	fi
	rclone moveto "$remote/$part" "$remote/$o" >/dev/null 2>&1 || log "moving $part to $o reported a failure; checking the remote"
	listing || { log "FAILED: the remote could not be listed after the move (retried next run)"; return 1; }
	if [ "$(rdigest "$o")" = "$d" ]; then
		if record "$n" "$size" "$d" && pend_rm "$n"; then log "sent $o ($size bytes, read back and checked)"; return 0; fi
		log "FAILED: cannot record $n as sent"; return 1
	fi
	log "FAILED: $o could not be confirmed at the remote after the move (retried next run)"
	return 1
}

done_names=" "
for f in $files; do
	n=$(basename "$f")
	done_names="$done_names$n "
	send "$n" "$f" || rc=1
done
# Pending uploads of backups no longer on disk: only their own temporary uploads go.
for r in "$PEND"/*.rec; do
	[ -e "$r" ] || continue
	n=$(basename "$r" .rec)
	case "$done_names" in *" $n "*) continue ;; esac
	part=$(pval "$n" tmpobj)
	if [ -n "$part" ] && rsize "$part" >/dev/null; then rclone deletefile "$remote/$part" >/dev/null 2>&1 || { rc=1; continue; }; fi
	pend_rm "$n"
done

# Remote pruning only after a fully successful cycle (see the header).
prune_ok=no
if [ "$rc" != 0 ]; then
	log "remote pruning skipped: this cycle was not fully successful"
elif [ -n "$(ls -A "$PEND" 2>/dev/null)" ]; then
	log "remote pruning skipped: an upload is still pending"; rc=1
elif [ -e "$SPJ_VAR/state/protect-obligation" ] || [ -L "$SPJ_VAR/state/protect-obligation" ]; then
	log "remote pruning paused: a protection obligation is open"
elif [ -e "$SPJ_VAR/state/FAILED" ] || [ -e "$SPJ_VAR/state/IN_PROGRESS" ] || [ -e "$SPJ_VAR/state/PROTECT_FAILED" ] || [ -L "$SPJ_VAR/state/FAILED" ] || [ -L "$SPJ_VAR/state/IN_PROGRESS" ]; then
	log "remote pruning paused: a deploy failure is open"
elif [ -f "$SPJ_VAR/state/required-backups" ] && ! while IFS= read -r _rq || [ -n "$_rq" ]; do [ -z "$_rq" ] || grep -qxF "$_rq" "$PROTECT" 2>/dev/null || exit 1; done < "$SPJ_VAR/state/required-backups"; then
	log "remote pruning paused: a required backup is not listed"
elif { [ -e "$PROTECT" ] || [ -L "$PROTECT" ]; } && { [ -L "$PROTECT" ] || [ ! -f "$PROTECT" ] || ! cat "$PROTECT" >/dev/null 2>&1; }; then
	log "remote pruning skipped: $PROTECT cannot be read as a list"; rc=1
elif ! listing; then
	log "remote pruning skipped: the remote could not be listed"; rc=1
else
	prune_ok=yes
	: > "$work/protected"
	if [ -f "$PROTECT" ]; then
		# The last line counts even without a final newline (Correction Round 9).
		while IFS= read -r p || [ -n "$p" ]; do
			[ -n "$p" ] || continue
			if managed daily "$p" || managed plain "$p" || managed predeploy "$p" || managed release "$p"; then
				echo "$p" >> "$work/protected"
			else
				prune_ok=no
			fi
		done < "$PROTECT"
		[ "$prune_ok" = yes ] || { log "remote pruning skipped: $PROTECT holds a line that is not a backup name"; rc=1; }
	fi
fi
if [ "$prune_ok" = yes ]; then
	cutoff=$(date -d "-$keep days" +%Y-%m-%d)
	: > "$work/delfail"
	for k in daily plain predeploy; do
		: > "$work/kind"
		: > "$work/seen"
		bad=0
		while IFS= read -r line; do
			sz=${line%%;*}
			o=${line#*;}
			[ "$o" != "$line" ] || continue
			case "$o" in *.age) managed "$k" "${o%.age}" || continue ;; *) continue ;; esac
			if grep -qxF "$o" "$work/seen"; then bad=1; break; fi
			echo "$o" >> "$work/seen"
			# Confirmed: one listing, a positive size, and a sent record of that same size.
			# Empty, invalid, unrecorded or size-mismatched objects are not counted.
			case "$sz" in "" | *[!0-9]* | 0) continue ;; esac
			rrc=0
			rec=$(rec_of "${o%.age}") || rrc=$?
			if [ "$rrc" = 2 ]; then
				log "confirmation of ${o%.age} is malformed or duplicated; not counted, left untouched"
				continue
			fi
			[ "$rrc" = 0 ] || continue
			[ "${rec%% *}" = "$sz" ] || continue
			echo "$o" >> "$work/kind"
		done < "$work/list"
		if [ "$bad" = 1 ]; then
			log "remote pruning skipped: the remote listing names the same object more than once"
			rc=1
			continue
		fi
		sort -r "$work/kind" > "$work/kind.sorted"
		mv "$work/kind.sorted" "$work/kind"
		confirmed=$(wc -l < "$work/kind" | tr -d ' ')
		if [ "$confirmed" -lt "$kmin" ]; then
			# Not enough confirmed copies yet: keep every copy of this kind. The cycle itself can
			# still succeed; nothing unconfirmed is treated as part of the minimum.
			log "remote pruning skipped: fewer than $kmin confirmed $k copies"
			continue
		fi
		head -n "$kmin" "$work/kind" > "$work/keep"
		while IFS= read -r o; do
			[ -n "$o" ] || continue
			grep -qxF "$o" "$work/keep" && continue
			grep -qxF "${o%.age}" "$work/protected" && continue
			day=$(printf '%s\n' "$o" | sed -n 's/^spj-\(predeploy-\)\{0,1\}\([0-9]\{4\}-[0-9]\{2\}-[0-9]\{2\}\)_.*/\2/p')
			[ -n "$day" ] && expr "$day" \< "$cutoff" >/dev/null || continue
			if rclone deletefile "$remote/$o" >/dev/null 2>&1; then log "removed old remote copy $o"; else log "could not remove $o"; echo "$o" >> "$work/delfail"; fi
		done < "$work/kind"
	done
	[ ! -s "$work/delfail" ] || rc=1
fi

# The sent list keeps a confirmation while the remote still holds that object at the recorded size,
# including after the local file has been rotated away (Correction Round 10).
# Ambiguous evidence is kept whole until it is reconciled by hand: compaction must not drop a
# conflicting or malformed row and leave one row that a later cycle would count.
if ! cat "$SENT" >/dev/null 2>&1 || ! awk '{print}' "$SENT" > "$SENT.read"; then
	rm -f "$SENT.read"
	log "the sent list could not be read; it was left as it was"
	rc=1
elif listing; then
	if ! sent_clean; then
		rm -f "$SENT.read"
		log "confirmation list is malformed or duplicated; left untouched, check it by hand"
	else
		: > "$SENT.tmp" || { log "the sent list could not be rewritten; it was left as it was"; rc=1; }
		_cok=yes
		while IFS= read -r line || [ -n "$line" ]; do
			[ -n "$line" ] || continue
			n=${line%% *}
			cnt=$(awk -v n="$n" '$1 == n {c++} END {print c+0}' "$SENT") || { _cok=no; break; }
			nf=$(printf '%s\n' "$line" | awk '{print NF}') || { _cok=no; break; }
			if [ "$cnt" != 1 ] || [ "$nf" != 3 ]; then
				printf '%s\n' "$line" >> "$SENT.tmp" || { _cok=no; break; }
				continue
			fi
			sz=$(printf '%s\n' "$line" | awk '{print $2}')
			dg=$(printf '%s\n' "$line" | awk '{print $3}')
			case "$sz" in "" | *[!0-9]* | 0) printf '%s\n' "$line" >> "$SENT.tmp" || _cok=no; continue ;; esac
			printf '%s\n' "$dg" | grep -Eqx '[0-9a-f]{64}' || { printf '%s\n' "$line" >> "$SENT.tmp" || _cok=no; continue; }
			have=$(rsize "$n.age" || true)
			if [ -e "$B/$n" ] || [ -e "$B/plain/$n" ] || { [ -n "$have" ] && [ "$have" = "$sz" ] && [ "$sz" -gt 0 ] 2>/dev/null; }; then
				printf '%s\n' "$line" >> "$SENT.tmp" || { _cok=no; break; }
			fi
		done < "$SENT.read" || _cok=no
		rm -f "$SENT.read"
		if [ "$_cok" != yes ] || ! publish_sent "$SENT.tmp"; then
			rm -f "$SENT.tmp"
			log "the sent list could not be rewritten; it was left as it was"
			rc=1
		fi
	fi
else
	rm -f "$SENT.read"
	log "the sent list was left as it was: the remote could not be listed"
	rc=1
fi
exit $rc
