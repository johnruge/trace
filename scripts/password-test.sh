#!/bin/sh
# Changes the password of a throwaway copy of Trace and checks who can log in.
# It has its own project name and settings file, so it never touches yours.
set -eu
cd "$(dirname "$0")/.."
work=$(mktemp -d)
export COMPOSE_PROJECT_NAME=trace-password-test COMPOSE_FILE=compose.yaml:compose.demo.yaml
export COMPOSE_ENV_FILES="$work/env"
export HTTP_PORT=0 # any free port
cleanup() {
  docker compose down --volumes --remove-orphans >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT
fail() { echo "password test: $*" >&2; exit 1; }
settings() {
  printf '%s\n' "SEC_CONTACT='Test test@example.invalid'" "ADMIN_PASSWORD_HASH=$1" \
    POSTGRES_PASSWORD=test-only OWNER_DB_PASSWORD=test-only APP_DB_PASSWORD=test-only
}
request() { docker compose exec -T caddy wget -qSO- "$@" 2>&1 || true; }
login() { request --header 'Content-Type: application/json' --post-data "{\"password\":\"$1\"}" http://127.0.0.1/api/login; }
status() { printf '%s\n' "$1" | sed -n 's/^ *HTTP\/1.1 \([0-9]*\).*/\1/p' | tail -n 1; }
same() { [ "$2" = "$3" ] || fail "$1: expected '$3', got '$2'"; }

settings unused > "$COMPOSE_ENV_FILES"
docker compose build --quiet
settings "$(echo 'the first password' | docker compose run --rm -T --no-deps migrate hash-password)" > "$COMPOSE_ENV_FILES"
docker compose up -d --wait caddy
docker compose exec -T db psql -qAt -U trace_app -d trace -c "INSERT INTO companies VALUES (1, 'Kept')"

in=$(login 'the first password')
same "the first password" "$(status "$in")" 204
cookie=$(printf '%s\n' "$in" | sed -n 's/^ *Set-Cookie: \([^;]*\).*/\1/p')
same "the first login" "$(status "$(request --header "Cookie: $cookie" http://127.0.0.1/api/session)")" 204

# Mistakes change nothing.
before=$(cat "$COMPOSE_ENV_FILES")
for answers in 'the second password\nsomething else\n' 'short\nshort\n'; do
  if printf "$answers" | scripts/change-password.sh >/dev/null 2>&1; then fail "accepted $answers"; fi
  same "settings after a mistake" "$(cat "$COMPOSE_ENV_FILES")" "$before"
done

out=$(printf 'the second password\nthe second password\n' | scripts/change-password.sh 2>&1) || fail "$out"
case "$out" in *"second password"*) fail "the password was shown" ;; esac
same "the old password" "$(status "$(login 'the first password')")" 401
same "the new password" "$(status "$(login 'the second password')")" 204
same "the first login, afterwards" "$(status "$(request --header "Cookie: $cookie" http://127.0.0.1/api/session)")" 401
same "saved data" "$(docker compose exec -T db psql -qAt -U trace_app -d trace -c 'SELECT name FROM companies')" Kept
same "other settings" "$(grep -v ADMIN "$COMPOSE_ENV_FILES")" "$(settings x | grep -v ADMIN)"
same "file permissions" "$(ls -l "$COMPOSE_ENV_FILES" | cut -c1-10)" "-rw-------"
same "files left behind" "$(ls "$work")" env
echo "password test: passed"
