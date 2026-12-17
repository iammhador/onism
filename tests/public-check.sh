#!/bin/bash
# Looks for things that must not be in a public repo: private keys, tokens,
# personal mail addresses, and words of your own. Prints file and line, never
# the text itself, so the log of a public build doesn't repeat a secret.
#
#   tests/public-check.sh
#   ONISM_PRIVATE_WORDS=~/private-words.txt tests/public-check.sh
#
# The word file has one word or phrase per line (# starts a comment; upper and
# lower case are the same). Names of clients, servers, people. Keep that file
# outside the repo: it is itself what it looks for.
set -uo pipefail
shopt -s lastpipe # report runs in this shell, so it can set bad
cd "$(dirname "$0")/.." || exit 2
git rev-parse --is-inside-work-tree >/dev/null 2>&1 || { echo "public-check: run it in the git repo" >&2; exit 2; }

bad=0
report() { # what, then file:line lines on stdin
  local hits
  hits=$(sort -u)
  [ -n "$hits" ] || return 0
  bad=1
  echo "$1:"
  while IFS= read -r h; do echo "  $h"; done <<<"$hits"
}
# search <git grep options...>: hits as file:line:text. It reads tracked and
# new files, not ignored ones.
search() {
  git grep --untracked -nI "$@"
  [ $? -le 1 ] || { echo "public-check: the search failed" >&2; kill -s TERM $$; }
}
where() { cut -d: -f1,2; }

# The placeholder in the form for adding a key.
search -E -e '-----BEGIN ([A-Z0-9]+ )*PRIVATE KEY( BLOCK)?-----|AGE-SECRET-KEY-1[A-Z0-9]{20}' |
  grep -vE '^internal/serve/web/servers\.js:[0-9]+:.*placeholder: "-----BEGIN OPENSSH [P]RIVATE KEY-----' |
  where | report "Private key"

tokens='(A3T[A-Z0-9]|AKIA|ASIA)[A-Z0-9]{16}'                  # AWS
tokens+='|gh[pousr]_[A-Za-z0-9]{36}|github_pat_[A-Za-z0-9_]{50}' # GitHub
tokens+='|glpat-[A-Za-z0-9_-]{20}'                            # GitLab
tokens+='|sk-(ant|proj|or)-[A-Za-z0-9_-]{20}|sk-[A-Za-z0-9]{40}' # AI services
tokens+='|xox[abeoprs]-[A-Za-z0-9-]{10}|hooks\.slack\.com/services/T[A-Z0-9]+/' # Slack
tokens+='|AIza[A-Za-z0-9_-]{35}|ya29\.[A-Za-z0-9_-]{20}'      # Google
tokens+='|(sk|rk)_live_[A-Za-z0-9]{20}|npm_[A-Za-z0-9]{36}|dop_v1_[a-f0-9]{64}' # Stripe, npm, DigitalOcean
tokens+='|[0-9]{8,10}:AA[A-Za-z0-9_-]{33}'                    # Telegram bots
tokens+='|eyJ[A-Za-z0-9_-]{15,}\.eyJ[A-Za-z0-9_-]{15,}\.[A-Za-z0-9_-]{20}' # JWT
search -E -e "$tokens" | where | report "Looks like a token"

# Addresses at mail services for people. These made-up ones are fine.
allow='(^|[^A-Za-z0-9._%+-])(you|sam|name|someone)@gmail\.com$'
search -oiE -e '[A-Z0-9._%+-]+@(gmail|googlemail|outlook|hotmail|live|msn|yahoo|ymail|icloud|me|mac|aol|proton|protonmail|pm|gmx|fastmail|zoho|yandex|mail)\.(com|me|net|de|co\.[a-z]{2}|ru)' |
  grep -viE "$allow" | where | report "Personal mail address"

if [ -n "${ONISM_PRIVATE_WORDS:-}" ]; then
  [ -r "$ONISM_PRIVATE_WORDS" ] || { echo "public-check: can't read $ONISM_PRIVATE_WORDS" >&2; exit 2; }
  words=$(sed -e 's/\r$//' -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//' "$ONISM_PRIVATE_WORDS" | grep -v -e '^#' -e '^$')
  [ -n "$words" ] || { echo "public-check: $ONISM_PRIVATE_WORDS has no words in it" >&2; exit 2; }
  search -iF -f - <<<"$words" | where | report "Private word"
  git ls-files -co --exclude-standard | grep -iF -f <(echo "$words") | report "Private word in a file name"
fi

if [ $bad = 1 ]; then
  echo "public-check: take these out before you publish. If one is already in a commit, it is in the history too: a real key or token must be replaced." >&2
  exit 1
fi
echo "public-check: nothing found"
