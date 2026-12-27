#!/bin/sh
# Deploys good and broken versions of a throwaway copy of Trace and checks which
# one is running afterwards. It has its own project name, so it never touches
# your real data or containers.
set -eu
cd "$(dirname "$0")/.."
export COMPOSE_PROJECT_NAME=trace-deploy-test
export COMPOSE_FILE=compose.yaml:compose.live.yaml
export POSTGRES_PASSWORD=test-only OWNER_DB_PASSWORD=test-only APP_DB_PASSWORD=test-only
export SEC_CONTACT=test@example.invalid ADMIN_PASSWORD_HASH=unused
export HTTP_PORT=0 # any free port

p=$COMPOSE_PROJECT_NAME
work=$(mktemp -d)
cleanup() {
  docker compose down --volumes --remove-orphans >/dev/null 2>&1 || true
  docker images --quiet --filter "reference=$p-*" | sort -u | xargs docker image rm --force >/dev/null 2>&1 || true
  sed -n 's/^Saved //p' "$work"/*.log | while read -r made; do rm -f "$made"; done
  rm -rf "$work"
}
trap cleanup EXIT
fail() { echo "deploy test: $*" >&2; cat "$work/last.log" >&2; exit 1; }
sql() { docker compose exec -T db psql -qAt -v ON_ERROR_STOP=1 -U postgres -d trace -c "$1"; }
variant() { printf 'FROM %s\n%s\n' "$2" "$3" | docker build --quiet --tag "$1" - >/dev/null; }

# deploy <works|fails> <server> <caddy>
deploys=0
deploy() {
  deploys=$((deploys + 1))
  if scripts/deploy.sh "$2" "$3" >"$work/last.log" 2>&1; then got=works; else got=fails; fi
  cp "$work/last.log" "$work/$deploys.log"
  [ "$got" = "$1" ] || fail "deploying $2 and $3: expected it $1, but it $got"
}
# running <server> <caddy>: these two are live, and the page and API answer
running() {
  for pair in "server $1" "worker $1" "caddy $2"; do
    now=$(docker inspect --format '{{.Image}}' "$(docker compose ps --quiet "${pair%% *}")")
    [ "$now" = "$(docker image inspect --format '{{.Id}}' "${pair#* }")" ] || fail "expected ${pair#* } to be running"
  done
  docker compose exec -T caddy wget -qO- http://127.0.0.1/ | grep -q '<div id="root">' || fail "the page is missing"
  docker compose exec -T worker /server healthcheck || fail "the worker is not healthy"
  docker compose exec -T caddy wget -qO- http://127.0.0.1/api/health || fail "the API does not answer"
}

docker build --quiet --target server --tag "$p-app:1" . >/dev/null
docker build --quiet --file web/Dockerfile --tag "$p-web:1" . >/dev/null
variant "$p-app:2" "$p-app:1" 'LABEL version=2'
variant "$p-web:2" "$p-web:1" 'LABEL version=2'
variant "$p-app:no-start" "$p-app:1" 'ENV LISTEN_ADDR=nowhere'
variant "$p-app:no-migrate" "$p-app:1" 'ENTRYPOINT ["/server", "not-a-command"]'
variant "$p-web:no-page" "$p-web:1" 'RUN rm /srv/index.html'
ADMIN_PASSWORD_HASH=$(echo "only for this test" | docker run --rm -i --network none "$p-app:1" hash-password)

# A first version that fails has nothing to go back to, so the site stays off.
deploy fails "$p-app:no-start" "$p-web:1"
[ -z "$(docker compose ps --quiet --status running server worker caddy)" ] || fail "a broken first version was left running"

deploy works "$p-app:1" "$p-web:1"
running "$p-app:1" "$p-web:1"
sql "INSERT INTO companies VALUES (1, 'Kept')"

# If the tables can't be updated, the running server isn't even restarted.
before=$(docker compose ps --quiet server)
deploy fails "$p-app:no-migrate" "$p-web:2"
running "$p-app:1" "$p-web:1"
[ "$(docker compose ps --quiet server)" = "$before" ] || fail "the server was replaced after a failed update"

deploy fails "$p-app:no-start" "$p-web:2"
running "$p-app:1" "$p-web:1"
deploy fails "$p-app:2" "$p-web:no-page"
running "$p-app:1" "$p-web:1"

# The same, but whoever started it is cut off once the new server has started.
scripts/deploy.sh "$p-app:no-start" "$p-web:2" 2>&1 | sed '/server-1 *Started/q' >"$work/last.log"
cp "$work/last.log" "$work/cut-off.log"
tail -n 1 "$work/last.log" | grep -q Started || fail "the connection was not cut where it should be"
running "$p-app:1" "$p-web:1"

deploy works "$p-app:2" "$p-web:2"
running "$p-app:2" "$p-web:2"

# Going back by hand must work even if the newer version had updated the tables.
sql "INSERT INTO goose_db_version (version_id, is_applied) VALUES (99999, true)"
deploy works "$p-server:previous" "$p-caddy:previous"
running "$p-app:1" "$p-web:1"
[ "$(sql 'SELECT name FROM companies')" = Kept ] || fail "saved data was lost"
echo "deploy test: passed"
