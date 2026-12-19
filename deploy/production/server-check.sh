#!/bin/sh
# Read-only check of the SPJ_GROUP_DUET production server (INFRA-01, Phase 08). Changes nothing.
#
# It prints only an allowlisted summary: one line per check, "PASS", "FAIL" or "UNKNOWN", the check's
# name and a short fact it chose itself (counts, versions, port numbers, modes). It never prints file
# contents, configuration files, key material, key comments, host names, addresses, environment values
# or raw command output, and it writes no temporary file. The last line says READY only when every
# check passed; any FAIL or UNKNOWN makes it NOT READY and the exit status 1.
#
# Runs as the deployment user: on the server by the owner (sh deploy/production/server-check.sh),
# or through the check-only SSH gate ("check"). Paths can be moved for tests.
SPJ_ROOT=${SPJ_ROOT:-/opt/spj-group-duet}
SPJ_VAR=${SPJ_VAR:-/var/lib/spj-group-duet}
DOMAIN=${SPJ_DOMAIN:-app.spjlive.com}
DAEMON_JSON=${SPJ_DAEMON_JSON:-/etc/docker/daemon.json}
SSHD_DIR=${SPJ_SSHD_DIR:-/etc/ssh}
AUTH_KEYS=${SPJ_AUTH_KEYS:-$HOME/.ssh/authorized_keys}
GATE=${SPJ_GATE:-/usr/local/sbin/spj-ssh-gate}
ALLOWED_KEYS=${SPJ_ALLOWED_KEYS:-$SPJ_VAR/config/allowed-ssh-keys}
SSH_PORT=${SPJ_SSH_PORT:-22}

npass=0 nfail=0 nunknown=0
# r STATE NAME FACT: FACT must be text this script made (numbers, versions, fixed words).
r() {
	case "$1" in PASS) npass=$((npass + 1)) ;; FAIL) nfail=$((nfail + 1)) ;; *) set -- UNKNOWN "$2" "$3"; nunknown=$((nunknown + 1)) ;; esac
	fact=$(printf '%s' "$3" | tr -cd 'A-Za-z0-9 .,:=/%()<>+_-' | cut -c1-120)
	printf '%-7s %s: %s\n' "$1" "$2" "$fact"
}
num() { case "$1" in "" | *[!0-9]*) return 1 ;; esac; }
mode() { stat -c %a "$1" 2>/dev/null; }
owner() { stat -c %U "$1" 2>/dev/null; }

# --- host ---
os=$( (. /etc/os-release 2>/dev/null && printf '%s %s' "${ID:-}" "${VERSION_ID:-}") )
case "$os" in ubuntu*) r PASS os "$os" ;; "" | " ") r UNKNOWN os "not readable" ;; *) r FAIL os "$os, expected ubuntu" ;; esac
cpus=$(nproc 2>/dev/null)
if num "$cpus" && [ "$cpus" -ge 4 ]; then r PASS cpus "$cpus"; elif num "$cpus"; then r FAIL cpus "$cpus, expected 4"; else r UNKNOWN cpus "not readable"; fi
mem=$(awk '/^MemTotal:/ {print int($2/1048576 + 0.5)}' /proc/meminfo 2>/dev/null)
if num "$mem" && [ "$mem" -ge 15 ]; then r PASS memory "${mem} GB"; elif num "$mem"; then r FAIL memory "${mem} GB, expected about 16"; else r UNKNOWN memory "not readable"; fi
swap=$(awk '/^SwapTotal:/ {print int($2/1048576 + 0.5)}' /proc/meminfo 2>/dev/null)
if num "$swap" && [ "$swap" -ge 4 ]; then r PASS swap "${swap} GB"; elif num "$swap"; then r FAIL swap "${swap} GB, expected 4"; else r UNKNOWN swap "not readable"; fi
for d in / /var/lib/docker; do
	# shellcheck disable=SC2046 # two numbers on purpose
	set -- $(df -Pk "$d" 2>/dev/null | awk 'NR==2 {gsub("%","",$5); print $5, int($4/1048576)}')
	if num "${1:-}" && num "${2:-}"; then
		if [ "$1" -le 80 ] && [ "$2" -ge 10 ]; then r PASS "disk $d" "$1% used, $2 GB free"; else r FAIL "disk $d" "$1% used, $2 GB free"; fi
	else r UNKNOWN "disk $d" "not readable"; fi
done
sync=$(timedatectl show -p NTPSynchronized --value 2>/dev/null)
case "$sync" in yes) r PASS "clock synchronised" yes ;; no) r FAIL "clock synchronised" no ;; *) r UNKNOWN "clock synchronised" "not readable" ;; esac

# --- docker ---
dv=$(docker version --format '{{.Server.Version}}' 2>/dev/null | tr -cd '0-9.')
if [ -n "$dv" ]; then r PASS "docker engine" "$dv"; else r FAIL "docker engine" "not reachable for this user"; fi
cv=$(docker compose version --short 2>/dev/null | tr -cd '0-9.')
cmaj=$(printf '%s' "$cv" | cut -d. -f1) cmin=$(printf '%s' "$cv" | cut -d. -f2)
if num "$cmaj" && num "$cmin"; then
	if [ "$cmaj" -gt 2 ] || { [ "$cmaj" = 2 ] && [ "$cmin" -ge 24 ]; }; then r PASS "docker compose" "$cv (2.24 or newer needed)"; else r FAIL "docker compose" "$cv, 2.24 or newer needed"; fi
else r FAIL "docker compose" "not found"; fi
if [ -r "$DAEMON_JSON" ]; then
	if grep -q '"max-size"' "$DAEMON_JSON" && grep -q '"max-file"' "$DAEMON_JSON"; then r PASS "docker log rotation" "max-size and max-file set"
	else r FAIL "docker log rotation" "max-size or max-file missing"; fi
else r UNKNOWN "docker log rotation" "daemon settings not readable"; fi

# --- network ---
ports=$(ss -Htln 2>/dev/null | awk '{print $4}' | grep -vE '^(127\.|\[::1\]|::1)' | sed 's/.*://' | sort -un | tr '\n' ' ')
if [ -n "$ports" ]; then
	extra=$(for p in $ports; do case "$p" in "$SSH_PORT" | 80 | 443) ;; *) printf '%s ' "$p" ;; esac; done)
	if [ -z "$extra" ]; then r PASS "public listening ports" "$ports"; else r FAIL "public listening ports" "unexpected: $extra"; fi
else r UNKNOWN "public listening ports" "not readable"; fi
st=$(systemctl is-active fail2ban 2>/dev/null)
case "$st" in active) r PASS fail2ban active ;; inactive | failed) r FAIL fail2ban "$st" ;; *) r UNKNOWN fail2ban "not readable" ;; esac
uf=$(sudo -n ufw status 2>/dev/null | head -n 1)
case "$uf" in "Status: active") r PASS firewall "ufw active" ;; "Status: inactive") r FAIL firewall "ufw inactive" ;; *) r UNKNOWN firewall "ufw status needs root (sudo ufw status)" ;; esac
dns=$(getent ahostsv4 "$DOMAIN" 2>/dev/null | awk '{print $1}' | sort -u)
local_ips=$(ip -4 -o addr show scope global 2>/dev/null | awk '{sub("/.*","",$4); print $4}')
if [ -z "$dns" ]; then r FAIL "dns $DOMAIN" "does not resolve"
elif [ -z "$local_ips" ]; then r UNKNOWN "dns $DOMAIN" "local addresses not readable"
else
	hit=; for a in $dns; do printf '%s\n' "$local_ips" | grep -qxF "$a" && hit=yes; done
	if [ -n "$hit" ]; then r PASS "dns $DOMAIN" "points at this server"; else r FAIL "dns $DOMAIN" "does not point at this server"; fi
fi

# --- ssh ---
sshd=$(sudo -n sshd -T 2>/dev/null)
sshv() {
	v=$(printf '%s\n' "$sshd" | awk -v k="$1" '$1 == k {print $2; exit}')
	[ -n "$v" ] || v=$(cat "$SSHD_DIR/sshd_config" "$SSHD_DIR"/sshd_config.d/*.conf 2>/dev/null | awk -v k="$1" 'tolower($1) == k {print tolower($2); exit}')
	printf '%s' "$v" | tr -cd 'a-z-'
}
pa=$(sshv passwordauthentication)
case "$pa" in no) r PASS "ssh password login" off ;; yes) r FAIL "ssh password login" on ;; *) r UNKNOWN "ssh password login" "not readable" ;; esac
rl=$(sshv permitrootlogin)
case "$rl" in no | prohibit-password | without-password) r PASS "ssh root login" "$rl" ;; yes) r FAIL "ssh root login" yes ;; *) r UNKNOWN "ssh root login" "not readable" ;; esac
if [ -r "$AUTH_KEYS" ]; then
	total=0 gated=0 restricted=0 unlisted=0 listed=0
	while IFS= read -r line; do
		case "$line" in "" | "#"*) continue ;; esac
		total=$((total + 1))
		case "$line" in *"command=\"$GATE "* | *"command=\"$GATE\""*) gated=$((gated + 1)) ;; esac
		case "$line" in *restrict*) restricted=$((restricted + 1)) ;; esac
		if [ -r "$ALLOWED_KEYS" ]; then
			fp=$(printf '%s\n' "$line" | ssh-keygen -lf - 2>/dev/null | awk '{print $2}')
			if [ -n "$fp" ] && grep -qxF "$fp" "$ALLOWED_KEYS"; then listed=$((listed + 1)); else unlisted=$((unlisted + 1)); fi
		fi
	done < "$AUTH_KEYS"
	if [ "$total" -gt 0 ]; then r PASS "authorized keys" "$total keys, $gated through the gate, $restricted restricted"
	else r FAIL "authorized keys" "none"; fi
	if [ -r "$ALLOWED_KEYS" ]; then
		if [ "$unlisted" = 0 ] && [ "$total" -gt 0 ]; then r PASS "only approved keys (old key gone)" "$listed of $total on the owner's list"
		else r FAIL "only approved keys (old key gone)" "$unlisted of $total keys not on the owner's list"; fi
	else r UNKNOWN "only approved keys (old key gone)" "no owner list of approved key fingerprints yet"; fi
else r UNKNOWN "authorized keys" "not readable"; fi
if [ -x "$GATE" ] && [ "$(owner "$GATE")" = root ] && [ "$(mode "$GATE")" = 755 ]; then r PASS "ssh gate" "installed, root-owned, 755"
elif [ -e "$GATE" ]; then r FAIL "ssh gate" "present but owner $(owner "$GATE") mode $(mode "$GATE")"
else r FAIL "ssh gate" "not installed"; fi

# --- repository ---
if [ -d "$SPJ_ROOT/.git" ]; then
	head=$(git -C "$SPJ_ROOT" rev-parse HEAD 2>/dev/null | tr -cd '0-9a-f')
	dirty=$(git -C "$SPJ_ROOT" status --porcelain 2>/dev/null | wc -l)
	if [ "$dirty" = 0 ]; then r PASS "checkout" "clean at $head"; else r FAIL "checkout" "$dirty uncommitted changes at $head"; fi
	remote=$(timeout 20 git -C "$SPJ_ROOT" ls-remote origin refs/heads/main 2>/dev/null | cut -c1-40 | tr -cd '0-9a-f')
	if [ -n "$remote" ]; then r PASS "github read access" "main is $remote"; else r FAIL "github read access" "origin main not readable"; fi
	if [ -e "$SPJ_ROOT/deploy/.env" ]; then r FAIL "no secrets in the checkout" "deploy/.env exists"; else r PASS "no secrets in the checkout" "no deploy/.env"; fi
else r FAIL "checkout" "no Git checkout at the code folder"; fi

# --- production folders (modes only, never contents) ---
for d in config:750 secrets:700 state:750 backups:750; do
	p="$SPJ_VAR/${d%%:*}" want=${d#*:}
	m=$(mode "$p")
	if [ -z "$m" ]; then r FAIL "folder ${d%%:*}" missing
	elif [ "$m" = "$want" ]; then r PASS "folder ${d%%:*}" "mode $m"
	else r FAIL "folder ${d%%:*}" "mode $m, want $want"; fi
done
for f in secrets/compose.env secrets/api.env secrets/owner.env; do
	m=$(mode "$SPJ_VAR/$f")
	if [ -z "$m" ]; then r FAIL "$f" missing; elif [ "$m" = 600 ]; then r PASS "$f" "present, mode 600"; else r FAIL "$f" "mode $m, want 600"; fi
done
for f in config/compose.env config/api.env; do
	if [ -e "$SPJ_VAR/$f" ]; then r PASS "$f" present; else r FAIL "$f" missing; fi
done
if [ -e "$SPJ_VAR/state/FAILED" ]; then r FAIL "deploy state" "an unresolved deploy failure is recorded"
elif [ -e "$SPJ_VAR/state/IN_PROGRESS" ]; then r FAIL "deploy state" "a deploy is running or was interrupted"
else r PASS "deploy state" "no unresolved failure"; fi

# --- https ---
code=$(curl -s -o /dev/null -m 10 -w '%{http_code}' "https://$DOMAIN/api/v1/health/live" 2>/dev/null | tr -cd '0-9')
case "$code" in 200) r PASS "https health" "200" ;; "" | 000) r FAIL "https health" "no answer" ;; *) r FAIL "https health" "HTTP $code" ;; esac
end=$(echo | timeout 10 openssl s_client -connect "$DOMAIN:443" -servername "$DOMAIN" 2>/dev/null | openssl x509 -noout -enddate 2>/dev/null | sed 's/^notAfter=//')
if [ -n "$end" ] && es=$(date -d "$end" +%s 2>/dev/null); then
	days=$(( (es - $(date +%s)) / 86400 ))
	if [ "$days" -ge 14 ]; then r PASS "https certificate" "$days days left"; else r FAIL "https certificate" "$days days left"; fi
else r FAIL "https certificate" "none served yet"; fi

if [ "$nfail" = 0 ] && [ "$nunknown" = 0 ]; then
	echo "SUMMARY: $npass PASS, 0 FAIL, 0 UNKNOWN: READY"
	exit 0
fi
echo "SUMMARY: $npass PASS, $nfail FAIL, $nunknown UNKNOWN: NOT READY"
exit 1
