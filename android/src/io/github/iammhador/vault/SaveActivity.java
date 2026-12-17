package io.github.iammhador.vault;

import android.os.Bundle;
import android.os.SystemClock;
import android.widget.Button;
import android.widget.EditText;
import android.widget.TextView;

import org.json.JSONObject;

import java.security.SecureRandom;
import java.util.HashMap;
import java.util.Iterator;
import java.util.Map;

/**
 * Opens from Android's "Save to ONISM?" prompt after a password was typed in
 * another app or website. It asks the engine what saving would do
 * (/api/autofill/save with dry): nothing if that password is already saved,
 * "Update password" for the login already saved there with that username,
 * or a small form for a new login. Unlocks first if needed.
 */
public class SaveActivity extends SheetActivity {
    static final String X_TOKEN = "token";

    /** Typed values wait here, in memory, for at most 10 minutes; the intent holds only a token. */
    private static final Map<String, Pending> PENDING = new HashMap<>();
    private static final long KEEP_MS = 10 * 60 * 1000;
    private static final SecureRandom RNG = new SecureRandom();

    private static final class Pending {
        final String domain, app, user, pass;
        final long at = SystemClock.elapsedRealtime();
        Pending(String domain, String app, String user, String pass) {
            this.domain = domain; this.app = app; this.user = user; this.pass = pass;
        }
    }

    static synchronized String stash(String domain, String app, String user, String pass) {
        long now = SystemClock.elapsedRealtime();
        for (Iterator<Pending> it = PENDING.values().iterator(); it.hasNext(); ) {
            if (now - it.next().at > KEEP_MS) it.remove();
        }
        byte[] b = new byte[16];
        RNG.nextBytes(b);
        StringBuilder t = new StringBuilder();
        for (byte x : b) t.append(String.format("%02x", x));
        PENDING.put(t.toString(), new Pending(domain, app, user, pass));
        return t.toString();
    }

    private static synchronized Pending take(String token) {
        Pending p = token == null ? null : PENDING.remove(token);
        return p != null && SystemClock.elapsedRealtime() - p.at <= KEEP_MS ? p : null;
    }

    private Pending p;

    @Override
    protected void onCreate(Bundle saved) {
        super.onCreate(saved);
        p = take(getIntent().getStringExtra(X_TOKEN));
        if (p == null) { finish(); return; }
        buildFrame("Save login for " + targetName(p.domain, p.app));
        busy("Opening ONISM…");
        bg.execute(() -> {
            if (!Engine.ensureServer(getApplicationContext())) {
                ui(() -> busy("ONISM couldn't start. Open the ONISM app once, then try again."));
                return;
            }
            check();
        });
    }

    @Override
    protected void onDestroy() {
        p = null;
        super.onDestroy();
    }

    private JSONObject body(boolean dry) throws org.json.JSONException {
        return new JSONObject().put("domain", p.domain).put("app", p.domain.isEmpty() ? p.app : "")
                .put("user", p.user).put("pass", p.pass).put("dry", dry);
    }

    /** What would saving do? Runs on bg. */
    private void check() {
        try {
            JSONObject r = Api.post(this, "/api/autofill/save", body(true));
            ui(() -> {
                switch (r.optString("action")) {
                    case "same": done("Already saved in ONISM as “" + r.optString("title") + "”."); break;
                    case "update": showUpdate(r); break;
                    default: showNew(); break;
                }
            });
        } catch (Api.Err e) {
            if (e.locked()) ui(() -> showUnlock(this::check));
            else ui(() -> busy(e.getMessage()));
        } catch (org.json.JSONException e) {
            ui(() -> busy("Something went wrong"));
        }
    }

    private void showUpdate(JSONObject r) {
        body.removeAllViews();
        say("");
        String user = r.optString("user");
        body.addView(text("Update the password of “" + r.optString("title") + "”?", 17, true));
        TextView sub = text((user.isEmpty() ? "" : user + " · ") + targetName(p.domain, p.app), 14, false);
        sub.setAlpha(0.75f);
        body.addView(sub, wide(6));
        Button upd = button("Update password", true), asNew = button("Save as a new login", false), no = button("Not now", false);
        body.addView(upd, wide(14));
        body.addView(asNew, wide(8));
        body.addView(no, wide(8));
        upd.setOnClickListener(v -> save(r.optString("id"), null));
        asNew.setOnClickListener(v -> showNew());
        no.setOnClickListener(v -> finish());
    }

    private void showNew() {
        body.removeAllViews();
        say("");
        body.addView(text("Save a new login?", 17, true));
        String suggested = !p.domain.isEmpty() ? p.domain.replaceFirst("^www\\.", "") : appLabel(p.app, false);
        EditText title = field("Name", suggested);
        EditText user = field("Username", p.user);
        body.addView(label("NAME"), wide(12));
        body.addView(title, wide(4));
        body.addView(label("USERNAME"), wide(10));
        body.addView(user, wide(4));
        body.addView(label("PASSWORD"), wide(10));
        TextView dots = text(dots(p.pass.length()), 16, false);
        dots.setTextColor(0xFFE8435F);
        body.addView(dots, wide(4));
        Button yes = button("Save to ONISM", true), no = button("Not now", false);
        body.addView(yes, wide(14));
        body.addView(no, wide(8));
        yes.setOnClickListener(v -> {
            String t = title.getText().toString().trim();
            if (t.isEmpty()) { say("Give it a name"); return; }
            save(null, new String[]{t, user.getText().toString().trim()});
        });
        no.setOnClickListener(v -> finish());
    }

    /** id: update that login's password; else form = {title, user} for a new login. */
    private void save(String id, String[] form) {
        busy("Saving…");
        bg.execute(() -> {
            try {
                JSONObject b = body(false);
                if (id != null) b.put("id", id);
                else b.put("title", form[0]).put("user", form[1]);
                JSONObject r = Api.post(this, "/api/autofill/save", b);
                JSONObject item = r.optJSONObject("item");
                String t = item == null ? "" : item.optString("title");
                ui(() -> done(id != null ? "Password updated in “" + t + "”." : "Saved to ONISM as “" + t + "”."));
            } catch (Api.Err e) {
                if (e.locked()) ui(() -> showUnlock(() -> save(id, form)));
                else ui(() -> busy(e.getMessage()));
            } catch (org.json.JSONException e) {
                ui(() -> busy("Something went wrong"));
            }
        });
    }

    private void done(String msg) {
        busy(msg);
        body.postDelayed(this::finish, 1400);
    }

    private TextView label(String s) {
        TextView t = text(s, 11, true);
        t.setLetterSpacing(0.15f);
        t.setAlpha(0.6f);
        return t;
    }

    private static String dots(int n) {
        StringBuilder b = new StringBuilder();
        for (int i = 0; i < Math.min(n, 16); i++) b.append('•');
        return b + "  (" + n + " characters)";
    }
}
