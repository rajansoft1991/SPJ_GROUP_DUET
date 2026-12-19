#!/bin/sh
# Read-only check of the SPJ_GROUP_DUET production server (INFRA-01, Phase 08). Changes nothing and
# prints no secret: for secret files only their presence, owner and mode; for SSH keys only their
# fingerprints and comments. Runs as the deployment user, through the SSH gate ("check") or piped in
# before the gate is installed:  ssh spjdeploy@server 'sh -s' < deploy/production/server-check.sh
SPJ_ROOT=${SPJ_ROOT:-/opt/spj-group-duet}
SPJ_VAR=${SPJ_VAR:-/var/lib/spj-group-duet}
SPJ_LOG_DIR=${SPJ_LOG_DIR:-/var/log/spj-group-duet}
DOMAIN=${SPJ_DOMAIN:-app.spjlive.com}

h() { printf '\n== %s\n' "$1"; }
run() { "$@" 2>&1 || echo "(exit $?)"; }

h "host"
echo "user: $(id -un) ($(id -Gn))"
echo "hostname: $(hostname)"
[ -r /etc/os-release ] && . /etc/os-release && echo "os: ${PRETTY_NAME:-?}"
echo "kernel: $(uname -r)"
echo "uptime: $(uptime -p 2>/dev/null || uptime)"
echo "cpus: $(nproc)"
free -m | sed -n '1,3p'
echo "time: $(date -u +%Y-%m-%dT%H:%M:%SZ) | zone: $(cat /etc/timezone 2>/dev/null || timedatectl show -p Timezone --value 2>/dev/null || echo ?)"
echo "clock synchronised: $(timedatectl show -p NTPSynchronized --value 2>/dev/null || echo unknown)"

h "disk"
df -hP / /var/lib/docker "$SPJ_VAR" 2>/dev/null | awk '!seen[$0]++'

h "docker"
run docker version --format 'engine {{.Server.Version}}, client {{.Client.Version}}'
run docker compose version
run docker buildx version
echo "log driver: $(docker info -f '{{.LoggingDriver}}' 2>/dev/null) | root dir: $(docker info -f '{{.DockerRootDir}}' 2>/dev/null)"
[ -r /etc/docker/daemon.json ] && { echo "daemon.json:"; sed 's/^/  /' /etc/docker/daemon.json; }
echo "containers:"; docker ps -a --format '  {{.Names}} {{.Image}} {{.Status}}' 2>&1
echo "images:"; docker image ls --format '  {{.Repository}}:{{.Tag}} {{.ID}} {{.CreatedSince}} {{.Size}}' 2>&1 | head -n 30
echo "volumes:"; docker volume ls --format '  {{.Name}}' 2>&1

h "network and firewall"
echo "listening TCP ports:"; ss -Htln 2>/dev/null | awk '{print "  " $4}' | sort -u
for s in ufw fail2ban ssh unattended-upgrades; do echo "$s: $(systemctl is-active "$s" 2>/dev/null || echo unknown)"; done
if command -v ufw >/dev/null; then sudo -n ufw status verbose 2>/dev/null || echo "ufw rules: need root to read (sudo ufw status verbose)"; fi
echo "public address of this server: $(curl -s -m 5 https://api.ipify.org 2>/dev/null || echo unknown)"
echo "$DOMAIN resolves to: $(getent ahostsv4 "$DOMAIN" 2>/dev/null | awk '{print $1}' | sort -u | tr '\n' ' ')"

h "ssh"
for k in passwordauthentication permitrootlogin pubkeyauthentication kbdinteractiveauthentication port; do
	v=$(sudo -n sshd -T 2>/dev/null | awk -v k="$k" '$1==k {print $2}')
	[ -n "$v" ] || v=$(grep -hiE "^[[:space:]]*${k}[[:space:]]" /etc/ssh/sshd_config /etc/ssh/sshd_config.d/*.conf 2>/dev/null | tail -n 1 | awk '{print $2}')
	echo "$k: ${v:-default}"
done
ak="$HOME/.ssh/authorized_keys"
if [ -r "$ak" ]; then
	echo "authorized keys of $(id -un) (fingerprint, comment, restrictions):"
	grep -vE '^[[:space:]]*(#|$)' "$ak" | while IFS= read -r line; do
		fp=$(printf '%s\n' "$line" | ssh-keygen -lf - 2>/dev/null | awk '{print $1, $2}')
		case "$line" in
			*command=*) r="forced command" ;;
			*) r="NO forced command" ;;
		esac
		case "$line" in *restrict*) r="$r, restrict" ;; esac
		c=$(printf '%s\n' "$line" | awk '{print $NF}')
		echo "  ${fp:-unreadable} | $c | $r"
	done
	echo "  keys: $(grep -cvE '^[[:space:]]*(#|$)' "$ak")"
else echo "no readable $ak"; fi
[ -x /usr/local/sbin/spj-ssh-gate ] && echo "gate: /usr/local/sbin/spj-ssh-gate installed ($(stat -c '%U:%G %a' /usr/local/sbin/spj-ssh-gate))" || echo "gate: not installed"
echo "sudo without password for $(id -un): $(sudo -n true 2>/dev/null && echo yes || echo no)"

h "repository"
if [ -d "$SPJ_ROOT/.git" ]; then
	echo "path: $SPJ_ROOT (owner $(stat -c %U "$SPJ_ROOT"))"
	echo "head: $(git -C "$SPJ_ROOT" log -1 --format='%H %s' 2>&1)"
	echo "branch: $(git -C "$SPJ_ROOT" rev-parse --abbrev-ref HEAD 2>&1)"
	echo "remote: $(git -C "$SPJ_ROOT" remote get-url origin 2>&1 | sed 's#//[^@]*@#//#')"
	echo "uncommitted changes: $(git -C "$SPJ_ROOT" status --porcelain 2>/dev/null | wc -l)"
	if timeout 20 git -C "$SPJ_ROOT" ls-remote origin refs/heads/main >/tmp/spj-lsr 2>&1; then
		echo "origin main: $(cut -c1-40 /tmp/spj-lsr) (read access works)"
	else echo "origin main: cannot read ($(head -c 200 /tmp/spj-lsr))"; fi
	rm -f /tmp/spj-lsr
	[ -f "$SPJ_ROOT/deploy/.env" ] && echo "WARNING: $SPJ_ROOT/deploy/.env exists inside the checkout"
else echo "no Git checkout at $SPJ_ROOT"; fi

h "production folders"
for d in "$SPJ_VAR" "$SPJ_VAR/config" "$SPJ_VAR/secrets" "$SPJ_VAR/state" "$SPJ_VAR/backups" "$SPJ_LOG_DIR"; do
	if [ -d "$d" ]; then echo "$d $(stat -c '%U:%G %a' "$d")"; else echo "$d missing"; fi
done
for f in config/compose.env config/api.env secrets/compose.env secrets/api.env secrets/owner.env; do
	p="$SPJ_VAR/$f"
	if [ -e "$p" ]; then echo "$f present $(stat -c '%U:%G %a' "$p" 2>/dev/null || echo '(not readable)')"; else echo "$f missing"; fi
done
[ -f "$SPJ_VAR/state/FAILED" ] && echo "UNRESOLVED DEPLOY FAILURE recorded in $SPJ_VAR/state/FAILED"
[ -f "$SPJ_VAR/state/current_commit" ] && echo "deployed commit: $(cat "$SPJ_VAR/state/current_commit")"

h "https"
code=$(curl -s -o /dev/null -m 10 -w '%{http_code}' "https://$DOMAIN/api/v1/health/live" 2>/dev/null)
echo "https://$DOMAIN/api/v1/health/live: ${code:-no answer}"
echo | timeout 10 openssl s_client -connect "$DOMAIN:443" -servername "$DOMAIN" 2>/dev/null |
	openssl x509 -noout -issuer -enddate 2>/dev/null || echo "no certificate served yet"

h "end"
echo "read-only check finished"
