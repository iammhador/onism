package io.github.iammhador.vault;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.graphics.Color;
import android.net.Uri;

import org.json.JSONObject;

/**
 * Saving from Android's "Save to ONISM?" prompt on Android 14 and later.
 *
 * There Android refuses to open ONISM's save screen from the background: the
 * app being signed in to (Chrome and most apps) sends it, and an app that
 * targets Android 14 doesn't lend its right to open screens. So the tap on
 * "Save" is taken as the answer: a new login is saved straight away and a
 * notification says so (tap: open it in ONISM). When there's a question
 * (a new password for a login already saved) or ONISM is locked, the
 * notification asks instead, and tapping it opens the save screen, which
 * Android always allows from a notification.
 */
final class SaveNotice {
    private SaveNotice() {}

    static final String CHANNEL = "saves";

    /** Runs off the main thread. */
    static void save(Context c, String domain, String app, String user, String pass) {
        String where = name(c, domain, app);
        if (!Engine.ensureServer(c)) {
            ask(c, domain, app, user, pass, "Save your login for " + where + "?", "ONISM wasn't running. Tap to save it.");
            return;
        }
        try {
            JSONObject b = new JSONObject().put("domain", domain).put("app", domain.isEmpty() ? app : "")
                    .put("user", user).put("pass", pass);
            JSONObject r = Api.post(c, "/api/autofill/save", new JSONObject(b.toString()).put("dry", true));
            switch (r.optString("action")) {
                case "same":
                    return; // that password is already saved there
                case "update":
                    ask(c, domain, app, user, pass, "Update the password of “" + r.optString("title") + "”?",
                            (user.isEmpty() ? "" : user + " · ") + "Tap to review");
                    return;
                default:
                    if (domain.isEmpty()) b.put("title", name(c, "", app)); // the app's name, not its package
                    JSONObject item = Api.post(c, "/api/autofill/save", b).optJSONObject("item");
                    String id = item == null ? "" : item.optString("id");
                    String title = item == null ? where : item.optString("title", where);
                    saved(c, id, "Saved to ONISM · " + title, user.isEmpty() ? where : user);
            }
        } catch (Api.Err e) {
            ask(c, domain, app, user, pass, "Save your login for " + where + "?",
                    e.locked() ? "ONISM is locked. Tap to unlock and save it." : e.getMessage() + ". Tap to try again.");
        } catch (Exception e) {
            ask(c, domain, app, user, pass, "Save your login for " + where + "?", "Tap to save it.");
        }
    }

    /** A notification that opens the save screen with these values (kept in memory, 10 minutes). */
    private static void ask(Context c, String domain, String app, String user, String pass, String title, String text) {
        String token = SaveActivity.stash(domain, app, user, pass);
        Intent i = new Intent(c, SaveActivity.class).putExtra(SaveActivity.X_TOKEN, token)
                .setFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        PendingIntent pi = PendingIntent.getActivity(c, token.hashCode(), i,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        show(c, ("save|" + domain + "|" + app).hashCode(), title, text, pi, "Save a login?");
    }

    private static void saved(Context c, String id, String title, String text) {
        Intent i = new Intent(c, AppActivity.class).setFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_SINGLE_TOP);
        if (!id.isEmpty()) i.setData(Uri.parse("vault://item/" + Uri.encode(id)));
        PendingIntent pi = PendingIntent.getActivity(c, ("saved|" + id).hashCode(), i,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        show(c, ("saved|" + id).hashCode(), title, text, pi, "Login saved");
    }

    private static void show(Context c, int nid, String title, String text, PendingIntent tap, String publicTitle) {
        NotificationManager nm = c.getSystemService(NotificationManager.class);
        if (nm == null) return;
        if (nm.getNotificationChannel(CHANNEL) == null) {
            NotificationChannel ch = new NotificationChannel(CHANNEL, c.getString(R.string.channel_saves), NotificationManager.IMPORTANCE_HIGH);
            ch.setLightColor(Color.parseColor("#E8435F"));
            nm.createNotificationChannel(ch);
        }
        Notification n = new Notification.Builder(c, CHANNEL)
                .setSmallIcon(R.drawable.ic_stat)
                .setColor(Color.parseColor("#E8435F"))
                .setContentTitle(title)
                .setContentText(text)
                .setCategory(Notification.CATEGORY_STATUS)
                .setContentIntent(tap)
                .setAutoCancel(true)
                .setTimeoutAfter(10 * 60 * 1000) // the values it holds are gone after 10 minutes
                // On a locked phone: no site or username.
                .setVisibility(Notification.VISIBILITY_PRIVATE)
                .setPublicVersion(new Notification.Builder(c, CHANNEL)
                        .setSmallIcon(R.drawable.ic_stat)
                        .setColor(Color.parseColor("#E8435F"))
                        .setContentTitle(publicTitle)
                        .setContentText("ONISM")
                        .build())
                .build();
        try {
            nm.notify(nid, n);
        } catch (SecurityException ignored) {
            // notifications turned off for ONISM
        }
    }

    /** "github.com", or the app's own name. */
    private static String name(Context c, String domain, String app) {
        if (domain != null && !domain.isEmpty()) return domain.replaceFirst("^www\\.", "");
        try {
            return c.getPackageManager().getApplicationLabel(c.getPackageManager().getApplicationInfo(app, 0)).toString();
        } catch (Exception e) {
            return app == null || app.isEmpty() ? "this app" : app;
        }
    }
}
