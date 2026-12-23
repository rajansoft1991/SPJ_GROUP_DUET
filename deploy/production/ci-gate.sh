#!/bin/sh
# Decides whether a commit of main may be deployed (INFRA-01). Used by .github/workflows/deploy.yml
# before any SSH; tested with synthetic run lists in tests/static-tests.sh.
#
#   ci-gate.sh MODE SHA TIP CI_RUNS.json INFRA_RUNS.json [STATUSES.json]
#
# MODE is auto (started by a finished workflow) or manual (started by hand). SHA is the commit to
# deploy and TIP the current tip of main; deploy.yml passes the TIP itself as SHA in auto mode, so an
# automatic run always decides on the newest commit, whatever commit's workflow started it. Each
# runs file is the answer of
#   GET /repos/{owner}/{repo}/actions/workflows/{file}/runs?head_sha=SHA&branch=main&event=push
# for ci.yml and infra.yml; for each workflow the newest run for exactly SHA decides. STATUSES is the
# answer of GET /repos/{owner}/{repo}/commits/SHA/statuses: the deploy job writes the status
# "spj/production-deploy" on the commit it deployed.
#
# Prints DECISION=deploy|wait|skip|refuse and REASON=..., and exits
#   0 deploy;
#   3 wait: the other workflow is still to finish; its own completion starts a new check;
#   4 skip (auto only, nothing wrong): the commit is no longer the tip, or it already carries a
#     successful "spj/production-deploy" status (an earlier run deployed it);
#   1 refuse.
# Why no eligible deploy is lost (docs/PRODUCTION.md, section 6): every completion of either workflow
# on main starts a run; GitHub keeps the newest pending run of the concurrency group and cancels older
# pending ones, and the newest run decides on the tip at the time it runs. A missing or unreadable
# status file never skips (the server's verified "already deployed" check makes a repeat harmless).
# In manual mode a wait or a stale commit is a refusal. Missing, failed and cancelled runs never deploy.
set -eu
mode=${1:-} sha=${2:-} tip=${3:-} ci=${4:-} infra=${5:-} statuses=${6:-}
out() { echo "DECISION=$1"; echo "REASON=$2"; case "$1" in deploy) exit 0 ;; wait) exit 3 ;; skip) exit 4 ;; *) exit 1 ;; esac; }
case "$mode" in auto | manual) ;; *) out refuse "mode must be auto or manual" ;; esac
printf '%s' "$sha" | grep -Eq '^[0-9a-f]{40}$' || out refuse "not a full commit: $sha"
printf '%s' "$tip" | grep -Eq '^[0-9a-f]{40}$' || out refuse "the tip of main could not be read"
if [ "$sha" != "$tip" ]; then
	[ "$mode" = auto ] && out skip "stale: $sha is not the tip of main ($tip); the newer commit's run decides"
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
# deployed: "yes" when the newest "spj/production-deploy" status on SHA is success.
deployed() {
	[ -n "$statuses" ] && [ -r "$statuses" ] || { echo unknown; return; }
	jq -r 'if type != "array" then "unknown" else
		([.[] | select(.context == "spj/production-deploy")] | sort_by(.created_at, .id) | last
		 | if . == null then "no" elif .state == "success" then "yes" else "no" end) end' "$statuses" 2>/dev/null || echo unknown
}
c=$(state "$ci") i=$(state "$infra")
reason="CI $c, infrastructure scenarios $i"
case "$c:$i" in
	success:success)
		if [ "$mode" = auto ] && [ "$(deployed)" = yes ]; then out skip "$reason; $sha is already deployed (spj/production-deploy success)"; fi
		out deploy "$reason, on $sha" ;;
	failed:* | *:failed:* | unreadable:* | *:unreadable) out refuse "$reason" ;;
esac
# Missing or pending on one side, and nothing failed.
[ "$mode" = auto ] && out wait "$reason"
out refuse "$reason (a manual deploy needs both finished and passed)"
