package io.github.iammhador.vault;

import android.content.ComponentName;
import android.content.Context;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;

import com.nothing.ketchum.Common;
import com.nothing.ketchum.Glyph;
import com.nothing.ketchum.GlyphFrame;
import com.nothing.ketchum.GlyphManager;

import org.json.JSONArray;
import org.json.JSONObject;

/**
 * Glyph lights on Nothing phones (Glyph Developer Kit):
 *  - countdown: from 10 minutes before a meeting the light bar drains as the
 *    start gets closer, then blinks when it begins;
 *  - a short blink when a reminder or meeting notification arrives;
 *  - "Test lights" in Settings.
 * Nothing lets only the app on screen use the lights, so all of this runs
 * while ONISM is open (AppActivity calls resume/pause). Everything is
 * wrapped: on other phones or on any error the lights are simply unused.
 *
 * The manifest's NothingKey is "test": on a phone without Nothing's key the
 * kit needs debug mode once: adb shell settings put global nt_glyph_interface_debug_enable 1
 */
final class GlyphLights {
    private static final Handler MAIN = new Handler(Looper.getMainLooper());
    private static final int MAX = 4000;              // the kit's full brightness
    static final long WINDOW_MS = 10 * 60_000L;       // countdown starts 10 minutes before
    private static final long AGENDA_EVERY_MS = 60_000L;

    private static GlyphManager gm;
    private static boolean ready;
    private static String device;
    private static Runnable whenReady;
    private static boolean inFront;
    private static Context app;
    private static long meetingAt = -1;               // next meeting start (ms), -1 = none
    private static String meetingId = "";
    private static String blinkedFor = "";
    private static long agendaAt;
    private static String lastKey = "";
    private static boolean blinking;

    private GlyphLights() {}

    private static String detect() {
        try {
            if (Common.is25111()) return Glyph.DEVICE_25111; // Phone (4a): A1 (top) … A6 (bottom)
            if (Common.is25131()) return Glyph.DEVICE_25131; // Phone (4b)
            if (Common.is24111()) return Glyph.DEVICE_24111; // Phone (3a)
            if (Common.is23113()) return Glyph.DEVICE_23113; // Phone (2a) Plus
            if (Common.is23111()) return Glyph.DEVICE_23111; // Phone (2a)
            if (Common.is22111()) return Glyph.DEVICE_22111; // Phone (2)
            if (Common.is20111()) return Glyph.DEVICE_20111; // Phone (1)
        } catch (Throwable ignored) {
        }
        return null;
    }

    /** Light-bar segments for the countdown, or 0 for the progress zone (older phones). */
    private static int segments(String dev) {
        if (Glyph.DEVICE_25111.equals(dev)) return 6;
        if (Glyph.DEVICE_25131.equals(dev)) return 4;
        return 0;
    }

    static boolean supported() {
        return Build.VERSION.SDK_INT >= 34 && "Nothing".equalsIgnoreCase(Build.MANUFACTURER) && detect() != null;
    }

    private static boolean pref(Context c, String k) {
        return c.getSharedPreferences("glyph", Context.MODE_PRIVATE).getBoolean(k, true);
    }

    static boolean enabled(Context c) { return pref(c, "on"); }

    static boolean countdownOn(Context c) { return pref(c, "countdown"); }

    static void setEnabled(Context c, boolean on) {
        c.getSharedPreferences("glyph", Context.MODE_PRIVATE).edit().putBoolean("on", on).apply();
        MAIN.post(() -> { if (!on) release(); else if (inFront) tick(); });
    }

    static void setCountdown(Context c, boolean on) {
        c.getSharedPreferences("glyph", Context.MODE_PRIVATE).edit().putBoolean("countdown", on).apply();
        MAIN.post(() -> { lastKey = ""; if (!on && !blinking) off(); if (inFront) tick(); });
    }

    // ---- session ----------------------------------------------------------------

    /** Connects (once) and runs r when the lights are ready. */
    private static void withSession(Context c, Runnable r) {
        if (!supported() || !enabled(c)) return;
        if (ready) { r.run(); return; }
        whenReady = r;
        if (gm != null) return; // connecting
        final String dev = detect();
        if (dev == null) return;
        try {
            final GlyphManager m = GlyphManager.getInstance(c.getApplicationContext());
            gm = m;
            m.init(new GlyphManager.Callback() {
                @Override
                public void onServiceConnected(ComponentName name) {
                    MAIN.post(() -> {
                        try {
                            m.register(dev);
                            m.openSession();
                            device = dev;
                            ready = true;
                            lastKey = "";
                            Runnable w = whenReady;
                            whenReady = null;
                            if (w != null) w.run();
                        } catch (Throwable t) {
                            release();
                        }
                    });
                }

                @Override
                public void onServiceDisconnected(ComponentName name) {
                    MAIN.post(() -> { ready = false; gm = null; });
                }
            });
        } catch (Throwable t) {
            release();
        }
    }

    private static void off() {
        lastKey = "";
        try { if (ready && gm != null) gm.turnOff(); } catch (Throwable ignored) {}
    }

    private static void release() {
        GlyphManager m = gm;
        gm = null;
        ready = false;
        device = null;
        whenReady = null;
        lastKey = "";
        blinking = false;
        if (m == null) return;
        try { m.turnOff(); } catch (Throwable ignored) {}
        try { m.closeSession(); } catch (Throwable ignored) {}
        try { m.unInit(); } catch (Throwable ignored) {}
    }

    // ---- blink --------------------------------------------------------------------

    /** Three soft blinks of the whole light. */
    static void blink(Context c) {
        MAIN.post(() -> withSession(c, () -> {
            try {
                GlyphFrame.Builder b = gm.getGlyphFrameBuilder();
                if (Glyph.DEVICE_20111.equals(device)) b = b.buildChannelD();
                else if (segments(device) > 0) b = b.buildChannelA();
                else b = b.buildChannelC();
                blinking = true;
                lastKey = "blink";
                gm.animate(b.buildPeriod(700).buildCycles(3).buildInterval(250).build());
            } catch (Throwable ignored) {
            }
            MAIN.postDelayed(() -> {
                blinking = false;
                lastKey = "";
                if (!inFront) release(); else tick();
            }, 3600);
        }));
    }

    // ---- countdown ------------------------------------------------------------------

    private static final Runnable TICK = GlyphLights::tick;

    /** ONISM came on screen: start watching for the next meeting. */
    static void resume(Context c) {
        app = c.getApplicationContext();
        inFront = true;
        agendaAt = 0;
        MAIN.removeCallbacks(TICK);
        MAIN.post(TICK);
    }

    /** ONISM left the screen: lights off and released (Nothing's rule). */
    static void pause() {
        inFront = false;
        MAIN.removeCallbacks(TICK);
        MAIN.post(() -> { if (!blinking) release(); });
    }

    private static void tick() {
        MAIN.removeCallbacks(TICK);
        if (!inFront || app == null || !supported() || !enabled(app)) return;
        long now = System.currentTimeMillis();
        if (now - agendaAt > AGENDA_EVERY_MS) {
            agendaAt = now;
            final Context c = app;
            new Thread(() -> {
                JSONArray items = Reminders.agenda(c); // readable while locked
                long best = -1;
                String id = "";
                long t0 = System.currentTimeMillis();
                for (int i = 0; i < items.length(); i++) {
                    JSONObject it = items.optJSONObject(i);
                    if (it == null || !"meeting".equals(it.optString("type"))) continue;
                    long t = Reminders.dueMs(it);
                    if (t > t0 - 5_000 && (best < 0 || t < best)) { best = t; id = it.optString("id"); }
                }
                final long b = best;
                final String bid = id;
                MAIN.post(() -> { meetingAt = b; meetingId = bid; tick(); });
            }).start();
        }
        if (!blinking && countdownOn(app) && meetingAt > 0) {
            long left = meetingAt - now;
            if (left <= 0) {
                if (!meetingId.equals(blinkedFor)) {   // it's starting: blink once
                    blinkedFor = meetingId;
                    blink(app);
                }
            } else if (left <= WINDOW_MS) {
                final float f = left / (float) WINDOW_MS;
                withSession(app, () -> show(f));
            } else if (!lastKey.isEmpty()) {
                off();
            }
        } else if (!blinking && !lastKey.isEmpty()) {
            off();
        }
        MAIN.postDelayed(TICK, 2_000);
    }

    /** f = share of the 10 minutes left (1 = all). */
    private static void show(float f) {
        if (!ready || gm == null || blinking) return;
        int seg = segments(device);
        try {
            if (seg > 0) {
                int[] lv = GlyphMath.levels(f, seg);
                StringBuilder key = new StringBuilder();
                for (int v : lv) key.append(v * 16 / MAX).append(',');
                if (key.toString().equals(lastKey)) return;
                lastKey = key.toString();
                GlyphFrame.Builder b = gm.getGlyphFrameBuilder();
                boolean any = false;
                for (int i = 0; i < seg; i++) if (lv[i] > 0) { b = b.buildChannel(i, lv[i]); any = true; }
                if (any) gm.toggle(b.build()); else gm.turnOff();
            } else {
                int pct = GlyphMath.percent(f);
                String key = "p" + pct;
                if (key.equals(lastKey)) return;
                lastKey = key;
                GlyphFrame.Builder b = gm.getGlyphFrameBuilder();
                GlyphFrame frame = (Glyph.DEVICE_20111.equals(device) ? b.buildChannelD() : b.buildChannelC()).build();
                gm.displayProgress(frame, pct);
            }
        } catch (Throwable ignored) {
        }
    }
}
