package io.github.iammhador.vault;

/** The countdown's light levels: pure maths, tested on a computer (GlyphMathTest). */
final class GlyphMath {
    static final int MAX = 4000; // the Glyph kit's full brightness

    private GlyphMath() {}

    /**
     * Brightness per segment (index 0 = top) for share f of the time left:
     * lit from the bottom up, the top lit segment dimming as its part drains
     * (never below 300 while it still has some time, so it stays visible).
     */
    static int[] levels(float f, int segments) {
        float exact = Math.max(0f, Math.min(1f, f)) * segments;
        int full = (int) exact;
        float part = exact - full;
        int[] lv = new int[segments];
        for (int i = 0; i < segments; i++) {
            int fromBottom = segments - 1 - i;
            lv[i] = fromBottom < full ? MAX : fromBottom == full ? (part > 0 ? Math.max(300, (int) (part * MAX)) : 0) : 0;
        }
        return lv;
    }

    /** Percent for the progress zone of older phones (rounded up, 0..100). */
    static int percent(float f) {
        return (int) Math.ceil(Math.max(0f, Math.min(1f, f)) * 100);
    }
}
