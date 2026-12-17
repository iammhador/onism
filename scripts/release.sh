#!/bin/bash
# Builds everything a release needs into dist/release, and signs it. It never
# uploads: at the end it prints the commands that do.
#
#   scripts/release.sh           a real release, of the version in VERSION
#   scripts/release.sh --test    to try it: goes to dist/release-test, takes a
#                                changed tree and a missing LICENSE, and
#                                needs a throwaway key in ONISM_RELEASE_KEY.
#                                SKIP_APK=1 leaves the phone app out.
#
# Needs: Go, git, GNU tar, and for the phone app what android/build.sh needs.
set -euo pipefail
cd "$(dirname "$0")/.."

die() { echo "release.sh: $*" >&2; exit 1; }

TEST=0 OUT=dist/release
case ${1:-} in
  "") ;;
  --test) TEST=1 OUT=dist/release-test ;;
  *) die "usage: scripts/release.sh [--test]" ;;
esac

VERSION=$(cat VERSION)
[[ $VERSION =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "VERSION must be like 3.0.0, not '$VERSION'"
TAG=v$VERSION
KEY=${ONISM_RELEASE_KEY:-$HOME/.local/share/onism-release/key}
[[ -f $KEY ]] || die "no release key in $KEY (make it once: go run ./cmd/onism-release keygen)"
PUB=$(go run ./cmd/onism-release pubkey --key "$KEY")
XFLAGS=""

if [[ $TEST == 1 ]]; then
  [[ -n ${ONISM_RELEASE_KEY:-} ]] || die "--test needs a throwaway key in ONISM_RELEASE_KEY"
  # The test build trusts the throwaway key, and can look for updates on this
  # computer (ONISM_TEST_URL).
  XFLAGS="-X vault/internal/cli.releaseKey=$PUB"
  if [[ -n ${ONISM_TEST_URL:-} ]]; then
    XFLAGS+=" -X vault/internal/cli.releaseAPI=$ONISM_TEST_URL/latest.json -X vault/internal/cli.releasePages=$ONISM_TEST_URL"
  fi
else
  [[ -z $(git status --porcelain) ]] || die "the source folder has changes that aren't committed"
  [[ -z ${SKIP_APK:-} ]] || die "a release has the phone app in it: SKIP_APK is only for --test"
  for f in LICENSE THIRD_PARTY.md; do
    [[ -f $f ]] || die "$f is missing"
  done
  # What scripts and tests run must be what people get.
  for f in docs/GUIDE.md:guide.md THIRD_PARTY.md:third_party.md LICENSE:license.txt; do
    cmp -s "${f%:*}" "internal/serve/web/${f#*:}" || die "internal/serve/web/${f#*:} is old: run make build and commit it"
  done
  grep -qF "const PublicKey = \"$PUB\"" internal/release/release.go ||
    die "PublicKey in internal/release/release.go isn't the public key of $KEY ($PUB)"
  [[ -f $HOME/.local/share/vault-android/release.jks ]] ||
    die "the Android signing key isn't here: with a new one, no phone could update"
  if git rev-parse -q --verify "refs/tags/$TAG" >/dev/null && [[ $(git rev-parse "$TAG^{commit}") != $(git rev-parse HEAD) ]]; then
    die "$TAG is already another commit: raise the number in VERSION"
  fi
fi

if [[ $TEST == 1 ]]; then rm -rf dist/release-test; else rm -rf dist/release; fi
mkdir -p "$OUT"
BUILD=$(git describe --always --dirty)
WHEN=$(git log -1 --format=%ct)

for arch in amd64 arm64; do
  echo "· onism-linux-$arch"
  dir=$OUT/$arch/onism
  mkdir -p "$dir"
  # No SrcDir: that is how ONISM knows it was downloaded.
  CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath \
    -ldflags "-s -w -X vault/internal/cli.Version=$VERSION -X vault/internal/cli.Build=$BUILD $XFLAGS" -o "$dir/onism" ./cmd/vault
  cp -r integrations/systemd integrations/omarchy "$dir/"
  for f in LICENSE THIRD_PARTY.md; do
    if [[ -f $f ]]; then cp "$f" "$dir/"; fi
  done
  tar -C "$OUT/$arch" --sort=name --owner=0 --group=0 --numeric-owner --mtime="@$WHEN" --mode=u=rwX,go=rX -cf - onism |
    gzip -9n > "$OUT/onism-linux-$arch.tar.gz"
done
(cd "$OUT" && rm -rf ./amd64 ./arm64)

if [[ -z ${SKIP_APK:-} ]]; then
  echo "· phone app"
  env -u DEBUG -u ABI android/build.sh
  cp dist/onism.apk "$OUT/onism.apk"
fi
cp install.sh "$OUT/install.sh"

# The first line says which version this is; ONISM checks it (internal/release).
(cd "$OUT" && { echo "# onism $TAG"; sha256sum -- *.tar.gz *.apk install.sh 2>/dev/null || true; } > SHA256SUMS)
WANT=4
if [[ -n ${SKIP_APK:-} ]]; then WANT=3; fi
[[ $(grep -c '^[0-9a-f]\{64\}  ' "$OUT/SHA256SUMS") == "$WANT" ]] || die "a file is missing in $OUT"
go run ./cmd/onism-release sign "$OUT/SHA256SUMS" --key "$KEY" --pub "$PUB"
go run ./cmd/onism-release verify "$OUT/SHA256SUMS" --pub "$PUB"

echo
echo "$OUT has ONISM $VERSION:"
ls -l "$OUT"
if [[ $TEST == 0 ]]; then
  echo
  echo "Nothing is uploaded. Try it, then:"
  echo "  git tag $TAG && git push origin $TAG"
  echo "  gh release create $TAG $OUT/* --title 'ONISM $VERSION' --verify-tag"
fi
