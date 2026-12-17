package io.github.iammhador.vault;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.RemoteInput;
import android.content.Context;
import android.content.Intent;
import android.graphics.Color;
import android.net.Uri;

import org.json.JSONArray;
import org.json.JSONObject;

/**
 * Server and Claude Code notifications from the monitor: a server down or
 * back, a disk filling, a certificate expiring, Claude finished or waiting.
 * Claude's come with Reply (and Allow/Deny for a permission question),
 * answered by ClaudeReceiver through the engine.
 */
final class ServerAlerts {
    static final String CHANNEL = "servers";
    static final String CHANNEL_CLAUDE = "claude";
    static final String REPLY = "reply";

    private ServerAlerts() {}

    static void channels(Context c) {
        NotificationManager nm = c.getSystemService(NotificationManager.class);
        if (nm == null) return;
        if (nm.getNotificationChannel(CHANNEL) == null) {
            NotificationChannel ch = new NotificationChannel(CHANNEL, c.getString(R.string.channel_servers), NotificationManager.IMPORTANCE_HIGH);
            ch.enableLights(true);
            ch.setLightColor(Color.parseColor("#E8435F"));
            nm.createNotificationChannel(ch);
        }
        if (nm.getNotificationChannel(CHANNEL_CLAUDE) == null) {
            NotificationChannel ch = new NotificationChannel(CHANNEL_CLAUDE, c.getString(R.string.channel_claude), NotificationManager.IMPORTANCE_HIGH);
            ch.enableLights(true);
            ch.setLightColor(Color.parseColor("#E8435F"));
            nm.createNotificationChannel(ch);
        }
    }

    /** Posts every alert in {"alerts":[…]}. */
    static void postAll(Context c, JSONObject res) {
        JSONArray a = res == null ? null : res.optJSONArray("alerts");
        if (a == null) return;
        for (int i = 0; i < a.length(); i++) {
            JSONObject al = a.optJSONObject(i);
            if (al != null) post(c, al);
        }
    }

    static int idFor(String key) { return ("srv|" + key).hashCode(); }

    static void post(Context c, JSONObject al) {
        channels(c);
        NotificationManager nm = c.getSystemService(NotificationManager.class);
        if (nm == null) return;
        String kind = al.optString("kind"), key = al.optString("key");
        boolean claude = kind.startsWith("claude");
        String title = al.optString("title"), body = al.optString("body");
        if (body.length() > 1200) body = body.substring(0, 1200) + "…";
        int id = idFor(key);
        Intent open = new Intent(c, AppActivity.class).setAction(Intent.ACTION_VIEW)
                .setData(Uri.parse("vault://view/servers")).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP);
        PendingIntent tap = PendingIntent.getActivity(c, id, open, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
        Notification.Builder b = new Notification.Builder(c, claude ? CHANNEL_CLAUDE : CHANNEL)
                .setSmallIcon(R.drawable.ic_stat)
                .setColor(Color.parseColor("#E8435F"))
                .setContentTitle(title)
                .setContentText(body)
                .setStyle(new Notification.BigTextStyle().bigText(body))
                .setContentIntent(tap)
                .setAutoCancel(true)
                .setCategory(claude ? Notification.CATEGORY_MESSAGE : Notification.CATEGORY_STATUS)
                .setVisibility(Notification.VISIBILITY_PRIVATE)
                .setPublicVersion(new Notification.Builder(c, claude ? CHANNEL_CLAUDE : CHANNEL)
                        .setSmallIcon(R.drawable.ic_stat)
                        .setColor(Color.parseColor("#E8435F"))
                        .setContentTitle(claude ? "Claude Code" : "Servers")
                        .setContentText("Onism")
                        .build());
        String server = al.optString("server"), pane = al.optString("pane"), tmux = al.optString("tmux");
        if (claude && !server.isEmpty() && (!pane.isEmpty() || !tmux.isEmpty())) {
            RemoteInput ri = new RemoteInput.Builder(REPLY).setLabel("Reply to Claude").build();
            b.addAction(locked(new Notification.Action.Builder(null, "Reply", action(c, id, "reply", server, pane, tmux, true))
                    .addRemoteInput(ri).setAllowGeneratedReplies(false)).build());
            if ("claude_wait".equals(kind) && body.toLowerCase().contains("permission")) {
                b.addAction(locked(new Notification.Action.Builder(null, "Allow", action(c, id, "allow", server, pane, tmux, false))).build());
                b.addAction(locked(new Notification.Action.Builder(null, "Deny", action(c, id, "deny", server, pane, tmux, false))).build());
            }
        }
        // A website started that opens straight over the network: Open goes
        // to it in the browser (one on localhost only opens from its page).
        String url = al.optString("url");
        if ("web_start".equals(kind) && url.matches("https?://[A-Za-z0-9.\\[\\]:-]{1,300}/")) {
            Intent view = new Intent(Intent.ACTION_VIEW, Uri.parse(url)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
            PendingIntent pv = PendingIntent.getActivity(c, (id + "|open").hashCode(), view, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
            b.addAction(new Notification.Action.Builder(null, "Open", pv).build());
        }
        try { nm.notify(id, b.build()); } catch (SecurityException ignored) { /* notifications off */ }
    }

    /** Answering Claude from the lock screen needs the phone unlocked first:
     *  anyone holding the phone could otherwise approve a command. */
    private static Notification.Action.Builder locked(Notification.Action.Builder a) {
        if (android.os.Build.VERSION.SDK_INT >= 31) a.setAuthenticationRequired(true);
        return a;
    }

    private static PendingIntent action(Context c, int id, String what, String server, String pane, String tmux, boolean mutable) {
        Intent i = new Intent(c, ClaudeReceiver.class).setAction("onism.CLAUDE." + what)
                .putExtra("what", what).putExtra("server", server).putExtra("pane", pane)
                .putExtra("tmux", tmux).putExtra("nid", id);
        int flags = PendingIntent.FLAG_UPDATE_CURRENT | (mutable ? PendingIntent.FLAG_MUTABLE : PendingIntent.FLAG_IMMUTABLE);
        return PendingIntent.getBroadcast(c, (id + "|" + what).hashCode(), i, flags);
    }

    /** A short follow-up on the same notification ("Sent", or why not). */
    static void note(Context c, int id, String title, String text) {
        channels(c);
        NotificationManager nm = c.getSystemService(NotificationManager.class);
        if (nm == null) return;
        Notification n = new Notification.Builder(c, CHANNEL_CLAUDE)
                .setSmallIcon(R.drawable.ic_stat)
                .setColor(Color.parseColor("#E8435F"))
                .setContentTitle(title)
                .setContentText(text)
                .setTimeoutAfter(text.startsWith("Sent") || text.startsWith("Allowed") || text.startsWith("Denied") ? 4000 : 60000)
                .setAutoCancel(true)
                .build();
        try { nm.notify(id, n); } catch (SecurityException ignored) { /* notifications off */ }
    }
}
