#!/usr/bin/env bash
# Tests for pg17-cluster.sh with harmless stubs: no real PostgreSQL, apt, curl or sudo is run. Each
# case works in its own temporary directory; files outside it are never touched. The stubs stand in
# for sudo, curl, gpg, apt-get, apt-cache, initdb, pg_ctl, postgres and psql, and sentinel files show
# whether anything the script did not create was changed.
#
#   scripts/ci/pg17-cluster_test.sh        exit 0 when every case passes
set -uo pipefail

SCRIPT="$(cd "$(dirname "$0")" && pwd)/pg17-cluster.sh"
fails=0
pass() { echo "PASS $1"; }
fail() { echo "FAIL $1: $2"; fails=$((fails + 1)); }

# setup makes a sandbox: $T/runner (RUNNER_TEMP), $T/etc (stands in for /etc and /usr/share),
# $T/stub (stub programs, first on PATH), $T/env (GITHUB_ENV), and the pg_ctl behaviour switches.
setup() {
  T="$(mktemp -d)"
  mkdir -p "$T/runner" "$T/etc" "$T/stub" "$T/bin"
  : > "$T/env"
  cat > "$T/stub/sudo" <<'S'
#!/usr/bin/env bash
"$@"
S
  for p in curl; do printf '#!/usr/bin/env bash\nwhile [ $# -gt 1 ]; do [ "$1" = -o ] && { echo key > "$2"; }; shift; done\n' > "$T/stub/$p"; done
  printf '#!/usr/bin/env bash\necho "fpr:::::::::B97B0AFCAA1A47F044F244A07FCC7D46ACCC4CF8:"\n' > "$T/stub/gpg"
  printf '#!/usr/bin/env bash\nexit 0\n' > "$T/stub/apt-get"
  printf '#!/usr/bin/env bash\necho "  500 https://apt.postgresql.org/pub/repos/apt noble-pgdg/main"\n' > "$T/stub/apt-cache"
  printf '#!/usr/bin/env bash\necho "postgres (PostgreSQL) 17.12"\n' > "$T/bin/postgres"
  printf '#!/usr/bin/env bash\necho 17.12\n' > "$T/bin/psql"
  cat > "$T/bin/initdb" <<'S'
#!/usr/bin/env bash
[ -n "${STUB_INITDB_FAIL:-}" ] && { echo "initdb: stub failure" >&2; exit 1; }
while [ $# -gt 0 ]; do [ "$1" = -D ] && { mkdir -p "$2"; echo 17 > "$2/PG_VERSION"; }; shift; done
S
  cat > "$T/bin/pg_ctl" <<'S'
#!/usr/bin/env bash
d=""; cmd=""
while [ $# -gt 0 ]; do case "$1" in -D) d="$2"; shift ;; start|stop|status) cmd="$1" ;; esac; shift; done
case "$cmd" in
  start) touch "$d/postmaster.pid" ;;
  status) [ -f "$d/PG_VERSION" ] || exit 4; [ -f "$d/postmaster.pid" ] && exit 0; exit 3 ;;
  stop) [ -n "${STUB_STOP_FAIL:-}" ] && { echo "pg_ctl: stub stop failure" >&2; exit 1; }; rm -f "$d/postmaster.pid" ;;
esac
S
  chmod +x "$T/stub/"* "$T/bin/"*
  export PATH="$T/stub:$PATH" RUNNER_TEMP="$T/runner" GITHUB_ENV="$T/env" SPJ_PG_BIN="$T/bin" \
    SPJ_CI_ETC="$T/etc" SPJ_PG_MAJOR=17
  unset SPJ_PG_ROOT SPJ_PG_OWNER STUB_INITDB_FAIL STUB_STOP_FAIL GITHUB_PATH
  mkdir -p "$T/etc/etc"; echo "VERSION_CODENAME=noble" > "$T/etc/etc/os-release"
}
# load reads what the last step wrote to GITHUB_ENV, as Actions does between steps.
load() { set -a; . "$T/env"; set +a; }
run() { bash "$SCRIPT" "$@" > "$T/out" 2>&1; }

# 1. Ordinary install, start and stop remove exactly what the script made.
setup
run install && load && run start && load
root="${SPJ_PG_ROOT:-}"
if [ -n "$root" ] && [ -d "$root/data" ] && [ -f "$T/etc/etc/postgresql-common/createcluster.d/spj-ci-no-main-cluster.conf" ]; then
  run stop
  if [ ! -e "$root" ] && [ ! -e "$T/etc/etc/postgresql-common/createcluster.d/spj-ci-no-main-cluster.conf" ] \
     && [ ! -e "$T/etc/etc/apt/sources.list.d/spj-ci-pgdg.list" ]; then pass "ordinary install, start, stop"
  else fail "ordinary install, start, stop" "something the script made was left behind"; fi
else fail "ordinary install, start, stop" "install or start did not set up a job-owned cluster: $(cat "$T/out")"; fi
rm -rf "$T"

# 2. A cluster that already exists at the old fixed root, and one named in SPJ_PG_ROOT without the
#    job's ownership mark, are never stopped or removed.
setup
pre="$RUNNER_TEMP/spj-pg17"; mkdir -p "$pre/data"; echo 17 > "$pre/data/PG_VERSION"; touch "$pre/data/postmaster.pid" "$pre/sentinel"
run start; s1=$?; load
if [ -f "$pre/sentinel" ] && [ -f "$pre/data/postmaster.pid" ]; then
  export SPJ_PG_ROOT="$pre"; unset SPJ_PG_OWNER
  run stop; s2=$?
  if [ -f "$pre/sentinel" ] && [ -f "$pre/data/postmaster.pid" ] && [ $s2 -ne 0 ]; then pass "pre-existing cluster left alone (start $s1, stop refused $s2)"
  else fail "pre-existing cluster left alone" "stop removed or stopped a cluster it did not make (exit $s2)"; fi
else fail "pre-existing cluster left alone" "start touched the existing cluster"; fi
rm -rf "$T"

# 3. Pre-existing apt and createcluster files are kept by install and by stop.
setup
mkdir -p "$T/etc/etc/postgresql-common/createcluster.d" "$T/etc/etc/apt/sources.list.d" "$T/etc/usr/share/keyrings"
echo theirs > "$T/etc/etc/postgresql-common/createcluster.d/spj-ci-no-main-cluster.conf"
echo theirs > "$T/etc/etc/apt/sources.list.d/spj-ci-pgdg.list"
echo theirs > "$T/etc/usr/share/keyrings/spj-ci-pgdg.asc"
run install; load; run stop
ok=1; for f in etc/postgresql-common/createcluster.d/spj-ci-no-main-cluster.conf etc/apt/sources.list.d/spj-ci-pgdg.list usr/share/keyrings/spj-ci-pgdg.asc; do
  [ "$(cat "$T/etc/$f" 2>/dev/null)" = theirs ] || ok=0; done
if [ $ok = 1 ]; then pass "pre-existing files kept"; else fail "pre-existing files kept" "a file the script did not create was changed or removed"; fi
rm -rf "$T"

# 4. A failed start leaves only the job's own directory, which stop then removes.
setup
run install; load
STUB_INITDB_FAIL=1 run start; s1=$?; load
root="${SPJ_PG_ROOT:-}"
run stop; s2=$?
if [ $s1 -ne 0 ] && [ -n "$root" ] && [ ! -e "$root" ] && [ $s2 -eq 0 ]; then pass "failed start cleaned up (start $s1, stop $s2)"
else fail "failed start cleaned up" "start $s1, stop $s2, root '${root}' exists: $([ -e "$root" ] && echo yes || echo no)"; fi
rm -rf "$T"

# 5. A failed stop keeps the cluster's files and fails the step.
setup
run install && load && run start && load
root="${SPJ_PG_ROOT:-}"
STUB_STOP_FAIL=1 run stop; s=$?
if [ $s -ne 0 ] && [ -n "$root" ] && [ -f "$root/data/PG_VERSION" ]; then pass "failed stop keeps the cluster (stop $s)"
else fail "failed stop keeps the cluster" "stop exit $s, data kept: $([ -f "$root/data/PG_VERSION" ] && echo yes || echo no)"; fi
rm -rf "$T"

# 6. Two starts in one job make two different directories (no fixed path).
setup
run start; load; r1="${SPJ_PG_ROOT:-}"; : > "$T/env"; unset SPJ_PG_ROOT SPJ_PG_OWNER
run start; load; r2="${SPJ_PG_ROOT:-}"
if [ -n "$r1" ] && [ -n "$r2" ] && [ "$r1" != "$r2" ]; then pass "unique job-owned directory"
else fail "unique job-owned directory" "got '$r1' and '$r2'"; fi
rm -rf "$T"

echo "$fails failed"
[ $fails -eq 0 ]
