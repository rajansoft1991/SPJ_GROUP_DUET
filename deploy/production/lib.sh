# Shared settings for the SPJ_GROUP_DUET production scripts (INFRA-01). Sourced, not run.
# Every path can be changed through the environment (the tests use a temporary tree).
SPJ_ROOT=${SPJ_ROOT:-/opt/spj-group-duet}
SPJ_VAR=${SPJ_VAR:-/var/lib/spj-group-duet}
SPJ_LOG_DIR=${SPJ_LOG_DIR:-/var/log/spj-group-duet}
SPJ_CONFIG_DIR=${SPJ_CONFIG_DIR:-$SPJ_VAR/config}
SPJ_SECRETS_DIR=${SPJ_SECRETS_DIR:-$SPJ_VAR/secrets}
SPJ_STATE_DIR=${SPJ_STATE_DIR:-$SPJ_VAR/state}
SPJ_BACKUP_DIR=${SPJ_BACKUP_DIR:-$SPJ_VAR/backups}
SPJ_OWNER_USER=${SPJ_OWNER_USER:-spj_owner}
SPJ_RUNTIME_USER=${SPJ_RUNTIME_USER:-spj_runtime}
SPJ_MAINTENANCE_USER=${SPJ_MAINTENANCE_USER:-spj_maintenance}
export SPJ_ROOT SPJ_VAR SPJ_LOG_DIR SPJ_CONFIG_DIR SPJ_SECRETS_DIR SPJ_STATE_DIR SPJ_BACKUP_DIR \
	SPJ_OWNER_USER SPJ_RUNTIME_USER SPJ_MAINTENANCE_USER

# docker compose reads these, so plain "docker compose" in deploy/ (restore.sh, rollback.sh) uses the
# production files and settings once spj_env has run.
spj_env() {
	# Production uses the project "spj" and images spj-api/spj-web. The scenario tests set other
	# names (SPJ_COMPOSE_PROJECT, SPJ_IMAGE_PREFIX) so they can never touch production resources.
	export COMPOSE_PROJECT_NAME=${SPJ_COMPOSE_PROJECT:-spj}
	export SPJ_IMAGE_PREFIX=${SPJ_IMAGE_PREFIX:-spj}
	export COMPOSE_FILE="$SPJ_ROOT/deploy/docker-compose.yml:$SPJ_ROOT/deploy/production/compose.prod.yml"
	export COMPOSE_ENV_FILES="$SPJ_CONFIG_DIR/compose.env,$SPJ_SECRETS_DIR/compose.env"
	export COMPOSE_PROJECT_DIRECTORY="$SPJ_ROOT/deploy"
}

dc() { (cd "$SPJ_ROOT/deploy" && docker compose "$@"); }

# A value from one of our KEY=value files, read without running the file as shell code.
env_value() { sed -n "s/^$2=//p" "$1" | tail -n 1; }

# Exports MIGRATION_DATABASE_URL (the schema owner) for one release or setup run. It is passed to
# that one container by name (-e MIGRATION_DATABASE_URL), never on a command line and never to a
# serving container.
owner_url() {
	pw=$(env_value "$SPJ_SECRETS_DIR/owner.env" SPJ_OWNER_PASSWORD)
	[ -n "$pw" ] || { echo "no SPJ_OWNER_PASSWORD in $SPJ_SECRETS_DIR/owner.env" >&2; return 1; }
	MIGRATION_DATABASE_URL="postgres://$SPJ_OWNER_USER:$pw@db:5432/spj?sslmode=disable"
	export MIGRATION_DATABASE_URL
	unset pw
}

# Secret files must be private to the deployment user: 0600, in a 0700 folder, not inside the checkout.
check_secret_files() {
	ok=0
	case "$SPJ_SECRETS_DIR/" in "$SPJ_ROOT"/*) echo "secrets folder is inside the Git checkout" >&2; return 1 ;; esac
	for f in compose.env api.env owner.env; do
		p="$SPJ_SECRETS_DIR/$f"
		if [ ! -f "$p" ]; then echo "missing $p (run: spj-ops gen-secrets)" >&2; ok=1; continue; fi
		mode=$(stat -c %a "$p")
		[ "$mode" = 600 ] || { echo "$p has mode $mode, needs 600" >&2; ok=1; }
	done
	dmode=$(stat -c %a "$SPJ_SECRETS_DIR" 2>/dev/null || echo none)
	[ "$dmode" = 700 ] || { echo "$SPJ_SECRETS_DIR has mode $dmode, needs 700" >&2; ok=1; }
	for f in compose.env api.env; do
		[ -f "$SPJ_CONFIG_DIR/$f" ] || { echo "missing $SPJ_CONFIG_DIR/$f (run: spj-ops init-config)" >&2; ok=1; }
	done
	return $ok
}

now_utc() { date -u +%Y-%m-%dT%H:%M:%SZ; }

# --- Rollback guard (Correction Rounds 5 and 6) ---------------------------------------------------
# state/rolled-back-commits lists commits that an automatic deploy must never bring back, one per
# line: "<40-hex commit> <why>". Written by spj-ops rollback (the rolled-back-from commit and the
# commit of an open failed or interrupted deploy) and by deploy.sh resolve (the failed or
# interrupted commit). A manual deploy, or any successful deploy, clears it. Every way the file can
# be wrong refuses an automatic deploy instead of allowing it. Sourced by sh scripts (no local
# variables), so the functions use only _spj_* names and never touch a caller's variable.
SPJ_GUARD="$SPJ_STATE_DIR/rolled-back-commits"
# open_failed_commit: the commit of an open FAILED or IN_PROGRESS marker; empty when there is none.
# Fails when a marker exists but its commit cannot be read.
open_failed_commit() {
	# A FAILED written for an unresolved restore or rollback (spj-ops, Correction Round 9) names no
	# failed commit: nothing to guard.
	if [ -e "$SPJ_STATE_DIR/FAILED" ] && grep -qxE 'kind=(restore|rollback)' "$SPJ_STATE_DIR/FAILED" 2>/dev/null; then return 0; fi
	# An interrupted spj-ops restore or rollback names no failed deploy commit (Correction Round 10).
	if [ ! -e "$SPJ_STATE_DIR/FAILED" ] && [ -e "$SPJ_STATE_DIR/IN_PROGRESS" ] &&
		grep -qxE 'kind=(restore|rollback)' "$SPJ_STATE_DIR/IN_PROGRESS" 2>/dev/null; then return 0; fi
	if [ -e "$SPJ_STATE_DIR/FAILED" ]; then
		_spj_c=$(sed -n 's/^commit=//p' "$SPJ_STATE_DIR/FAILED" 2>/dev/null | head -n 1)
	elif [ -e "$SPJ_STATE_DIR/IN_PROGRESS" ]; then
		_spj_c=$(head -n 1 "$SPJ_STATE_DIR/IN_PROGRESS" 2>/dev/null | cut -d' ' -f2)
	else
		return 0
	fi
	printf '%s' "$_spj_c" | grep -Eq '^[0-9a-f]{40}$' || return 1
	echo "$_spj_c"
}
# guard_add COMMIT WHY: appends one line and proves it is there; 1 on any failure. Never through a
# link (Correction Round 7): a link, also a dangling one, is refused, and a new guard file is made
# with noclobber (O_EXCL), so a link put in place meanwhile makes the write fail instead of following it.
guard_add() {
	printf '%s' "$1" | grep -Eq '^[0-9a-f]{40}$' || return 1
	_spj_line="$1 $(printf '%s' "$2" | tr -cd 'A-Za-z0-9 ._:+-' | cut -c1-200)"
	[ ! -L "$SPJ_GUARD" ] || return 1
	if [ ! -e "$SPJ_GUARD" ]; then (set -C; : > "$SPJ_GUARD") 2>/dev/null || return 1; fi
	{ [ -f "$SPJ_GUARD" ] && [ ! -L "$SPJ_GUARD" ]; } || return 1
	{ printf '%s\n' "$_spj_line" >> "$SPJ_GUARD" && [ ! -L "$SPJ_GUARD" ] && grep -qxF "$_spj_line" "$SPJ_GUARD"; } 2>/dev/null
}
# guard_check COMMIT: 0 when not guarded; 1 when guarded (GUARD_WHY says why); 2 when the guard
# cannot be trusted (GUARD_WHY says why): not a regular file, unreadable, or a malformed line.
# shellcheck disable=SC2034 # GUARD_WHY is read by the callers
guard_check() {
	GUARD_WHY=
	[ -e "$SPJ_GUARD" ] || [ -L "$SPJ_GUARD" ] || return 0
	if [ ! -f "$SPJ_GUARD" ] || [ -L "$SPJ_GUARD" ]; then GUARD_WHY="$SPJ_GUARD is malformed (not a regular file)"; return 2; fi
	if ! _spj_g=$(cat "$SPJ_GUARD" 2>/dev/null) || [ ! -r "$SPJ_GUARD" ]; then GUARD_WHY="$SPJ_GUARD cannot be read"; return 2; fi
	if printf '%s\n' "$_spj_g" | grep -v '^$' | grep -Evq '^[0-9a-f]{40} [^[:cntrl:]]+$'; then
		GUARD_WHY="$SPJ_GUARD is malformed (a line is not '<40-hex commit> <why>')"; return 2
	fi
	_spj_w=$(printf '%s\n' "$_spj_g" | grep "^$1 " | head -n 1 | cut -d' ' -f2-)
	[ -n "$_spj_w" ] || return 0
	GUARD_WHY=$_spj_w
	return 1
}

# --- Deployed-commit record (Correction Round 7) -------------------------------------------------
# current_check: sets CUR to the commit in state/current_commit, or to nothing when no commit was ever
# recorded (no such file: a first install). Returns 1 with CURRENT_WHY when the record exists but
# cannot be trusted: not a regular file (a link, also to a valid record, or a folder), unreadable,
# empty, or not exactly one 40-hex commit. Callers refuse then: an empty value must never pass for
# "no previous release" (that skips the ancestry, back-out and guard checks).
# shellcheck disable=SC2034 # CUR and CURRENT_WHY are read by the callers
current_check() {
	CUR='' CURRENT_WHY=''
	_spj_f="$SPJ_STATE_DIR/current_commit"
	if [ ! -e "$_spj_f" ] && [ ! -L "$_spj_f" ]; then return 0; fi
	if [ -L "$_spj_f" ] || [ ! -f "$_spj_f" ]; then CURRENT_WHY="it is not a regular file"; return 1; fi
	if ! _spj_c=$(cat "$_spj_f" 2>/dev/null) || [ ! -r "$_spj_f" ]; then CURRENT_WHY="it cannot be read"; return 1; fi
	if [ -z "$_spj_c" ]; then CURRENT_WHY="it is empty"; return 1; fi
	if ! printf '%s\n' "$_spj_c" | grep -Eqx '[0-9a-f]{40}' || [ "$(printf '%s\n' "$_spj_c" | wc -l)" != 1 ]; then
		CURRENT_WHY="it is not exactly one commit"; return 1
	fi
	CUR=$_spj_c
}
# state_write FILE VALUE: writes one line to a state file through a new file in the same folder and a
# rename, so a link at FILE is replaced, never written through. 1 on any failure.
state_write() {
	# A link goes first (mv onto a link to a folder would move the file into that folder); a real
	# folder at FILE is refused.
	[ ! -L "$1" ] || rm -f "$1" || return 1
	[ ! -d "$1" ] || return 1
	_spj_t=$(mktemp "$1.XXXXXX" 2>/dev/null) || return 1
	if printf '%s\n' "$2" > "$_spj_t" 2>/dev/null && chmod 644 "$_spj_t" && mv -f "$_spj_t" "$1" 2>/dev/null; then
		[ ! -L "$1" ] && [ "$(cat "$1" 2>/dev/null)" = "$2" ]
	else
		rm -f "$_spj_t"; return 1
	fi
}

# state_links: prints every state file path that is a symbolic link (Correction Round 8). The deploy,
# resolve, restore and rollback refuse while any is, so no marker, record, list or lock is ever read
# through or written through a link (a dangling IN_PROGRESS link would otherwise pass "no marker").
state_links() {
	for _spj_n in current_commit previous_commit FAILED IN_PROGRESS rolled-back-commits protected-backups required-backups PROTECT_FAILED protect-obligation protect-hold deploy.lock offsite-sent offsite.lock autovacuum-paused; do
		[ ! -L "$SPJ_STATE_DIR/$_spj_n" ] || echo "$SPJ_STATE_DIR/$_spj_n"
	done
}

# backup_ours NAME: NAME is exactly a file name that backup.sh writes (daily, plain or pre-deploy);
# such a file must have its checksum record (Correction Round 9).
backup_ours() {
	printf '%s\n' "$1" | grep -Eqx 'spj-[0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{6}(-[2-9])?\.(dump|sql\.gz)|spj-predeploy-[0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{6}-[0-9a-f]{12}(-[2-9])?\.dump'
}
# protect_name NAME: a backup name that may be listed in protected-backups.
protect_name() {
	case "$1" in "" | . | .. | *[!A-Za-z0-9._-]*) return 1 ;; esac
	return 0
}
# protect_list_ok FILE: missing is an empty list. An existing file must be a regular readable file
# whose every line, including a last line without a newline, is one backup name.
protect_list_ok() {
	[ -e "$1" ] || [ -L "$1" ] || return 0
	[ ! -L "$1" ] && [ -f "$1" ] && [ -r "$1" ] || return 1
	while IFS= read -r _spj_p || [ -n "$_spj_p" ]; do
		[ -n "$_spj_p" ] || return 1
		protect_name "$_spj_p" || return 1
	done < "$1"
}
# protect_names_kept FILE COPY: every name in COPY is still an exact line of FILE.
protect_names_kept() {
	[ -f "$2" ] || return 0
	while IFS= read -r _spj_p || [ -n "$_spj_p" ]; do
		[ -n "$_spj_p" ] || return 1
		grep -qxF "$_spj_p" "$1" || return 1
	done < "$2"
}
# protect_restore FILE COPY: put the saved original back. COPY empty means the list did not exist.
protect_restore() {
	if [ -n "$2" ] && [ -f "$2" ]; then
		mv -f "$2" "$1" || return 1
	else
		rm -f "$1" || return 1
	fi
}
# protect_add FILE NAME: copy the old list, prove the copy matches, build the new list, validate it,
# and only then publish. A failed read, copy, write, rename or readback leaves the original names.
protect_add() {
	_spj_f=$1 _spj_n=$2
	protect_name "$_spj_n" || return 1
	[ ! -L "$_spj_f" ] || return 1
	protect_list_ok "$_spj_f" || return 1
	if [ -f "$_spj_f" ] && grep -qxF "$_spj_n" "$_spj_f"; then
		grep -qxF "$_spj_n" "$_spj_f"
		return
	fi
	_spj_old=
	if [ -e "$_spj_f" ]; then
		[ -f "$_spj_f" ] || return 1
		_spj_old=$(mktemp "$_spj_f.old.XXXXXX" 2>/dev/null) || return 1
		cp "$_spj_f" "$_spj_old" || { rm -f "$_spj_old"; return 1; }
		cmp -s "$_spj_f" "$_spj_old" || { rm -f "$_spj_old"; return 1; }
		protect_list_ok "$_spj_old" || { rm -f "$_spj_old"; return 1; }
	fi
	_spj_t=$(mktemp "$_spj_f.XXXXXX" 2>/dev/null) || { rm -f "$_spj_old"; return 1; }
	{
		if [ -n "$_spj_old" ]; then
			while IFS= read -r _spj_p || [ -n "$_spj_p" ]; do
				printf '%s\n' "$_spj_p"
			done < "$_spj_old" || exit 1
		fi
		printf '%s\n' "$_spj_n"
	} > "$_spj_t" || { rm -f "$_spj_t" "$_spj_old"; return 1; }
	protect_list_ok "$_spj_t" || { rm -f "$_spj_t" "$_spj_old"; return 1; }
	grep -qxF "$_spj_n" "$_spj_t" || { rm -f "$_spj_t" "$_spj_old"; return 1; }
	protect_names_kept "$_spj_t" "$_spj_old" || { rm -f "$_spj_t" "$_spj_old"; return 1; }
	mv -f "$_spj_t" "$_spj_f" || { rm -f "$_spj_t" "$_spj_old"; return 1; }
	if ! protect_list_ok "$_spj_f" || ! grep -qxF "$_spj_n" "$_spj_f" || ! protect_names_kept "$_spj_f" "$_spj_old"; then
		protect_restore "$_spj_f" "$_spj_old" || true
		rm -f "$_spj_old"
		return 1
	fi
	rm -f "$_spj_old"
	return 0
}
# obligation_add NAME: independent proof, written before either list is appended. Resolve, deploy
# and pruning stay blocked until every obligated name is listed in protected-backups.
obligation_add() {
	protect_name "$1" || return 1
	[ ! -L "$SPJ_STATE_DIR/protect-obligation" ] || return 1
	protect_add "$SPJ_STATE_DIR/protect-obligation" "$1"
}
# obligation_open: an obligation file exists and is not yet proven by the protection list.
obligation_open() {
	_spj_ob="$SPJ_STATE_DIR/protect-obligation"
	[ -e "$_spj_ob" ] || [ -L "$_spj_ob" ] || return 1
	[ ! -L "$_spj_ob" ] && [ -f "$_spj_ob" ] && [ -r "$_spj_ob" ] || return 0
	protect_list_ok "$_spj_ob" || return 0
	while IFS= read -r _spj_p || [ -n "$_spj_p" ]; do
		[ -n "$_spj_p" ] || return 0
		grep -qxF "$_spj_p" "$SPJ_STATE_DIR/protected-backups" 2>/dev/null || return 0
	done < "$_spj_ob"
	return 1
}
# hold_note NAME: remember a name this operation is protecting only for itself. A name that was
# already listed stays a permanent or incident protection and is not recorded here.
hold_note() {
	protect_name "$1" || return 1
	if [ -f "$SPJ_STATE_DIR/protected-backups" ] && grep -qxF "$1" "$SPJ_STATE_DIR/protected-backups"; then
		return 0
	fi
	[ ! -L "$SPJ_STATE_DIR/protect-hold" ] || return 1
	protect_add "$SPJ_STATE_DIR/protect-hold" "$1"
}
# hold_release: drop only this operation's temporary holds. Other names stay.
hold_release() {
	_spj_hold="$SPJ_STATE_DIR/protect-hold"
	_spj_prot="$SPJ_STATE_DIR/protected-backups"
	[ -e "$_spj_hold" ] || [ -L "$_spj_hold" ] || return 0
	[ ! -L "$_spj_hold" ] && [ -f "$_spj_hold" ] || return 1
	protect_list_ok "$_spj_hold" || return 1
	if [ -e "$_spj_prot" ] || [ -L "$_spj_prot" ]; then
		protect_list_ok "$_spj_prot" || return 1
		_spj_t=$(mktemp "$_spj_prot.XXXXXX" 2>/dev/null) || return 1
		: > "$_spj_t" || { rm -f "$_spj_t"; return 1; }
		while IFS= read -r _spj_line || [ -n "$_spj_line" ]; do
			[ -n "$_spj_line" ] || { rm -f "$_spj_t"; return 1; }
			if grep -qxF "$_spj_line" "$_spj_hold"; then
				continue
			fi
			printf '%s\n' "$_spj_line" >> "$_spj_t" || { rm -f "$_spj_t"; return 1; }
		done < "$_spj_prot"
		protect_list_ok "$_spj_t" || { rm -f "$_spj_t"; return 1; }
		mv -f "$_spj_t" "$_spj_prot" || { rm -f "$_spj_t"; return 1; }
		protect_list_ok "$_spj_prot" || return 1
		while IFS= read -r _spj_line || [ -n "$_spj_line" ]; do
			[ -n "$_spj_line" ] || return 1
			grep -qxF "$_spj_line" "$_spj_prot" && return 1
		done < "$_spj_hold"
	fi
	rm -f "$_spj_hold" || return 1
	[ ! -e "$_spj_hold" ] && [ ! -L "$_spj_hold" ] || return 1
	return 0
}
# clean_close: verified success or verified clean back-out. Temporary holds of this operation go;
# the obligation goes only after those holds are released. Incident names that were already listed stay.
# A failed removal, or a required state file that is still present, is a failure.
clean_close() {
	hold_release || return 1
	for _spj_close in required-backups PROTECT_FAILED protect-obligation; do
		rm -f "$SPJ_STATE_DIR/$_spj_close" || return 1
		[ ! -e "$SPJ_STATE_DIR/$_spj_close" ] && [ ! -L "$SPJ_STATE_DIR/$_spj_close" ] || return 1
	done
	[ ! -e "$SPJ_STATE_DIR/protect-hold" ] && [ ! -L "$SPJ_STATE_DIR/protect-hold" ] || return 1
	return 0
}
# sum_text TEXT NAME: the digest of TEXT when it is exactly one checksum record for NAME
# ("<64 hex>  NAME"); fails otherwise (the same rule as backup.sh's sum_record).
sum_text() {
	case "$1" in *"
"*) return 1 ;; esac
	[ "${1#*  }" = "$2" ] || return 1
	_spj_d=${1%%  *}
	printf '%s\n' "$_spj_d" | grep -Eqx '[0-9a-f]{64}' || return 1
	echo "$_spj_d"
}
