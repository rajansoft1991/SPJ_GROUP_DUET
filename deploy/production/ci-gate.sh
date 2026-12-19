#!/bin/sh
# Decides whether a commit of main may be deployed (INFRA-01). Used by .github/workflows/deploy.yml
# before any SSH; tested with synthetic run lists in tests/static-tests.sh.
#
#   ci-gate.sh MODE SHA TIP CI_RUNS.json INFRA_RUNS.json [TRIGGER]
#
# MODE is auto (started by a finished workflow) or manual (started by hand). SHA is the commit to
# deploy, TIP the current tip of main. Each JSON file is the answer of
#   GET /repos/{owner}/{repo}/actions/workflows/{file}/runs?head_sha=SHA&branch=main&event=push
# for ci.yml and infra.yml. For each workflow the newest run for exactly SHA decides. TRIGGER (auto
# only) is ci or infra: the workflow whose completion started this check.
#
# Prints DECISION=deploy|wait|skip|refuse and REASON=..., and exits
#   0 deploy;
#   3 wait: the other workflow is still to finish; its own completion starts the check again;
#   4 skip (auto only, nothing wrong): the commit is no longer the tip (a newer push deploys
#     instead), or both passed and the OTHER workflow finished last, so its check deploys; this keeps
#     two workflows finishing together from starting two deploys;
#   1 refuse.
# In manual mode a wait or a stale commit is a refusal. Missing, failed and cancelled runs never deploy.
set -eu
mode=${1:-} sha=${2:-} tip=${3:-} ci=${4:-} infra=${5:-} trigger=${6:-}
out() { echo "DECISION=$1"; echo "REASON=$2"; case "$1" in deploy) exit 0 ;; wait) exit 3 ;; skip) exit 4 ;; *) exit 1 ;; esac; }
case "$mode" in auto | manual) ;; *) out refuse "mode must be auto or manual" ;; esac
if [ "$mode" = auto ]; then case "$trigger" in ci | infra) ;; *) out refuse "auto mode needs the trigger: ci or infra" ;; esac; fi
printf '%s' "$sha" | grep -Eq '^[0-9a-f]{40}$' || out refuse "not a full commit: $sha"
printf '%s' "$tip" | grep -Eq '^[0-9a-f]{40}$' || out refuse "the tip of main could not be read"
if [ "$sha" != "$tip" ]; then
	[ "$mode" = auto ] && out skip "stale: $sha is not the tip of main ($tip); the newer commit deploys instead"
	out refuse "stale: $sha is not the tip of main ($tip)"
fi

# state FILE: success | pending | missing | failed:<conclusion> | unreadable
state() {
	[ -r "$1" ] || { echo unreadable; return; }
	jq -r --arg sha "$sha" '
		if (.workflow_runs | type) != "array" then "unreadable" else
		[.workflow_runs[] | select(.head_sha == $sha and .head_branch == "main" and .event == "push")]
		| sort_by(.run_number, .run_attempt) | last
		| if . == null then "missing"
		  elif .status != "completed" then "pending"
		  elif .conclusion == "success" then "success"
		  else "failed:" + (.conclusion // "unknown") end end' "$1" 2>/dev/null || echo unreadable
}
# finished FILE: when the deciding run last changed (its completion), ISO 8601 UTC.
finished() {
	jq -r --arg sha "$sha" '[.workflow_runs[] | select(.head_sha == $sha and .head_branch == "main" and .event == "push")]
		| sort_by(.run_number, .run_attempt) | last | .updated_at // ""' "$1" 2>/dev/null || true
}
c=$(state "$ci") i=$(state "$infra")
reason="CI $c, infrastructure scenarios $i"
case "$c:$i" in
	success:success)
		[ "$mode" = manual ] && out deploy "$reason, on $sha"
		ct=$(finished "$ci") it=$(finished "$infra")
		# The workflow that finished last deploys; on a tie (or an unreadable time) the scenarios do.
		last=infra
		if [ -n "$ct" ] && [ -n "$it" ] && [ "$(printf '%s\n%s\n' "$ct" "$it" | sort | tail -n 1)" = "$ct" ] && [ "$ct" != "$it" ]; then last=ci; fi
		[ "$trigger" = "$last" ] || out skip "$reason; the other workflow finished last and its check deploys"
		out deploy "$reason, on $sha" ;;
	failed:* | *:failed:* | unreadable:* | *:unreadable) out refuse "$reason" ;;
esac
# Missing or pending on one side, and nothing failed.
[ "$mode" = auto ] && out wait "$reason"
out refuse "$reason (a manual deploy needs both finished and passed)"
