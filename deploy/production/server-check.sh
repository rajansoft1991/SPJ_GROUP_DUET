#!/bin/sh
# Read-only check of the SPJ_GROUP_DUET production server (INFRA-01, Phase 08). Changes nothing.
#
# It prints only an allowlisted summary: one line per check, "PASS", "FAIL" or "UNKNOWN", the check's
# name and a short fact it chose itself (counts, versions, port numbers, modes). It never prints file
# contents, configuration files, key material, key comments, host names, addresses, environment values
# or raw command output, and it writes no temporary file. The last line says READY only when every
# check passed; any FAIL or UNKNOWN makes it NOT READY and the exit status 1. Before the first deploy
# (no deployed commit recorded), HTTPS that is not served yet is PENDING, not a failure: with nothing
# else open the last line says READY FOR FIRST DEPLOY (exit 0). A domain that does not resolve, a
# connection that times out or any HTTP answer other than 200 is a FAIL even then.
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
# Test seams only (synthetic host files in static-tests.sh); the defaults are the real files.
OS_RELEASE=${SPJ_OS_RELEASE:-/etc/os-release}
MEMINFO=${SPJ_MEMINFO:-/proc/meminfo}

npass=0 nfail=0 nunknown=0 npending=0
# r STATE NAME FACT: FACT must be text this script made (numbers, versions, fixed words).
r() {
	case "$1" in PASS) npass=$((npass + 1)) ;; FAIL) nfail=$((nfail + 1)) ;; PENDING) npending=$((npending + 1)) ;; *) set -- UNKNOWN "$2" "$3"; nunknown=$((nunknown + 1)) ;; esac
	fact=$(printf '%s' "$3" | tr -cd 'A-Za-z0-9 .,:=/%()<>+_-' | cut -c1-120)
	printf '%-7s %s: %s\n' "$1" "$2" "$fact"
}
num() { case "$1" in "" | *[!0-9]*) return 1 ;; esac; }
mode() { stat -c %a "$1" 2>/dev/null; }
owner() { stat -c %U "$1" 2>/dev/null; }

# --- host ---
osv() { sed -n "s/^$1=//p" "$OS_RELEASE" 2>/dev/null | head -n 1 | tr -d '"' | tr -cd 'A-Za-z0-9._-'; }
os=$(printf '%s %s' "$(osv ID)" "$(osv VERSION_ID)")
case "$os" in ubuntu*) r PASS os "$os" ;; "" | " ") r UNKNOWN os "not readable" ;; *) r FAIL os "$os, expected ubuntu" ;; esac
cpus=$(nproc 2>/dev/null)
if num "$cpus" && [ "$cpus" -ge 4 ]; then r PASS cpus "$cpus"; elif num "$cpus"; then r FAIL cpus "$cpus, expected 4"; else r UNKNOWN cpus "not readable"; fi
mem=$(awk '/^MemTotal:/ {print int($2/1048576 + 0.5)}' "$MEMINFO" 2>/dev/null)
if num "$mem" && [ "$mem" -ge 15 ]; then r PASS memory "${mem} GB"; elif num "$mem"; then r FAIL memory "${mem} GB, expected about 16"; else r UNKNOWN memory "not readable"; fi
swap=$(awk '/^SwapTotal:/ {print int($2/1048576 + 0.5)}' "$MEMINFO" 2>/dev/null)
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
# Authorized keys against the owner's list of approved keys, one per line "ROLE FINGERPRINT":
#   deploy SHA256:...   exactly one: the GitHub deploy key, only command="GATE deploy-key",restrict
#   check  SHA256:...   exactly one, a different key: the GitHub check key, only command="GATE check-key",restrict
#   owner  SHA256:...   the owner's own administration keys (none if the owner uses another account
#                       or the provider console): each must be present and keep full access
# Every key in authorized_keys must be on the list once, with the restrictions of its role; anything
# missing, doubled, differently restricted or not readable keeps the server NOT READY. Only counts
# are printed, never a key, fingerprint or comment.
keyopts() { # the options in front of the key type of one authorized_keys line ("" when none)
	printf '%s\n' "$1" | awk '{ for (i = 1; i <= NF; i++) if ($i ~ /^(ssh-|ecdsa-|sk-)/) { o = ""; for (j = 1; j < i; j++) o = o (j > 1 ? " " : "") $j; print o; exit } }'
}
gated_as() { # gated_as OPTIONS MODE: exactly the gate with MODE plus restrict, nothing else
	[ "$1" = "command=\"$GATE $2\",restrict" ] || [ "$1" = "restrict,command=\"$GATE $2\"" ]
}
if [ ! -r "$ALLOWED_KEYS" ] || [ -L "$ALLOWED_KEYS" ] || [ ! -f "$ALLOWED_KEYS" ]; then
	r UNKNOWN "approved key list" "no readable owner list of approved keys (role and fingerprint) yet"
	r UNKNOWN "authorized keys" "not checked without the approved key list"
else
	ldeploy=0 lcheck=0 lowner=0 lbad=0 ldup=0
	# "|| [ -n ... ]": a last record without a final newline is read like any other (Correction Round 9).
	while read -r role fp rest || [ -n "$role" ]; do
		case "$role" in "" | "#"*) continue ;; esac
		case "$role:$fp:$rest" in deploy:SHA256:?*: | check:SHA256:?*: | owner:SHA256:?*:) ;; *) lbad=$((lbad + 1)); continue ;; esac
		[ "$(awk -v f="$fp" '$2 == f' "$ALLOWED_KEYS" | wc -l)" = 1 ] || ldup=$((ldup + 1))
		case "$role" in deploy) ldeploy=$((ldeploy + 1)) ;; check) lcheck=$((lcheck + 1)) ;; owner) lowner=$((lowner + 1)) ;; esac
	done < "$ALLOWED_KEYS"
	if [ "$lbad" = 0 ] && [ "$ldup" = 0 ] && [ "$ldeploy" = 1 ] && [ "$lcheck" = 1 ]; then
		r PASS "approved key list" "1 deploy key, 1 separate check key, $lowner owner keys"
	else
		r FAIL "approved key list" "$ldeploy deploy, $lcheck check (1 each needed), $ldup listed twice, $lbad unreadable lines"
	fi
	if [ -r "$AUTH_KEYS" ] && [ -f "$AUTH_KEYS" ]; then
		total=0 bad=0 unlisted=0 dup=0 nodeploy=0 nocheck=0 deploy=0 check=0 owners=0 ownerlimited=0
		while IFS= read -r line || [ -n "$line" ]; do
			case "$line" in "" | "#"*) continue ;; esac
			total=$((total + 1))
			fp=$(printf '%s\n' "$line" | ssh-keygen -lf - 2>/dev/null | awk 'NR == 1 {print $2}')
			[ -n "$fp" ] || { bad=$((bad + 1)); continue; }
			n=0
			while IFS= read -r other || [ -n "$other" ]; do
				case "$other" in "" | "#"*) continue ;; esac
				[ "$(printf '%s\n' "$other" | ssh-keygen -lf - 2>/dev/null | awk 'NR == 1 {print $2}')" != "$fp" ] || n=$((n + 1))
			done < "$AUTH_KEYS"
			[ "$n" = 1 ] || dup=$((dup + 1))
			role=$(awk -v f="$fp" '$2 == f {print $1; exit}' "$ALLOWED_KEYS")
			opts=$(keyopts "$line")
			case "$role" in
			deploy) if gated_as "$opts" deploy-key; then deploy=$((deploy + 1)); else nodeploy=$((nodeploy + 1)); fi ;;
			check) if gated_as "$opts" check-key; then check=$((check + 1)); else nocheck=$((nocheck + 1)); fi ;;
			owner) case "$opts" in *command=* | *restrict*) ownerlimited=$((ownerlimited + 1)) ;; *) owners=$((owners + 1)) ;; esac ;;
			*) unlisted=$((unlisted + 1)) ;;
			esac
		done < "$AUTH_KEYS"
		akm=$(mode "$AUTH_KEYS")
		# authorized_keys must not be writable by the group or others (as sshd's StrictModes requires)
		case "$akm" in [0-7][0145][0145]) akw=0 ;; *) akw=1 ;; esac
		if [ "$total" -gt 0 ] && [ "$bad$unlisted$dup$nodeploy$nocheck$ownerlimited$akw" = 0000000 ] && [ "$deploy" = 1 ] && [ "$check" = 1 ] \
			&& [ "$owners" = "$lowner" ] && [ "$lbad$ldup$ldeploy$lcheck" = 0011 ]; then
			r PASS "authorized keys" "$total keys: deploy and check keys gated and restricted, $owners owner keys with full access"
		else
			r FAIL "authorized keys" "$total keys, $unlisted unapproved, $dup doubled, $bad unreadable, deploy ok $deploy bad $nodeploy, check ok $check bad $nocheck, owner full $owners of $lowner, mode $akm"
		fi
	else r UNKNOWN "authorized keys" "not readable"; fi
fi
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
# Never deployed: no current_commit record (a record that is a link, empty or unreadable counts as
# deployed, so HTTPS is required).
if [ -e "$SPJ_VAR/state/current_commit" ] || [ -L "$SPJ_VAR/state/current_commit" ]; then first=no; else first=yes; fi
crc=0
code=$(curl -s -o /dev/null -m 10 -w '%{http_code}' "https://$DOMAIN/api/v1/health/live" 2>/dev/null) || crc=$?
code=$(printf '%s' "$code" | tr -cd '0-9')
# PENDING only for the confirmed absence of any HTTPS listener before the first deploy: connection
# refused (curl 7) and no certificate presented on port 443. A certificate that fails verification
# (wrong name or trust, curl 60 or 51), a failed or ambiguous TLS handshake (35 and others), a
# timeout or a name that does not resolve block readiness (Correction Round 9).
cert=$(echo | timeout 10 openssl s_client -connect "$DOMAIN:443" -servername "$DOMAIN" 2>/dev/null | openssl x509 -noout -enddate 2>/dev/null | sed 's/^notAfter=//')
absent=no
[ "$first" = yes ] && [ "$crc" = 7 ] && [ -z "$cert" ] && absent=yes
case "$crc:$code" in
0:200) r PASS "https health" "200" ;;
6:*) r FAIL "https health" "the domain does not resolve" ;;
28:*) r FAIL "https health" "no answer in 10 seconds (firewall or port 443 closed)" ;;
60:* | 51:*) r FAIL "https health" "the certificate presented fails verification (curl $crc)" ;;
35:*) r FAIL "https health" "the TLS handshake failed (curl 35)" ;;
7:*) if [ "$absent" = yes ]; then r PENDING "https health" "not served yet: expected before the first deploy"; else r FAIL "https health" "not served (curl 7)"; fi ;;
*) case "$code" in "" | 000) r FAIL "https health" "no answer (curl $crc)" ;; *) r FAIL "https health" "HTTP $code" ;; esac ;;
esac
if [ -n "$cert" ] && es=$(date -d "$cert" +%s 2>/dev/null); then
	days=$(( (es - $(date +%s)) / 86400 ))
	# A certificate that curl could not verify is no PASS, whatever its date.
	if [ "$crc" != 0 ]; then r FAIL "https certificate" "presented but not verified (curl $crc), $days days left"
	elif [ "$days" -ge 14 ]; then r PASS "https certificate" "$days days left"; else r FAIL "https certificate" "$days days left"; fi
elif [ "$absent" = yes ]; then r PENDING "https certificate" "none yet: Caddy gets it at the first deploy"
else r FAIL "https certificate" "none served yet"; fi

if [ "$nfail" = 0 ] && [ "$nunknown" = 0 ] && [ "$npending" = 0 ]; then
	echo "SUMMARY: $npass PASS, 0 FAIL, 0 UNKNOWN: READY"
	exit 0
fi
if [ "$nfail" = 0 ] && [ "$nunknown" = 0 ]; then
	echo "SUMMARY: $npass PASS, $npending PENDING (HTTPS before the first deploy), 0 FAIL, 0 UNKNOWN: READY FOR FIRST DEPLOY"
	exit 0
fi
echo "SUMMARY: $npass PASS, $npending PENDING, $nfail FAIL, $nunknown UNKNOWN: NOT READY"
exit 1
