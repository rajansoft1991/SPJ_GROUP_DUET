#!/usr/bin/env bash
# PostgreSQL 17 for CI jobs, on the runner itself (no Docker Hub image).
#
#   pg17-cluster.sh install   install PostgreSQL 17 from apt.postgresql.org, key checked by fingerprint
#   pg17-cluster.sh start     make and start a temporary cluster owned by this job, on a free port
#   pg17-cluster.sh stop      stop and delete that cluster and the files this script added
#
# Only resources this script creates are touched: it never stops, drops or reconfigures a cluster or
# service it did not create, and never removes an apt source it did not add. The job's cluster lives
# under $SPJ_PG_ROOT (default $RUNNER_TEMP/spj-pg17) and listens on localhost only. "start" writes
# SPJ_PG_PORT, SPJ_PG_ROOT, SPJ_PG_BIN and the PGHOST/PGPORT/PGUSER/PGPASSWORD defaults to $GITHUB_ENV
# (or prints them when run outside Actions), and puts the PostgreSQL 17 programs on $GITHUB_PATH.
# Synthetic CI credentials only: user postgres, password postgres, scram-sha-256.
set -euo pipefail

PGDG_KEY_FINGERPRINT=B97B0AFCAA1A47F044F244A07FCC7D46ACCC4CF8
OUR_LIST=/etc/apt/sources.list.d/spj-ci-pgdg.list
OUR_KEY=/usr/share/keyrings/spj-ci-pgdg.asc
OUR_CREATECLUSTER=/etc/postgresql-common/createcluster.d/spj-ci-no-main-cluster.conf
ROOT="${SPJ_PG_ROOT:-${RUNNER_TEMP:-/tmp}/spj-pg17}"
BIN="${SPJ_PG_BIN:-/usr/lib/postgresql/17/bin}"
MAJOR="${SPJ_PG_MAJOR:-17}"  # only a local dry run on another major sets this

emit() { # name value
  if [ -n "${GITHUB_ENV:-}" ]; then echo "$1=$2" >> "$GITHUB_ENV"; else echo "export $1=$2"; fi
}

install_pg() {
  # Stop the packages from creating their own "main" cluster: a job-owned drop-in file, removed by stop.
  sudo install -d -m 0755 "$(dirname "$OUR_CREATECLUSTER")"
  echo 'create_main_cluster = false' | sudo tee "$OUR_CREATECLUSTER" >/dev/null
  if grep -rqs 'apt\.postgresql\.org' /etc/apt/sources.list /etc/apt/sources.list.d/; then
    echo "apt.postgresql.org is already configured on this runner; using that entry unchanged."
  else
    key="$(mktemp)"
    curl -fsSL --retry 3 -o "$key" https://www.postgresql.org/media/keys/ACCC4CF8.asc
    got=$(gpg --show-keys --with-colons "$key" | awk -F: '/^fpr/ {print $10; exit}')
    if [ "$got" != "$PGDG_KEY_FINGERPRINT" ]; then
      echo "PostgreSQL apt signing key has fingerprint $got, expected $PGDG_KEY_FINGERPRINT"; exit 1
    fi
    sudo install -m 0644 "$key" "$OUR_KEY"
    rm -f "$key"
    . /etc/os-release
    echo "deb [signed-by=$OUR_KEY] https://apt.postgresql.org/pub/repos/apt ${VERSION_CODENAME}-pgdg main" \
      | sudo tee "$OUR_LIST" >/dev/null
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
  [ ! -e "$ROOT" ] || { echo "$ROOT already exists; refusing to reuse it"; exit 1; }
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
  if [ -d "$ROOT/data" ]; then
    "$BIN/pg_ctl" -D "$ROOT/data" -m fast -w stop || true
    rm -rf "$ROOT"
  fi
  sudo rm -f "$OUR_CREATECLUSTER"
  if [ -f "$OUR_LIST" ]; then sudo rm -f "$OUR_LIST" "$OUR_KEY"; fi
}

case "${1:-}" in
  install) install_pg ;;
  start) start_pg ;;
  stop) stop_pg ;;
  *) echo "usage: $0 install|start|stop"; exit 2 ;;
esac
