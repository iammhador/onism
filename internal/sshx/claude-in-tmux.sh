#!/bin/bash
# claude-in-tmux: runs Claude Code inside its own tmux session.
# Installed by ONISM (Servers → a computer → Claude Code → Set up watcher);
# "Turn off watcher" removes it again.
#
# Why: ONISM's Claude watcher can only answer a Claude that runs in tmux
# (Reply, Allow, Deny from the phone), and a tmux session keeps running when
# the terminal window closes. The claude() function in ~/.bashrc sends every
# `claude` typed in a terminal through here.
#
# Only a chat in a terminal is wrapped. These run exactly as before: print
# mode (-p), --help and --version, subcommands (claude mcp, claude update …),
# pipes and scripts, and anything already inside tmux.
#
#   CLAUDE_NO_TMUX=1 claude …    one run without tmux
#   tmux ls                      sessions still running (their names start with claude-)
#   tmux attach -t <name>        open one again

set -u
self=$(realpath -- "${BASH_SOURCE[0]}")

# ---- inside the tmux session: put the caller's environment back, run Claude ----
if [[ ${1:-} == --inside ]]; then
  dir=${2:-}
  # What tmux set for this pane stays; the rest comes from the shell that started us.
  t_term=${TERM:-} t_tmux=${TMUX:-} t_pane=${TMUX_PANE:-}
  t_prog=${TERM_PROGRAM:-} t_ver=${TERM_PROGRAM_VERSION:-}
  args=()
  if [[ -r $dir/env && -r $dir/args ]]; then
    # shellcheck disable=SC1091
    source "$dir/env"
    mapfile -d '' -t args <"$dir/args"
    rm -f "$dir/env" "$dir/args"
  fi
  export TERM=$t_term TMUX=$t_tmux TMUX_PANE=$t_pane
  if [[ -n $t_prog ]]; then export TERM_PROGRAM=$t_prog TERM_PROGRAM_VERSION=$t_ver; else unset TERM_PROGRAM TERM_PROGRAM_VERSION; fi
  cd -- "${PWD:-$HOME}" 2>/dev/null || cd
  real=$(type -P claude) || { echo "claude-in-tmux: no claude on PATH"; sleep 3; exit 127; }
  "$real" "${args[@]}"
  code=$?
  # Hand the last lines on screen (the "resume with" line, or an error) to the
  # terminal we came from. If nobody is waiting there, the folder is gone.
  if [[ -d $dir ]]; then
    tmux capture-pane -p -t "$t_pane" 2>/dev/null |
      awk '{ l[NR] = $0 } /[^[:space:]]/ { n = NR } END { s = n - 19; if (s < 1) s = 1; for (i = s; i <= n; i++) print l[i] }' >"$dir/screen"
    echo "$code" >"$dir/code"
  fi
  exit "$code"
fi

# ---- outside: decide whether this is a chat in a terminal ----
real=$(type -P claude) || { echo "claude-in-tmux: Claude Code isn't installed (no claude on PATH)" >&2; exit 127; }
plain() { exec "$real" "$@"; }

[[ -n ${TMUX:-} || -n ${CLAUDE_NO_TMUX:-} ]] && plain "$@"
[[ -t 0 && -t 1 ]] || plain "$@"
type -P tmux >/dev/null || plain "$@"
case ${1:-} in
accept-program | agents | attach | auth | auto-mode | doctor | gateway | import | install | logs | mcp | plugin | plugins | purge | respawn | rm | setup-token | stop | kill | ultrareview | update | upgrade)
  plain "$@"
  ;;
esac
for a in "$@"; do
  case $a in
  --) break ;;
  -p | --print | -h | --help | -v | --version | --bg | --background | --tmux | --tmux=* | --cloud | --cloud=* | --desktop) plain "$@" ;;
  --*) ;;
  -*p*) plain "$@" ;; # -cp and the like
  esac
done

# ---- start the session ----
# Same naming as ONISM's own Claude sessions (sshx.TmuxName):
# claude-<folder>-<month day>-<hour minute>, lower case, at most 32 characters after "claude-".
n=$(printf '%s-%s' "$(basename -- "$PWD")" "$(date +%m%d-%H%M)" | tr '[:upper:]' '[:lower:]' |
  sed -e 's/[^a-z0-9-][^a-z0-9-]*/-/g' -e 's/^-*//' -e 's/-*$//' | cut -c1-32 | sed -e 's/-*$//')
base="claude-${n:-main}"
name=$base
n=2
while tmux has-session -t "=$name" 2>/dev/null; do
  name="$base-$n"
  n=$((n + 1))
done

umask 077
dir=$(mktemp -d "${XDG_RUNTIME_DIR:-/tmp}/claude-in-tmux.XXXXXX") || plain "$@"
trap 'rm -rf "$dir"' EXIT
declare -px >"$dir/env"
printf '%s\0' "$@" >"$dir/args"
# A chat with no arguments: an empty list, not one empty argument.
[[ $# -eq 0 ]] && : >"$dir/args"

where=()
[[ $PWD != *\; ]] && where=(-c "$PWD")
# No tmux status line (it looks like a plain terminal), and leaving this
# session never drops the terminal into another one.
tmux new-session -s "$name" "${where[@]}" "$self" --inside "$dir" \; \
  set-option status off \; set-option detach-on-destroy on

if tmux has-session -t "=$name" 2>/dev/null; then
  echo "Claude is still running in the tmux session $name."
  echo "Open it again:  tmux attach -t $name"
  exit 0
fi
[[ -s $dir/screen ]] && cat "$dir/screen"
code=0
[[ -r $dir/code ]] && read -r code <"$dir/code"
exit "${code:-0}"
