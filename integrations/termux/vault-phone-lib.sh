# Shared helpers for the Termux widget scripts. Sourced, not run.
export SSL_CERT_FILE="${SSL_CERT_FILE:-$PREFIX/etc/tls/cert.pem}"

toast() { termux-toast -b black -c white -g bottom "$1" 2>/dev/null || true; }

# ask TITLE [password] → prints the text, fails on cancel
ask() {
  local out
  if [[ ${2:-} == password ]]; then
    out=$(termux-dialog text -p -t "$1") || return 1
  else
    out=$(termux-dialog text -t "$1") || return 1
  fi
  [[ $(jq -r '.code' <<<"$out") == "-1" ]] || return 1
  jq -r '.text' <<<"$out"
}

# ensure_unlocked: ask for the passphrase in a dialog if needed.
ensure_unlocked() {
  vault status --check >/dev/null 2>&1 && return 0
  local pass
  pass=$(ask "Onism passphrase" password) || return 1
  if vault --pass-fd 3 unlock --quiet 3< <(printf '%s\n' "$pass"); then
    return 0
  fi
  toast "Wrong passphrase"
  return 1
}
