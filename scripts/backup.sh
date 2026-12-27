#!/bin/sh
# Saves the database to backups/. Trace can keep running while this works.
set -eu
cd "$(dirname "$0")/.."
umask 077 # only you can read the files
mkdir -p backups
# Two backups in the same second must not share a file, so the first claims the name.
claimed=
for _ in 1 2 3 4 5; do
  file="backups/trace-$(date -u +%Y%m%d-%H%M%S).dump"
  if [ ! -e "$file" ] && (set -C; : > "$file.partial") 2>/dev/null; then claimed=yes; break; fi
  sleep 1
done
if [ -z "$claimed" ]; then
  echo "backup: can't create $file.partial. Is backups/ writable, and is there space on the disk?" >&2
  exit 1
fi
trap 'rm -f "$file.partial"' EXIT

# Logins are left out, so a stolen or old backup can't bring a session back.
docker compose exec -T db pg_dump --username trace_owner --dbname trace \
  --format custom --exclude-table-data public.sessions > "$file.partial"
# Read it all back. A damaged file should fail today, not on the day you need it.
docker compose exec -T db pg_restore --file /dev/null < "$file.partial"
mv "$file.partial" "$file"
echo "Saved $file"
