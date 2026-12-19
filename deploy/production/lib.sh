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
