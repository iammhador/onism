package io.github.iammhador.vault;

import android.app.AlarmManager;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.graphics.Color;
import android.net.Uri;

import org.json.JSONArray;
import org.json.JSONObject;

import java.time.OffsetDateTime;
import java.time.format.DateTimeFormatter;
import java.util.HashSet;
import java.util.Set;

/**
 * Reminder and meeting notifications. The engine keeps an agenda (upcoming
 * reminders and meetings of the "daily" group) that can be read while the
 * vault is locked; from it we set one alarm 10 minutes before and one at the
 * time. When an alarm fires, the agenda is read again so a reminder that was
 * done, moved or deleted in the meantime stays quiet.
 */
final class Reminders {
    static final String CHANNEL = "reminders";
    static final long LEAD_MS = 10 * 60_000L;
    private static final long HORIZON_MS = 48 * 3600_000L;
    private static final String PREFS = "alarms";

    private Reminders() {}

    static JSONArray agenda(Context c) { return list(c, "items"); }

    /** Notices to give some days before a renewal ("Spotify renews in 3 days"). */
    static JSONArray ahead(Context c) { return list(c, "ahead"); }

    private static JSONArray list(Context c, String key) {
        JSONArray a = read(c, key);
        return a == null ? new JSONArray() : a;
    }

    /** The agenda list, or null when the engine couldn't be asked: that is
     *  not "nothing is due", so alarms are kept and notices still given. */
    private static JSONArray read(Context c, String key) {
        Engine.Result r = Engine.run(c, 20, "agenda", "--json");
        if (r.code != 0) return null;
        try {
            JSONArray items = new JSONObject(r.out).optJSONArray(key);
            return items == null ? new JSONArray() : items;
        } catch (Exception e) {
            return null;
        }
    }

    static long dueMs(JSONObject it) {
        try {
            return OffsetDateTime.parse(it.getString("due")).toInstant().toEpochMilli();
        } catch (Exception e) {
            return -1;
        }
    }

    private static PendingIntent intent(Context c, String id, String due, String kind, int flags) {
        Intent i = new Intent(c, ReminderReceiver.class)
                .setAction("vault.REMIND")
                .putExtra("id", id).putExtra("due", due).putExtra("kind", kind);
        return PendingIntent.getBroadcast(c, (id + "|" + kind).hashCode(), i, flags | PendingIntent.FLAG_IMMUTABLE);
    }

    /** Sets alarms for the next 48 hours and cancels ones no longer needed. */
    static synchronized void schedule(Context c) {
        AlarmManager am = c.getSystemService(AlarmManager.class);
        if (am == null) return;
        scheduleMorning(c, am);
        JSONArray items = read(c, "items");
        if (items == null) return; // engine not answering: keep the alarms that are set
        long now = System.currentTimeMillis();
        Set<String> want = new HashSet<>();
        Set<String> kept = new HashSet<>(); // "id|kind" of every alarm set now
        for (int i = 0; i < items.length(); i++) {
            JSONObject it = items.optJSONObject(i);
            if (it == null) continue;
            String id = it.optString("id"), due = it.optString("due");
            long t = dueMs(it);
            if (id.isEmpty() || t < 0) continue;
            long[] at = {t - LEAD_MS, t};
            String[] kind = {"soon", "due"};
            for (int k = 0; k < 2; k++) {
                if (at[k] <= now || at[k] > now + HORIZON_MS) continue;
                String key = id + "|" + kind[k];
                want.add(key + "|" + due);
                kept.add(key);
                PendingIntent pi = intent(c, id, due, kind[k], PendingIntent.FLAG_UPDATE_CURRENT);
                try {
                    am.setExactAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, at[k], pi);
                } catch (SecurityException e) {
                    am.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, at[k], pi);
                }
            }
        }
        // Renewals: one notice some days before (the day itself is a reminder above).
        JSONArray early = read(c, "ahead");
        if (early == null) early = new JSONArray();
        for (int i = 0; i < early.length(); i++) {
            JSONObject it = early.optJSONObject(i);
            if (it == null) continue;
            String id = it.optString("id"), due = it.optString("due");
            long t = dueMs(it);
            if (id.isEmpty() || t <= now || t > now + HORIZON_MS) continue;
            want.add(id + "|ahead|" + due);
            kept.add(id + "|ahead");
            PendingIntent pi = intent(c, id, due, "ahead", PendingIntent.FLAG_UPDATE_CURRENT);
            try {
                am.setExactAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, t, pi);
            } catch (SecurityException e) {
                am.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, t, pi);
            }
        }
        // Cancel alarms we set before that are no longer in the agenda.
        SharedPreferences sp = c.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
        for (String old : sp.getStringSet("set", new HashSet<>())) {
            if (want.contains(old)) continue;
            String[] p = old.split("\\|", 3);
            if (p.length < 3) continue;
            // Same item and kind, new time: the alarm just set IS that one
            // (its identity is id|kind), so cancelling would undo it.
            if (kept.contains(p[0] + "|" + p[1])) continue;
            PendingIntent pi = intent(c, p[0], p[2], p[1], PendingIntent.FLAG_NO_CREATE);
            if (pi != null) am.cancel(pi);
        }
        sp.edit().putStringSet("set", want).apply();
        VaultWidget.render(c, items);
    }

    static void ensureChannel(Context c) {
        NotificationManager nm = c.getSystemService(NotificationManager.class);
        if (nm == null || nm.getNotificationChannel(CHANNEL) != null) return;
        NotificationChannel ch = new NotificationChannel(CHANNEL, c.getString(R.string.channel_reminders), NotificationManager.IMPORTANCE_HIGH);
        ch.enableLights(true);
        ch.setLightColor(Color.parseColor("#E8435F"));
        ch.enableVibration(true);
        nm.createNotificationChannel(ch);
    }

    // ---------- the morning summary (8 AM) ----------
    static final String CHANNEL_MORNING = "morning";
    static final int MORNING_HOUR = 8;

    /** One alarm at the next 8:00 AM; set again every time we schedule. */
    static void scheduleMorning(Context c, AlarmManager am) {
        java.time.ZonedDateTime now = java.time.ZonedDateTime.now();
        java.time.ZonedDateTime at = now.toLocalDate().atTime(MORNING_HOUR, 0).atZone(now.getZone());
        if (!at.isAfter(now)) at = at.plusDays(1);
        PendingIntent pi = intent(c, "morning", "daily", "morning", PendingIntent.FLAG_UPDATE_CURRENT);
        long t = at.toInstant().toEpochMilli();
        try {
            am.setExactAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, t, pi);
        } catch (SecurityException e) {
            am.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, t, pi);
        }
    }

    /** Posts the summary once a day, and nothing when there's nothing to say. */
    static void fireMorning(Context c) {
        AlarmManager am = c.getSystemService(AlarmManager.class);
        if (am != null) scheduleMorning(c, am); // tomorrow's
        String today = java.time.LocalDate.now().toString();
        SharedPreferences sp = c.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
        if (today.equals(sp.getString("morning", ""))) return;
        if (java.time.LocalTime.now().getHour() >= 14) return; // a late alarm (phone was off): too late to be useful
        Engine.Result r = Engine.run(c, 30, "summary", "--json");
        if (r.code != 0) return;
        JSONObject s;
        try { s = new JSONObject(r.out); } catch (Exception e) { return; }
        sp.edit().putString("morning", today).apply();
        if (s.optBoolean("empty", true)) return;
        NotificationManager nm = c.getSystemService(NotificationManager.class);
        if (nm == null) return;
        if (nm.getNotificationChannel(CHANNEL_MORNING) == null) {
            nm.createNotificationChannel(new NotificationChannel(CHANNEL_MORNING, c.getString(R.string.channel_morning), NotificationManager.IMPORTANCE_DEFAULT));
        }
        String body = s.optString("body");
        PendingIntent open = PendingIntent.getActivity(c, "morning|open".hashCode(),
                new Intent(c, AppActivity.class).setAction(Intent.ACTION_VIEW).setData(Uri.parse("vault://view/today"))
                        .setFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP),
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        Notification n = new Notification.Builder(c, CHANNEL_MORNING)
                .setSmallIcon(R.drawable.ic_stat)
                .setColor(Color.parseColor("#E8435F"))
                .setContentTitle(s.optString("title", "Good morning"))
                .setContentText(body.split("\n", 2)[0])
                .setStyle(new Notification.BigTextStyle().bigText(body))
                .setContentIntent(open)
                .setAutoCancel(true)
                .setVisibility(Notification.VISIBILITY_PRIVATE)
                .setPublicVersion(new Notification.Builder(c, CHANNEL_MORNING)
                        .setSmallIcon(R.drawable.ic_stat)
                        .setColor(Color.parseColor("#E8435F"))
                        .setContentTitle("Good morning")
                        .setContentText("Onism")
                        .build())
                .build();
        try { nm.notify("morning".hashCode(), n); } catch (SecurityException ignored) { /* notifications off */ }
    }

    /** Shows the notification if the item is still in the agenda at that time. */
    static void fire(Context c, String id, String due, String kind) {
        if ("morning".equals(kind)) { fireMorning(c); return; }
        boolean early = "ahead".equals(kind);
        JSONArray items = read(c, early ? "ahead" : "items");
        JSONObject hit = null;
        if (items == null) {
            // The engine didn't answer: still remind, with what the alarm knows.
            try { hit = new JSONObject().put("title", "A reminder (open ONISM to see it)").put("where", "onism"); } catch (Exception e) { return; }
        } else {
            for (int i = 0; i < items.length(); i++) {
                JSONObject it = items.optJSONObject(i);
                if (it != null && id.equals(it.optString("id")) && due.equals(it.optString("due"))) hit = it;
            }
        }
        if (hit == null) return;
        boolean meeting = "meeting".equals(hit.optString("type"));
        String clock;
        try {
            clock = OffsetDateTime.parse(due).atZoneSameInstant(java.time.ZoneId.systemDefault()).format(DateTimeFormatter.ofPattern("h:mm a", java.util.Locale.US));
        } catch (Exception e) {
            clock = "";
        }
        String title = early ? "Coming up" : "soon".equals(kind)
                ? (meeting ? "Meeting in 10 min · " : "In 10 min · ") + clock
                : (meeting ? "Meeting now · " : "Due now · ") + clock;
        String text = hit.optString("title") + "  ·  @" + hit.optString("where");
        ensureChannel(c);
        // Tapping it opens this item (after unlocking, if ONISM is locked).
        PendingIntent open = PendingIntent.getActivity(c, (id + "|open").hashCode(),
                new Intent(c, AppActivity.class).setData(Uri.parse("vault://item/" + Uri.encode(id)))
                        .setFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_SINGLE_TOP),
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        Notification n = new Notification.Builder(c, CHANNEL)
                .setSmallIcon(R.drawable.ic_stat)
                .setColor(Color.parseColor("#E8435F"))
                .setContentTitle(title)
                .setContentText(text)
                .setCategory(meeting ? Notification.CATEGORY_EVENT : Notification.CATEGORY_REMINDER)
                .setContentIntent(open)
                .setAutoCancel(true)
                // On a locked phone show only "Reminder · 10:30", not the title.
                .setVisibility(Notification.VISIBILITY_PRIVATE)
                .setPublicVersion(new Notification.Builder(c, CHANNEL)
                        .setSmallIcon(R.drawable.ic_stat)
                        .setColor(Color.parseColor("#E8435F"))
                        .setContentTitle(early ? "Coming up" : (meeting ? "Meeting · " : "Reminder · ") + clock)
                        .setContentText("Onism")
                        .build())
                .build();
        NotificationManager nm = c.getSystemService(NotificationManager.class);
        if (nm != null) nm.notify((id + "|" + kind).hashCode(), n);
        // Nothing phones: blink the Glyph lights too (only possible while ONISM is open).
        if (AppActivity.inFront) GlyphLights.blink(c);
    }
}
