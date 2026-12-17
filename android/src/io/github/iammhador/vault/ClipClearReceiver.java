package io.github.iammhador.vault;

import android.app.AlarmManager;
import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.ClipDescription;
import android.content.ClipboardManager;
import android.content.Context;
import android.content.Intent;
import android.os.Build;
import android.os.SystemClock;

/**
 * Clears a copied password when its time is up, even if Android has closed
 * ONISM by then (the in-app timer dies with the app; this alarm doesn't).
 * Only our own copy is cleared; when Android won't say what the clipboard
 * holds (an app in the background), it is cleared anyway. A newer copy from
 * ONISM replaces the alarm (same request code), so its full time counts.
 */
public class ClipClearReceiver extends BroadcastReceiver {
    static final String LABEL = "vault";

    /** Called right after a copy. */
    static void schedule(Context c, int secs) {
        Context app = c.getApplicationContext();
        AlarmManager am = app.getSystemService(AlarmManager.class);
        if (am == null) return;
        long t = SystemClock.elapsedRealtime() + secs * 1000L;
        try {
            if (Build.VERSION.SDK_INT < 31 || am.canScheduleExactAlarms()) am.setExactAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME_WAKEUP, t, pending(app));
            else am.setAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME_WAKEUP, t, pending(app));
        } catch (Exception ignored) {
            // no alarm: the in-app timer still clears it while ONISM runs
        }
    }

    /** The in-app timer cleared it: the alarm isn't needed. */
    static void cancel(Context c) {
        AlarmManager am = c.getApplicationContext().getSystemService(AlarmManager.class);
        if (am != null) am.cancel(pending(c.getApplicationContext()));
    }

    private static PendingIntent pending(Context app) {
        return PendingIntent.getBroadcast(app, 7101, new Intent(app, ClipClearReceiver.class),
                PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
    }

    @Override
    public void onReceive(Context c, Intent i) {
        clear(c.getApplicationContext());
    }

    /** Clears the clipboard if it still holds ONISM's copy. */
    static void clear(Context app) {
        try {
            ClipboardManager cm = app.getSystemService(ClipboardManager.class);
            if (cm == null) return;
            ClipDescription d = cm.getPrimaryClipDescription();
            boolean ours;
            if (d != null) {
                CharSequence l = d.getLabel();
                ours = l != null && LABEL.contentEquals(l);
            } else {
                // Android hides the clipboard from apps in the background:
                // better a cleared clipboard than a password left on it.
                ours = true;
            }
            if (ours) cm.clearPrimaryClip();
        } catch (Exception ignored) {
        }
    }
}
