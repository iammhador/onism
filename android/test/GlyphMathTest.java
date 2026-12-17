package io.github.iammhador.vault;

import java.util.Arrays;

/** Run: android/test/run.sh (plain JDK, no phone needed). */
public class GlyphMathTest {
    static int fails = 0;

    static void eq(String what, int[] got, int[] want) {
        boolean ok = Arrays.equals(got, want);
        System.out.println((ok ? "ok   " : "FAIL ") + what + " " + Arrays.toString(got));
        if (!ok) fails++;
    }

    static void is(String what, boolean ok) {
        System.out.println((ok ? "ok   " : "FAIL ") + what);
        if (!ok) fails++;
    }

    public static void main(String[] a) {
        int M = GlyphMath.MAX;
        // Phone (4a): 6 segments, index 0 = top (A1), 5 = bottom (A6).
        eq("10 min left: all lit", GlyphMath.levels(1f, 6), new int[]{M, M, M, M, M, M});
        eq("5 min left: bottom half lit", GlyphMath.levels(0.5f, 6), new int[]{0, 0, 0, M, M, M});
        eq("0 left: all off", GlyphMath.levels(0f, 6), new int[]{0, 0, 0, 0, 0, 0});
        int[] q = GlyphMath.levels(0.25f, 6); // 1.5 segments
        is("2.5 min: bottom full, next half bright, rest off", q[5] == M && q[4] == M / 2 && q[3] == 0 && q[0] == 0);
        int[] tiny = GlyphMath.levels(0.001f, 6);
        is("a few seconds left: bottom still visible (>=300)", tiny[5] >= 300 && tiny[4] == 0);
        eq("over 10 min clamps to full", GlyphMath.levels(3f, 6), new int[]{M, M, M, M, M, M});
        eq("negative clamps to off", GlyphMath.levels(-1f, 6), new int[]{0, 0, 0, 0, 0, 0});
        // Never brighter as time passes (no flicker up).
        boolean mono = true;
        int prev = Integer.MAX_VALUE;
        for (int s = 600; s >= 0; s--) {
            int sum = 0;
            for (int v : GlyphMath.levels(s / 600f, 6)) sum += v;
            if (sum > prev) mono = false;
            prev = sum;
        }
        is("light only goes down second by second over 10 minutes", mono);
        eq("Phone (4b): 4 segments, 3/4 left", GlyphMath.levels(0.75f, 4), new int[]{0, M, M, M});
        is("progress zone: 100% at start, 1% at the end, 0 at 0", GlyphMath.percent(1f) == 100 && GlyphMath.percent(0.004f) == 1 && GlyphMath.percent(0f) == 0);
        System.out.println(fails == 0 ? "\nALL PASSED" : "\n" + fails + " FAILED");
        System.exit(fails == 0 ? 0 : 1);
    }
}
