#!/bin/sh
# Lints the web page scripts for names that are used but never defined (a
# button calling a function its file doesn't have fails only when tapped).
# Needs eslint: npx eslint@10, or ESLINT=/path/to/eslint.js.
set -e
cd "$(dirname "$0")/../../internal/serve/web"
if [ -n "$ESLINT" ]; then run="node $ESLINT"; else run="npx --yes eslint@10"; fi
exec $run -c ../../../tests/web-lint/eslint.config.mjs app.js servers.js screen.js sound.js renewals.js look.js sw.js
