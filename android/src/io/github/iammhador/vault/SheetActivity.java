package io.github.iammhador.vault;

import android.app.Activity;
import android.content.res.Configuration;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.os.Bundle;
import android.text.InputType;
import android.util.TypedValue;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowManager;
import android.view.inputmethod.EditorInfo;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import org.json.JSONObject;

import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * The small ONISM sheet shown over another app by autofill (FillActivity)
 * and by "Save to ONISM" (SaveActivity): the frame, a few styled views, and
 * unlocking with a fingerprint or the passphrase. Network calls go on bg.
 */
abstract class SheetActivity extends Activity {
    protected final ExecutorService bg = Executors.newSingleThreadExecutor();
    protected boolean dark;
    protected LinearLayout body;
    private TextView status;

    @Override
    protected void onCreate(Bundle saved) {
        super.onCreate(saved);
        // Passwords and the passphrase are on screen: no screenshots or recents preview.
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        dark = (getResources().getConfiguration().uiMode & Configuration.UI_MODE_NIGHT_MASK) == Configuration.UI_MODE_NIGHT_YES;
        setResult(RESULT_CANCELED);
    }

    @Override
    protected void onDestroy() {
        bg.shutdownNow();
        super.onDestroy();
    }

    /** ONISM, a line saying what this is for, a status line, then the body. */
    protected void buildFrame(String subtitle) {
        ScrollView sv = new ScrollView(this);
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        int p = dp(20);
        root.setPadding(p, p, p, p);
        root.setBackgroundColor(dark ? 0xFF141828 : 0xFFF2F4F9);
        TextView brand = text("ONISM", 13, true);
        brand.setLetterSpacing(0.12f);
        brand.setTextColor(0xFFE8435F);
        root.addView(brand);
        TextView who = text(subtitle, 15, false);
        who.setAlpha(0.75f);
        root.addView(who, wide(2));
        status = text("", 14, false);
        root.addView(status, wide(10));
        body = new LinearLayout(this);
        body.setOrientation(LinearLayout.VERTICAL);
        root.addView(body, wide(4));
        sv.addView(root);
        setContentView(sv);
        getWindow().setLayout(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
    }

    // ---------- unlocking ----------

    /** The passphrase box (and fingerprint, if turned on); runs then on bg once unlocked. */
    protected void showUnlock(Runnable then) {
        body.removeAllViews();
        say("");
        body.addView(text("ONISM is locked", 17, true));
        EditText pass = new EditText(this);
        pass.setHint("Passphrase");
        pass.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_PASSWORD);
        pass.setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS);
        pass.setSingleLine(true);
        pass.setImeOptions(EditorInfo.IME_ACTION_DONE);
        style(pass);
        body.addView(pass, wide(12));
        Button unlock = button("Unlock", true);
        body.addView(unlock, wide(10));
        final Runnable go = () -> {
            String p = pass.getText().toString();
            if (p.isEmpty()) return;
            pass.setText("");
            busy("Unlocking…");
            bg.execute(() -> unlockWith(p, then));
        };
        unlock.setOnClickListener(v -> go.run());
        pass.setOnEditorActionListener((v, a, e) -> { go.run(); return true; });
        if (Biometric.enabled(this)) {
            Button fp = button("Unlock with fingerprint", false);
            body.addView(fp, wide(8));
            fp.setOnClickListener(v -> fingerprint(then));
            fingerprint(then);
        } else {
            pass.requestFocus();
        }
    }

    private void fingerprint(Runnable then) {
        Biometric.unlock(this, new Biometric.Done() {
            public void ok(String p) { busy("Unlocking…"); bg.execute(() -> unlockWith(p, then)); }
            public void err(String why) {
                if ("changed".equals(why)) say("Fingerprints changed: type your passphrase.");
            }
        });
    }

    private void unlockWith(String pass, Runnable then) {
        try {
            Api.post(this, "/api/unlock", new JSONObject().put("passphrase", pass));
            then.run();
        } catch (Api.Err e) {
            ui(() -> { showUnlock(then); say(e.code.equals("wrong_passphrase") ? "Wrong passphrase" : e.getMessage()); });
        } catch (org.json.JSONException e) {
            ui(() -> busy("Something went wrong"));
        }
    }

    // ---------- small UI helpers ----------

    /** Clears the body and shows msg in the status line. */
    protected void busy(String msg) {
        if (body != null) body.removeAllViews();
        say(msg);
    }

    protected void say(String msg) { if (status != null) status.setText(msg == null ? "" : msg); }

    protected void ui(Runnable r) { runOnUiThread(() -> { if (!isFinishing() && !isDestroyed()) r.run(); }); }

    protected int fg() { return dark ? 0xFFF1F3FA : 0xFF12172A; }

    protected TextView text(String s, int sp, boolean bold) {
        TextView t = new TextView(this);
        t.setText(s);
        t.setTextSize(TypedValue.COMPLEX_UNIT_SP, sp);
        t.setTextColor(fg());
        if (bold) t.setTypeface(Typeface.DEFAULT_BOLD);
        return t;
    }

    protected Button button(String s, boolean primary) {
        Button b = new Button(this);
        b.setText(s);
        b.setAllCaps(false);
        b.setTextColor(primary ? Color.WHITE : fg());
        GradientDrawable g = new GradientDrawable();
        g.setCornerRadius(dp(14));
        g.setColor(primary ? 0xFFE8435F : (dark ? 0xFF272D45 : 0xFFE2E6F0));
        b.setBackground(g);
        b.setGravity(Gravity.CENTER);
        return b;
    }

    protected EditText field(String hint, String value) {
        EditText e = new EditText(this);
        e.setHint(hint);
        e.setText(value == null ? "" : value);
        e.setSingleLine(true);
        e.setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS);
        style(e);
        return e;
    }

    protected void style(EditText e) {
        e.setTextColor(fg());
        e.setHintTextColor(dark ? 0xFF8B93AE : 0xFF69718E);
        int p = dp(12);
        e.setPadding(p, p, p, p);
        e.setBackground(box(true));
    }

    protected GradientDrawable box(boolean field) {
        GradientDrawable g = new GradientDrawable();
        g.setCornerRadius(dp(field ? 10 : 14));
        g.setColor(dark ? 0xFF1E2337 : 0xFFFFFFFF);
        return g;
    }

    /** A tappable two-line card. */
    protected LinearLayout card(String title, String sub) {
        LinearLayout r = new LinearLayout(this);
        r.setOrientation(LinearLayout.VERTICAL);
        int p = dp(12);
        r.setPadding(p, p, p, p);
        r.setBackground(box(false));
        r.setClickable(true);
        r.addView(text(title, 16, true));
        if (sub != null && !sub.isEmpty()) {
            TextView s = text(sub, 13, false);
            s.setAlpha(0.7f);
            r.addView(s);
        }
        return r;
    }

    protected LinearLayout.LayoutParams wide(int topDp) {
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        lp.topMargin = dp(topDp);
        return lp;
    }

    protected int dp(int v) { return Math.round(v * getResources().getDisplayMetrics().density); }

    /** "github.com", or "Bank (com.bank.app)" for an app. */
    protected String targetName(String domain, String app) {
        if (domain != null && !domain.isEmpty()) return domain;
        return appLabel(app, true);
    }

    protected String appLabel(String app, boolean withPackage) {
        try {
            CharSequence l = getPackageManager().getApplicationLabel(getPackageManager().getApplicationInfo(app, 0));
            return withPackage ? l + " (" + app + ")" : l.toString();
        } catch (Exception e) {
            return app == null || app.isEmpty() ? "this app" : app;
        }
    }

    protected static String enc(String s) {
        try {
            return URLEncoder.encode(s == null ? "" : s, StandardCharsets.UTF_8.name());
        } catch (Exception e) {
            return "";
        }
    }
}
