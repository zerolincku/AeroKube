#!/bin/sh
set -eu

SERVER_BIN="/app/server"

if [ "$#" -eq 0 ]; then
  set -- start
fi

if [ "$1" != "start" ]; then
  exec "$SERVER_BIN" "$@"
fi

RAW_DSN="${APP_DATABASE_DSN:-/app/data/aero-kube.db}"
SERVER_MODE="${APP_SERVER_MODE:-release}"

resolve_db_path() {
  dsn="$1"
  case "$dsn" in
    :memory:*|"" )
      printf '%s' ""
      return
      ;;
    sqlite://*)
      dsn="${dsn#sqlite://}"
      ;;
    file:*)
      dsn="${dsn#file:}"
      ;;
  esac
  # Strip optional query string (e.g. ?mode=rwc&_pragma=...)
  dsn="${dsn%%\?*}"
  printf '%s' "$dsn"
}

DB_PATH="$(resolve_db_path "$RAW_DSN")"
if [ -n "$DB_PATH" ]; then
  DATA_DIR="$(dirname "$DB_PATH")"
  mkdir -p "$DATA_DIR"
else
  DATA_DIR="/app/data"
  mkdir -p "$DATA_DIR"
fi

# Generate and persist a cluster encryption key on first run in release mode if unset.
if [ "$SERVER_MODE" = "release" ] && [ -z "${APP_CLUSTER_ENCRYPTION_KEY:-}" ]; then
  KEY_FILE="${DATA_DIR}/.encryption_key"
  if [ -s "$KEY_FILE" ]; then
    APP_CLUSTER_ENCRYPTION_KEY="$(tr -d '\r\n' < "$KEY_FILE")"
  else
    APP_CLUSTER_ENCRYPTION_KEY="$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')"
    (umask 077 && printf '%s\n' "$APP_CLUSTER_ENCRYPTION_KEY" > "$KEY_FILE")
    echo "[aerokube] Generated and persisted encryption key at ${KEY_FILE}"
  fi
  export APP_CLUSTER_ENCRYPTION_KEY
fi

# Auto-bootstrap the initial admin account only when initializing a brand-new SQLite database.
SENTINEL="${DATA_DIR}/.bootstrapped"
if [ -n "$DB_PATH" ] && [ ! -e "$DB_PATH" ] && [ ! -e "$SENTINEL" ]; then
  ADMIN_USER="${APP_BOOTSTRAP_USERNAME:-admin}"
  GENERATED_PASS=0
  if [ -n "${APP_BOOTSTRAP_PASSWORD:-}" ]; then
    INIT_PASS="$APP_BOOTSTRAP_PASSWORD"
  else
    INIT_PASS="AeroKube-$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')"
    GENERATED_PASS=1
  fi

  APP_BOOTSTRAP_PASSWORD="$INIT_PASS" "$SERVER_BIN" bootstrap-admin -username "$ADMIN_USER"
  (umask 077 && : > "$SENTINEL")

  if [ "$GENERATED_PASS" -eq 1 ]; then
    echo "================================================================"
    echo "AeroKube initial administrator created (shown once on first run):"
    echo "  Username: ${ADMIN_USER}"
    echo "  Password: ${INIT_PASS}"
    echo "Please sign in and change this password promptly."
    echo "================================================================"
  else
    echo "[aerokube] Initial administrator '${ADMIN_USER}' created using APP_BOOTSTRAP_PASSWORD."
  fi
  unset INIT_PASS
elif [ -n "${APP_BOOTSTRAP_PASSWORD:-}" ]; then
  echo "[aerokube] Database already exists; ignoring APP_BOOTSTRAP_PASSWORD."
fi

unset APP_BOOTSTRAP_PASSWORD APP_BOOTSTRAP_USERNAME || true
exec "$SERVER_BIN" "$@"
