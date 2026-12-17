#!/bin/sh
# Tests install.sh against a pretend release on a local web server, in a
# throwaway home folder (dist/test-install) and with a pretend systemctl:
# your own ONISM and services are never touched.
#
#   tests/install/run.sh           # with sh
#   tests/install/run.sh dash      # with another shell ("busybox sh" too)
#
# Needs: python3 (the web server), curl or wget, tar.
set -eu
cd "$(dirname "$0")/../.."
SHELL_CMD=${1:-sh}
rm -rf dist/test-install
mkdir -p dist/test-install
W=$(cd dist/test-install && pwd)
BAD=0
ok() { echo "  ok   $1"; }
bad() { echo "  FAIL $1"; BAD=1; }
check() { # check TEXT COMMAND...
  text=$1
  shift
  if "$@"; then ok "$text"; else bad "$text"; fi
}
no() { ! "$@"; }
said() { grep -qF -- "$1" "$W/out"; }
called() { grep -qF -- "$1" "$W/calls"; }

# ---- the pretend releases v2.8.0 and v2.9.0 (the newest) ----
for v in 2.8.0 2.9.0; do
  d=$W/tar/$v/onism
  mkdir -p "$d" "$W/www/download/v$v"
  cp -r integrations/systemd integrations/omarchy "$d/"
  echo license >"$d/LICENSE"
  if [ $v = 2.9.0 ]; then echo third >"$d/THIRD_PARTY.md"; fi # may be missing
  printf '#!/bin/sh\necho onism %s\n' $v >"$d/onism"
  chmod 755 "$d/onism"
  for a in amd64 arm64; do tar -C "$W/tar/$v" -czf "$W/www/download/v$v/onism-linux-$a.tar.gz" onism; done
  (cd "$W/www/download/v$v" && { echo "# onism v$v"; sha256sum -- *.tar.gz; } >SHA256SUMS)
done
mkdir -p "$W/www/latest"
cp -r "$W/www/download/v2.9.0" "$W/www/latest/download"
cp -r "$W/www/download/v2.8.0" "$W/www/download/v6.6.6" # says it is v2.8.0
mkdir -p "$W/evil"
cp -r "$W/www" "$W/evil/www"
echo changed >>"$W/evil/www/latest/download/onism-linux-amd64.tar.gz"
echo changed >>"$W/evil/www/latest/download/onism-linux-arm64.tar.gz"

python3 -u -m http.server 0 --bind 127.0.0.1 --directory "$W" >"$W/server" 2>/dev/null &
SERVER=$!
trap 'kill $SERVER 2>/dev/null' EXIT
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
  if [ -s "$W/server" ]; then break; fi
  sleep 0.2
done
PORT=$(sed -n 's/.* port \([0-9]*\).*/\1/p' "$W/server" | head -n 1)
[ -n "$PORT" ] || { echo "the web server didn't start"; exit 1; }
URL=http://127.0.0.1:$PORT

# ---- a PATH with only what install.sh may need, and the pretend systemctl ----
mkdir -p "$W/tools" "$W/sysd" "$W/tmp"
for t in sh dash busybox bash env cat curl wget ssl_client awk sha256sum tar gzip mktemp uname id grep head readlink ln cp mv rm rmdir mkdir chmod; do
  p=$(command -v $t || true)
  if [ -n "$p" ]; then ln -s "$p" "$W/tools/$t"; fi
done
cat >"$W/sysd/systemctl" <<EOS
#!/bin/sh
echo "\$*" >>"$W/calls"
EOS
chmod 755 "$W/sysd/systemctl"

# go HOME PATH [options]: runs install.sh as "curl | sh" does. → $W/out, $RC
go() {
  home=$W/$1 path=$2
  shift 2
  mkdir -p "$home"
  : >"$W/calls"
  RC=0
  env -i HOME="$home" PATH="$path" TMPDIR="$W/tmp" ONISM_BASE_URL="$FROM" SHELL=/bin/bash $SHELL_CMD -s -- "$@" <install.sh >"$W/out" 2>&1 || RC=$?
}
FROM=$URL/www
PLAIN=$W/tools SYSD=$W/tools:$W/sysd

echo "a first install with systemd"
go h1 "$SYSD"
B=$W/h1/.local/bin U=$W/h1/.config/systemd/user
check "it works" [ $RC = 0 ]
check "the newest version is there" [ "$("$B/onism")" = "onism 2.9.0" ]
check "vault is a link to it" [ "$(readlink "$B/vault")" = onism ]
check "all nine units are there" [ "$(ls "$U" | wc -l)" -eq 9 ]
check "the web app service starts" called "--user enable --now vault-serve.service"
check "the timers start" called "--user enable --now vault-sync.timer"
check "no Omarchy scripts" [ ! -e "$B/vault-menu" ]
check "the licences are there" [ -f "$W/h1/.local/share/doc/onism/THIRD_PARTY.md" ]
check "it warns about PATH" said "isn't in your PATH"
check "it says what is next" said "serve --open"

echo "again, as an update"
echo mine >"$U/vault-sync.service"
go h1 "$SYSD:$B" --version 2.8.0
check "it works" [ $RC = 0 ]
check "the asked version is there" [ "$("$B/onism")" = "onism 2.8.0" ]
check "the one before is kept" [ "$("$B/onism.old")" = "onism 2.9.0" ]
check "the units are new again" grep -q ExecStart "$U/vault-sync.service"
check "nothing is switched on again" no called enable
check "the service restarts" called "--user try-restart vault-serve.service"
check "no warning about PATH" no said "isn't in your PATH"
check "the last line is the next step" [ "$(tail -n 1 "$W/out")" = "Next:  onism serve --open" ]

echo "Omarchy"
go h1 "$SYSD" --omarchy
check "the scripts are there" [ -x "$B/vault-menu" ]
check "the library isn't a program" [ -f "$B/vault-lib.sh" -a ! -x "$B/vault-lib.sh" ]
check "it says where the key bindings are" said "omarchy/bindings.lua"
echo old >"$B/vault-menu"
go h1 "$SYSD"
check "an update renews them" grep -q SUPER "$B/vault-menu"

echo "uninstall"
mkdir -p "$W/h1/.local/share/vault" "$W/h1/.local/share/doc/other"
echo secret >"$W/h1/.local/share/vault/data"
echo other >"$B/other-program"
echo unit >"$U/other.service"
go h1 "$SYSD" --uninstall
check "it works" [ $RC = 0 ]
check "only other programs are left" [ "$(ls "$B")" = other-program ]
check "only other units are left" [ "$(ls "$U")" = other.service ]
check "the services stop first" called "--user disable --now"
check "the data stays" [ "$(cat "$W/h1/.local/share/vault/data")" = secret ]
check "it says where" said "$W/h1/.local/share/vault "
check "the docs are gone" [ ! -e "$W/h1/.local/share/doc/onism" -a -d "$W/h1/.local/share/doc/other" ]
go h1 "$SYSD" --uninstall
check "a second time does no harm" [ $RC = 0 ]

echo "without systemd, and --no-service"
go h2 "$PLAIN"
check "it works" [ $RC = 0 ]
check "it says how to start by hand" said "Start ONISM with: onism serve --open"
check "no units" [ ! -e "$W/h2/.config" ]
go "h 3" "$SYSD" --no-service
check "--no-service works" [ $RC = 0 ]
check "no units, and systemctl isn't asked" [ ! -e "$W/h 3/.config" -a ! -s "$W/calls" ]
check "a home folder with a space in it" [ -x "$W/h 3/.local/bin/onism" ]

echo "another program called vault"
mkdir -p "$W/h4/.local/bin"
echo hashicorp >"$W/h4/.local/bin/vault"
go h4 "$PLAIN"
check "it stays" [ "$(cat "$W/h4/.local/bin/vault")" = hashicorp ]
go h4 "$PLAIN" --uninstall
check "also after an uninstall" [ "$(ls "$W/h4/.local/bin")" = vault ]

echo "what it refuses"
refused() { # refused TEXT WORDS: nothing is installed
  if [ $RC != 0 ] && said "$2" && [ ! -e "$W/h5/.local" ]; then ok "$1"; else bad "$1"; cat "$W/out"; fi
}
FROM=$URL/evil/www
go h5 "$SYSD"
refused "a changed download" "checksum"
FROM=$URL/www
go h5 "$SYSD" --version v6.6.6
refused "an old release under a new tag" "isn't v6.6.6"
go h5 "$SYSD" --version v1.1.1
refused "a version that isn't there" "couldn't download"
go h5 "$SYSD" --version '../evil'
refused "a version that isn't one" "looks like"
go h5 "$SYSD" --nonsense
refused "an unknown option" "unknown option"
for u in http://example.com http://127.0.0.1.example.com http://127.0.0.1:80@example.com ftp://example.com; do
  FROM=$u
  go h5 "$SYSD"
  refused "$u" "ONISM_BASE_URL"
done
FROM=$URL/www
check "no folders left in TMPDIR" [ -z "$(ls "$W/tmp")" ]

echo "a download of install.sh that breaks off"
SIZE=$(wc -c <install.sh)
CUT=0 STARTED=0
mkdir -p "$W/h6"
while [ $CUT -lt $((SIZE - 1)) ]; do # all but the last line break is the whole script
  head -c $CUT install.sh >"$W/cut.sh"
  env -i HOME="$W/h6" PATH="$SYSD" TMPDIR="$W/tmp" ONISM_BASE_URL="$FROM" $SHELL_CMD <"$W/cut.sh" >"$W/out" 2>&1 || true
  if [ -e "$W/h6/.local" ] || grep -q Downloading "$W/out"; then STARTED=$CUT; fi
  if [ $CUT -lt $((SIZE - 160)) ]; then CUT=$((CUT + 97)); else CUT=$((CUT + 1)); fi
done
check "does nothing, wherever it stops" [ $STARTED = 0 ]
go h6 "$SYSD"
check "and whole, it installs" [ -x "$W/h6/.local/bin/onism" ]

if [ $BAD = 0 ]; then echo "install.sh: all good"; else echo "install.sh: FAILED"; fi
exit $BAD
