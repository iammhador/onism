package io.github.iammhador.vault;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;

/** After a reboot or an app update, alarms are gone: set them again. */
public class BootReceiver extends BroadcastReceiver {
    @Override
    public void onReceive(Context c, Intent i) {
        // Only the system's own broadcasts (it is exported for them): any app
        // could otherwise send it in a loop, starting the engine each time.
        String act = i == null ? null : i.getAction();
        if (!Intent.ACTION_BOOT_COMPLETED.equals(act) && !Intent.ACTION_MY_PACKAGE_REPLACED.equals(act)
                && !Intent.ACTION_LOCKED_BOOT_COMPLETED.equals(act)) return;
        final PendingResult done = goAsync();
        final Context app = c.getApplicationContext();
        new Thread(() -> {
            try {
                NativeBridge.fixIcon(app); // an update may have dropped the chosen launcher icon
                SyncJob.schedule(app);
                Reminders.schedule(app);
            } finally {
                done.finish();
            }
        }).start();
    }
}
