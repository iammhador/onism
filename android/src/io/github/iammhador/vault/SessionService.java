package io.github.iammhador.vault;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.graphics.Color;
import android.net.Uri;
import android.os.Build;
import android.os.IBinder;

import org.json.JSONArray;
import org.json.JSONObject;

/**
 * Keeps ONISM (and the engine that holds the SSH connections) running while
 * terminals or port forwards are open, and, when "Claude live" is on,
 * checks the Claude computers every minute so a finished or waiting
 * session is notified within a minute. Stops itself when there's nothing
 * to keep.
 */
public class SessionService extends Service {
    private static final String CHANNEL = "sessions";
    private static final int NID = 7301;
    private static final String PREFS = "sessions";
    private volatile boolean running;
    private Thread loop;

    /** Starts the service if there's anything to keep (the page calls this). */
    static void kick(Context c) {
        Intent i = new Intent(c, SessionService.class);
        try { c.startForegroundService(i); } catch (Exception ignored) { /* not allowed from the background */ }
    }

    static boolean claudeLive(Context c) { return c.getSharedPreferences(PREFS, MODE_PRIVATE).getBoolean("claude_live", false); }

    static void setClaudeLive(Context c, boolean on) {
        c.getSharedPreferences(PREFS, MODE_PRIVATE).edit().putBoolean("claude_live", on).apply();
        if (on) kick(c);
    }

    @Override
    public IBinder onBind(Intent i) { return null; }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        if (intent != null && "stop".equals(intent.getAction())) {
            new Thread(() -> {
                try {
                    Api.post(this, "/api/x/term/close", new JSONObject().put("all", true));
                    JSONArray fw = Api.get(this, "/api/x/term/list").optJSONArray("forwards");
                    for (int k = 0; fw != null && k < fw.length(); k++) {
                        Api.post(this, "/api/x/fwd/stop", new JSONObject().put("id", fw.getJSONObject(k).optString("id")));
                    }
                } catch (Exception ignored) { /* already gone */ }
                setClaudeLive(this, false);
                stopForeground(STOP_FOREGROUND_REMOVE);
                stopSelf();
            }).start();
            return START_NOT_STICKY;
        }
        Notification n = note("ONISM is keeping your connections", "Checking…");
        try {
            if (Build.VERSION.SDK_INT >= 34) startForeground(NID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE);
            else startForeground(NID, n);
        } catch (RuntimeException e) {
            // Android won't start it from the background (a restart after
            // the process was killed): it starts again when ONISM is opened.
            stopSelf();
            return START_NOT_STICKY;
        }
        if (!running) {
            running = true;
            loop = new Thread(this::run, "onism-sessions");
            loop.start();
        }
        return START_STICKY;
    }

    @Override
    public void onDestroy() {
        running = false;
        if (loop != null) loop.interrupt();
        super.onDestroy();
    }

    private void run() {
        long lastClaude = 0;
        int idle = 0;
        while (running) {
            int terms = 0, fwds = 0;
            boolean live = claudeLive(this);
            try {
                Engine.ensureServer(this);
                JSONObject l = Api.get(this, "/api/x/term/list");
                JSONArray ss = l.optJSONArray("sessions");
                for (int k = 0; ss != null && k < ss.length(); k++) if (!ss.getJSONObject(k).optBoolean("ended")) terms++;
                JSONArray fw = l.optJSONArray("forwards");
                fwds = fw == null ? 0 : fw.length();
            } catch (Exception ignored) { /* engine restarting */ }
            if (live && System.currentTimeMillis() - lastClaude > 55_000) {
                lastClaude = System.currentTimeMillis();
                try {
                    ServerAlerts.postAll(this, Api.post(this, "/api/x/monitor/run", new JSONObject().put("claude", true)));
                } catch (Exception ignored) { /* a computer asleep: next time */ }
            }
            if (terms == 0 && fwds == 0 && !live) {
                if (++idle >= 2) break; // twice in a row: nothing left to keep
            } else idle = 0;
            StringBuilder s = new StringBuilder();
            if (terms > 0) s.append(terms).append(terms == 1 ? " terminal" : " terminals");
            if (fwds > 0) s.append(s.length() > 0 ? " · " : "").append(fwds).append(fwds == 1 ? " port forward" : " port forwards");
            if (live) s.append(s.length() > 0 ? " · " : "").append("watching Claude");
            NotificationManager nm = getSystemService(NotificationManager.class);
            if (nm != null && s.length() > 0) {
                try { nm.notify(NID, note("ONISM · " + s, "Tap to open. Disconnect closes them all.")); } catch (SecurityException ignored) { /* off */ }
            }
            try { Thread.sleep(30_000); } catch (InterruptedException e) { break; }
        }
        running = false;
        stopForeground(STOP_FOREGROUND_REMOVE);
        stopSelf();
    }

    private Notification note(String title, String text) {
        NotificationManager nm = getSystemService(NotificationManager.class);
        if (nm != null && nm.getNotificationChannel(CHANNEL) == null) {
            NotificationChannel ch = new NotificationChannel(CHANNEL, getString(R.string.channel_sessions), NotificationManager.IMPORTANCE_LOW);
            ch.setShowBadge(false);
            nm.createNotificationChannel(ch);
        }
        Intent open = new Intent(this, AppActivity.class).setAction(Intent.ACTION_VIEW)
                .setData(Uri.parse("vault://view/servers")).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP);
        PendingIntent tap = PendingIntent.getActivity(this, NID, open, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
        PendingIntent stop = PendingIntent.getService(this, NID + 1, new Intent(this, SessionService.class).setAction("stop"), PendingIntent.FLAG_IMMUTABLE);
        return new Notification.Builder(this, CHANNEL)
                .setSmallIcon(R.drawable.ic_stat)
                .setColor(Color.parseColor("#E8435F"))
                .setContentTitle(title)
                .setContentText(text)
                .setContentIntent(tap)
                .setOngoing(true)
                .setOnlyAlertOnce(true)
                .addAction(new Notification.Action.Builder(null, "Disconnect", stop).build())
                .build();
    }
}
