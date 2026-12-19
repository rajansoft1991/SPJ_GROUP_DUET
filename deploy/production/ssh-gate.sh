#!/bin/sh
# SSH forced command for the GitHub Actions deploy key (INFRA-01). Installed by root as
# /usr/local/sbin/spj-ssh-gate (root-owned, so the deployment user cannot change it), and named in
# ~spjdeploy/.ssh/authorized_keys for that one key:
#
#   command="/usr/local/sbin/spj-ssh-gate",restrict ssh-ed25519 AAAA... github-actions-spj-deploy
#
# "restrict" turns off port, agent and X11 forwarding and the terminal. The key can then run only:
#   check                      the read-only server check
#   status                     deploy.sh status
#   deploy <40-hex> [run-id]   deploy.sh deploy
# Anything else is refused and logged. The command arrives in SSH_ORIGINAL_COMMAND.
set -eu
SPJ_ROOT=${SPJ_ROOT:-/opt/spj-group-duet}
SPJ_LOG_DIR=${SPJ_LOG_DIR:-/var/log/spj-group-duet}
cmdline=${SSH_ORIGINAL_COMMAND:-}

note() {
	mkdir -p "$SPJ_LOG_DIR" 2>/dev/null || true
	# Only the first 80 safe characters of a refused command are logged.
	safe=$(printf '%s' "$cmdline" | tr -cd 'A-Za-z0-9 ._-' | cut -c1-80)
	printf '%s gate %s from=%s cmd="%s"\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$1" "$(printf %s "${SSH_CLIENT:-local}" | cut -d" " -f1)" "$safe" \
		>> "$SPJ_LOG_DIR/ssh-gate.log" 2>/dev/null || true
}
refuse() { note refused; echo "refused: allowed commands are check, status, deploy <40-hex commit> [run id]" >&2; exit 126; }

# One line, plain words only: no shell characters can reach anything below.
case "$cmdline" in *[!A-Za-z0-9\ ._-]*) refuse ;; esac
set -f
# shellcheck disable=SC2086 # split on purpose, globbing is off
set -- $cmdline
set +f
case "${1:-}" in
check)
	[ $# -eq 1 ] || refuse
	note allowed
	exec sh "$SPJ_ROOT/deploy/production/server-check.sh" ;;
status)
	[ $# -eq 1 ] || refuse
	note allowed
	exec sh "$SPJ_ROOT/deploy/production/deploy.sh" status ;;
deploy)
	{ [ $# -eq 2 ] || [ $# -eq 3 ]; } || refuse
	printf '%s' "$2" | grep -Eq '^[0-9a-f]{40}$' || refuse
	[ $# -eq 2 ] || printf '%s' "$3" | grep -Eq '^[0-9]{1,20}$' || refuse
	note allowed
	# The deploy script of the commit already on the server runs first; it refuses anything but the
	# tip of origin/main. It runs in its own session with its output in a log file, so a dropped SSH
	# connection never stops a deploy half-way; the output is streamed back while it runs.
	mkdir -p "$SPJ_LOG_DIR"
	log="$SPJ_LOG_DIR/deploy-$(date -u +%Y%m%dT%H%M%SZ)-$(printf '%.12s' "$2").log"
	setsid sh "$SPJ_ROOT/deploy/production/deploy.sh" deploy "$2" "${3:-}" > "$log" 2>&1 < /dev/null &
	pid=$!
	tail -n +1 --pid="$pid" -f "$log" 2>/dev/null || true
	rc=0
	wait "$pid" || rc=$?
	ls -1t "$SPJ_LOG_DIR"/deploy-*.log 2>/dev/null | tail -n +51 | while read -r f; do rm -f "$f"; done
	exit "$rc" ;;
*) refuse ;;
esac
