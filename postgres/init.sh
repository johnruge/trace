#!/bin/sh
# Runs once, when the database volume is first created.
# Creates two ordinary (non-superuser) roles:
#   trace_owner  owns the tables and runs migrations
#   trace_app    used by the running server; reads and writes rows only
set -eu
psql -v ON_ERROR_STOP=1 -v owner_pw="$OWNER_DB_PASSWORD" -v app_pw="$APP_DB_PASSWORD" \
     --username "$POSTGRES_USER" --dbname postgres <<'SQL'
CREATE ROLE trace_owner LOGIN PASSWORD :'owner_pw';
CREATE ROLE trace_app LOGIN PASSWORD :'app_pw' CONNECTION LIMIT 20;
CREATE DATABASE trace OWNER trace_owner;
REVOKE ALL ON DATABASE trace FROM PUBLIC;
GRANT CONNECT ON DATABASE trace TO trace_app;
SQL
