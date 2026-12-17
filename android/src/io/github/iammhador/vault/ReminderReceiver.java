package io.github.iammhador.vault;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;

/** An alarm set by Reminders went off. */
public class ReminderReceiver extends BroadcastReceiver {
    @Override
    public void onReceive(Context c, Intent i) {
        final String id = i.getStringExtra("id"), due = i.getStringExtra("due"), kind = i.getStringExtra("kind");
        if (id == null || due == null || kind == null) return;
        final PendingResult done = goAsync();
        final Context app = c.getApplicationContext();
        new Thread(() -> {
            try {
                Reminders.fire(app, id, due, kind);
            } finally {
                done.finish();
            }
        }).start();
    }
}
