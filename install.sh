#!/bin/sh
# Installs ONISM for you alone, without root:
#
#   curl -fsSL https://github.com/iammhador/onism/releases/latest/download/install.sh | sh
#   curl -fsSL …/install.sh | sh -s -- --omarchy      (with options)
#
# Run it again to update. Everything is inside functions and the last line
# starts it, so a download that breaks off halfway does nothing.
set -eu

# Where releases are. Tests use a server on this computer instead.
BASE=${ONISM_BASE_URL:-https://github.com/iammhador/onism/releases}

TIMERS="vault-sync.timer vault-notify.timer vault-backup.timer vault-monitor.timer"
SERVICE=vault-serve.service

usage() {
  cat <<'TXT'
install.sh [options]
  --no-service       only the program: nothing starts by itself
  --omarchy          also the menu, capture and screenshot scripts for Omarchy
  --version v3.0.0   this version, not the newest
  --uninstall        remove the program and its services; your data stays
TXT
}

say() { printf '%s\n' "$*"; }
warn() { printf 'note: %s\n' "$*" >&2; }
die() {
  printf 'install.sh: %s\n' "$*" >&2
  exit 1
}
have() { command -v "$1" >/dev/null 2>&1; }

# Is there a systemd that runs your own services?
user_systemd() { have systemctl && systemctl --user show-environment >/dev/null 2>&1; }

# fetch URL FILE: https only, also after a redirect (except on this computer).
fetch() {
  if have curl; then
    if [ "$LOCAL" = 1 ]; then
      curl -fsSL -A onism -o "$2" "$1"
    else
      curl -fsSL -A onism --proto '=https' --proto-redir '=https' --tlsv1.2 -o "$2" "$1"
    fi
  else
    wget -q -U onism -O "$2" "$1"
  fi
}

check_base() {
  LOCAL=0
  case $BASE in
  *@* | *' '*) die "ONISM_BASE_URL isn't an address this script trusts" ;;
  https://*) ;;
  http://127.0.0.1:[0-9]* | http://127.0.0.1/*) LOCAL=1 ;;
  *) die "ONISM_BASE_URL must start with https://" ;;
  esac
  have curl && return
  have wget || die "curl is missing: install it and run this again"
  # BusyBox's own https doesn't check who it talks to; with ssl_client it does.
  if [ "$LOCAL" = 0 ] && wget --help 2>&1 | grep -qi busybox && ! have ssl_client; then
    die "curl is missing: install it and run this again"
  fi
}

find_arch() {
  [ "$(uname -s)" = Linux ] || die "this is for Linux. Android: get onism.apk from $BASE"
  case $(uname -m) in
  x86_64 | amd64) ARCH=amd64 ;;
  aarch64 | arm64) ARCH=arm64 ;;
  *) die "there is no build for $(uname -m), only for x86_64 and arm64" ;;
  esac
}

# The folder for the download. It goes away at the end, whatever happens.
make_work() {
  WORK=$(mktemp -d "${TMPDIR:-/tmp}/onism-install.XXXXXX") || die "can't make a folder in ${TMPDIR:-/tmp}"
  trap clean EXIT
  trap 'exit 1' HUP INT TERM
}
clean() {
  cd "$WORK" 2>/dev/null || return 0
  rm -rf ./onism ./onism.tar.gz ./SHA256SUMS
  cd / && rmdir "$WORK" 2>/dev/null || true
}

download() {
  file=onism-linux-$ARCH.tar.gz
  if [ -n "$VERSION" ]; then from=$BASE/download/$VERSION; else from=$BASE/latest/download; fi
  say "Downloading ONISM${VERSION:+ $VERSION} ($ARCH)…"
  fetch "$from/SHA256SUMS" "$WORK/SHA256SUMS" || die "couldn't download $from/SHA256SUMS"
  fetch "$from/$file" "$WORK/onism.tar.gz" || die "couldn't download $from/$file"
  want=$(awk -v f="$file" '$2 == f || $2 == "*" f { print $1; exit }' "$WORK/SHA256SUMS")
  got=$(sha256sum <"$WORK/onism.tar.gz") || die "sha256sum is missing"
  got=${got%% *}
  if [ -z "$want" ] || [ "$want" != "$got" ]; then
    die "the checksum of $file is wrong: nothing was installed. Try again later"
  fi
  if [ -n "$VERSION" ] && [ "$(head -n 1 "$WORK/SHA256SUMS")" != "# onism $VERSION" ]; then
    die "the download isn't $VERSION: nothing was installed"
  fi
  (cd "$WORK" && tar -xzf onism.tar.gz) || die "couldn't unpack the download"
  # Here and not after the copying: the program must run on this computer.
  NEW=$("$WORK/onism/onism" version) || die "the program doesn't run on this computer: nothing was installed"
}

# put FILE MODE TARGET: in one step, also while the old one is running.
put() {
  cp "$1" "$3.new"
  chmod "$2" "$3.new"
  mv -f "$3.new" "$3"
}

# The short name `vault` is ONISM's, unless another program has it here.
vault_is_ours() {
  [ ! -e "$BIN/vault" ] && [ ! -L "$BIN/vault" ] && return 0
  case $(readlink "$BIN/vault" 2>/dev/null) in onism | */onism) return 0 ;; esac
  return 1
}

install_program() {
  mkdir -p "$BIN" "$DOC"
  if [ -f "$BIN/onism" ]; then
    cp -p "$BIN/onism" "$BIN/onism.old.new" && mv -f "$BIN/onism.old.new" "$BIN/onism.old"
  fi
  put "$WORK/onism/onism" 755 "$BIN/onism"
  if vault_is_ours; then
    ln -sf onism "$BIN/vault"
  else
    warn "$BIN/vault is another program, so it stays. Use the command onism."
  fi
  for f in LICENSE THIRD_PARTY.md; do
    if [ -f "$WORK/onism/$f" ]; then put "$WORK/onism/$f" 644 "$DOC/$f"; fi
  done
}

install_omarchy() {
  # Without --omarchy, scripts that are here already are still renewed.
  if [ "$OMARCHY" = 0 ] && [ ! -f "$BIN/vault-menu" ]; then return 0; fi
  for f in vault-menu vault-capture vault-log vault-unlock vault-app vault-ocr; do
    put "$WORK/onism/omarchy/$f" 755 "$BIN/$f"
  done
  put "$WORK/onism/omarchy/vault-lib.sh" 644 "$BIN/vault-lib.sh"
  mkdir -p "$DOC/omarchy"
  cp -R "$WORK/onism/omarchy/." "$DOC/omarchy/"
  if ! vault_is_ours; then warn "the Omarchy scripts need the command vault to be ONISM"; fi
}

install_services() {
  if [ "$SERVICES" = 0 ]; then return 0; fi
  if ! user_systemd; then
    warn "there is no systemd for your user here, so nothing starts by itself."
    warn "Start ONISM with: onism serve --open    Sync now and then with: onism sync"
    return 0
  fi
  mkdir -p "$UNITS"
  # An update keeps what you switched off: only units that are new get enabled.
  new=
  for f in $TIMERS $SERVICE; do
    [ -f "$UNITS/$f" ] || new="$new $f"
  done
  for f in $TIMERS; do
    put "$WORK/onism/systemd/${f%.timer}.service" 644 "$UNITS/${f%.timer}.service"
    put "$WORK/onism/systemd/$f" 644 "$UNITS/$f"
  done
  put "$WORK/onism/systemd/$SERVICE" 644 "$UNITS/$SERVICE"
  systemctl --user daemon-reload || warn "systemctl --user daemon-reload failed"
  for f in $new; do
    systemctl --user enable --now "$f" >/dev/null 2>&1 || warn "couldn't start $f: systemctl --user status $f"
  done
  case $new in
  *"$SERVICE"*) ;;
  *) systemctl --user try-restart "$SERVICE" || warn "couldn't restart $SERVICE" ;;
  esac
}

check_path() {
  case ":${PATH:-}:" in
  *":$BIN:"*) return 0 ;;
  esac
  warn "$BIN isn't in your PATH, so your terminal can't find onism yet. Add it:"
  # shellcheck disable=SC2016
  case ${SHELL:-} in
  */fish) warn '  fish_add_path ~/.local/bin' ;;
  */zsh) warn '  echo '\''export PATH="$HOME/.local/bin:$PATH"'\'' >> ~/.zshrc    then open a new terminal' ;;
  *) warn '  echo '\''export PATH="$HOME/.local/bin:$PATH"'\'' >> ~/.profile    then log out and in' ;;
  esac
  ONISM=$BIN/onism
}

uninstall() {
  if user_systemd && [ -f "$UNITS/$SERVICE" ]; then
    # shellcheck disable=SC2086
    systemctl --user disable --now $TIMERS $SERVICE >/dev/null 2>&1 || warn "some services didn't stop"
  fi
  # Fixed names in the folders this script fills, nothing else.
  if [ -d "$UNITS" ]; then
    (cd "$UNITS" && rm -f vault-sync.service vault-sync.timer vault-notify.service vault-notify.timer \
      vault-backup.service vault-backup.timer vault-monitor.service vault-monitor.timer vault-serve.service \
      timers.target.wants/vault-sync.timer timers.target.wants/vault-notify.timer timers.target.wants/vault-backup.timer \
      timers.target.wants/vault-monitor.timer default.target.wants/vault-serve.service)
    if user_systemd; then systemctl --user daemon-reload || true; fi
  fi
  if [ -d "$BIN" ]; then
    if vault_is_ours; then (cd "$BIN" && rm -f vault); fi
    (cd "$BIN" && rm -f onism onism.old vault-menu vault-capture vault-log vault-unlock vault-app vault-ocr vault-lib.sh)
  fi
  if [ -d "$DOC" ]; then (cd "$DOC/.." && rm -rf ./onism); fi
  data=${VAULT_HOME:-${XDG_DATA_HOME:-$HOME/.local/share}/vault}
  say "ONISM is removed. Your data is still here:"
  say "  $data            notes and passwords (encrypted)"
  say "  $data-backups    backups"
  say "  ${VAULT_CONFIG:-${XDG_CONFIG_HOME:-$HOME/.config}/vault/config.toml}    settings"
  say "Install ONISM again and it finds them. If it was open in a terminal, close it there."
}

main() {
  SERVICES=1 OMARCHY=0 VERSION='' UNINSTALL=0
  while [ $# -gt 0 ]; do
    case $1 in
    --no-service) SERVICES=0 ;;
    --omarchy) OMARCHY=1 ;;
    --uninstall) UNINSTALL=1 ;;
    --version)
      [ $# -gt 1 ] || die "--version needs a version, like v3.0.0"
      VERSION=$2
      shift
      ;;
    --version=*) VERSION=${1#*=} ;;
    -h | --help)
      usage
      return 0
      ;;
    *)
      usage >&2
      die "unknown option: $1"
      ;;
    esac
    shift
  done
  if [ -n "$VERSION" ]; then
    VERSION=v${VERSION#v}
    printf '%s\n' "$VERSION" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$' || die "a version looks like v3.0.0"
  fi
  if [ -z "${HOME:-}" ] || [ ! -d "$HOME" ]; then die "HOME isn't set to your home folder"; fi
  BIN=$HOME/.local/bin
  UNITS=$HOME/.config/systemd/user
  DOC=$HOME/.local/share/doc/onism
  ONISM=onism
  if [ "$(id -u)" = 0 ]; then warn "running as root installs ONISM for root only. It doesn't need root."; fi

  if [ "$UNINSTALL" = 1 ]; then
    uninstall
    return 0
  fi
  check_base
  find_arch
  make_work
  download
  install_program
  install_omarchy
  install_services
  say "Installed $NEW in $BIN"
  check_path
  if [ "$OMARCHY" = 1 ]; then say "Omarchy: the key bindings to copy are in $DOC/omarchy/bindings.lua"; fi
  say ""
  say "Next:  $ONISM serve --open"
}

# In braces: cut off anywhere before the last one, this is an error and not a start.
{
  main "$@"
  exit
}
