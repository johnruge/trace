#!/bin/sh
# Changes the password you log in with and ends every login. Nothing else in
# .env changes, and saved data is not touched.
set -eu
cd "$(dirname "$0")/.."
file=${COMPOSE_ENV_FILES:-.env}
[ -f "$file" ] && [ "$(grep -c '^ADMIN_PASSWORD_HASH=' "$file")" = 1 ] || {
  echo "There is no .env to change. Run make setup first." >&2; exit 1; }

. scripts/ask-password.sh
ask_password
hash=$(printf '%s\n' "$password" | docker compose run --rm -T --no-deps migrate hash-password)
[ -n "$hash" ] || { echo "The password could not be saved. Nothing was changed." >&2; exit 1; }

umask 077 # only you can read the files
cp "$file" "$file.old"
restarting=
undo() {
  trap - EXIT
  trap '' HUP INT TERM
  mv "$file.old" "$file"
  rm -f "$file.new"
  # The server may already have started with the new password.
  [ -z "$restarting" ] || docker compose up -d --no-deps --no-build --wait --wait-timeout 60 server >/dev/null 2>&1 || true
  echo "The password was not changed." >&2
  exit 1
}
trap undo EXIT
trap 'exit 1' HUP INT TERM
# grep, not sed: a hash can hold characters that sed treats as special.
grep -v '^ADMIN_PASSWORD_HASH=' "$file.old" > "$file.new"
printf 'ADMIN_PASSWORD_HASH=%s\n' "$hash" >> "$file.new"
mv "$file.new" "$file"

if [ -n "$(docker compose ps --quiet --status running server)" ]; then
  restarting=yes
  docker compose up -d --no-deps --no-build --wait --wait-timeout 60 server || {
    echo "The server did not start with the new password." >&2; exit 1; }
fi
trap - EXIT HUP INT TERM
rm -f "$file.old"
echo "The password is changed. Every login has ended, so log in again."
