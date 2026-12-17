package io.github.iammhador.vault;

import android.app.PendingIntent;
import android.appwidget.AppWidgetManager;
import android.appwidget.AppWidgetProvider;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.widget.RemoteViews;

import org.json.JSONArray;
import org.json.JSONObject;

import java.time.Instant;
import java.time.LocalDate;
import java.time.ZoneId;
import java.time.ZonedDateTime;
import java.time.format.DateTimeFormatter;

/**
 * Home-screen widget: the next meeting or reminder (from the agenda, which
 * can be read while the vault is locked) and buttons to add a note, add a
 * reminder or open TODAY.
 */
public class VaultWidget extends AppWidgetProvider {

    @Override
    public void onUpdate(Context c, AppWidgetManager m, int[] ids) {
        final PendingResult res = goAsync();
        final Context app = c.getApplicationContext();
        new Thread(() -> {
            try { render(app, Reminders.agenda(app)); } finally { res.finish(); }
        }).start();
    }

    /** Redraws every widget from agenda items (sorted by due). */
    static void render(Context c, JSONArray items) {
        AppWidgetManager m = AppWidgetManager.getInstance(c);
        int[] ids = m.getAppWidgetIds(new ComponentName(c, VaultWidget.class));
        if (ids == null || ids.length == 0) return;
        RemoteViews v = new RemoteViews(c.getPackageName(), R.layout.widget);
        JSONObject next = null;
        long now = System.currentTimeMillis();
        for (int i = 0; items != null && i < items.length(); i++) {
            JSONObject it = items.optJSONObject(i);
            if (it == null) continue;
            long t = Reminders.dueMs(it);
            boolean meeting = "meeting".equals(it.optString("type"));
            // Overdue reminders still count; a meeting is "next" until an hour after it starts.
            if (t < 0 || (meeting && t + 3600_000L < now)) continue;
            next = it;
            break;
        }
        if (next == null) {
            v.setTextViewText(R.id.w_label, "ONISM");
            v.setTextViewText(R.id.w_when, "");
            v.setTextViewText(R.id.w_title, "Nothing coming up");
        } else {
            boolean meeting = "meeting".equals(next.optString("type"));
            long t = Reminders.dueMs(next);
            v.setTextViewText(R.id.w_label, meeting ? "NEXT MEETING" : (t < now ? "OVERDUE" : "NEXT REMINDER"));
            v.setTextViewText(R.id.w_when, whenLabel(t));
            v.setTextViewText(R.id.w_title, next.optString("title") + "  ·  @" + shortPlace(next.optString("where")));
        }
        v.setOnClickPendingIntent(R.id.w_note, open(c, "vault://view/add?type=note", 11));
        v.setOnClickPendingIntent(R.id.w_remind, open(c, "vault://view/add?type=reminder", 12));
        v.setOnClickPendingIntent(R.id.w_open, open(c, "vault://view/today", 13));
        v.setOnClickPendingIntent(R.id.w_title, open(c, "vault://view/today", 14));
        m.updateAppWidget(ids, v);
    }

    private static String shortPlace(String w) {
        int i = w.lastIndexOf('/');
        return i >= 0 ? w.substring(i + 1) : w;
    }

    private static String whenLabel(long t) {
        ZonedDateTime d = Instant.ofEpochMilli(t).atZone(ZoneId.systemDefault());
        LocalDate today = LocalDate.now();
        String hm = d.format(DateTimeFormatter.ofPattern("h:mm a", java.util.Locale.US));
        if (d.toLocalDate().equals(today)) return hm;
        if (d.toLocalDate().equals(today.plusDays(1))) return "TMRW " + hm;
        return d.format(DateTimeFormatter.ofPattern("EEE h:mm a", java.util.Locale.US)).toUpperCase();
    }

    private static PendingIntent open(Context c, String uri, int code) {
        Intent i = new Intent(Intent.ACTION_VIEW, Uri.parse(uri), c, AppActivity.class)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_SINGLE_TOP);
        return PendingIntent.getActivity(c, code, i, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
    }
}
