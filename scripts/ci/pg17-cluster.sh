#!/usr/bin/env bash
# PostgreSQL 17 for CI jobs, on the runner itself (no Docker Hub image).
#
#   pg17-cluster.sh install   install PostgreSQL 17 from apt.postgresql.org, key checked by fingerprint
#   pg17-cluster.sh start     make and start a temporary cluster owned by this job, on a free port
#   pg17-cluster.sh stop      stop and delete that cluster and the files this script added
#
# Ownership: the first install or start makes a new directory with mktemp under $RUNNER_TEMP
# (spj-pg17.XXXXXX), writes a random owner mark into it and records SPJ_PG_ROOT and SPJ_PG_OWNER in
# $GITHUB_ENV. Every file the script adds outside that directory (apt source, key, createcluster
# drop-in) is listed in the directory's "created" record, and only when the file did not exist before.
# "stop" acts only when SPJ_PG_ROOT carries the matching owner mark; otherwise it refuses and changes
# nothing. It removes only the listed files, and if a running cluster does not stop it keeps the
# cluster's directory and fails. It never stops, drops or reconfigures a cluster or service it did not
# create. The cluster listens on localhost only. "start" writes SPJ_PG_PORT, SPJ_PG_ROOT, SPJ_PG_BIN
# and the PGHOST/PGPORT/PGUSER/PGPASSWORD defaults to $GITHUB_ENV (or prints them outside Actions),
# and puts the PostgreSQL 17 programs on $GITHUB_PATH.
# Synthetic CI credentials only: user postgres, password postgres, scram-sha-256.
#
# scripts/ci/pg17-cluster_test.sh tests this script with harmless stubs; SPJ_CI_ETC moves the system
# paths under a sandbox for that test only.
set -euo pipefail

PGDG_KEY_FINGERPRINT=B97B0AFCAA1A47F044F244A07FCC7D46ACCC4CF8
ETC="${SPJ_CI_ETC:-}"
OUR_LIST="$ETC/etc/apt/sources.list.d/spj-ci-pgdg.list"
OUR_KEY="$ETC/usr/share/keyrings/spj-ci-pgdg.asc"
OUR_CREATECLUSTER="$ETC/etc/postgresql-common/createcluster.d/spj-ci-no-main-cluster.conf"
OS_RELEASE="${ETC:+$ETC/etc/os-release}"; OS_RELEASE="${OS_RELEASE:-/etc/os-release}"
TMPBASE="${RUNNER_TEMP:-/tmp}"
MARK=.spj-ci-owner
ROOT=""
BIN="${SPJ_PG_BIN:-/usr/lib/postgresql/17/bin}"
MAJOR="${SPJ_PG_MAJOR:-17}"  # only a local dry run on another major sets this

emit() { # name value
  if [ -n "${GITHUB_ENV:-}" ]; then echo "$1=$2" >> "$GITHUB_ENV"; else echo "export $1=$2"; fi
}

# owned DIR: true when DIR carries this job's owner mark.
owned() {
  [ -n "${SPJ_PG_OWNER:-}" ] && [ -d "$1" ] && [ ! -L "$1" ] && [ -f "$1/$MARK" ] \
    && [ "$(cat "$1/$MARK")" = "$SPJ_PG_OWNER" ]
}

# use_root: reuse this job's directory from an earlier step, or make a new one.
use_root() {
  if [ -n "${SPJ_PG_ROOT:-}" ] && owned "$SPJ_PG_ROOT"; then ROOT="$SPJ_PG_ROOT"; return; fi
  ROOT="$(mktemp -d "$TMPBASE/spj-pg17.XXXXXX")"
  SPJ_PG_OWNER="$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')"
  printf '%s' "$SPJ_PG_OWNER" > "$ROOT/$MARK"
  : > "$ROOT/created"
  export SPJ_PG_ROOT="$ROOT"
  emit SPJ_PG_ROOT "$ROOT"
  emit SPJ_PG_OWNER "$SPJ_PG_OWNER"
}

# add_file PATH: write stdin to PATH only if PATH does not exist yet, and record it as ours.
add_file() {
  if [ -e "$1" ] || [ -L "$1" ]; then
    echo "$1 already exists; leaving it as it is"; cat >/dev/null; return 0
  fi
  sudo install -d -m 0755 "$(dirname "$1")"
  sudo tee "$1" >/dev/null
  echo "$1" >> "$ROOT/created"
}

install_pg() {
  use_root
  # Stop the packages from creating their own "main" cluster: a job-owned drop-in file, removed by stop.
  echo 'create_main_cluster = false' | add_file "$OUR_CREATECLUSTER"
  if grep -rqs 'apt\.postgresql\.org' "$ETC/etc/apt/sources.list" "$ETC/etc/apt/sources.list.d/"; then
    echo "apt.postgresql.org is already configured on this runner; using that entry unchanged."
  else
    key="$(mktemp)"
    curl -fsSL --retry 3 -o "$key" https://www.postgresql.org/media/keys/ACCC4CF8.asc
    got=$(gpg --show-keys --with-colons "$key" | awk -F: '/^fpr/ {print $10; exit}')
    if [ "$got" != "$PGDG_KEY_FINGERPRINT" ]; then
      echo "PostgreSQL apt signing key has fingerprint $got, expected $PGDG_KEY_FINGERPRINT"; exit 1
    fi
    add_file "$OUR_KEY" < "$key"
    rm -f "$key"
    . "$OS_RELEASE"
    echo "deb [signed-by=$OUR_KEY] https://apt.postgresql.org/pub/repos/apt ${VERSION_CODENAME}-pgdg main" \
      | add_file "$OUR_LIST"
  fi
  sudo apt-get update
  sudo apt-get install -y --no-install-recommends postgresql-17 postgresql-client-17
  apt-cache policy postgresql-17 | grep -q 'apt\.postgresql\.org' \
    || { echo "postgresql-17 did not come from apt.postgresql.org"; exit 1; }
  "$BIN/postgres" --version | grep -E "PostgreSQL\) $MAJOR\."
}

free_port() {
  local p
  for p in $(seq 54321 54420); do
    if ! (exec 3<>"/dev/tcp/127.0.0.1/$p") 2>/dev/null && [ ! -e "/tmp/.s.PGSQL.$p" ]; then
      echo "$p"; return 0
    fi
  done
  echo "no free port between 54321 and 54420" >&2; return 1
}

start_pg() {
  use_root
  [ ! -e "$ROOT/data" ] || { echo "$ROOT/data already exists; refusing to reuse it"; exit 1; }
  mkdir -p "$ROOT/sock"
  port=$(free_port)
  printf 'postgres\n' > "$ROOT/pw"
  "$BIN/initdb" -D "$ROOT/data" -U postgres --auth=scram-sha-256 --pwfile="$ROOT/pw" \
    --encoding=UTF8 --locale=C.UTF-8 >/dev/null
  rm "$ROOT/pw"
  "$BIN/pg_ctl" -D "$ROOT/data" -l "$ROOT/server.log" -w \
    -o "-p $port -c listen_addresses=localhost -k $ROOT/sock" start
  echo "$port" > "$ROOT/port"
  PGPASSWORD=postgres "$BIN/psql" -h localhost -p "$port" -U postgres -d postgres -Atc 'SHOW server_version' \
    | grep -E "^$MAJOR\."
  emit SPJ_PG_PORT "$port"
  emit SPJ_PG_ROOT "$ROOT"
  emit SPJ_PG_BIN "$BIN"
  # Defaults for psql and createdb in later steps; Go tests always name host and port in their URLs.
  emit PGHOST localhost
  emit PGPORT "$port"
  emit PGUSER postgres
  emit PGPASSWORD postgres
  if [ -n "${GITHUB_PATH:-}" ]; then echo "$BIN" >> "$GITHUB_PATH"; fi
  echo "PostgreSQL 17 test cluster on localhost:$port (data in $ROOT/data)"
}

stop_pg() {
  if [ -z "${SPJ_PG_ROOT:-}" ]; then echo "no cluster or files were made by this job; nothing to remove"; return 0; fi
  if ! owned "$SPJ_PG_ROOT"; then
    echo "$SPJ_PG_ROOT does not carry this job's owner mark; refusing to stop or remove anything there"
    return 1
  fi
  ROOT="$SPJ_PG_ROOT"
  case "$ROOT" in "$TMPBASE"/spj-pg17.*) ;; *) echo "$ROOT is not a job directory under $TMPBASE; refusing"; return 1 ;; esac
  local kept=0
  if [ -d "$ROOT/data" ]; then
    local st=0
    "$BIN/pg_ctl" -D "$ROOT/data" status >/dev/null 2>&1 || st=$?
    if [ $st -eq 0 ]; then
      if ! "$BIN/pg_ctl" -D "$ROOT/data" -m fast -w stop; then
        echo "the cluster in $ROOT/data did not stop; keeping its files"
        kept=1
      fi
    fi
  fi
  # Remove only the files this job created, and only while they are still there.
  while IFS= read -r f; do
    [ -n "$f" ] || continue
    if [ -e "$f" ]; then sudo rm -f "$f"; fi
  done < "$ROOT/created"
  : > "$ROOT/created"
  if [ $kept -eq 1 ]; then return 1; fi
  rm -rf "$ROOT"
}

case "${1:-}" in
  install) install_pg ;;
  start) start_pg ;;
  stop) stop_pg ;;
  *) echo "usage: $0 install|start|stop"; exit 2 ;;
esac
