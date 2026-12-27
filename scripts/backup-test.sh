#!/bin/sh
# Backs up and restores a throwaway copy of Trace, then checks what came back.
# It has its own project name, so it never touches your real data or containers.
set -eu
cd "$(dirname "$0")/.."
export COMPOSE_PROJECT_NAME=trace-backup-test
export COMPOSE_FILE=compose.yaml:compose.demo.yaml # an invented SEC
export POSTGRES_PASSWORD=test-only OWNER_DB_PASSWORD=test-only APP_DB_PASSWORD=test-only
export SEC_CONTACT=test@example.invalid ADMIN_PASSWORD_HASH=unused

work=$(mktemp -d)
made=
cleanup() {
  docker compose down --volumes --remove-orphans >/dev/null 2>&1 || true
  [ -z "$made" ] || rm -f "$made"
  rm -rf "$work"
}
trap cleanup EXIT
fail() { echo "backup test: $*" >&2; exit 1; }
sql() { docker compose exec -T db psql -qAt -v ON_ERROR_STOP=1 -U "$1" -d trace -c "$2"; }
same() { [ "$2" = "$3" ] || fail "$1: expected '$3', got '$2'"; }
documents="SELECT name, encode(content, 'hex'), encode(sha256, 'hex'), body_text FROM documents ORDER BY id"

docker compose build --quiet server worker migrate
ADMIN_PASSWORD_HASH=$(echo "only for this test" | docker compose run --rm -T --no-deps migrate hash-password)
docker compose up -d --wait server worker

sql trace_app "INSERT INTO companies VALUES (1, 'Before');
  INSERT INTO filings (accession, cik, form, filing_date, accepted_raw) VALUES ('a-1', 1, '8-K', '2026-01-02', 'x');
  INSERT INTO documents (accession, name, doc_type, url, content, sha256, body_text)
    VALUES ('a-1', 'd', '8-K', 'https://example.invalid', '\x00ff0a', sha256('\x00ff0a'), 'It’s a quote');
  INSERT INTO sessions VALUES ('\x01', now(), now() + interval '1 day')"
want=$(sql trace_app "$documents")
# A question that was being answered when the backup was made.
sql trace_app "INSERT INTO runs (question, status, lease_until) VALUES ('Why?', 'running', now() + interval '1 hour');
  INSERT INTO model_calls (run_id, job, model, cost_microdollars) VALUES (1, 'x', 'x', 100)"

made=$(scripts/backup.sh | sed -n 's/^Saved //p')
[ -s "$made" ] || fail "no backup was made"
same "file permissions" "$(ls -l "$made" | cut -c1-10)" "-rw-------"

sql trace_app "INSERT INTO model_calls (run_id, job, model, cost_microdollars) VALUES (1, 'x', 'x', 900)"

# This one loads, but its tables can't be updated: the record of their version is missing.
docker compose exec -T db pg_dump --username trace_owner --dbname trace \
  --format custom --exclude-table public.goose_db_version > "$work/no-version.dump"

# A damaged file must change nothing.
sql trace_app "UPDATE companies SET name = 'After'"
head -c "$(($(wc -c < "$made") - 200))" "$made" > "$work/cut-short.dump"
if scripts/restore.sh "$work/cut-short.dump" >/dev/null 2>&1; then fail "a damaged backup was accepted"; fi
same "after a damaged backup" "$(sql trace_app 'SELECT name FROM companies')" After

# Nor may one that loads but can't be updated, and the site must come back.
if scripts/restore.sh "$work/no-version.dump" >/dev/null 2>&1; then fail "a backup that can't be updated was accepted"; fi
same "after a failed update" "$(sql trace_app 'SELECT name FROM companies')" After
healthy() { for s in server worker; do docker compose exec -T $s /server healthcheck || fail "the $s is not healthy $1"; done; }
healthy "after a failed update"

scripts/restore.sh "$made"
same "company" "$(sql trace_app 'SELECT name FROM companies')" Before
same "documents" "$(sql trace_app "$documents")" "$want"
same "a question from the backup" "$(sql trace_app 'SELECT status FROM runs')" stopped
same "money spent since the backup" "$(sql trace_app 'SELECT sum(cost_microdollars) FROM model_calls')" 1000
same "logins" "$(sql trace_app 'SELECT count(*) FROM sessions')" 0
same "databases kept" "$(sql postgres "SELECT count(*) FROM pg_database WHERE datname LIKE 'trace_before_%'")" 1
# The app must still be unable to rewrite evidence.
same "app's rights" "$(sql postgres "SELECT has_table_privilege('trace_app', 'documents', 'INSERT'),
  has_table_privilege('trace_app', 'documents', 'UPDATE'), has_table_privilege('trace_app', 'documents', 'DELETE'),
  has_database_privilege('public', 'trace', 'CONNECT')")" "t|f|f|f"
healthy "after restoring"
echo "backup test: passed"
