#!/bin/sh
# Creates .env with your contact details and random database passwords.
set -eu
cd "$(dirname "$0")/.."
if [ -e .env ]; then
  echo ".env already exists. Move it away first if you want to start over." >&2
  exit 1
fi

printf 'The SEC asks automated tools to say who is using them.\nYour name and email, sent only to the SEC: '
read -r contact
case "$contact" in
  *@*) ;;
  *) echo "That needs to include an email address." >&2; exit 1 ;;
esac
case "$contact" in
  *[\'\"\$\\]*) echo "Please leave out quotes, dollar signs and backslashes." >&2; exit 1 ;;
esac

secret() { od -An -N32 -tx1 /dev/urandom | tr -d ' \n'; }

umask 077
cat > .env <<EOF
SEC_CONTACT='$contact'
POSTGRES_PASSWORD=$(secret)
OWNER_DB_PASSWORD=$(secret)
APP_DB_PASSWORD=$(secret)
EOF
echo "Saved .env. Next, run: docker compose up --build"
echo "Then open: http://localhost:8080"
