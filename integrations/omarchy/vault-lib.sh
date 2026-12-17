# Shared helpers for the Omarchy vault wrappers. Sourced, not run.
PATH="$HOME/.local/bin:/usr/share/omarchy/bin:$PATH"

VAULT_GLYPH=$'\U000f033e'

vault_notify() { # headline [description] [-u critical]
  local urgency=low
  if [[ ${3:-} == critical ]]; then urgency=critical; fi
  if command -v omarchy-notification-send >/dev/null; then
    omarchy-notification-send --app-name ONISM -g "$VAULT_GLYPH" -u "$urgency" "$1" "${2:-}" >/dev/null 2>&1
  else
    notify-send -a ONISM -u "$urgency" "$1" "${2:-}"
  fi
}

# vault_term TITLE CMD [ARGS...]: run a command in Omarchy's floating terminal.
vault_term() {
  local title=$1
  shift
  setsid uwsm-app -- xdg-terminal-exec --app-id=org.omarchy.terminal --title="$title" -e "$@" >/dev/null 2>&1 &
}

# vault_ensure_unlocked [group]: unlock in a floating terminal if needed and
# wait for it. Returns non-zero if the user closed it without unlocking.
vault_ensure_unlocked() {
  local group=${1:-}
  if ! vault status --json >/dev/null 2>&1; then
    vault_notify "ONISM isn't set up" "Run: vault init (in a terminal)" critical
    return 1
  fi
  vault status --check $group >/dev/null 2>&1 && return 0
  local marker
  marker=$(mktemp -u "${XDG_RUNTIME_DIR:-/tmp}/vault-unlock.XXXXXX")
  vault_term "ONISM unlock" bash -c 'vault unlock "$@"; echo $? >"'"$marker"'"' _ $group
  local i
  for ((i = 0; i < 600; i++)); do # up to 2 minutes
    sleep 0.2
    if [[ -e $marker ]]; then
      rm -f "$marker"
      break
    fi
  done
  vault status --check $group >/dev/null 2>&1
}

# vault_pick_place TITLE: menu of places (default first, then most recently
# used, then "New project…"). Prints the path, e.g. agency/webshop.
vault_pick_place() {
  local places rows sel wss ws name sub
  places=$(vault places --menu 2>/dev/null) || return 1
  rows=$(grep ' · default' <<<"$places"; grep -v ' · default' <<<"$places"; printf '\U000f0257\tNew project…\tstart a new one\n')
  sel=$(omarchy-menu-select "$1" -- --width 600 <<<"$rows") || return 1
  if [[ ${sel%%$'\t'*} == "New project…" ]]; then
    wss=$(vault places --json | jq -r '.places[] | select(.project | not) | .path')
    ws=$(omarchy-menu-select "New project in which workspace?" -- --width 420 <<<"$wss") || return 1
    name=$(omarchy-menu-input "Project name (e.g. webshop)" --width 520) || return 1
    name=$(tr '[:upper:]' '[:lower:]' <<<"$name" | sed -E 's/[^[:alnum:]_-]+/-/g; s/^-+|-+$//g')
    [[ -n $name ]] || return 1
    printf '%s/%s\n' "$ws" "$name"
  else
    sub=${sel#*$'\t'}
    printf '%s\n' "${sub%% · *}"
  fi
}
