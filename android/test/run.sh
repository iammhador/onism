#!/bin/bash
# Pure-Java tests for the Android shell (no phone or emulator needed).
set -euo pipefail
cd "$(dirname "$0")/.."
out=$(mktemp -d)
javac -d "$out" glyph/with-kit/io/github/iammhador/vault/GlyphMath.java test/GlyphMathTest.java
java -cp "$out" io.github.iammhador.vault.GlyphMathTest
rm -rf "$out"
