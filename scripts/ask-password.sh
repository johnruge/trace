# Used by setup.sh and change-password.sh. Sets $password, without showing it or
# passing it on a command line, where other programs could see it.
ask_password() {
  trap 'stty echo 2>/dev/null || true' EXIT
  trap 'exit 1' HUP INT TERM
  stty -echo 2>/dev/null || true
  printf 'Choose a password for Trace (12 characters or more): '
  read -r password; echo
  printf 'Type it again: '
  read -r again; echo
  stty echo 2>/dev/null || true
  trap - EXIT HUP INT TERM
  [ "$password" = "$again" ] || { echo "Those didn't match." >&2; exit 1; }
}
