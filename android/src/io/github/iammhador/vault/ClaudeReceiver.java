package io.github.iammhador.vault;

import android.app.RemoteInput;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.os.Bundle;

import org.json.JSONObject;

/** Reply, Allow or Deny from a Claude notification: typed into Claude's tmux pane over SSH. */
public class ClaudeReceiver extends BroadcastReceiver {
    @Override
    public void onReceive(Context ctx, Intent i) {
        final Context c = ctx.getApplicationContext();
        final String what = i.getStringExtra("what");
        final String server = i.getStringExtra("server");
        final int nid = i.getIntExtra("nid", 0);
        if (what == null || server == null) return;
        String text = null;
        if ("reply".equals(what)) {
            Bundle r = RemoteInput.getResultsFromIntent(i);
            CharSequence cs = r == null ? null : r.getCharSequence(ServerAlerts.REPLY);
            if (cs == null || cs.toString().trim().isEmpty()) return;
            text = cs.toString();
        }
        final String reply = text;
        final PendingResult pr = goAsync();
        // Android allows a broadcast about 10 s: past that it reports the app
        // as not responding and may kill it (and every open session). The
        // broadcast is let go after 8 s; the answer keeps going meanwhile.
        final java.util.concurrent.atomic.AtomicBoolean finished = new java.util.concurrent.atomic.AtomicBoolean();
        final Runnable release = () -> { if (finished.compareAndSet(false, true)) pr.finish(); };
        new android.os.Handler(android.os.Looper.getMainLooper()).postDelayed(release, 8000);
        new Thread(() -> {
            try {
                JSONObject b = new JSONObject()
                        .put("id", server)
                        .put("pane", i.getStringExtra("pane"))
                        .put("tmux", i.getStringExtra("tmux"));
                if (reply != null) b.put("text", reply); else b.put("key", what);
                Engine.ensureServer(c);
                Api.post(c, "/api/x/claude/send", b);
                ServerAlerts.note(c, nid, "Claude Code", reply != null ? "Sent: " + reply : "allow".equals(what) ? "Allowed" : "Denied");
            } catch (Api.Err e) {
                ServerAlerts.note(c, nid, "Couldn't answer Claude", e.locked() ? "Unlock ONISM first, then answer from the app" : e.getMessage());
            } catch (Exception e) {
                ServerAlerts.note(c, nid, "Couldn't answer Claude", "Open ONISM and try there");
            } finally {
                release.run();
            }
        }).start();
    }
}
