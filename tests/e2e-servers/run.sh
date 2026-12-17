#!/bin/sh
# End-to-end test of the Servers (SSH) feature against a throwaway sshd on
# 127.0.0.1:2222 whose sessions get a fake HOME (your real ~/.ssh, ~/.claude
# and tmux are never touched) and a throwaway vault served on 127.0.0.1:8899.
#
#   tests/e2e-servers/run.sh                # build, set up, run the test
#   tests/e2e-servers/run.sh --setup-only   # leave sshd + vault running (for the browser)
#
# Needs: sshd (not running as a service is fine), ssh-keygen, tmux, git, node 22+.
set -e
# Inside tmux (claude-in-tmux runs Claude there), tmux follows $TMUX and
# ignores TMUX_TMPDIR: kill-server below would end your real tmux server and
# every Claude session in it. Forget it, so all tmux here is the throwaway one.
unset TMUX TMUX_PANE
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
W=${E2E_DIR:-${TMPDIR:-/tmp}/onism-e2e}
E=$W/run
mkdir -p "$W"
( cd "$ROOT" && go build -o "$W/vault" ./cmd/vault )
# Stop what an earlier run left.
[ -f "$E/sshd/pid" ] && { pkill -P "$(cat "$E/sshd/pid")" 2>/dev/null || true; kill "$(cat "$E/sshd/pid")" 2>/dev/null || true; }
pkill -f "^$W/vault serve --port 8899" 2>/dev/null || true
TMUX_TMPDIR=$E/tmux tmux kill-server 2>/dev/null || true
sleep 0.5
rm -rf "$E"; mkdir -p "$E/home" "$E/cfg" "$E/sshd" "$E/fh/.ssh" "$E/tmux"; chmod 700 "$E/fh/.ssh" "$E/tmux"
export VAULT_HOME=$E/home VAULT_CONFIG=$E/cfg/config.toml
printf 'correct horse battery staple 42\ncorrect horse battery staple 42\n' > "$E/pw"
"$W/vault" --pass-fd 3 init 3<"$E/pw" >/dev/null 2>&1 || { echo "vault init failed"; exit 1; }
ssh-keygen -q -t ed25519 -N '' -f "$E/sshd/host_ed25519" -C e2e-host
ssh-keygen -q -t ed25519 -N '' -f "$E/client_ed25519" -C e2e-client
cp "$E/client_ed25519.pub" "$E/sshd/authorized_keys"
# Never the real shutdown or desktop notifications: fakes first on the test
# sessions' PATH (SetEnv below). shutdown records its arguments, and refuses
# like logind over SSH while $HOME/shutdown-deny exists.
mkdir -p "$E/fh/bin"
cat > "$E/fh/bin/shutdown" <<'EOS'
#!/bin/sh
echo "$*" >> "$HOME/shutdown-calls"
[ -f "$HOME/shutdown-deny" ] && { echo "Call to ScheduleShutdown failed: Interactive authentication required."; exit 1; }
echo "Shutdown scheduled"
EOS
printf '#!/bin/sh\necho "$*" >> "$HOME/notify-calls"\n' > "$E/fh/bin/notify-send"
# A pretend desktop for the screen test, in its own runtime folder: while
# $HOME/fake-desktop exists, ps says Hyprland runs. The pretend wayvnc (moved
# into place by the test) is an Xvnc on the socket ONISM asks for. Your own
# desktop is never looked at.
mkdir -p "$E/xdg"; chmod 700 "$E/xdg"
cat > "$E/fh/bin/ps" <<'EOS'
#!/bin/sh
[ "$1" = "-u" ] && [ -f "$HOME/fake-desktop" ] && { cat "$HOME/fake-desktop"; exit 0; }
exec /usr/bin/ps "$@"
EOS
cat > "$E/fh/wayvnc.later" <<'EOS'
#!/bin/sh
[ "$1" = "--help" ] && { echo "Usage: wayvnc [options] [address...]"; exit 0; }
echo "$WAYLAND_DISPLAY $*" >> "$HOME/wayvnc-calls"
for a; do case $a in unix:*) s=${a#unix:} ;; esac; done
exec Xvnc :97 -rfbunixpath "$s" -rfbport -1 -SecurityTypes None -geometry 1280x720
EOS
printf '#!/bin/sh\necho "$*" >> "$HOME/wayvncctl-calls"\n' > "$E/fh/bin/wayvncctl"
# A pretend recorder: a 440 Hz tone in real time, never this computer's sound.
cat > "$E/fh/bin/parec" <<'EOS'
#!/bin/sh
echo "$$ $*" >> "$HOME/parec-calls"
[ -f "$HOME/parec-fails" ] && { echo "Connection failure: Connection refused" >&2; exit 1; }
exec ffmpeg -hide_banner -loglevel quiet -re -f lavfi -i "sine=frequency=440:sample_rate=48000" -af volume=4 -ac 2 -f s16le -flush_packets 1 -
EOS
chmod 755 "$E/fh/bin/"* "$E/fh/wayvnc.later"
SFTP=$(ls /usr/lib/ssh/sftp-server /usr/libexec/sftp-server /usr/lib/openssh/sftp-server 2>/dev/null | head -1)
cat > "$E/sshd/sshd_config" <<EOC
Port 2222
ListenAddress 127.0.0.1
HostKey $E/sshd/host_ed25519
PidFile $E/sshd/pid
AuthorizedKeysFile $E/sshd/authorized_keys $E/fh/.ssh/authorized_keys
PasswordAuthentication no
KbdInteractiveAuthentication no
UsePAM no
StrictModes no
AllowTcpForwarding yes
SetEnv HOME=$E/fh TMUX_TMPDIR=$E/tmux XDG_RUNTIME_DIR=$E/xdg PATH=$E/fh/bin:/usr/local/bin:/usr/bin:/bin
Subsystem sftp $SFTP
EOC
"$(command -v sshd || echo /usr/bin/sshd)" -f "$E/sshd/sshd_config" -E "$E/sshd/log"
ssh-keyscan -p 2222 127.0.0.1 2>/dev/null | sed 's/^127.0.0.1/[127.0.0.1]:2222/' > "$E/sshd/kh"
# An SSH config and keys in the fake home, for the import test (the serve
# process gets the fake HOME too, so it never reads your real ~/.ssh).
ssh-keygen -q -t ed25519 -N '' -f "$E/fh/.ssh/id_local" -C e2e-local
ssh-keygen -q -t ed25519 -N 'a passphrase' -f "$E/fh/.ssh/id_locked" -C e2e-locked
cat > "$E/fh/.ssh/config" <<EOC
Host *
  User e2euser
Host localbox
  HostName 198.51.100.21
  IdentityFile ~/.ssh/id_local
Host lockedbox
  HostName 198.51.100.22
  IdentityFile ~/.ssh/id_locked
  ProxyJump localbox
EOC
( cd "$E" && HOME="$E/fh" setsid "$W/vault" serve --port 8899 </dev/null > "$E/serve.log" 2>&1 & )
sleep 1.2
cat "$VAULT_HOME/serve.token" > "$E/tok" # it is printed only to a terminal
if [ "$1" = "--setup-only" ]; then echo "ready: $E (vault on http://127.0.0.1:8899, token in $E/tok)"; exit 0; fi
rm -f /tmp/pwn
node "$ROOT/tests/e2e-servers/e2e.mjs" "$E"
