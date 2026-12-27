#!/bin/sh
# Creates .env. Needs only Docker. Your password is hashed, never stored.
set -eu
cd "$(dirname "$0")/.."
if [ -e .env ]; then
  echo ".env already exists. Move it away first if you want to start over." >&2
  exit 1
fi
command -v docker >/dev/null || { echo "Docker is needed first." >&2; exit 1; }

printf 'The SEC asks automated tools to say who is using them.\nYour name and email, sent only to the SEC: '
read -r contact
case "$contact" in
  *@*) ;;
  *) echo "That needs to include an email address." >&2; exit 1 ;;
esac
case "$contact" in
  *[\'\"\$\\]*) echo "Please leave out quotes, dollar signs and backslashes." >&2; exit 1 ;;
esac

. scripts/ask-password.sh
ask_password

echo "Building the server (slow the first time)..."
image=$(docker build --quiet --target server .)
hash=$(printf '%s\n' "$password" | docker run --rm -i --network none "$image" hash-password)
secret() { od -An -N32 -tx1 /dev/urandom | tr -d ' \n'; }

umask 077
cat > .env <<EOF
SEC_CONTACT='$contact'
ADMIN_PASSWORD_HASH=$hash
POSTGRES_PASSWORD=$(secret)
OWNER_DB_PASSWORD=$(secret)
APP_DB_PASSWORD=$(secret)
EOF
echo "Saved .env. Next, run: docker compose up --build"
