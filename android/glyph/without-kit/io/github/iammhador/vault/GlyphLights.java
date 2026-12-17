package io.github.iammhador.vault;

import android.content.Context;

/**
 * Stands in for the Glyph lights in a normal build, which has no Nothing code
 * in it: not supported, so Settings doesn't show them, and nothing happens.
 * The real one is in glyph/with-kit (see "Glyph lights" in android/README.md);
 * both must have the methods below.
 */
final class GlyphLights {
    private GlyphLights() {}

    static boolean supported() { return false; }

    static boolean enabled(Context c) { return false; }

    static void setEnabled(Context c, boolean on) {}

    static boolean countdownOn(Context c) { return false; }

    static void setCountdown(Context c, boolean on) {}

    static void blink(Context c) {}

    static void resume(Context c) {}

    static void pause() {}
}
