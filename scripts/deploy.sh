#!/bin/sh
# Puts a new version of Trace live. If it isn't healthy, the version from before
# comes back. Backs up the database first. Run it on the machine that hosts Trace.
#
# The images tagged "current" are the ones Compose runs, so every other command
# keeps using the right version. "previous" is the pair they replaced.
set -eu
usage() { echo "usage: scripts/deploy.sh <server image> <caddy image>" >&2; exit 1; }
[ $# -eq 2 ] || usage
case "$1$2" in -*|*[!A-Za-z0-9._/:@-]*) usage ;; esac
case "$2" in -*) usage ;; esac
cd "$(dirname "$0")/.."

images=$(docker compose config --images)
server=$(echo "$images" | grep -- '-server:current$' | head -n 1) || true
caddy=$(echo "$images" | grep -- '-caddy:current$') || true
[ -n "$server" ] && [ -n "$caddy" ] || {
  echo "Add COMPOSE_FILE=compose.yaml:compose.live.yaml to .env first." >&2; exit 1; }

id() { docker image inspect --format '{{.Id}}' "$1" 2>/dev/null; }
new_server=$(id "$1" || { docker pull --quiet "$1" >&2 && id "$1"; })
new_caddy=$(id "$2" || { docker pull --quiet "$2" >&2 && id "$2"; })
old_server=$(id "$server" || true)
old_caddy=$(id "$caddy" || true)

start() { docker compose up -d --no-deps --wait --wait-timeout 120 server worker caddy; }

docker compose up -d --wait db
scripts/backup.sh

# From here on, anything that stops this script brings the old version back.
# That includes a dropped connection, so going back must work with nobody left
# to read its output.
undo() {
  trap - EXIT
  trap '' HUP INT TERM PIPE
  if [ -z "$old_server" ] || [ -z "$old_caddy" ]; then
    docker compose stop server worker caddy >/dev/null 2>&1 || true
    docker image rm "$server" "$caddy" >/dev/null 2>&1 || true
    echo "The deploy did not finish, and there is no version from before. The site is off." >&2
    exit 1
  fi
  docker tag "$old_server" "$server"
  docker tag "$old_caddy" "$caddy"
  if start >/dev/null 2>&1; then
    echo "The deploy did not finish. The version from before is back." >&2
  else
    echo "The deploy did not finish, and the version from before did not start. The site may be down." >&2 || true
    docker compose logs --no-color --tail 20 server worker caddy >&2 || true
  fi
  exit 1
}
trap undo EXIT
trap 'exit 1' HUP INT TERM
docker tag "$new_server" "$server"
docker tag "$new_caddy" "$caddy"

# The old version keeps serving while the tables are updated. That is safe
# because migrations must work with the version before them, and it is also why
# going back never needs to undo one.
docker compose run --rm migrate
if ! start; then
  docker compose logs --no-color --tail 20 server worker caddy >&2 || true
  exit 1
fi
trap - EXIT HUP INT TERM

if [ "$old_server$old_caddy" = "$new_server$new_caddy" ]; then
  # A name already on this machine is not downloaded again.
  echo "These images were already live. For a newer version, use a tag this machine doesn't have yet."
  exit 0
fi
if [ -n "$old_server" ] && [ -n "$old_caddy" ]; then
  docker tag "$old_server" "${server%current}previous"
  docker tag "$old_caddy" "${caddy%current}previous"
  echo "To go back: scripts/deploy.sh ${server%current}previous ${caddy%current}previous"
fi
echo "The new version is live."
