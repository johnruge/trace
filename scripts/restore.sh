#!/bin/sh
# Replaces the database with a backup. The backup is loaded beside the current
# database and swapped in only once all of it has loaded. If it can't be loaded
# or updated, the current database stays. Otherwise it is kept under another name.
set -eu
[ $# -eq 1 ] && [ -f "$1" ] || { echo "usage: scripts/restore.sh backups/trace-<date>.dump" >&2; exit 1; }
file=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
cd "$(dirname "$0")/.."

# Creating and renaming databases needs the superuser. It is reached only from
# inside the db container; the restored data itself is loaded as trace_owner.
admin() { docker compose exec -T db psql --quiet --set ON_ERROR_STOP=1 --username postgres --dbname postgres "$@"; }

admin --command 'DROP DATABASE IF EXISTS trace_restoring' \
      --command 'CREATE DATABASE trace_restoring OWNER trace_owner' \
      --command 'REVOKE ALL ON DATABASE trace_restoring FROM PUBLIC' \
      --command 'GRANT CONNECT ON DATABASE trace_restoring TO trace_app'
if ! docker compose exec -T db pg_restore --username trace_owner --dbname trace_restoring \
    --exit-on-error --single-transaction < "$file"; then
  admin --command 'DROP DATABASE trace_restoring'
  echo "That backup could not be loaded. Nothing was changed." >&2
  exit 1
fi

old="trace_before_$(date -u +%Y%m%d_%H%M%S)"
running=$(docker compose ps --services --status running server worker)
# $running is unquoted to give one name to each argument.
start() { [ -z "$running" ] || docker compose start --wait $running; }
trap start EXIT
[ -z "$running" ] || docker compose stop $running
admin --single-transaction \
      --command "ALTER DATABASE trace RENAME TO $old" \
      --command 'ALTER DATABASE trace_restoring RENAME TO trace'
trap - EXIT

# An older backup may lack newer tables, so update it before the server starts.
# If that fails, go back to the database from before.
if ! docker compose run --rm migrate; then
  admin --single-transaction \
        --command 'ALTER DATABASE trace RENAME TO trace_restoring' \
        --command "ALTER DATABASE $old RENAME TO trace"
  start
  admin --command 'DROP DATABASE trace_restoring'
  echo "That backup could not be updated. The database from before is back." >&2
  exit 1
fi

# Questions that were waiting when the backup was made would be answered, and
# paid for, again. Money spent since then must still count towards the day's limit.
owner() { docker compose exec -T db psql --quiet --no-align --tuples-only --set ON_ERROR_STOP=1 --username trace_owner --dbname "$@"; }
recent="SELECT coalesce(sum(cost_microdollars), 0)::bigint FROM model_calls WHERE made_at > now() - interval '24 hours'"
carry_over() {
  owner trace --command "UPDATE runs SET status = 'stopped', finished_at = now(), lease_until = NULL WHERE status IN ('queued', 'running')" || return 1
  [ -n "$(owner "$old" --command "SELECT to_regclass('public.model_calls')")" ] || return 0
  spent=$(owner "$old" --command "$recent") && counted=$(owner trace --command "$recent") || return 1
  [ "$spent" -le "$counted" ] || owner trace --command "INSERT INTO model_calls (job, model, cost_microdollars)
    VALUES ('spent before a restore', '', $((spent - counted)))"
}
carry_over || echo "Warning: unfinished questions may run again, and today's spending may not be counted." >&2
start
echo "Restored. The database from before is kept as $old."
echo "Once you are happy with it, delete the old one with:"
echo "  docker compose exec db dropdb --username postgres $old"
