#!/bin/sh
# Follows the README with a throwaway copy and an invented SEC: set up, start, ask on
# the page and as an agent. It has its own project name, so it never touches your
# real data or containers.
set -eu
cd "$(dirname "$0")/.."
work=$(mktemp -d)
export HTTP_PORT=0 # any free port
compose() { docker compose --env-file "$work/.env" -p trace-start-test -f compose.yaml -f compose.demo.yaml "$@"; }
cleanup() {
  compose down --volumes --remove-orphans --rmi local >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT
fail() { echo "start test: $*" >&2; compose logs --no-color --tail 20 >&2 || true; exit 1; }

# setup.sh writes .env beside itself, so a copy leaves yours alone.
mkdir "$work/scripts"
cp scripts/setup.sh "$work/scripts/"
echo "Test test@example.invalid" | "$work/scripts/setup.sh" >/dev/null

compose up --build --detach --wait >"$work/log" 2>&1 || { cat "$work/log" >&2; fail "it didn't start"; }
address=$(compose port caddy 80)
case "$address" in 127.0.0.1:*) ;; *) fail "it can be reached from other computers: $address" ;; esac
[ "$(compose ps --format '{{.Ports}}' | grep -c -e '->')" = 1 ] || fail "something besides the page has an open port"

curl -fsS "http://$address/agents" | grep -q '<div id="root">' || fail "the page is missing"
curl -fsS "http://$address/api/find?q=DEMO+earnings+last+quarter" | grep -q '"status":"complete"' || fail "no answer to a question"
curl -fsS "http://$address/mcp" -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' -H 'MCP-Protocol-Version: 2025-11-25' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_filings","arguments":{"question":"DEMO leadership changes"}}}' |
  grep -q 'documentId' || fail "no answer to an agent"

# A website that points its own name at this computer gets nothing.
code=$(curl -s -o /dev/null -w '%{http_code}' -H 'Host: evil.example' "http://$address/api/find?q=DEMO")
[ "$code" = 421 ] || fail "another name was let in: $code"
echo "start test: passed"
