#!/usr/bin/env bash
# Project-local PostgreSQL for development, no Docker: a private cluster in apps/backend/.pgdata on
# 127.0.0.1:${PGPORT:-5440}, trust auth (localhost only, dev data only), database "mythlore".
# Usage: scripts/devdb.sh start|stop|status|reset|psql
set -euo pipefail

DIR="$(cd "$(dirname "$0")/.." && pwd)"
DATA="$DIR/.pgdata"
PORT="${PGPORT:-5440}"
LOG="$DATA/server.log"
URL="postgres://mythlore@127.0.0.1:$PORT/mythlore?sslmode=disable"

init() {
  [ -f "$DATA/PG_VERSION" ] && return
  initdb -D "$DATA" -U mythlore --auth=trust --encoding=UTF8 --no-locale >/dev/null
  # Listen on loopback only and keep the socket inside the data dir (no /run/postgresql needed).
  cat >>"$DATA/postgresql.conf" <<EOF
listen_addresses = '127.0.0.1'
port = $PORT
unix_socket_directories = '$DATA'
EOF
}

start() {
  init
  if pg_ctl -D "$DATA" status >/dev/null 2>&1; then
    echo "already running: $URL"
    return
  fi
  pg_ctl -D "$DATA" -l "$LOG" -w start >/dev/null
  psql -h 127.0.0.1 -p "$PORT" -U mythlore -d postgres -Atqc "SELECT 1 FROM pg_database WHERE datname = 'mythlore'" | grep -q 1 \
    || createdb -h 127.0.0.1 -p "$PORT" -U mythlore mythlore
  echo "running: $URL"
}

case "${1:-}" in
  start) start ;;
  stop) pg_ctl -D "$DATA" -w stop >/dev/null && echo stopped ;;
  status) pg_ctl -D "$DATA" status ;;
  reset) # drops all local game data
    pg_ctl -D "$DATA" -w stop >/dev/null 2>&1 || true
    rm -rf "$DATA"
    start ;;
  psql) exec psql "$URL" ;;
  *) echo "usage: $0 start|stop|status|reset|psql" >&2; exit 2 ;;
esac
