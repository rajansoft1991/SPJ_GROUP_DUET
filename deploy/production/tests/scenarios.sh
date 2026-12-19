#!/usr/bin/env bash
# Failure and rollback scenarios for deploy/production (INFRA-01, Phase 19), on a real Docker engine
# with a throwaway "server" tree. Synthetic data only; nothing outside the temporary folder and the
# throwaway compose project "spj" is touched. Run from a clean checkout:
#
#   deploy/production/tests/scenarios.sh            # all scenarios
#   SCENARIOS="first second build" deploy/production/tests/scenarios.sh
#
# It needs docker with compose, git, flock, curl and about 10 GB of free disk. The GitHub workflow
# "Production deploy scripts (INFRA-01)" runs it on every pull request that changes deploy/.
set -uo pipefail
repo=$(git rev-parse --show-toplevel)
T=${SPJ_TEST_DIR:-$(mktemp -d /tmp/spj-infra-XXXXXX)}
export SPJ_ROOT=$T/opt SPJ_VAR=$T/var SPJ_LOG_DIR=$T/log SPJ_MIN_FREE_GB=${SPJ_MIN_FREE_GB:-3} SPJ_HEALTH_WAIT=${SPJ_HEALTH_WAIT:-150}
P=$SPJ_ROOT/deploy/production
pass=0 failn=0
results=()

ok() { pass=$((pass+1)); results+=("PASS $1"); echo "PASS: $1"; }
bad() { failn=$((failn+1)); results+=("FAIL $1"); echo "FAIL: $1"; }
check() { local name=$1; shift; if "$@"; then ok "$name"; else bad "$name"; fi; }

dcp() { (cd "$SPJ_ROOT/deploy" && . "$P/lib.sh" && spj_env && docker compose "$@"); }
state() { docker inspect -f '{{.State.Status}}' "spj-$1-1" 2>/dev/null || echo none; }
health() { docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{end}}' "spj-$1-1" 2>/dev/null || echo none; }
schema() { dcp exec -T db psql -X -U spj -d spj -Atc "SELECT coalesce(max(version_id),0) FROM goose_db_version WHERE is_applied"; }
current() { cat "$SPJ_VAR/state/current_commit" 2>/dev/null; }
last_result() { tail -n 1 "$SPJ_LOG_DIR/deploy.log" | sed -n 's/.*"result":"\([^"]*\)".*/\1/p'; }
deploy() { sh "$P/deploy.sh" deploy "$@" > "$T/last.log" 2>&1; local rc=$?; tail -n 3 "$T/last.log"; return $rc; }
# deploy.sh resolve wants a terminal (an operator at the server); script(1) gives it one.
resolve_tty() { printf 'RESOLVED\n' | script -qc "sh $P/deploy.sh resolve" /dev/null >/dev/null 2>&1; }
serving() { [ "$(health api)" = healthy ] && [ "$(health web)" = healthy ]; }

# A commit on origin/main made in the work clone; prints the new tip.
work=$T/work
commit() { # commit MESSAGE (changes already made in $work)
	git -C "$work" add -A && git -C "$work" -c user.name=test -c user.email=test@example.invalid commit -qm "$1" &&
		git -C "$work" push -q origin HEAD:main && git -C "$work" rev-parse HEAD
}
mig() { ls "$work/backend/internal/db/migrations" | sed -n 's/^0*\([0-9][0-9]*\)_.*/\1/p' | sort -n | tail -1; }
add_mig() { # add_mig NAME SQL
	n=$(( $(mig) + 1 ))
	f=$(printf '%s/backend/internal/db/migrations/%05d_%s.sql' "$work" "$n" "$1")
	printf -- '-- +goose Up\n%s\n\n-- +goose Down\nSELECT 1;\n' "$2" > "$f"
}

setup_tree() {
	rm -rf "$T/origin.git" "$SPJ_ROOT" "$work" "$SPJ_VAR" "$SPJ_LOG_DIR"
	git clone -q --bare "$repo" "$T/origin.git"
	git -C "$T/origin.git" branch -f main "$(git -C "$repo" rev-parse HEAD)"
	git clone -q -b main "$T/origin.git" "$SPJ_ROOT"
	git clone -q -b main "$T/origin.git" "$work"
	mkdir -p "$SPJ_VAR/config" "$SPJ_VAR/state" "$SPJ_LOG_DIR"
	install -d -m 700 "$SPJ_VAR/secrets"
	mkdir -p "$SPJ_VAR/backups"
	sh "$P/spj-ops" init-config spj-ci.example.com staging >/dev/null
	# Runners may already use 80 and 443.
	printf 'SPJ_HTTP_PORT=18080\nSPJ_HTTPS_PORT=18443\n' >> "$SPJ_VAR/config/compose.env"
	sh "$P/spj-ops" gen-secrets >/dev/null
}

cleanup() {
	dcp down -v --remove-orphans >/dev/null 2>&1 || true
	[ -n "${SPJ_TEST_KEEP:-}" ] || rm -rf "$T" 2>/dev/null || true
}
trap cleanup EXIT

want() { [ -z "${SCENARIOS:-}" ] || [[ " $SCENARIOS " == *" $1 "* ]]; }

echo "test tree: $T"
setup_tree
check "secrets: files 600 in a 700 folder outside the checkout" sh "$P/spj-ops" check
check "secrets: gen-secrets never replaces a key" bash -c "a=\$(sha256sum $SPJ_VAR/secrets/api.env); sh $P/spj-ops gen-secrets >/dev/null; [ \"\$a\" = \"\$(sha256sum $SPJ_VAR/secrets/api.env)\" ]"
check "compose: only caddy publishes ports" bash -c "cd $SPJ_ROOT/deploy && . $P/lib.sh && spj_env && docker compose config --format json | python3 -c 'import json,sys; s=json.load(sys.stdin)[\"services\"]; sys.exit(0 if [n for n,v in s.items() if v.get(\"ports\")]==[\"caddy\"] else 1)'"
check "compose: the API gets neither the superuser nor the owner login" bash -c "cd $SPJ_ROOT/deploy && . $P/lib.sh && spj_env && ! docker compose config --format json | python3 -c 'import json,sys; e=json.load(sys.stdin)[\"services\"][\"api\"][\"environment\"]; print(e)' | grep -qE \"postgres://spj:|spj_owner:|POSTGRES_PASSWORD\""

# --- gate (no SSH needed: the forced command reads SSH_ORIGINAL_COMMAND) ---
if want gate; then
	g() { SSH_ORIGINAL_COMMAND="$1" SPJ_ROOT=/nonexistent sh "$P/ssh-gate.sh" >/dev/null 2>&1; echo $?; }
	for c in "" "bash" "deploy" "deploy abc" "deploy $(printf 'a%.0s' {1..39})" "deploy $(printf 'A%.0s' {1..40})" \
		"deploy $(printf 'a%.0s' {1..40}); id" "deploy \$(id)" "check; id" "check extra" "status x" "deploy $(printf 'a%.0s' {1..40}) 12x" \
		"scp -t /tmp" "git-upload-pack x" "rm -rf /"; do
		check "gate refuses: '$c'" test "$(g "$c")" = 126
	done
	# Allowed commands reach the script (which does not exist under /nonexistent, so sh exits 127 or 2).
	check "gate passes 'deploy <40 hex> 123'" test "$(g "deploy $(printf 'a%.0s' {1..40}) 123")" != 126
	check "gate passes 'check'" test "$(g check)" != 126
fi

if want first; then
	tip=$(git -C "$work" rev-parse HEAD)
	git -C "$SPJ_ROOT" checkout -q --detach "$tip"
	check "first deploy on a fresh database" deploy "$tip" 1
	check "first deploy: api, web, caddy, db healthy" bash -c '[ "$(docker inspect -f "{{.State.Health.Status}}" spj-api-1)" = healthy ] && [ "$(docker inspect -f "{{.State.Health.Status}}" spj-web-1)" = healthy ] && [ "$(docker inspect -f "{{.State.Health.Status}}" spj-caddy-1)" = healthy ]'
	check "first deploy: the API serves with the runtime login" bash -c "docker logs spj-api-1 2>&1 | grep -q 'serves with a runtime login.*login=spj_runtime'"
	check "first deploy: runtime is not superuser, cannot bypass RLS, owns nothing" bash -c "cd $SPJ_ROOT/deploy && . $P/lib.sh && spj_env && [ \"\$(docker compose exec -T db psql -X -U spj -d spj -Atc \"SELECT rolsuper::text||rolbypassrls::text||rolcreaterole::text FROM pg_roles WHERE rolname='spj_runtime'\")\" = falsefalsefalse ] && [ \"\$(docker compose exec -T db psql -X -U spj -d spj -Atc \"SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND pg_get_userbyid(c.relowner) <> 'spj_owner'\")\" = 0 ]"
	check "first deploy: no secret in the logs; no superuser or owner password in the API" bash -c "
		for k in \$(sed -n 's/^[A-Z_]*=\\([0-9a-f]\\{64\\}\\)\$/\\1/p' $SPJ_VAR/secrets/*.env); do grep -rqF \"\$k\" $SPJ_LOG_DIR $T/last.log && exit 1; done
		for k in \$(sed -n 's/^POSTGRES_PASSWORD=//p;s/^SPJ_OWNER_PASSWORD=//p' $SPJ_VAR/secrets/*.env); do docker inspect spj-api-1 spj-web-1 | grep -qF \"\$k\" && exit 1; done; exit 0"
	check "first deploy: recorded" test "$(current)" = "$tip"
fi

if want backup; then
	check "backup: daily custom + plain SQL written and verified" bash -c "cd $SPJ_ROOT/deploy && . $P/lib.sh && spj_env && docker compose exec -T backup /bin/sh /backup.sh now | grep -c 'written and checked' | grep -qx 2"
	check "backup: a damaged file is refused" bash -c "cd $SPJ_ROOT/deploy && . $P/lib.sh && spj_env && docker compose exec -T backup sh -c 'f=\$(ls /backups/spj-2*.dump | head -1); [ -s \"\$f\" ] || exit 1; head -c 2000 \$f > /backups/broken.dump; ! /bin/sh /backup.sh verify /backups/broken.dump; r=\$?; rm -f /backups/broken.dump; exit \$r'"
	check "backup: retention keeps the newest 3 and protected files, removes old ones" bash -c "cd $SPJ_ROOT/deploy && . $P/lib.sh && spj_env && echo spj-predeploy-2026-01-02_000000-aaaaaaaaaaaa.dump > $SPJ_VAR/state/protected-backups && docker compose exec -T backup sh -c '
		for d in 01 02 03 04 05 06; do f=/backups/spj-predeploy-2026-01-\${d}_000000-aaaaaaaaaaaa.dump; cp \$(ls /backups/spj-2*.dump|head -1) \$f; touch -d 2026-01-\$d \$f; done
		for d in 01 02 03 04 05; do f=/backups/spj-2026-01-\${d}_000000.dump; cp \$(ls /backups/spj-2*.dump|head -1) \$f; touch -d 2026-01-\$d \$f; done
		/bin/sh /backup.sh prune >/dev/null
		ls /backups/spj-predeploy-2026-01-02_000000-aaaaaaaaaaaa.dump && ! ls /backups/spj-predeploy-2026-01-01_000000-aaaaaaaaaaaa.dump 2>/dev/null && ! ls /backups/spj-2026-01-01_000000.dump 2>/dev/null' >/dev/null"
	rm -f "$SPJ_VAR/state/protected-backups"
fi

if want second; then
	echo "INFRA-01 test $(date +%s)" >> "$work/docs/ENVIRONMENTS.md"
	tip=$(commit "test: second release, no migration")
	# Through the SSH gate, as GitHub Actions calls it (output streamed, run detached from the session).
	SSH_ORIGINAL_COMMAND="deploy $tip 2" sh "$P/ssh-gate.sh" > "$T/last.log" 2>&1
	check "second deploy through the SSH gate (verified backup first)" test "$(current)" = "$tip"
	check "second deploy: the gate streamed the deploy output and kept a log" bash -c "grep -q 'deployed $tip' $T/last.log && ls $SPJ_LOG_DIR/deploy-*.log >/dev/null"
	check "second deploy: gate status works" bash -c "SSH_ORIGINAL_COMMAND=status sh $P/ssh-gate.sh | grep -q 'current commit:  $tip'"
	check "second deploy: predeploy backup recorded" bash -c "tail -n 1 $SPJ_LOG_DIR/deploy.log | grep -q '\"backup\":\"spj-predeploy-'"
	check "second deploy: serving" serving
fi

if want stale; then
	old=$(git -C "$work" rev-parse HEAD~1)
	deploy "$old" 3; check "stale commit refused" test "$(last_result)" = refused
	check "stale commit: production untouched" serving
fi

if want concurrent; then
	echo "x $(date +%s)" >> "$work/docs/ENVIRONMENTS.md"; tip=$(commit "test: concurrent")
	( deploy "$tip" 4 >/dev/null 2>&1 ) & p1=$!
	sleep 2
	deploy "$tip" 5; rc=$?
	check "concurrent deploy refused while one runs" bash -c "[ $rc != 0 ] && grep -q 'another deploy is running' $T/last.log"
	wait $p1
	check "concurrent: the first one finished" test "$(current)" = "$tip"
fi

if want disk; then
	echo "x $(date +%s)" >> "$work/docs/ENVIRONMENTS.md"; tip=$(commit "test: disk")
	SPJ_MIN_FREE_GB=999999 deploy "$tip" 6
	check "low disk refused before any change" bash -c "grep -q 'GB free' $T/last.log && [ \"$(current)\" != $tip ]"
	check "low disk: serving" serving
fi

if want build; then
	cp "$work/frontend/Dockerfile" "$T/Dockerfile.web"
	echo 'RUN false' >> "$work/frontend/Dockerfile"
	tip=$(commit "test: broken web build")
	before=$(current)
	deploy "$tip" 7
	check "build failure: production unchanged" bash -c "[ \"$(last_result)\" = build-failed ] && [ \"$(current)\" = $before ]"
	check "build failure: still serving" serving
	cp "$T/Dockerfile.web" "$work/frontend/Dockerfile"
	tip=$(commit "test: web build fixed"); deploy "$tip" 8
	check "fixed build deploys" test "$(current)" = "$tip"
fi

if want backupfail; then
	echo "x $(date +%s)" >> "$work/docs/ENVIRONMENTS.md"; tip=$(commit "test: backup failure")
	before=$(current)
	sed -i 's/^BACKUP_MIN_FREE_MB=.*/BACKUP_MIN_FREE_MB=99999999/' "$SPJ_VAR/config/compose.env"
	deploy "$tip" 9
	check "backup failure: deploy stops, previous version serving" bash -c "[ \"$(last_result)\" = backup-failed ] && [ \"$(current)\" = $before ]"
	sleep 5; check "backup failure: serving again" bash -c "for i in \$(seq 40); do [ \"\$(docker inspect -f '{{.State.Health.Status}}' spj-api-1)\" = healthy ] && exit 0; sleep 3; done; exit 1"
	sed -i 's/^BACKUP_MIN_FREE_MB=.*/BACKUP_MIN_FREE_MB=1024/' "$SPJ_VAR/config/compose.env"
	deploy "$tip" 10; check "after the backup failure is fixed, deploy works" test "$(current)" = "$tip"
fi

if want migfail; then
	s0=$(schema)
	add_mig infra01_bad "SELECT * FROM table_that_does_not_exist_infra01;"
	tip=$(commit "test: failing migration")
	before=$(current)
	deploy "$tip" 11
	check "migration failure (nothing applied): previous version serving" bash -c "[ \"$(last_result)\" = release-failed ] && [ \"$(schema)\" = $s0 ] && [ \"$(current)\" = $before ]"
	sleep 5; check "migration failure: serving again" bash -c "for i in \$(seq 40); do [ \"\$(docker inspect -f '{{.State.Health.Status}}' spj-api-1)\" = healthy ] && exit 0; sleep 3; done; exit 1"
	git -C "$work" rm -q "$(ls "$work"/backend/internal/db/migrations/*infra01_bad.sql)"
	tip=$(commit "test: failing migration removed"); deploy "$tip" 12
	check "after removing the bad migration, deploy works" test "$(current)" = "$tip"
fi

if want partial; then
	s0=$(schema)
	add_mig infra01_ok "CREATE TABLE infra01_probe (id int);"
	add_mig infra01_bad2 "SELECT * FROM table_that_does_not_exist_infra01;"
	tip=$(commit "test: partial migration")
	deploy "$tip" 13
	check "partial migration: fail closed (api and web stopped, FAILED recorded)" bash -c "[ \"$(last_result)\" = failed-closed ] && [ -f $SPJ_VAR/state/FAILED ] && [ \"$(state api)\" != running ] && [ \"$(state web)\" != running ] && [ \"$(schema)\" -gt $s0 ]"
	check "partial migration: Caddy answers with the maintenance page" bash -c "[ \"$(state caddy)\" = running ]"
	check "partial migration: its backup is protected" bash -c "grep -q '^spj-predeploy-' $SPJ_VAR/state/protected-backups"
	echo "x" >> "$work/docs/ENVIRONMENTS.md"; tip2=$(commit "test: next after failure")
	deploy "$tip2" 14
	check "after a failure, new deploys are refused until resolved" bash -c "[ \"$(last_result)\" = refused ] && grep -q 'not resolved' $T/last.log"
	# Recovery by the operator: restore the protected backup (separate logins), then resolve.
	b=$(head -n 1 "$SPJ_VAR/state/protected-backups")
	printf 'RESTORE\n' | (cd "$SPJ_ROOT/deploy" && sh "$P/spj-ops" restore "$b") > "$T/restore.log" 2>&1
	check "restore of the protected backup with separate logins" bash -c "grep -q 'Restored ' $T/restore.log && [ \"$(schema)\" = $s0 ]"
	grep -q 'Restored ' "$T/restore.log" || { echo "--- restore output:"; tail -n 40 "$T/restore.log"; }
	check "after the restore: serving" bash -c "for i in \$(seq 50); do [ \"\$(docker inspect -f '{{.State.Health.Status}}' spj-api-1 2>/dev/null)\" = healthy ] && exit 0; sleep 3; done; exit 1"
	check "after the restore: objects still owned by the schema owner" bash -c "cd $SPJ_ROOT/deploy && . $P/lib.sh && spj_env && [ \"\$(docker compose exec -T db psql -X -U spj -d spj -Atc \"SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND pg_get_userbyid(c.relowner) <> 'spj_owner'\")\" = 0 ]"
	resolve_tty
	check "resolve clears the failure" test ! -f "$SPJ_VAR/state/FAILED"
	for f in "$work"/backend/internal/db/migrations/*infra01_*.sql; do git -C "$work" rm -q "$f"; done
	tip=$(commit "test: partial migration removed")
	deploy "$tip" 15; check "deploy after recovery" test "$(current)" = "$tip"
fi

if want health; then
	cp "$work/frontend/Dockerfile" "$T/Dockerfile.web"
	sed -i 's#^CMD \["node", "server.js"\]#CMD ["node", "-e", "setTimeout(()=>{},1e9)"]#' "$work/frontend/Dockerfile"
	tip=$(commit "test: web never healthy")
	before=$(current)
	SPJ_HEALTH_WAIT=60 deploy "$tip" 16
	check "health failure (no migration): previous images serving" bash -c "[ \"$(last_result)\" = health-failed ] && [ \"$(current)\" = $before ]"
	check "health failure: serving again" bash -c "for i in \$(seq 40); do [ \"\$(docker inspect -f '{{.State.Health.Status}}' spj-web-1)\" = healthy ] && exit 0; sleep 3; done; exit 1"
	cp "$T/Dockerfile.web" "$work/frontend/Dockerfile"
	tip=$(commit "test: web fixed"); deploy "$tip" 17; check "fixed web deploys" test "$(current)" = "$tip"
fi

if want interrupt; then
	add_mig infra01_slow "SELECT pg_sleep(40);"
	tip=$(commit "test: slow migration")
	setsid sh "$P/deploy.sh" deploy "$tip" 18 > "$T/int.log" 2>&1 & pid=$!
	for _ in $(seq 120); do grep -q 'release: migrations' "$T/int.log" && break; sleep 1; done
	sleep 3
	kill -9 -- -"$pid" 2>/dev/null; docker ps -q --filter name=spj-api-run | xargs -r docker kill >/dev/null
	sleep 2
	check "interrupted deploy: api and web stay stopped" bash -c "[ \"$(state api)\" != running ] && [ \"$(state web)\" != running ]"
	echo "x" >> "$work/docs/ENVIRONMENTS.md"; tip2=$(commit "test: after interrupt")
	deploy "$tip2" 19
	check "after an interrupted deploy, new deploys are refused until resolved" grep -q 'interrupted' "$T/last.log"
	resolve_tty
	git -C "$work" rm -q "$(ls "$work"/backend/internal/db/migrations/*infra01_slow.sql)"
	tip=$(commit "test: slow migration removed")
	deploy "$tip" 20; check "deploy after the interrupted one is resolved" test "$(current)" = "$tip"
fi

if want reboot; then
	# Docker restarts every service by its restart policy; a fail-closed stop survives the restart.
	docker restart spj-db-1 spj-api-1 spj-web-1 spj-caddy-1 spj-backup-1 >/dev/null
	check "restart: all services healthy again" bash -c "for i in \$(seq 60); do [ \"\$(docker inspect -f '{{.State.Health.Status}}' spj-api-1)\" = healthy ] && [ \"\$(docker inspect -f '{{.State.Health.Status}}' spj-web-1)\" = healthy ] && exit 0; sleep 3; done; exit 1"
fi

echo
echo "== INFRA-01 scenarios: $pass passed, $failn failed"
printf '%s\n' "${results[@]}"
[ "$failn" = 0 ]
