#!/data/data/com.termux/files/usr/bin/bash
# Install vault on the phone (Termux). Run from the unpacked bundle folder:
#   bash install.sh
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
say() { printf '\033[1m%s\033[0m\n' "$*"; }

say "vault · Termux setup"
pkg install -y termux-api jq ca-certificates >/dev/null 2>&1 || {
  echo "Could not install termux-api/jq. Run: pkg install termux-api jq"; exit 1; }
if ! command -v termux-notification >/dev/null; then
  echo "Also install the Termux:API app (F-Droid, same source as Termux)."
fi

install -m 755 "$here/onism" "$PREFIX/bin/onism"
ln -sf onism "$PREFIX/bin/vault"
mkdir -p "$HOME/.shortcuts/tasks" "$HOME/.vault"
install -m 755 "$here/vault-phone-lib.sh" "$HOME/.vault/vault-phone-lib.sh"
# The app was renamed to Onism: drop the old "Vault …" shortcuts.
rm -f "$HOME/.shortcuts/tasks/Vault" "$HOME/.shortcuts/tasks/Vault "{add,log,sync}
for f in "$here"/shortcuts/tasks/*; do install -m 755 "$f" "$HOME/.shortcuts/tasks/"; done
install -m 755 "$here/vault-job.sh" "$HOME/.vault/vault-job.sh"

# Background sync + reminders about every 15 minutes (Android decides the
# exact time; keep Termux out of battery optimisation).
termux-job-scheduler --job-id 4711 --period-ms 900000 --persisted true \
  --network any --script "$HOME/.vault/vault-job.sh" >/dev/null 2>&1 || true

# Show today's reminders when a Termux session opens.
grep -q 'vault today' "$HOME/.bashrc" 2>/dev/null || cat >>"$HOME/.bashrc" <<'RC'

# vault: what's due today (works while locked)
command -v vault >/dev/null && vault today --quiet-empty
RC

say "Installed. Next:"
cat <<'TXT'
  1. Join your vault (needs the R2 details and your daily passphrase):
       vault init --join
  2. Long-press the home screen → Widgets → Termux:Widget, and add:
       Onism (opens the app) · Onism add · Onism log · Onism sync
  3. Settings → Apps → Termux → Battery → Unrestricted, so sync and
     reminders keep running.
TXT
