package io.github.iammhador.vault;

import android.app.PendingIntent;
import android.app.assist.AssistStructure;
import android.content.Context;
import android.content.Intent;
import android.content.IntentSender;
import android.os.Build;
import android.os.Bundle;
import android.os.CancellationSignal;
import android.service.autofill.AutofillService;
import android.service.autofill.Dataset;
import android.service.autofill.FillCallback;
import android.service.autofill.FillContext;
import android.service.autofill.FillRequest;
import android.service.autofill.FillResponse;
import android.service.autofill.SaveCallback;
import android.service.autofill.SaveInfo;
import android.service.autofill.SaveRequest;
import android.view.autofill.AutofillId;
import android.widget.RemoteViews;

import org.json.JSONArray;
import org.json.JSONObject;

import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicInteger;

/**
 * ONISM as the phone's autofill service (Settings → Passwords → Autofill
 * service). For a login screen it offers the logins saved for that website
 * or app, as chips above the keyboard (inline suggestions) and in the
 * dropdown under the box. When a password is typed on a screen, Android
 * then offers "Save to ONISM", which opens SaveActivity.
 *
 * No suggestion carries a value: each one opens FillActivity, which fetches
 * the username, password or 2FA code only after it is tapped. While ONISM is
 * locked there is one suggestion, "Unlock ONISM".
 */
public class FillService extends AutofillService {
    private static final AtomicInteger REQ = new AtomicInteger(5000);
    private static final int MAX_MATCHES = 6;
    private final ExecutorService exec = Executors.newSingleThreadExecutor();

    @Override
    public void onFillRequest(FillRequest req, CancellationSignal cancel, FillCallback cb) {
        List<FillContext> ctxs = req.getFillContexts();
        if (ctxs.isEmpty()) { cb.onSuccess(null); return; }
        AssistStructure st = ctxs.get(ctxs.size() - 1).getStructure();
        final FillFields f = FillFields.parse(st);
        // Never offer ONISM's own logins to ONISM's own boxes.
        if (getPackageName().equals(f.app)) { cb.onSuccess(null); return; }
        if (f.empty()) { note(f, "no login boxes recognised"); cb.onSuccess(null); return; }
        final AtomicBoolean answered = new AtomicBoolean();
        cancel.setOnCancelListener(() -> { answered.set(true); note(f, "cancelled by Android (too slow?)"); });
        exec.execute(() -> {
            FillResponse r = null;
            String what;
            try {
                r = build(req, f, true);
                what = "offered " + offered + (inlineUsed ? " (keyboard chips)" : " (dropdown)")
                        + (engineError != null ? "; engine error: " + engineError : "");
            } catch (Exception e) {
                // Keyboard chips failed: offer the dropdown instead.
                what = "chips failed: " + e;
                try {
                    r = build(req, f, false);
                    what += "; offered " + offered + " in the dropdown";
                } catch (Exception e2) {
                    what += "; dropdown failed too: " + e2;
                }
            }
            if (answered.compareAndSet(false, true)) cb.onSuccess(r);
            else what += " (too late: Android had stopped waiting)";
            note(f, what);
        });
    }

    /**
     * The person tapped "Save" on Android's "Save to ONISM?" prompt. The
     * typed values stay in this process (SaveActivity.stash); only a random
     * token goes into the intent.
     */
    @Override
    @SuppressWarnings("deprecation") // Bundle.getParcelable(key, Class) is API 33+
    public void onSaveRequest(SaveRequest req, SaveCallback cb) {
        Bundle cs = req.getClientState();
        if (cs == null || cs.getBoolean(CS_DELAY)) { cb.onSuccess(); return; } // an email screen alone: nothing to save yet
        AutofillId userId = cs.getParcelable(CS_USER), passId = cs.getParcelable(CS_PASS);
        String pass = FillFields.textOf(req.getFillContexts(), passId);
        if (pass.isEmpty()) { cb.onSuccess(); return; }
        String user = FillFields.textOf(req.getFillContexts(), userId).trim();
        String domain = cs.getString(CS_DOMAIN, ""), app = cs.getString(CS_APP, "");
        if (Build.VERSION.SDK_INT >= 34) {
            // Android 14+ won't let the save screen open from here: save now and
            // tell (or ask) with a notification. See SaveNotice.
            cb.onSuccess();
            Context c = getApplicationContext();
            exec.execute(() -> SaveNotice.save(c, domain, app, user, pass));
            return;
        }
        String token = SaveActivity.stash(domain, app, user, pass);
        Intent i = new Intent(this, SaveActivity.class).putExtra(SaveActivity.X_TOKEN, token);
        int flags = PendingIntent.FLAG_CANCEL_CURRENT | PendingIntent.FLAG_IMMUTABLE;
        cb.onSuccess(PendingIntent.getActivity(this, REQ.incrementAndGet(), i, flags).getIntentSender());
    }

    private static final String CS_USER = "user", CS_PASS = "pass", CS_DOMAIN = "domain", CS_APP = "app", CS_DELAY = "delay";

    /**
     * Asks Android to offer saving when a password is typed here, and
     * remembers which boxes. Two-step sign-ins (email on one screen, the
     * password on the next: Google, Microsoft, Zoho…): on the email screen
     * the save is delayed (FLAG_DELAY_SAVE), Android carries that screen and
     * its box into the next request, and the final save then has both.
     */
    @SuppressWarnings("deprecation") // Bundle.getParcelable(key, Class) is API 33+
    private static void offerSave(FillResponse.Builder rb, FillFields f, Bundle prev) {
        if (f.pass == null) {
            if (f.user == null || f.otp != null || Build.VERSION.SDK_INT < 28) return;
            Bundle cs = new Bundle();
            cs.putParcelable(CS_USER, f.user);
            cs.putString(CS_DOMAIN, f.domain);
            cs.putString(CS_APP, f.app);
            cs.putBoolean(CS_DELAY, true);
            rb.setClientState(cs);
            rb.setSaveInfo(new SaveInfo.Builder(SaveInfo.SAVE_DATA_TYPE_USERNAME, new AutofillId[]{f.user})
                    .setFlags(SaveInfo.FLAG_DELAY_SAVE).build());
            return;
        }
        Bundle cs = new Bundle();
        AutofillId save = f.saveId(); // a change-password form: the new one, not the current
        cs.putParcelable(CS_PASS, save);
        AutofillId user = f.user;
        if (user == null && prev != null && prev.getBoolean(CS_DELAY)
                && f.domain.equals(prev.getString(CS_DOMAIN, "")) && f.app.equals(prev.getString(CS_APP, ""))) {
            user = prev.getParcelable(CS_USER); // the email typed on the screen before
        }
        if (user != null) cs.putParcelable(CS_USER, user);
        cs.putString(CS_DOMAIN, f.domain);
        cs.putString(CS_APP, f.app);
        rb.setClientState(cs);
        int type = SaveInfo.SAVE_DATA_TYPE_PASSWORD | (user != null ? SaveInfo.SAVE_DATA_TYPE_USERNAME : 0);
        SaveInfo.Builder sb = new SaveInfo.Builder(type, new AutofillId[]{save})
                // Apps often swap screens without closing the login one.
                .setFlags(SaveInfo.FLAG_SAVE_ON_ALL_VIEWS_INVISIBLE);
        if (f.user != null) sb.setOptionalIds(new AutofillId[]{f.user});
        rb.setSaveInfo(sb.build());
    }

    private int offered;
    private boolean inlineUsed;
    private String engineError;

    /** What happened on the last login screen, for Settings → Autofill. No values, only names. */
    private void note(FillFields f, String what) {
        String where = !f.domain.isEmpty() ? f.domain + " in " + f.app : f.app;
        String boxes = (f.user != null ? "user " : "") + (f.pass != null ? "password " : "") + (f.newPass != null && f.newPass != f.pass ? "new-password " : "") + (f.otp != null ? "2FA code " : "");
        String line = new java.text.SimpleDateFormat("h:mm:ss a", java.util.Locale.US).format(new java.util.Date())
                + " · " + where + " · boxes: " + (boxes.isEmpty() ? "none" : boxes.trim()) + " · " + what;
        getSharedPreferences("autofill", MODE_PRIVATE).edit().putString("last", line).apply();
    }

    static String lastNote(android.content.Context c) {
        return c.getSharedPreferences("autofill", MODE_PRIVATE).getString("last", "");
    }

    private FillResponse build(FillRequest req, FillFields f, boolean chips) {
        InlineChip.Specs inline = chips && Build.VERSION.SDK_INT >= 30 ? InlineChip.Specs.from(req) : null;
        inlineUsed = inline != null;
        offered = 0;
        engineError = null;
        boolean locked = false;
        JSONArray items = new JSONArray();
        if (!Engine.healthy(this)) {
            // Not running (ONISM wasn't opened since the phone started, so it
            // is locked anyway). Start it for FillActivity; answer at once.
            new Thread(() -> Engine.ensureServer(getApplicationContext())).start();
            locked = true;
        } else {
            try {
                JSONObject j = Api.get(this, "/api/autofill?domain=" + enc(f.domain) + "&app=" + enc(f.domain.isEmpty() ? f.app : ""));
                items = j.optJSONArray("items");
                if (items == null) items = new JSONArray();
            } catch (Api.Err e) {
                // Locked, or the engine answered with an error: one suggestion
                // that opens ONISM, which shows the problem plainly.
                if (!e.locked()) engineError = e.getMessage();
                locked = true;
            }
        }
        FillResponse.Builder rb = new FillResponse.Builder();
        offerSave(rb, f, req.getClientState());
        int n = 0;
        if (locked) {
            rb.addDataset(dataset(f, engineError == null ? "Unlock ONISM" : "Open ONISM", target(f), FillActivity.intent(this, f, null, false), inline, n++, true));
            offered = n;
            return rb.build();
        }
        int max = inline == null ? MAX_MATCHES : Math.min(MAX_MATCHES, Math.max(1, inline.max - 1));
        for (int i = 0; i < items.length() && n < max; i++) {
            JSONObject it = items.optJSONObject(i);
            if (it == null) continue;
            if (f.otpOnly() && !it.optBoolean("has_totp")) continue;
            String title = it.optString("title", "Login");
            String sub = f.otpOnly() ? "2FA code" : it.optString("user", "");
            if (sub.isEmpty()) sub = it.optString("where", "");
            rb.addDataset(dataset(f, title, sub, FillActivity.intent(this, f, it.optString("id"), true), inline, n++, false));
        }
        rb.addDataset(dataset(f, "Search ONISM…", target(f), FillActivity.intent(this, f, null, false), inline, n, true));
        offered = n + 1;
        return rb.build();
    }

    /** One suggestion: no values, opens FillActivity when tapped. */
    @SuppressWarnings("deprecation")
    private Dataset dataset(FillFields f, String title, String sub, Intent open, InlineChip.Specs inline, int index, boolean pinned) {
        RemoteViews rv = presentation(this, title, sub);
        Dataset.Builder b = new Dataset.Builder(rv);
        for (AutofillId id : new AutofillId[]{f.user, f.pass, f.otp}) {
            if (id != null) b.setValue(id, null);
        }
        if (Build.VERSION.SDK_INT >= 30 && inline != null && index < inline.max) {
            b.setInlinePresentation(InlineChip.make(this, title, sub, inline.spec(index), pinned));
        }
        b.setAuthentication(sender(open));
        return b.build();
    }

    private IntentSender sender(Intent i) {
        // Mutable: Android adds the screen's structure to it when it is sent.
        int flags = PendingIntent.FLAG_CANCEL_CURRENT | (Build.VERSION.SDK_INT >= 31 ? PendingIntent.FLAG_MUTABLE : 0);
        return PendingIntent.getActivity(this, REQ.incrementAndGet(), i, flags).getIntentSender();
    }

    static RemoteViews presentation(android.content.Context c, String title, String sub) {
        RemoteViews rv = new RemoteViews(c.getPackageName(), R.layout.autofill_item);
        rv.setTextViewText(R.id.af_title, title);
        rv.setTextViewText(R.id.af_sub, sub == null ? "" : sub);
        return rv;
    }

    private static String target(FillFields f) {
        if (!f.domain.isEmpty()) return f.domain;
        return f.app;
    }

    private static String enc(String s) {
        try {
            return URLEncoder.encode(s == null ? "" : s, StandardCharsets.UTF_8.name());
        } catch (Exception e) {
            return "";
        }
    }
}
