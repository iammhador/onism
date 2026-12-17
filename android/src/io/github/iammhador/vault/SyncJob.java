package io.github.iammhador.vault;

import android.app.job.JobInfo;
import android.app.job.JobParameters;
import android.app.job.JobScheduler;
import android.app.job.JobService;
import android.content.ComponentName;
import android.content.Context;

/**
 * About every 15 minutes (Android picks the moment): sync with R2 if the
 * sync credentials are unlocked in the key cache, then refresh the reminder
 * alarms from the agenda, and check servers and websites.
 */
public class SyncJob extends JobService {
    private static final int ID = 4711;

    static void schedule(Context c) {
        JobScheduler js = c.getSystemService(JobScheduler.class);
        if (js == null || js.getPendingJob(ID) != null) return;
        js.schedule(new JobInfo.Builder(ID, new ComponentName(c, SyncJob.class))
                .setPeriodic(15 * 60_000L)
                .setRequiredNetworkType(JobInfo.NETWORK_TYPE_ANY)
                .setPersisted(true)
                .build());
    }

    @Override
    public boolean onStartJob(final JobParameters p) {
        final Context app = getApplicationContext();
        new Thread(() -> {
            Engine.run(app, 120, "sync", "--quiet");
            // One encrypted backup a day in the app's storage (the newest 14 are kept).
            Engine.run(app, 120, "backup", "--auto", "--quiet");
            Reminders.schedule(app);
            // Servers and websites (works while locked: a read-only key).
            Engine.Result m = Engine.run(app, 100, "monitor", "--once", "--json");
            if (m.code == 0) {
                try { ServerAlerts.postAll(app, new org.json.JSONObject(m.out)); } catch (Exception ignored) { /* not JSON */ }
            }
            jobFinished(p, false);
        }).start();
        return true;
    }

    @Override
    public boolean onStopJob(JobParameters p) { return true; }
}
