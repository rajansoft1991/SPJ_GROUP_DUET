#!/usr/bin/env bash
# Start the local API and web app. Run from anywhere:
#   bash scripts/dev.sh
# Stop both with Ctrl+C.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BACKEND="$ROOT/backend"
FRONTEND="$ROOT/frontend"
ENV_FILE="$BACKEND/.env"

if [[ ! -f "$ENV_FILE" ]]; then
  echo "Missing backend/.env. Copy backend/.env.example to backend/.env and fill it in."
  exit 1
fi

need() {
  command -v "$1" >/dev/null 2>&1 || { echo "Need $1 on PATH."; exit 1; }
}
need go
need node
need npm
need curl

port_busy() {
  local port="$1"
  if command -v ss >/dev/null 2>&1; then
    ss -ltn | grep -qE ":${port}[[:space:]]"
  else
    curl -s -o /dev/null --max-time 1 "http://127.0.0.1:${port}/" && return 0
    return 1
  fi
}

if port_busy 8080; then
  echo "Port 8080 is already in use. Stop that process, then run this script again."
  exit 1
fi
if port_busy 3000; then
  echo "Port 3000 is already in use. Stop that process, then run this script again."
  exit 1
fi

# backend/.env is the source of truth. Do not let a leftover shell variable override it.
while IFS= read -r line || [[ -n "$line" ]]; do
  [[ -z "$line" || "$line" == \#* ]] && continue
  key="${line%%=*}"
  val="${line#*=}"
  [[ "$key" =~ ^[A-Za-z_][A-Za-z0-9_]*$ ]] || continue
  export "$key=$val"
done < "$ENV_FILE"

echo "Building API..."
(cd "$BACKEND" && go build -o bin/api ./cmd/api)

echo "Applying database release..."
(cd "$BACKEND" && ./bin/api -release)

if [[ ! -d "$FRONTEND/node_modules" ]]; then
  echo "Installing frontend packages..."
  (cd "$FRONTEND" && npm install)
fi

API_PID=""
WEB_PID=""
cleanup() {
  trap - EXIT INT TERM
  [[ -n "$WEB_PID" ]] && kill "$WEB_PID" 2>/dev/null || true
  [[ -n "$API_PID" ]] && kill "$API_PID" 2>/dev/null || true
  wait 2>/dev/null || true
}
trap cleanup EXIT INT TERM

echo "Starting API on http://localhost:8080 ..."
(cd "$BACKEND" && ./bin/api) &
API_PID=$!

for _ in $(seq 1 40); do
  if curl -sf --max-time 1 http://127.0.0.1:8080/api/v1/health >/dev/null; then
    break
  fi
  if ! kill -0 "$API_PID" 2>/dev/null; then
    echo "API stopped before it became ready."
    exit 1
  fi
  sleep 0.25
done
if ! curl -sf --max-time 1 http://127.0.0.1:8080/api/v1/health >/dev/null; then
  echo "API did not become ready on port 8080."
  exit 1
fi

echo "Starting web on http://localhost:3000 ..."
(cd "$FRONTEND" && API_URL=http://127.0.0.1:8080 npm run dev -- --hostname :: --port 3000) &
WEB_PID=$!

echo
echo "Open http://localhost:3000/login"
echo "Ctrl+C stops the API and the web app."
echo

wait "$API_PID" "$WEB_PID"
