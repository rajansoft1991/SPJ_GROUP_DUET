#!/usr/bin/env bash
# Fast tests for the production scripts and workflows (INFRA-01). No Docker, no network, no secret:
# synthetic fixtures only. Run from a checkout: deploy/production/tests/static-tests.sh
#   1. SSH gate: each key mode allows only its own commands.
#   2. server-check.sh: allowlisted output; synthetic secret values never appear; no temp files;
#      an incomplete check is NOT READY.
#   3. ci-gate.sh: deploy only when CI and the infrastructure scenarios both passed on the exact tip.
#   4. Workflow policy: manual workflows only from main and in protected environments, no piped SSH,
#      deploy gated on both workflows, scenarios on every push to main without secrets.
set -uo pipefail
repo=$(git rev-parse --show-toplevel)
P=$repo/deploy/production
T=$(mktemp -d)
trap 'rm -rf "$T"' EXIT
pass=0 failn=0
ok() { pass=$((pass + 1)); echo "PASS: $1"; }
bad() { failn=$((failn + 1)); echo "FAIL: $1"; }
check() { local _cn=$1; shift; if "$@"; then ok "$_cn"; else bad "$_cn"; fi; }

# --- 1. SSH gate ---------------------------------------------------------------------------------
# A stand-in code folder whose scripts only say that they ran, so allowed paths are visible.
fake=$T/root
mkdir -p "$fake/deploy/production"
# Each run of a stand-in script is also appended to ran.log, so a refused command that still reached a
# script would be counted.
printf '#!/bin/sh\necho CHECK-RAN\necho check >> %s/ran.log\n' "$T" > "$fake/deploy/production/server-check.sh"
printf '#!/bin/sh\necho "DEPLOY-RAN $*"\necho "deploy $*" >> %s/ran.log\n' "$T" > "$fake/deploy/production/deploy.sh"
gate() { SSH_ORIGINAL_COMMAND="$2" SPJ_ROOT=$fake SPJ_LOG_DIR=$T/glog sh "$P/ssh-gate.sh" $1 2>/dev/null; }
h40=$(printf 'a%.0s' {1..40})
check "gate: check key runs the check" bash -c "[ \"\$(SSH_ORIGINAL_COMMAND=check SPJ_ROOT=$fake SPJ_LOG_DIR=$T/glog sh $P/ssh-gate.sh check-key)\" = CHECK-RAN ]"
check "gate: deploy key runs status" test "$(gate deploy-key status)" = "DEPLOY-RAN status"
check "gate: deploy key runs deploy <sha> <run>" bash -c "SSH_ORIGINAL_COMMAND='deploy $h40 77' SPJ_ROOT=$fake SPJ_LOG_DIR=$T/glog sh $P/ssh-gate.sh deploy-key | grep -qx 'DEPLOY-RAN deploy $h40 77'"
check "gate: deploy key runs deploy <sha> <run> manual" bash -c "SSH_ORIGINAL_COMMAND='deploy $h40 78 manual' SPJ_ROOT=$fake SPJ_LOG_DIR=$T/glog sh $P/ssh-gate.sh deploy-key | grep -qx 'DEPLOY-RAN deploy $h40 78 manual'"
for c in "deploy $h40" status "check x" "sh -s" "bash" ""; do
	gate check-key "$c" >/dev/null; rc=$?
	check "gate: check key refuses '$c'" test "$rc" = 126
done
for c in check "deploy $h40;id" "deploy \$(id)" "deploy ${h40}0" "deploy $h40 1 2" "deploy $h40 1 auto" "deploy $h40 manual" "deploy $h40 1 manual x" "status now" "sh -s"; do
	gate deploy-key "$c" >/dev/null; rc=$?
	check "gate: deploy key refuses '$c'" test "$rc" = 126
done
for c in check status "deploy $h40"; do
	gate "" "$c" >/dev/null; rc=$?
	check "gate: key line without a mode refuses '$c'" test "$rc" = 126
done
check "gate: nothing refused ever reached a script (only the 4 allowed runs)" bash -c "[ \$(wc -l < $T/ran.log) = 4 ] && [ \$(grep -c ' refused ' $T/glog/ssh-gate.log) -ge 16 ]"
# The assertion above must fail when a refused command does reach a script.
echo "deploy smuggled" >> "$T/ran.log"
check "gate: the run counter catches a refused command that reached a script" bash -c "! [ \$(wc -l < $T/ran.log) = 4 ]"

# --- 2. server-check.sh --------------------------------------------------------------------------
S=$T/srv
mkdir -p "$S/var/config" "$S/var/secrets" "$S/var/state" "$S/var/backups" "$S/ssh/sshd_config.d" "$S/home/.ssh" "$S/root/deploy"
chmod 750 "$S/var/config" "$S/var/state" "$S/var/backups"; chmod 700 "$S/var/secrets"
MARK=SYNTHSECRET7731
for f in compose.env api.env owner.env; do printf 'JWT_SECRET=%s-%s\nPOSTGRES_PASSWORD=%s-pw\n' "$MARK" "$f" "$MARK" > "$S/var/secrets/$f"; chmod 600 "$S/var/secrets/$f"; done
printf 'DOMAIN=%s.example\n' "$MARK" > "$S/var/config/compose.env"; printf 'X=%s\n' "$MARK" > "$S/var/config/api.env"
printf '{"log-driver":"json-file","log-opts":{"max-size":"10m","max-file":"3"},"registry-mirrors":["https://%s.example"]}\n' "$MARK" > "$S/daemon.json"
printf 'PasswordAuthentication no\nPermitRootLogin no\n# %s\n' "$MARK" > "$S/ssh/sshd_config"
ssh-keygen -q -t ed25519 -N '' -C "$MARK-keycomment" -f "$T/k1" && ssh-keygen -q -t ed25519 -N '' -C "$MARK-oldkey" -f "$T/k2"
ssh-keygen -q -t ed25519 -N '' -C "$MARK-deploy" -f "$T/kd" && ssh-keygen -q -t ed25519 -N '' -C "$MARK-owner" -f "$T/ko"
pub1=$(cut -d' ' -f2 "$T/k1.pub")
fpr() { ssh-keygen -lf "$T/$1.pub" | awk '{print $2}'; }
G=$S/nogate
# Synthetic keys: kd = deploy, k1 = check, ko = owner, k2 = an old key that should be gone.
akd="command=\"$G deploy-key\",restrict $(cat "$T/kd.pub")" akc="command=\"$G check-key\",restrict $(cat "$T/k1.pub")"
ako=$(cat "$T/ko.pub") akx=$(cat "$T/k2.pub")
printf '%s\n' "$akd" "$akc" "$ako" "$akx" > "$S/home/.ssh/authorized_keys"
printf 'deploy %s\ncheck %s\nowner %s\n' "$(fpr kd)" "$(fpr k1)" "$(fpr ko)" > "$S/var/config/allowed-ssh-keys"
git -C "$S/root" init -q && git -C "$S/root" -c user.email=t@e.invalid -c user.name=t commit -q --allow-empty -m init
mkdir -p "$T/tmpwatch"
sc() { HTTPS_PROXY='' https_proxy='' ALL_PROXY='' all_proxy='' TMPDIR=$T/tmpwatch HOME=$S/home SPJ_ROOT=$S/root SPJ_VAR=$S/var SPJ_DAEMON_JSON=$S/daemon.json SPJ_SSHD_DIR=$S/ssh SPJ_DOMAIN=${SCD:-localhost} \
	SPJ_GATE=$S/nogate sh "$P/server-check.sh" > "$T/sc.out" 2>&1; echo $? > "$T/sc.rc"; }
sc
check "server check: every line is PASS, FAIL, UNKNOWN or the summary" bash -c "! grep -vE '^(PASS|FAIL|UNKNOWN|PENDING) +[^:]+: |^SUMMARY: ' $T/sc.out"
check "server check: no synthetic secret, comment, config value or key material in the output" bash -c "! grep -qE '$MARK|$pub1|BEGIN|ssh-ed25519' $T/sc.out"
check "server check: an unapproved (old) key is counted, not shown" bash -c "grep -q '^FAIL    authorized keys: 4 keys, 1 unapproved' $T/sc.out && ! grep -q SHA256 $T/sc.out"
check "server check: log rotation read without printing daemon settings" grep -q '^PASS    docker log rotation' "$T/sc.out"
check "server check: secret files reported by mode only" grep -q '^PASS    secrets/owner.env: present, mode 600' "$T/sc.out"
check "server check: incomplete check is NOT READY with exit 1" bash -c "grep -q 'NOT READY' $T/sc.out && [ \$(cat $T/sc.rc) = 1 ] && ! grep -q ': READY' $T/sc.out"
check "server check: no fixed temporary path or temp file in the script, nothing left in TMPDIR" bash -c "! grep -qE '/tmp|mktemp' $P/server-check.sh && [ -z \"\$(ls -A $T/tmpwatch)\" ]"
chmod 644 "$S/var/secrets/api.env"; sc
check "server check: a readable secret file is a FAIL" grep -q '^FAIL    secrets/api.env: mode 644, want 600' "$T/sc.out"

# Correction Round 8: approved fingerprints alone are not enough; each automation key needs its own
# role's gate and restrict, the deploy and check keys must be two different keys, owner keys keep
# full access, and anything missing, doubled, differently restricted or unreadable is not READY.
AK=$S/home/.ssh/authorized_keys AL=$S/var/config/allowed-ssh-keys
goodlist=$(cat "$AL")
akcase() { # akcase NAME WANT_PREFIX AUTHORIZED_LINES...: the authorized keys line of the check
	local name=$1 want=$2; shift 2
	printf '%s\n' "$@" > "$AK"; chmod 600 "$AK"; sc
	if grep -q "^$want" "$T/sc.out" && ! grep -qE 'SHA256|ssh-ed25519|AAAA|'"$MARK" "$T/sc.out"; then ok "ssh keys: $name"
	else bad "ssh keys: $name (got: $(grep -E 'authorized keys|approved key list' "$T/sc.out" | tr '\n' ' '))"; fi
}
akcase "deploy and check gated and restricted, owner unrestricted: PASS" "PASS    authorized keys: 3 keys" "$akd" "$akc" "$ako"
check "  the approved key list passes (1 deploy, 1 check, owner)" grep -q '^PASS    approved key list: 1 deploy key, 1 separate check key, 1 owner keys' "$T/sc.out"
akcase "restrict before the command is accepted too" "PASS    authorized keys" "restrict,command=\"$G deploy-key\" $(cat "$T/kd.pub")" "$akc" "$ako"
akcase "approved deploy key with no gate and no restrict: FAIL" "FAIL    authorized keys" "$(cat "$T/kd.pub")" "$akc" "$ako"
akcase "deploy key gated as the check key: FAIL" "FAIL    authorized keys" "command=\"$G check-key\",restrict $(cat "$T/kd.pub")" "$akc" "$ako"
akcase "deploy key gated but without restrict: FAIL" "FAIL    authorized keys" "command=\"$G deploy-key\" $(cat "$T/kd.pub")" "$akc" "$ako"
akcase "deploy key with an extra option (port forwarding back on): FAIL" "FAIL    authorized keys" "command=\"$G deploy-key\",restrict,port-forwarding $(cat "$T/kd.pub")" "$akc" "$ako"
akcase "deploy key gated through another program: FAIL" "FAIL    authorized keys" "command=\"/bin/sh deploy-key\",restrict $(cat "$T/kd.pub")" "$akc" "$ako"
akcase "check key missing: FAIL" "FAIL    authorized keys" "$akd" "$ako"
akcase "deploy key missing: FAIL" "FAIL    authorized keys" "$akc" "$ako"
akcase "deploy key twice: FAIL" "FAIL    authorized keys" "$akd" "$akd" "$akc" "$ako"
akcase "deploy key also unrestricted on a second line: FAIL" "FAIL    authorized keys" "$akd" "$(cat "$T/kd.pub")" "$akc" "$ako"
akcase "an unreadable key line: FAIL" "FAIL    authorized keys" "$akd" "$akc" "$ako" "ssh-ed25519 not-a-key"
akcase "owner key under a forced command (admin access lost): FAIL" "FAIL    authorized keys" "$akd" "$akc" "command=\"$G check-key\",restrict $ako"
akcase "listed owner key missing: FAIL" "FAIL    authorized keys" "$akd" "$akc"
printf '%s\n' "$akd" "$akc" "$ako" > "$AK"; chmod 620 "$AK"; sc
check "ssh keys: authorized_keys writable by the group: FAIL" grep -q '^FAIL    authorized keys: .*mode 620' "$T/sc.out"
chmod 600 "$AK"
printf 'deploy %s\ncheck %s\nowner %s\n' "$(fpr kd)" "$(fpr kd)" "$(fpr ko)" > "$AL"
akcase "one key listed as both deploy and check (not separate keys): list FAIL" "FAIL    approved key list" "$akd" "command=\"$G check-key\",restrict $(cat "$T/kd.pub")" "$ako"
check "  and the authorized keys are not READY either" grep -q '^FAIL    authorized keys' "$T/sc.out"
printf 'deploy %s\nowner %s\n' "$(fpr kd)" "$(fpr ko)" > "$AL"
akcase "list without a check key: list FAIL" "FAIL    approved key list" "$akd" "$ako"
printf '%s\n' "$(fpr kd)" "$(fpr k1)" > "$AL"
akcase "list of bare fingerprints without roles: list FAIL" "FAIL    approved key list" "$akd" "$akc"
rm -f "$AL"
akcase "no approved key list: UNKNOWN" "UNKNOWN authorized keys: not checked" "$akd" "$akc" "$ako"
printf '%s\n' "$goodlist" > "$T/al-real"; ln -s "$T/al-real" "$AL"
akcase "approved key list is a link: UNKNOWN" "UNKNOWN approved key list" "$akd" "$akc" "$ako"
rm -f "$AL"; printf '%s\n' "$goodlist" > "$AL"
printf '%s\n' "$akd" "$akc" "$ako" > "$AK"; chmod 000 "$AK"
if [ "$(id -u)" != 0 ]; then sc; check "ssh keys: unreadable authorized_keys: UNKNOWN" grep -q '^UNKNOWN authorized keys: not readable' "$T/sc.out"; fi
chmod 600 "$AK"
check "ssh keys: no case printed a key, fingerprint or comment" bash -c "! grep -qE 'SHA256|$MARK' $T/sc.out"

# Correction Round 8: before the first deploy (no current_commit), HTTPS that is not served yet is
# PENDING; a domain that does not resolve is still a FAIL; once deployed, no HTTPS is a FAIL.
rm -f "$S/var/state/current_commit"; sc
check "first deploy: HTTPS not served yet (connection refused) is PENDING, not FAIL" bash -c "grep -q '^PENDING https health: not served yet: expected before the first deploy' $T/sc.out && grep -q '^PENDING https certificate' $T/sc.out && ! grep -q '^FAIL    https' $T/sc.out"
check "  the summary counts it as PENDING and still says NOT READY while other checks fail" bash -c "grep -q '^SUMMARY: .* 2 PENDING, .*: NOT READY' $T/sc.out"
SCD=spj-unresolvable.invalid sc
check "first deploy: a domain that does not resolve is a FAIL" bash -c "grep -q '^FAIL    https health: the domain does not resolve' $T/sc.out && grep -q '^FAIL    https certificate' $T/sc.out"
printf '%s\n' "$(printf 'a%.0s' {1..40})" > "$S/var/state/current_commit"; sc
check "deployed (current_commit recorded): HTTPS not served is a FAIL" bash -c "grep -q '^FAIL    https health: not served' $T/sc.out && grep -q '^FAIL    https certificate: none served yet' $T/sc.out && ! grep -q '^PENDING' $T/sc.out"
ln -sf /nonexistent "$S/var/state/current_commit"; sc
check "a current_commit that is a link counts as deployed: FAIL, not PENDING" bash -c "grep -q '^FAIL    https health' $T/sc.out && ! grep -q '^PENDING' $T/sc.out"
rm -f "$S/var/state/current_commit"

# Correction Round 9: a last record without a final newline is read like any other, in the approved
# list and in authorized_keys (also in the duplicate check). Same inventories with and without it.
nonl() { printf '%s\n' "$@" | head -c -1; }   # the lines, the last without its newline
akcase_nl() { # akcase_nl NAME WANT LINES...: the case twice, last line with and without a newline
	local name=$1 want=$2; shift 2
	printf '%s\n' "$@" > "$AK"; chmod 600 "$AK"; sc; local a; a=$(grep -E '^(PASS|FAIL|UNKNOWN) +authorized keys' "$T/sc.out" | cut -c1-7)
	nonl "$@" > "$AK"; chmod 600 "$AK"; sc; local b; b=$(grep -E '^(PASS|FAIL|UNKNOWN) +authorized keys' "$T/sc.out" | cut -c1-7)
	if [ "$a" = "$want" ] && [ "$b" = "$want" ] && ! grep -qE 'SHA256|ssh-ed25519|AAAA|'"$MARK" "$T/sc.out"; then ok "ssh keys, final newline or not: $name"
	else bad "ssh keys, final newline or not: $name (with: '$a', without: '$b', want '$want')"; fi
}
akcase_nl "approved inventory: PASS both ways" "PASS   " "$akd" "$akc" "$ako"
akcase_nl "an unapproved final record: FAIL both ways" "FAIL   " "$akd" "$akc" "$ako" "$akx"
akcase_nl "a duplicate final record: FAIL both ways" "FAIL   " "$akd" "$akc" "$ako" "$akd"
akcase_nl "a malformed final record: FAIL both ways" "FAIL   " "$akd" "$akc" "$ako" "ssh-ed25519 not-a-key"
nonl "deploy $(fpr kd)" "check $(fpr k1)" "owner $(fpr ko)" > "$AL"
akcase_nl "approved list whose last record (owner) has no newline: PASS both ways" "PASS   " "$akd" "$akc" "$ako"
nonl "deploy $(fpr kd)" "check $(fpr k1)" "check $(fpr k2)" > "$AL"
printf '%s\n' "$akd" "$akc" "$ako" > "$AK"; sc
check "ssh keys: a second check key as the list's unterminated last record: list FAIL" grep -q '^FAIL    approved key list' "$T/sc.out"
printf '%s\n' "$goodlist" > "$AL"; printf '%s\n' "$akd" "$akc" "$ako" > "$AK"; chmod 600 "$AK"

# Correction Round 9: HTTPS readiness with every other check passing (synthetic host: stub commands
# and files). PENDING only for a confirmed absence of any HTTPS listener before the first deploy.
F=$T/full; FB=$F/bin
mkdir -p "$FB" "$F/var/config" "$F/var/secrets" "$F/var/state" "$F/var/backups" "$F/home/.ssh" "$F/ssh"
chmod 750 "$F/var/config" "$F/var/state" "$F/var/backups"; chmod 700 "$F/var/secrets"
for f in compose.env api.env owner.env; do echo "X=$MARK" > "$F/var/secrets/$f"; chmod 600 "$F/var/secrets/$f"; done
echo "DOMAIN=app.example.test" > "$F/var/config/compose.env"; echo "Y=1" > "$F/var/config/api.env"
printf 'ID=ubuntu\nVERSION_ID="24.04"\n' > "$F/os-release"
printf 'MemTotal: 16384000 kB\nSwapTotal: 4194304 kB\n' > "$F/meminfo"
printf '{"log-opts":{"max-size":"10m","max-file":"3"}}\n' > "$F/daemon.json"
gate=$(readlink -f "$(command -v sh)")
printf '%s\n' "command=\"$gate deploy-key\",restrict $(cat "$T/kd.pub")" "command=\"$gate check-key\",restrict $(cat "$T/k1.pub")" "$ako" > "$F/home/.ssh/authorized_keys"
chmod 600 "$F/home/.ssh/authorized_keys"
printf '%s\n' "$goodlist" > "$F/var/config/allowed-ssh-keys"
git init -q --bare "$F/origin.git"
git clone -q "$F/origin.git" "$F/root" 2>/dev/null; git -C "$F/root" -c user.email=t@e.invalid -c user.name=t commit -q --allow-empty -m init
git -C "$F/root" push -q origin HEAD:main 2>/dev/null
stub() { printf '#!/bin/sh\n%s\n' "$2" > "$FB/$1"; chmod +x "$FB/$1"; }
stub nproc 'echo 4'
stub df 'echo "Filesystem 1024-blocks Used Available Capacity Mounted"; echo "/dev/x 100000000 10000000 90000000 10% /"'
stub timedatectl 'echo yes'
stub docker 'case "$1 $2" in "version --format") echo 29.1.3 ;; "compose version") echo 2.29.0 ;; *) exit 1 ;; esac'
stub ss 'echo "LISTEN 0 128 0.0.0.0:22 0.0.0.0:*"; echo "LISTEN 0 128 0.0.0.0:80 0.0.0.0:*"; echo "LISTEN 0 128 0.0.0.0:443 0.0.0.0:*"'
stub systemctl 'echo active'
stub sudo 'case "$*" in "-n ufw status") echo "Status: active" ;; "-n sshd -T") printf "passwordauthentication no\npermitrootlogin no\n" ;; *) exit 1 ;; esac'
stub getent 'echo "10.0.0.5 STREAM app.example.test"'
stub ip 'echo "2: eth0 inet 10.0.0.5/24 brd 10.0.0.255 scope global eth0"'
stub curl 'printf "%s" "${STUB_CODE:-000}"; exit "${STUB_CURL:-7}"'
stub openssl 'case "$1" in s_client) [ -z "${STUB_CERT:-}" ] || echo CERT ;; x509) [ -n "$(cat)" ] && echo "notAfter=$(date -d "+60 days" "+%b %d %H:%M:%S %Y GMT")" ;; esac'
fsc() { # fsc: the full synthetic check; output in $T/fsc.out, exit status in $T/fsc.rc
	env PATH="$FB:$PATH" HOME="$F/home" SPJ_ROOT="$F/root" SPJ_VAR="$F/var" SPJ_DAEMON_JSON="$F/daemon.json" SPJ_SSHD_DIR="$F/ssh" \
		SPJ_DOMAIN=app.example.test SPJ_GATE="$gate" SPJ_OS_RELEASE="$F/os-release" SPJ_MEMINFO="$F/meminfo" \
		sh "$P/server-check.sh" > "$T/fsc.out" 2>&1; echo $? > "$T/fsc.rc"
}
if [ "$(stat -c '%U %a' "$gate")" = "root 755" ]; then
	printf '%s\n' "$(printf 'a%.0s' {1..40})" > "$F/var/state/current_commit"
	STUB_CURL=0 STUB_CODE=200 STUB_CERT=1 fsc
	check "full check, deployed, working HTTPS, every check passing: READY, exit 0" \
		bash -c "grep -q '^SUMMARY: .* 0 FAIL, 0 UNKNOWN: READY\$' $T/fsc.out && [ \$(cat $T/fsc.rc) = 0 ] && ! grep -qE '^(FAIL|UNKNOWN|PENDING)' $T/fsc.out"
	rm -f "$F/var/state/current_commit"
	STUB_CURL=7 fsc
	check "first deploy, connection refused and no certificate (genuine absence): READY FOR FIRST DEPLOY, exit 0" \
		bash -c "grep -q 'READY FOR FIRST DEPLOY' $T/fsc.out && [ \$(cat $T/fsc.rc) = 0 ] && [ \$(grep -c '^PENDING' $T/fsc.out) = 2 ]"
	STUB_CURL=60 STUB_CERT=1 fsc
	check "first deploy, a certificate that fails trust (curl 60), 60 days left: NOT READY" \
		bash -c "grep -q ': NOT READY' $T/fsc.out && [ \$(cat $T/fsc.rc) = 1 ] && grep -q '^FAIL    https health: the certificate presented fails verification' $T/fsc.out && grep -q '^FAIL    https certificate: presented but not verified' $T/fsc.out"
	STUB_CURL=51 STUB_CERT=1 fsc
	check "first deploy, a certificate for another name (curl 51): NOT READY" bash -c "grep -q ': NOT READY' $T/fsc.out && [ \$(cat $T/fsc.rc) = 1 ]"
	STUB_CURL=35 fsc
	check "first deploy, a failed TLS handshake (curl 35): NOT READY" bash -c "grep -q ': NOT READY' $T/fsc.out && grep -q '^FAIL    https health: the TLS handshake failed' $T/fsc.out && ! grep -q '^PENDING' $T/fsc.out"
	STUB_CURL=7 STUB_CERT=1 fsc
	check "first deploy, connection refused but a certificate presented on 443 (ambiguous): NOT READY" bash -c "grep -q ': NOT READY' $T/fsc.out && ! grep -q '^PENDING' $T/fsc.out"
	STUB_CURL=28 fsc
	check "first deploy, a timeout (curl 28): NOT READY" bash -c "grep -q ': NOT READY' $T/fsc.out"
else
	bad "full check needs a root-owned 755 file as the gate stand-in ($gate)"
fi

# --- 2b. init-config never keeps another environment's settings (Correction Round 8) -------------
IC=$T/ic
icrun() { SPJ_ROOT=$repo SPJ_VAR=$IC/var SPJ_LOG_DIR=$IC/log sh "$P/spj-ops" "$@" > "$IC/out" 2>&1; echo $?; }
mkdir -p "$IC/var/config" "$IC/var/state"; install -d -m 700 "$IC/var/secrets"
rc=$(icrun init-config spj-ci.example.com staging)
check "init-config: staging settings written" bash -c "[ $rc = 0 ] && grep -qx APP_ENV=staging $IC/var/config/compose.env"
sum0=$(sha256sum "$IC/var/config/compose.env")
rc=$(icrun init-config app.example.test production)
check "init-config: production asked over staging settings is refused, file unchanged, promote named" \
	bash -c "[ $rc = 1 ] && [ \"\$(sha256sum $IC/var/config/compose.env)\" = '$sum0' ] && grep -q 'spj-ops promote-production app.example.test' $IC/out"
rc=$(icrun init-config other.example.test staging)
check "init-config: another domain for the same environment is refused" bash -c "[ $rc = 1 ] && grep -q 'nothing was changed' $IC/out"
rc=$(icrun init-config spj-ci.example.com staging)
check "init-config: the same environment and domain keeps the files" bash -c "[ $rc = 0 ] && grep -q 'kept' $IC/out"
rc=$(icrun promote-production app.example.test < /dev/null)
check "promote-production: refused without a terminal, nothing changed" bash -c "[ $rc = 1 ] && grep -q 'in a terminal' $IC/out && [ \"\$(sha256sum $IC/var/config/compose.env)\" = '$sum0' ]"
rc=$(icrun promote-production 'a.example;id')
check "promote-production: a domain with other characters is refused" test "$rc" = 2

# --- 3. ci-gate.sh -------------------------------------------------------------------------------
sha=$(printf 'b%.0s' {1..40}) other=$(printf 'c%.0s' {1..40})
run() { # run SHA BRANCH EVENT STATUS CONCLUSION NUMBER [ATTEMPT]
	printf '{"head_sha":"%s","head_branch":"%s","event":"%s","status":"%s","conclusion":%s,"run_number":%s,"run_attempt":%s}' \
		"$1" "$2" "$3" "$4" "$( [ "$5" = null ] && echo null || echo "\"$5\"")" "$6" "${7:-1}"
}
runs() { local IFS=,; echo "{\"total_count\":$#,\"workflow_runs\":[$*]}"; }
ok_ci=$(runs "$(run "$sha" main push completed success 10)")
ok_inf=$(runs "$(run "$sha" main push completed success 5)")
gatecase() { # gatecase NAME MODE TIP CI INFRA WANT_DECISION WANT_RC
	printf '%s' "$4" > "$T/ci.json"; printf '%s' "$5" > "$T/inf.json"
	out=$(sh "$P/ci-gate.sh" "$2" "$sha" "$3" "$T/ci.json" "$T/inf.json"); rc=$?
	if grep -qx "DECISION=$6" <<< "$out" && [ "$rc" = "$7" ]; then ok "ci gate: $1"; else bad "ci gate: $1 (got rc $rc: $out)"; fi
}
gatecase "both passed on the tip deploys" auto "$sha" "$ok_ci" "$ok_inf" deploy 0
gatecase "both passed, by hand, deploys" manual "$sha" "$ok_ci" "$ok_inf" deploy 0
gatecase "stale commit skipped, not deployed (auto)" auto "$other" "$ok_ci" "$ok_inf" skip 4
gatecase "stale commit refused (manual)" manual "$other" "$ok_ci" "$ok_inf" refuse 1
gatecase "scenarios missing waits (auto)" auto "$sha" "$ok_ci" "$(runs)" wait 3
gatecase "scenarios missing refused (manual)" manual "$sha" "$ok_ci" "$(runs)" refuse 1
gatecase "CI still running waits (auto)" auto "$sha" "$(runs "$(run "$sha" main push in_progress null 11)")" "$ok_inf" wait 3
gatecase "CI failed refused" auto "$sha" "$(runs "$(run "$sha" main push completed failure 11)")" "$ok_inf" refuse 1
gatecase "scenarios cancelled refused" auto "$sha" "$ok_ci" "$(runs "$(run "$sha" main push completed cancelled 6)")" refuse 1
gatecase "scenarios timed out refused" auto "$sha" "$ok_ci" "$(runs "$(run "$sha" main push completed timed_out 6)")" refuse 1
gatecase "newest attempt decides: failed then re-run passed" auto "$sha" "$(runs "$(run "$sha" main push completed failure 12 1)" "$(run "$sha" main push completed success 12 2)")" "$ok_inf" deploy 0
gatecase "newest attempt decides: passed then re-run failed" auto "$sha" "$(runs "$(run "$sha" main push completed success 12 1)" "$(run "$sha" main push completed failure 12 2)")" "$ok_inf" refuse 1
gatecase "a pull-request run of the same commit does not count" auto "$sha" "$(runs "$(run "$sha" feature pull_request completed success 13)")" "$ok_inf" wait 3
gatecase "a run of another commit does not count" manual "$sha" "$(runs "$(run "$other" main push completed success 14)")" "$ok_inf" refuse 1
gatecase "unreadable answer refused" auto "$sha" '{"message":"Not Found"}' "$ok_inf" refuse 1
gatecase "missing tip refused" auto "" "$ok_ci" "$ok_inf" refuse 1
# Automatic runs decide on the tip; a tip already deployed (status spj/production-deploy) is skipped.
st() { local IFS=,; echo "[$*]"; }
stv() { printf '{"context":"%s","state":"%s","created_at":"%s","id":%s}' "$1" "$2" "$3" "$4"; }
printf '%s' "$(st "$(stv spj/production-deploy success 2026-12-19T10:00:00Z 1)")" > "$T/st-ok.json"
printf '%s' "$(st "$(stv spj/production-deploy success 2026-12-19T10:00:00Z 1)" "$(stv spj/production-deploy failure 2026-12-19T11:00:00Z 2)")" > "$T/st-later-fail.json"
printf '%s' "$(st "$(stv ci/other success 2026-12-19T10:00:00Z 3)")" > "$T/st-other.json"
printf '%s' '{"message":"Not Found"}' > "$T/st-bad.json"
stcase() { # stcase NAME MODE STATUSFILE WANT_DECISION WANT_RC
	printf '%s' "$ok_ci" > "$T/ci.json"; printf '%s' "$ok_inf" > "$T/inf.json"
	out=$(sh "$P/ci-gate.sh" "$2" "$sha" "$sha" "$T/ci.json" "$T/inf.json" "$3"); rc=$?
	if grep -qx "DECISION=$4" <<< "$out" && [ "$rc" = "$5" ]; then ok "ci gate: $1"; else bad "ci gate: $1 (got rc $rc: $out)"; fi
}
stcase "tip already deployed: automatic run skips" auto "$T/st-ok.json" skip 4
stcase "tip deployed, then a later deploy of it failed: deploys again" auto "$T/st-later-fail.json" deploy 0
stcase "only other statuses: deploys" auto "$T/st-other.json" deploy 0
stcase "unreadable statuses never skip: deploys" auto "$T/st-bad.json" deploy 0
stcase "missing statuses file never skips: deploys" auto "$T/none.json" deploy 0
stcase "manual run ignores the status (the server checks it)" manual "$T/st-ok.json" deploy 0
printf '%s' "$(runs "$(run "$sha" main push completed failure 11)")" > "$T/ci.json"
out=$(sh "$P/ci-gate.sh" auto "$sha" "$sha" "$T/ci.json" "$T/inf.json" "$T/st-ok.json"); rc=$?
check "ci gate: a deployed status never hides a failed run" test "$rc" = 1

# --- 3b. scenario isolation: the scenario script refuses the production names before any Docker call.
out=$(SPJ_TEST_PREFIX=spj bash "$repo/deploy/production/tests/scenarios.sh" 2>&1); rc=$?
check "scenarios refuse the production prefix 'spj' (exit 2, before Docker)" bash -c "[ $rc = 2 ] && grep -q 'REFUSED' <<< '$out'"
out=$(SPJ_TEST_PREFIX='Bad_Name' bash "$repo/deploy/production/tests/scenarios.sh" 2>&1); rc=$?
check "scenarios refuse an invalid prefix" test "$rc" = 2
check "production compose names stay the defaults (project spj, images spj-api/spj-web)" bash -c "grep -q 'COMPOSE_PROJECT_NAME=\\\${SPJ_COMPOSE_PROJECT:-spj}' $P/lib.sh && grep -q 'image: \\\${SPJ_IMAGE_PREFIX:-spj}-api' $P/compose.prod.yml"

# --- 3c. rollback guard (lib.sh): every way the record can be wrong refuses an automatic deploy.
guard_case() { # guard_case SETUP EXPECTED_RC
	local d; d=$(mktemp -d "$T/g.XXXXXX")
	( SPJ_ROOT=$d SPJ_VAR=$d SPJ_LOG_DIR=$d; export SPJ_ROOT SPJ_VAR SPJ_LOG_DIR
	  . "$P/lib.sh"; mkdir -p "$SPJ_STATE_DIR"; eval "$1"; guard_check "$A"; echo $? ) 2>/dev/null
}
A=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa; B=bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb; export A B
check "guard: no record, not guarded" test "$(guard_case ':' )" = 0
check "guard: empty record, not guarded" test "$(guard_case ': > "$SPJ_GUARD"')" = 0
check "guard: another commit only, not guarded" test "$(guard_case 'echo "$B rolled back" > "$SPJ_GUARD"')" = 0
check "guard: listed commit refused" test "$(guard_case 'echo "$A rolled back by hand" > "$SPJ_GUARD"')" = 1
check "guard: malformed line refuses (even for another commit)" test "$(guard_case 'printf "%s x\nnot a commit\n" "$B" > "$SPJ_GUARD"')" = 2
check "guard: short commit refuses" test "$(guard_case 'echo "aaaa x" > "$SPJ_GUARD"')" = 2
check "guard: commit without a reason refuses" test "$(guard_case 'echo "$B" > "$SPJ_GUARD"')" = 2
check "guard: a folder in place of the file refuses" test "$(guard_case 'mkdir "$SPJ_GUARD"')" = 2
check "guard: a symbolic link refuses" test "$(guard_case 'echo "$B x" > "$SPJ_GUARD.t"; ln -s "$SPJ_GUARD.t" "$SPJ_GUARD"')" = 2
check "guard: a dangling symbolic link refuses" test "$(guard_case 'ln -s /nonexistent/guard "$SPJ_GUARD"')" = 2
if [ "$(id -u)" != 0 ]; then
	check "guard: an unreadable record refuses" test "$(guard_case 'echo "$B x" > "$SPJ_GUARD"; chmod 000 "$SPJ_GUARD"')" = 2
fi
gadd() { # gadd SETUP: guard_add of A, then prints its rc and whether A is now guarded
	local d; d=$(mktemp -d "$T/g.XXXXXX")
	( SPJ_ROOT=$d SPJ_VAR=$d SPJ_LOG_DIR=$d; export SPJ_ROOT SPJ_VAR SPJ_LOG_DIR
	  . "$P/lib.sh"; mkdir -p "$SPJ_STATE_DIR"; eval "$1"; guard_add "$A" "why: test"; r=$?; guard_check "$A"; echo "$r $?" ) 2>/dev/null
}
check "guard_add records a commit" test "$(gadd ':')" = "0 1"
check "guard_add into a folder fails (and the path still refuses)" test "$(gadd 'mkdir "$SPJ_GUARD"')" = "1 2"
check "guard_add refuses a bad commit id" bash -c "d=\$(mktemp -d $T/g.XXXXXX); SPJ_VAR=\$d; export SPJ_VAR; . $P/lib.sh; mkdir -p \$SPJ_STATE_DIR; ! guard_add notacommit why && [ ! -e \$SPJ_GUARD ]"
check "guard functions leave the caller's variables alone (deploy.sh keeps its own g, c, w, line)" bash -c "d=\$(mktemp -d $T/g.XXXXXX); SPJ_VAR=\$d; export SPJ_VAR; . $P/lib.sh; mkdir -p \$SPJ_STATE_DIR; echo \"$B x\" > \$SPJ_GUARD; printf 'commit=%s\n' $A > \$SPJ_STATE_DIR/FAILED; g=0 c=1 w=2 line=3; guard_check $A; guard_add $A why; guard_check $A; open_failed_commit >/dev/null; [ \"\$g \$c \$w \$line\" = '0 1 2 3' ]"
# Correction Round 7: guard links. Nothing is written through a link, and nothing is made at its target.
glink() { # glink SETUP: guard_add of A with the guard path set up by SETUP; prints rc and outside state
	local d; d=$(mktemp -d "$T/g.XXXXXX")
	( SPJ_VAR=$d; export SPJ_VAR; . "$P/lib.sh"; mkdir -p "$SPJ_STATE_DIR"; echo "outside" > "$d/outside"; eval "$1"
	  guard_add "$A" "why: test"; r=$?; echo "$r $(cat "$d/outside" 2>/dev/null | tr '\n' ' ')$( [ -e "$d/made" ] && echo made)" ) 2>/dev/null
}
check "guard_add refuses a guard that is a link to another file, and writes nothing there" test "$(glink 'ln -s "$d/outside" "$SPJ_GUARD"')" = "1 outside "
check "guard_add refuses a dangling guard link, and makes nothing at its target" test "$(glink 'ln -s "$d/made" "$SPJ_GUARD"')" = "1 outside "
check "guard_add refuses a guard that is a link to a folder" test "$(glink 'mkdir "$d/dir"; ln -s "$d/dir" "$SPJ_GUARD"')" = "1 outside "
# Correction Round 7: the deployed-commit record (state/current_commit).
ccase() { # ccase SETUP: current_check's rc and CUR
	local d; d=$(mktemp -d "$T/g.XXXXXX")
	( SPJ_VAR=$d; export SPJ_VAR; . "$P/lib.sh"; mkdir -p "$SPJ_STATE_DIR"; f=$SPJ_STATE_DIR/current_commit; eval "$1"
	  current_check; echo "$? ${CUR:-}" ) 2>/dev/null
}
check "deployed-commit record missing: none recorded" test "$(ccase ':')" = "0 "
check "deployed-commit record valid: read" test "$(ccase 'echo $A > "$f"')" = "0 $A"
check "deployed-commit record empty: not trusted" test "$(ccase ': > "$f"' | cut -d' ' -f1)" = 1
check "deployed-commit record garbage: not trusted" test "$(ccase 'echo nonsense > "$f"' | cut -d' ' -f1)" = 1
check "deployed-commit record with two lines: not trusted" test "$(ccase 'printf "%s\n%s\n" $A $B > "$f"' | cut -d' ' -f1)" = 1
check "deployed-commit record is a link (even to a valid commit): not trusted" test "$(ccase 'echo $A > "$f.real"; ln -s "$f.real" "$f"' | cut -d' ' -f1)" = 1
check "deployed-commit record is a folder: not trusted" test "$(ccase 'mkdir "$f"' | cut -d' ' -f1)" = 1
if [ "$(id -u)" != 0 ]; then
	check "deployed-commit record unreadable: not trusted" test "$(ccase 'echo $A > "$f"; chmod 000 "$f"' | cut -d' ' -f1)" = 1
fi
check "state_write replaces a link with a file and never writes through it" bash -c "d=\$(mktemp -d $T/g.XXXXXX); SPJ_VAR=\$d; export SPJ_VAR; . $P/lib.sh; mkdir -p \$SPJ_STATE_DIR; echo outside > \$d/outside; ln -s \$d/outside \$SPJ_STATE_DIR/current_commit; state_write \$SPJ_STATE_DIR/current_commit $A && [ ! -L \$SPJ_STATE_DIR/current_commit ] && [ \"\$(cat \$SPJ_STATE_DIR/current_commit)\" = $A ] && [ \"\$(cat \$d/outside)\" = outside ]"
ofc() { # ofc SETUP: open_failed_commit's output and rc
	local d; d=$(mktemp -d "$T/g.XXXXXX")
	( SPJ_VAR=$d; export SPJ_VAR; . "$P/lib.sh"; mkdir -p "$SPJ_STATE_DIR"; eval "$1"; o=$(open_failed_commit); echo "$? $o" ) 2>/dev/null
}
check "failed commit: none open" test "$(ofc ':')" = "0 "
check "failed commit: from FAILED (commit= line)" test "$(ofc 'printf "time=x\ncommit=%s\nprevious=%s\n" "$A" "$B" > "$SPJ_STATE_DIR/FAILED"')" = "0 $A"
check "failed commit: from an interrupted IN_PROGRESS" test "$(ofc 'printf "2026-12-19T00:00:00Z %s\nunresolved: x\n" "$B" > "$SPJ_STATE_DIR/IN_PROGRESS"')" = "0 $B"
check "failed commit: an interrupted restore marker names no deploy commit" test "$(ofc 'printf "time=x\nkind=restore\ncommit=none\nreason=started\n" > "$SPJ_STATE_DIR/IN_PROGRESS"')" = "0 "
check "failed commit: an interrupted rollback marker names no deploy commit" test "$(ofc 'printf "time=x\nkind=rollback\ncommit=none\nreason=started\n" > "$SPJ_STATE_DIR/IN_PROGRESS"')" = "0 "
r=$(ofc 'echo garbage > "$SPJ_STATE_DIR/FAILED"')
check "failed commit: a marker without a readable commit fails" test "${r%% *}" != 0

# --- 3e. Correction Round 8: the safety test never mounts or deletes with an unknown test folder.
# A scenario script that never reports its test folder, and a docker stand-in that only records its
# calls: no "docker run" may mount anything (an empty folder would mount the host's /var).
if [ "$(id -u)" != 0 ]; then
	sd=$(mktemp -d "$T/safety.XXXXXX"); mkdir -p "$sd/bin"
	printf '#!/bin/sh\nexit 0\n' > "$sd/silent-scenarios.sh"
	cat > "$sd/bin/docker" <<'SH'
#!/bin/sh
echo "docker $*" >> "$DOCKER_CALLS"
exit 0
SH
	chmod +x "$sd/bin/docker"
	DOCKER_CALLS=$sd/calls PATH="$sd/bin:$PATH" SAFETY_CASES=foreign SAFETY_PAUSE_WAIT=2 SCENARIO_SCRIPT="$sd/silent-scenarios.sh" \
		bash "$repo/deploy/production/tests/scenario-safety-tests.sh" > "$sd/out" 2>&1
	check "safety test: with an unknown test folder nothing is mounted (no host /var)" bash -c "! grep -E '^docker run .*-v ' $sd/calls"
	check "safety test: an unknown test folder is reported as a failure" grep -q "FAIL: the scenario run's own test folder is identified" "$sd/out"
fi

# --- 4. workflow policy --------------------------------------------------------------------------
policy() {
	python3 - "$repo/.github/workflows" <<'PY'
import sys, os, yaml
d = sys.argv[1]
def load(n):
    with open(os.path.join(d, n)) as f:
        y = yaml.safe_load(f)
    y['on'] = y.get('on', y.get(True))
    return y, open(os.path.join(d, n)).read()
fails = []
def need(c, msg):
    if not c: fails.append(msg)
sc, sct = load('server-check.yml')
need(list(sc['on'].keys()) == ['workflow_dispatch'], 'server-check: only workflow_dispatch')
need(not (sc['on']['workflow_dispatch'] or {}).get('inputs'), 'server-check: no inputs (no mode, no branch choice)')
j = sc['jobs']['check']
need("github.ref == 'refs/heads/main'" in j.get('if', ''), 'server-check: main only')
need(j.get('environment') == 'production-check', 'server-check: production-check environment')
need('actions/checkout' not in sct and 'sh -s' not in sct, 'server-check: no checkout, no piped script')
need('VPS_CHECK_SSH_KEY' in sct and 'secrets.VPS_SSH_KEY' not in sct, 'server-check: check key only')
dp, dpt = load('deploy.yml')
need(set(dp['on'].keys()) == {'workflow_run', 'workflow_dispatch'}, 'deploy: triggers')
need(set(dp['on']['workflow_run']['workflows']) == {'CI', 'Production deploy scripts (INFRA-01)'}, 'deploy: both workflows')
g = dp['jobs']['gate']['if']
need("vars.SPJ_DEPLOY_ENABLED == 'true'" in g, 'deploy: off unless SPJ_DEPLOY_ENABLED')
need("github.ref == 'refs/heads/main'" in g and "event == 'push'" in g and 'head_repository.full_name == github.repository' in g, 'deploy: main pushes of this repository only')
dj = dp['jobs']['deploy']
need(dj.get('needs') == 'gate' and "decision == 'deploy'" in dj.get('if', ''), 'deploy: needs the gate decision')
need(dj['environment']['name'] == 'production', 'deploy: production environment')
need('ci-gate.sh' in dpt and 'infra.yml' in dpt and 'ci.yml' in dpt, 'deploy: checks both workflows')
need('sha=$tip mode=auto' in dpt, 'deploy: an automatic run decides on the current tip of main')
need('statuses.json' in dpt and dp['permissions'].get('statuses') == 'read', 'deploy: the gate reads the deployed-commit status')
need(dj.get('permissions', {}).get('statuses') == 'write' and 'spj/production-deploy' in dpt, 'deploy: the deploy job records spj/production-deploy')
need(dp['concurrency']['cancel-in-progress'] is False, 'deploy: a running deploy is never cancelled')
need(dp['concurrency'].get('queue') == 'max', 'deploy: pending runs wait in line (queue: max), none replaced')
need(sc['concurrency']['group'] != dp['concurrency']['group'], 'server check: its own concurrency group')
groups = {}
for n in os.listdir(d):
    y = yaml.safe_load(open(os.path.join(d, n)))
    g = (y.get('concurrency') or {}).get('group') if isinstance(y.get('concurrency'), dict) else y.get('concurrency')
    if g: groups.setdefault(str(g), []).append(n)
need(groups.get(dp['concurrency']['group']) == ['deploy.yml'], 'deploy: no other workflow shares its concurrency group')
need('[ "$rc" = 75 ]' in dpt, 'deploy: a busy server (exit 75) is retried')
need('how=" manual"' in dpt and 'workflow_dispatch ] && how=' in dpt and '$RUN_ID$how' in dpt, 'deploy: only a run started by hand is sent as manual')
need('0 | 3 | 4) exit 0' in dpt, 'deploy: only a refusal fails the gate job')
need('secrets.' not in yaml.safe_dump(dp['jobs']['gate']), 'deploy: the gate job holds no secret')
inf, inft = load('infra.yml')
need(inf['on'].get('push', {}).get('branches') == ['main'] and 'paths' not in inf['on']['push'], 'infra: every push to main')
need('secrets.' not in inft, 'infra: no secrets')
need('actions/checkout@11d5960a326750d5838078e36cf38b85af677262' in dpt and 'actions/checkout@v4' not in dpt, 'deploy: checkout pinned')
need('persist-credentials: false' in dpt, 'deploy: checkout discards credentials')
need(inft.count('actions/checkout@11d5960a326750d5838078e36cf38b85af677262') == 2 and 'actions/checkout@v4' not in inft, 'infra: both checkouts pinned')
need('actions/upload-artifact@ea165f8d65b6e75b540449e92b4886f43607fa02' in inft and 'actions/upload-artifact@v4' not in inft, 'infra: upload-artifact pinned')
need(inft.count('persist-credentials: false') == 2, 'infra: checkouts discard credentials')
for n in os.listdir(d):
    if 'pull_request_target' in open(os.path.join(d, n)).read():
        fails.append(n + ': pull_request_target')
print('\n'.join(fails))
sys.exit(1 if fails else 0)
PY
}
check "workflow policy (main only, protected environments, check-only key, both workflows gate the deploy)" policy

echo
echo "== static tests: $pass passed, $failn failed"
[ "$failn" = 0 ]
