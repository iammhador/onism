#!/bin/bash
# Builds dist/onism.apk: the vault engine (Go, android/arm64) + the Java shell,
# with only the Android SDK's own tools (aapt2, javac, d8, zipalign,
# apksigner). No Gradle.
#
# Needs: Go, a JDK (17 or newer), zip, and the Android SDK at $ANDROID_HOME
# (default ~/Android/Sdk) with platforms/android-36 and build-tools 37.0.0.
# Signing key: ~/.local/share/vault-android/release.jks, created on first
# build. Keep it: Android only installs updates signed with the same key.
#
# GLYPH_JAR=/path/to/classes.jar adds the Glyph lights of Nothing phones,
# with the library from Nothing's own kit. All of this is in android/README.md.
set -euo pipefail
GLYPH_JAR=${GLYPH_JAR:-}
# A path given from the caller's folder still works after the cd below.
[[ -z $GLYPH_JAR || $GLYPH_JAR == /* ]] || GLYPH_JAR=$PWD/$GLYPH_JAR
cd "$(dirname "$0")"
ROOT=$(cd .. && pwd)
SDK=${ANDROID_HOME:-$HOME/Android/Sdk}
BUILD_TOOLS=${BUILD_TOOLS:-37.0.0}
PLATFORM=${PLATFORM:-android-36}
BT=$SDK/build-tools/$BUILD_TOOLS
JAR=$SDK/platforms/$PLATFORM/android.jar
OUT=$ROOT/build/android
KEYDIR=$HOME/.local/share/vault-android
# The version people see (Settings, the phone's app info): the number in VERSION.
VERSION_NAME=$(cat "$ROOT/VERSION" 2>/dev/null || echo dev)
BUILD_ID=$(cd "$ROOT" && git describe --always --dirty 2>/dev/null || echo dev)
# Minutes since 2026-01-01, above the earlier yymmddHH codes so updates install.
VERSION_CODE=$(( 30000000 + ($(date +%s) - 1767225600) / 60 ))
# DEBUG=1 makes a debuggable build (for testing on an emulator only).
# ABI=x86_64 builds a copy for the emulator (dist/onism-x86_64.apk).
ABI=${ABI:-arm64-v8a}
# Only DEBUG=1 (not DEBUG=0 or any other value left in the shell) makes it
# debuggable, and a debuggable build never takes the release file's name.
DBG=""
[[ ${DEBUG:-} == 1 ]] && DBG=--debug-mode
case $ABI in
  arm64-v8a) GOARCH=arm64; APK=onism.apk ;;
  x86_64) GOARCH=amd64; APK=onism-x86_64.apk ;;
  *) echo "ABI must be arm64-v8a or x86_64" >&2; exit 1 ;;
esac

# ---- is everything here? Says all that is missing at once. ----
MISSING=0
need() { MISSING=1; echo "missing: $1" >&2; echo "    $2" >&2; }

GO_MIN=$(awk '$1 == "go" { print $2 }' "$ROOT/go.mod")
if ! command -v go >/dev/null; then
  need "Go" "install Go $GO_MIN or newer: https://go.dev/dl/"
elif ! (cd "$ROOT" && go list -m) >/dev/null 2>&1; then
  need "Go $GO_MIN or newer" "'go list -m' fails here with $(cd / && go version 2>/dev/null || echo "this Go"). Update it: https://go.dev/dl/"
fi

JDK=$(javac -version 2>&1 | sed -n 's/^javac \([0-9][0-9]*\).*/\1/p' || true)
if [[ -z $JDK ]]; then
  need "a JDK (javac)" "install a JDK 17 or newer, not only a JRE: your package manager, or https://adoptium.net"
elif (( JDK < 17 )); then
  need "JDK 17 or newer" "javac here is version $JDK"
else
  for t in java keytool; do
    command -v $t >/dev/null || need "$t" "it comes with the JDK: put the JDK's bin folder in PATH"
  done
fi
command -v zip >/dev/null || need "zip" "install it with your package manager"

if [[ ! -d $SDK ]]; then
  need "the Android SDK (looked in $SDK)" "install it (android/README.md shows how), or set ANDROID_HOME to where it is"
else
  [[ -e $JAR ]] || need "Android SDK platform $PLATFORM" "sdkmanager \"platforms;$PLATFORM\""
  for t in aapt2 d8 zipalign apksigner; do
    [[ -e $BT/$t ]] || { need "Android SDK build-tools $BUILD_TOOLS ($t)" "sdkmanager \"build-tools;$BUILD_TOOLS\""; break; }
  done
  if [[ $ABI == x86_64 ]]; then
    # android/amd64 needs cgo, so the emulator build uses the NDK's clang.
    NDK=$(ls -d "$SDK"/ndk/* 2>/dev/null | sort -V | tail -1 || true)
    export CGO_ENABLED=1 CC="$NDK/toolchains/llvm/prebuilt/linux-x86_64/bin/x86_64-linux-android29-clang"
    [[ -e $CC ]] || need "an Android NDK (only the x86_64 emulator build needs it)" "sdkmanager --list shows the ndk;… versions to install"
  fi
fi
if [[ -n $GLYPH_JAR ]] && ! unzip -l "$GLYPH_JAR" 2>/dev/null | grep 'com/nothing/ketchum/GlyphManager.class' >/dev/null; then
  need "Nothing's library (GLYPH_JAR is $GLYPH_JAR)" "it must be the classes.jar from inside Nothing's .aar: see android/README.md, \"Glyph lights\""
fi
(( MISSING == 0 )) || { echo "Nothing was built. See android/README.md, \"Build it yourself\"." >&2; exit 1; }

rm -rf "$OUT" && mkdir -p "$OUT"/{gen,classes,"lib/$ABI",apk}

[[ -n $DBG && $APK == onism.apk ]] && APK=onism-debug.apk
echo "· engine (go, android/$GOARCH)"
[[ ! -f $ROOT/LICENSE ]] || cp "$ROOT/LICENSE" "$ROOT/internal/serve/web/license.txt"
[[ ! -f $ROOT/THIRD_PARTY.md ]] || cp "$ROOT/THIRD_PARTY.md" "$ROOT/internal/serve/web/third_party.md"
(cd "$ROOT" && cp docs/GUIDE.md internal/serve/web/guide.md && CGO_ENABLED=${CGO_ENABLED:-0} GOOS=android GOARCH=$GOARCH go build -trimpath -ldflags "-s -w -X vault/internal/cli.Version=$VERSION_NAME -X vault/internal/cli.Build=$BUILD_ID" -o "$OUT/lib/$ABI/libvault.so" ./cmd/vault)

# Glyph lights: the real code, Nothing's library and the manifest's two lines
# with GLYPH_JAR; a class that does nothing without it.
cp AndroidManifest.xml "$OUT/AndroidManifest.xml"
GLYPH_SRC=glyph/without-kit
if [[ -n $GLYPH_JAR ]]; then
  echo "· with Glyph lights ($GLYPH_JAR)"
  GLYPH_SRC=glyph/with-kit
  # "test" is the kit's debug key; see GlyphLights.java.
  sed -e 's|<!-- GLYPH_PERMISSION.*-->|<uses-permission android:name="com.nothing.ketchum.permission.ENABLE" />|' \
      -e 's|<!-- GLYPH_KEY.*-->|<meta-data android:name="NothingKey" android:value="test" />|' \
      AndroidManifest.xml > "$OUT/AndroidManifest.xml"
fi

echo "· resources"
"$BT/aapt2" compile --dir res -o "$OUT/res.zip"
"$BT/aapt2" link -I "$JAR" --manifest "$OUT/AndroidManifest.xml" -o "$OUT/base.apk" \
  --java "$OUT/gen" --min-sdk-version 29 --target-sdk-version 34 \
  --version-code "$VERSION_CODE" --version-name "$VERSION_NAME" $DBG "$OUT/res.zip"

echo "· java"
javac --release 17 -nowarn -Xlint:-options -cp "$JAR${GLYPH_JAR:+:$GLYPH_JAR}" -d "$OUT/classes" $(find src $GLYPH_SRC "$OUT/gen" -name '*.java')
"$BT/d8" --release --min-api 29 --lib "$JAR" --output "$OUT" $(find "$OUT/classes" -name '*.class') ${GLYPH_JAR:+"$GLYPH_JAR"}

echo "· package"
cp "$OUT/base.apk" "$OUT/apk/unsigned.apk"
(cd "$OUT" && zip -q apk/unsigned.apk classes.dex && zip -q apk/unsigned.apk "lib/$ABI/libvault.so")
"$BT/zipalign" -f -p 4 "$OUT/apk/unsigned.apk" "$OUT/apk/aligned.apk"

if [[ ! -f $KEYDIR/release.jks ]]; then
  echo "· new signing key in $KEYDIR (keep it for updates)"
  mkdir -p "$KEYDIR" && chmod 700 "$KEYDIR"
  head -c 24 /dev/urandom | base64 | tr -d '/+=' > "$KEYDIR/pass" && chmod 600 "$KEYDIR/pass"
  keytool -genkeypair -keystore "$KEYDIR/release.jks" -alias vault -keyalg RSA -keysize 3072 -validity 10000 \
    -dname "CN=vault" -storepass:file "$KEYDIR/pass" -keypass:file "$KEYDIR/pass" >"$OUT/keytool.log" 2>&1 || { cat "$OUT/keytool.log" >&2; echo "keytool could not make the signing key" >&2; exit 1; }
  chmod 600 "$KEYDIR/release.jks"
fi
mkdir -p "$ROOT/dist"
VAULT_KS_PASS=$(cat "$KEYDIR/pass") "$BT/apksigner" sign --ks "$KEYDIR/release.jks" --ks-key-alias vault \
  --ks-pass env:VAULT_KS_PASS --key-pass env:VAULT_KS_PASS \
  --out "$ROOT/dist/$APK" "$OUT/apk/aligned.apk"
"$BT/apksigner" verify "$ROOT/dist/$APK" 2>&1 | grep -v '^WARNING' || true
echo "dist/$APK ready ($(du -h "$ROOT/dist/$APK" | cut -f1), version $VERSION_NAME, build $BUILD_ID / $VERSION_CODE)"
