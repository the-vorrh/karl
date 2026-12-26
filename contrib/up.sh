#!/bin/bash
# up.sh FOLDER: starts karl's Postgres and then karl, whichever is down. FOLDER is where
# that Postgres keeps its files. what is up already is left alone, so it can be run at any
# time. docs/postgres.md says how to make one.
set -uo pipefail
data=${1:?say where the Postgres keeps its files: up.sh /somewhere/karl-postgres}
if ! command -v pg_ctl >/dev/null; then
  echo "pg_ctl is not on your PATH. with homebrew:"
  # it is for them to run, as it is
  # shellcheck disable=SC2016
  echo '  export PATH="$(brew --prefix postgresql@18)/bin:$PATH"'
  exit 1
fi

if pg_ctl -D "$data" status >/dev/null 2>&1; then
  echo "postgres: up already"
elif pg_ctl -D "$data" -l "$data/server.log" -w start >/dev/null 2>&1; then
  echo "postgres: started"
else
  echo "postgres: did not start. what it last said:"
  tail -5 "$data/server.log"
  exit 1
fi

if karl health >/dev/null 2>&1; then
  echo "karl: up already"
else
  karl start || exit 1
fi
karl state
