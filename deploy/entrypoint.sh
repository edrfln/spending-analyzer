#!/bin/sh
# Starts the server, wrapped in Litestream replication when a backup bucket is configured.
set -eu

if [ -n "${LITESTREAM_BUCKET:-}" ]; then
  # Fresh volume: pull the latest replica down before the server creates an empty database.
  litestream restore -if-db-not-exists -if-replica-exists "$DB_PATH"
  # Litestream supervises the server, forwards signals and flushes WAL on shutdown.
  exec litestream replicate -exec "server $*"
fi

exec server "$@"
