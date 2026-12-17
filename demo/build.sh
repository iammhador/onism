#!/bin/sh
# Builds the online demo into dist/demo: ONISM's page, with its engine
# compiled for the browser. Any web server can host that folder, in any path.
set -eu
cd "$(dirname "$0")/.."
export LC_ALL=C
out=dist/demo
web=internal/serve/web

rm -rf dist/demo
mkdir -p "$out"
cp -r "$web"/. "$out"/
rm -f "$out/sw.js" "$out/manifest.webmanifest"
cp docs/GUIDE.md "$out/guide.md"
cp THIRD_PARTY.md "$out/third_party.md"
cp LICENSE "$out/license.txt"
cp demo/demo.js demo/demo.css demo/404.html "$out"/

root=$(go env GOROOT)
for f in "$root/lib/wasm/wasm_exec.js" "$root/misc/wasm/wasm_exec.js"; do
  if [ -f "$f" ]; then cp "$f" "$out/wasm_exec.js"; fi
done
[ -f "$out/wasm_exec.js" ] || { echo "Go's wasm_exec.js wasn't found in $root" >&2; exit 1; }

GOOS=js GOARCH=wasm go build -trimpath -ldflags "-s -w -X vault/internal/cli.Version=$(cat VERSION) -X vault/internal/cli.Build=demo" -o "$out/onism.wasm" ./cmd/demo
gzip -9n "$out/onism.wasm"
size=$(wc -c < "$out/onism.wasm.gz" | tr -d ' ')

# The page's own files sit beside it, wherever the demo is hosted.
own='icons|fonts|vendor|style\.css|look\.js|app\.js|servers\.js|screen\.js|renewals\.js|sound\.js|guide\.md|third_party\.md|license\.txt'
for f in "$out"/*.js "$out/style.css" "$out/index.html"; do
  case $f in */demo.js | */wasm_exec.js) continue ;; esac
  sed -E -e "s#import\(\"/vendor#import(\"./vendor#g" -e "s#([\"'\`(])/($own)#\1\2#g" "$f" > "$f.new"
  mv "$f.new" "$f"
done

csp="default-src 'none'; img-src 'self' data: blob:; media-src 'self' blob:; style-src 'self' 'unsafe-inline'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self'; font-src 'self'; worker-src 'self'; base-uri 'none'; form-action 'none'"
awk -v csp="$csp" -v size="$size" '
  /<link rel="manifest"/ { next }
  /<script src="look.js">/ {
    print "<link rel=\"stylesheet\" href=\"demo.css\">"
    print "<script src=\"demo.js\"></script>"
    print; next
  }
  /<script src="[a-z]+\.js" defer>/ {
    match($0, /src="[a-z]+\.js/); names = names (names ? " " : "") substr($0, RSTART + 5, RLENGTH - 5); next
  }
  /<meta charset/ {
    print
    print "<meta http-equiv=\"Content-Security-Policy\" content=\"" csp "\">"
    print "<meta name=\"description\" content=\"Try ONISM in your browser, with made-up data. Nothing to install, nothing is saved.\">"
    next
  }
  /<title>/ { print "<title>ONISM demo</title>"; next }
  /<body>/ {
    print "<body data-size=\"" size "\" data-scripts=\"@SCRIPTS@\">"
    print "<div class=\"demo-bar\"><span>Demo with made-up data<span class=\"wide\">. What you type stays in this tab.</span></span><a href=\"https://github.com/iammhador/onism\" target=\"_blank\" rel=\"noopener\">Get ONISM</a><a href=\"docs/\" target=\"_blank\" rel=\"noopener\">How to use it</a></div>"
    print "<div class=\"demo-load\" id=\"demo-load\" role=\"status\"><img src=\"icons/icon.svg\" alt=\"\" width=\"72\" height=\"72\"><p id=\"demo-text\">Loading ONISM, 5 MB</p><div class=\"demo-line\"><i id=\"demo-fill\"></i></div><noscript><p>The demo needs JavaScript.</p></noscript></div>"
    next
  }
  /<\/body>/ { print "<script src=\"wasm_exec.js\"></script>" }
  { print }
  END { print names > "/dev/stderr" }
' "$out/index.html" > "$out/index.new" 2> "$out/scripts.txt"
sed "s#@SCRIPTS@#$(cat "$out/scripts.txt")#" "$out/index.new" > "$out/index.html"
rm -f "$out/index.new" "$out/scripts.txt"
echo "dist/demo ready ($(du -sh "$out" | cut -f1)), engine $((size / 1024)) KB"
