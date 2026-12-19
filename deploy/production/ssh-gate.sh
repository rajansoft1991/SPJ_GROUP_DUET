#!/bin/sh
# SSH forced command for the two GitHub Actions keys (INFRA-01). Installed by root as
# /usr/local/sbin/spj-ssh-gate (root-owned, so the deployment user cannot change it), and named in
# ~spjdeploy/.ssh/authorized_keys once per key, with the key's mode as its argument:
#
#   command="/usr/local/sbin/spj-ssh-gate check-key",restrict ssh-ed25519 AAAA... (VPS_CHECK_SSH_KEY)
#   command="/usr/local/sbin/spj-ssh-gate deploy-key",restrict ssh-ed25519 AAAA... (VPS_SSH_KEY)
#
# "restrict" turns off port, agent and X11 forwarding and the terminal. Then:
#   check-key   may run only:  check                      (the read-only server check)
#   deploy-key  may run only:  status | deploy <40-hex> [run-id [manual]]
# A key line without a mode, or any other command, is refused and logged (first 80 safe characters).
set -eu
SPJ_ROOT=${SPJ_ROOT:-/opt/spj-group-duet}
SPJ_LOG_DIR=${SPJ_LOG_DIR:-/var/log/spj-group-duet}
keymode=${1:-}
cmdline=${SSH_ORIGINAL_COMMAND:-}

note() {
	mkdir -p "$SPJ_LOG_DIR" 2>/dev/null || true
	safe=$(printf '%s' "$cmdline" | tr -cd 'A-Za-z0-9 ._-' | cut -c1-80)
	printf '%s gate %s key=%s from=%s cmd="%s"\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$1" \
		"$(printf '%s' "$keymode" | tr -cd 'a-z-')" "$(printf %s "${SSH_CLIENT:-local}" | cut -d" " -f1 | tr -cd '0-9a-f.:')" "$safe" \
		>> "$SPJ_LOG_DIR/ssh-gate.log" 2>/dev/null || true
}
refuse() {
	note refused
	case "$keymode" in
		check-key) echo "refused: this key may only run: check" >&2 ;;
		deploy-key) echo "refused: this key may only run: status, deploy <40-hex commit> [run id [manual]]" >&2 ;;
		*) echo "refused: the key has no gate mode" >&2 ;;
	esac
	exit 126
}

# One line, plain words only: no shell characters can reach anything below.
case "$cmdline" in *[!A-Za-z0-9\ ._-]*) refuse ;; esac
set -f
# shellcheck disable=SC2086 # split on purpose, globbing is off
set -- $cmdline
set +f
case "$keymode:${1:-}" in
check-key:check)
	[ $# -eq 1 ] || refuse
	note allowed
	exec sh "$SPJ_ROOT/deploy/production/server-check.sh" ;;
deploy-key:status)
	[ $# -eq 1 ] || refuse
	note allowed
	exec sh "$SPJ_ROOT/deploy/production/deploy.sh" status ;;
deploy-key:deploy)
	{ [ $# -eq 2 ] || [ $# -eq 3 ] || [ $# -eq 4 ]; } || refuse
	printf '%s' "$2" | grep -Eq '^[0-9a-f]{40}$' || refuse
	[ $# -eq 2 ] || printf '%s' "$3" | grep -Eq '^[0-9]{1,20}$' || refuse
	[ $# -lt 4 ] || [ "$4" = manual ] || refuse
	note allowed
	# The deploy script of the commit already on the server runs first; it refuses anything but the
	# tip of origin/main. It runs in its own session with its output in a log file, so a dropped SSH
	# connection never stops a deploy half-way; the output is streamed back while it runs.
	mkdir -p "$SPJ_LOG_DIR"
	log="$SPJ_LOG_DIR/deploy-$(date -u +%Y%m%dT%H%M%SZ)-$(printf '%.12s' "$2").log"
	setsid sh "$SPJ_ROOT/deploy/production/deploy.sh" deploy "$2" "${3:-}" ${4:+"$4"} > "$log" 2>&1 < /dev/null &
	pid=$!
	tail -n +1 --pid="$pid" -f "$log" 2>/dev/null || true
	rc=0
	wait "$pid" || rc=$?
	ls -1t "$SPJ_LOG_DIR"/deploy-*.log 2>/dev/null | tail -n +51 | while read -r f; do rm -f "$f"; done
	exit "$rc" ;;
*) refuse ;;
esac
