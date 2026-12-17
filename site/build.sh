#!/bin/sh
# Builds the whole website into dist/site: the product page, the demo (/demo)
# and the documentation (/docs). It stops when the product page points to a
# file or a heading that doesn't exist.
set -eu
cd "$(dirname "$0")/.."
export LC_ALL=C
out=dist/site

rm -rf dist/site
mkdir -p "$out/img" "$out/icons" "$out/fonts"
demo/build.sh
cp -r dist/demo "$out/demo"
make -s docs

cp site/index.html site/404.html site/site.css site/site.js "$out"/
cp internal/serve/web/icons/icon.svg "$out/icons/"
cp internal/serve/web/fonts/Figtree.woff2 internal/serve/web/fonts/OFL.txt "$out/fonts/"
cp site/img/* docs/images/social.png "$out/img/"
for f in $(grep -oE '"img/[a-z0-9-]+\.webp"' site/index.html | tr -d '"' | sort -u); do
  [ -f "$out/$f" ] || cp "docs/manual/$f" "$out/$f"
done

bad=0
for to in $(grep -oE '(href|src|srcset)="[^"]+"' "$out/index.html" | cut -d'"' -f2 | grep -vE '^https?:' | sort -u); do
  file=${to%%#*}
  case $file in '' | ./) file=index.html ;; */) file=${file}index.html ;; esac
  if [ ! -f "$out/$file" ]; then echo "site: $to doesn't exist" >&2; bad=1; continue; fi
  case $to in *'#'*) grep -q "id=\"${to#*#}\"" "$out/$file" || { echo "site: $to has no such heading" >&2; bad=1; } ;; esac
done
[ "$bad" = 0 ] || exit 1
echo "dist/site ready ($(du -sh "$out" | cut -f1))"
