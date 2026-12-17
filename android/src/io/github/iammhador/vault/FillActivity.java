package io.github.iammhador.vault;

import android.content.Context;
import android.content.Intent;
import android.os.Bundle;
import android.service.autofill.Dataset;
import android.text.Editable;
import android.text.InputType;
import android.text.TextWatcher;
import android.view.View;
import android.view.autofill.AutofillId;
import android.view.autofill.AutofillManager;
import android.view.autofill.AutofillValue;
import android.widget.Button;
import android.widget.CheckBox;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;

import org.json.JSONArray;
import org.json.JSONObject;

/**
 * Opens when an ONISM autofill suggestion is tapped. It unlocks ONISM if
 * needed (fingerprint or passphrase), lets the person pick a login when the
 * suggestion was "Search" or "Unlock", fetches the values, and hands them
 * back to Android to fill. A login picked for a site or app it isn't saved
 * for is filled only after a clear confirmation.
 */
public class FillActivity extends SheetActivity {
    private static final String X_USER = "user", X_PASS = "pass", X_OTP = "otp", X_DOMAIN = "domain", X_APP = "app",
            X_ID = "id", X_OTP_ONLY = "otpOnly";

    private AutofillId userId, passId, otpId;
    private String domain, app, itemId;
    private boolean otpOnly;
    private EditText search;
    private LinearLayout list;
    private int searchSeq;

    /** The intent a suggestion opens. id: the login to fill; null: pick one. */
    static Intent intent(Context c, FillFields f, String id, boolean matched) {
        Intent i = new Intent(c, FillActivity.class);
        if (f.user != null) i.putExtra(X_USER, f.user);
        if (f.pass != null) i.putExtra(X_PASS, f.pass);
        if (f.otp != null) i.putExtra(X_OTP, f.otp);
        i.putExtra(X_DOMAIN, f.domain).putExtra(X_APP, f.app).putExtra(X_OTP_ONLY, f.otpOnly());
        if (id != null && matched) i.putExtra(X_ID, id);
        return i;
    }

    @Override
    protected void onCreate(Bundle saved) {
        super.onCreate(saved);
        Intent in = getIntent();
        userId = in.getParcelableExtra(X_USER);
        passId = in.getParcelableExtra(X_PASS);
        otpId = in.getParcelableExtra(X_OTP);
        domain = in.getStringExtra(X_DOMAIN) == null ? "" : in.getStringExtra(X_DOMAIN);
        app = in.getStringExtra(X_APP) == null ? "" : in.getStringExtra(X_APP);
        itemId = in.getStringExtra(X_ID);
        otpOnly = in.getBooleanExtra(X_OTP_ONLY, false);
        buildFrame((otpOnly ? "2FA code for " : "Login for ") + targetName(domain, app));
        busy("Opening ONISM…");
        bg.execute(() -> {
            if (!Engine.ensureServer(getApplicationContext())) {
                ui(() -> busy("ONISM couldn't start. Open the ONISM app once, then try again."));
                return;
            }
            if (itemId != null) fill(itemId, true, false);
            else loadMatches();
        });
    }

    private String query() { return "/api/autofill?domain=" + enc(domain) + "&app=" + enc(domain.isEmpty() ? app : ""); }

    // ---------- steps ----------

    /** The logins saved for this site or app, then a search box for any other. */
    private void loadMatches() {
        try {
            JSONArray items = Api.get(this, query()).optJSONArray("items");
            ui(() -> showPicker(items == null ? new JSONArray() : items));
        } catch (Api.Err e) {
            if (e.locked()) ui(() -> showUnlock(this::loadMatches));
            else ui(() -> busy(e.getMessage()));
        }
    }

    private void runSearch(String q) {
        final int seq = ++searchSeq;
        bg.execute(() -> {
            try {
                String path = q.trim().isEmpty() ? query() : query() + "&q=" + enc(q.trim());
                JSONArray items = Api.get(this, path).optJSONArray("items");
                ui(() -> { if (seq == searchSeq) fillList(items == null ? new JSONArray() : items); });
            } catch (Api.Err e) {
                if (e.locked()) ui(() -> showUnlock(() -> runSearch(q)));
            }
        });
    }

    /** Fetches the values and gives them to Android. Runs on bg. */
    private void fill(String id, boolean matched, boolean remember) {
        try {
            if (remember && !matched) {
                JSONObject b = new JSONObject().put("id", id);
                if (!domain.isEmpty()) b.put("domain", domain); else b.put("app", app);
                try { Api.post(this, "/api/autofill/remember", b); } catch (Api.Err ignored) { /* still fill */ }
            }
            JSONObject v = Api.post(this, "/api/autofill/values", new JSONObject().put("id", id));
            ui(() -> finishWith(v));
        } catch (Api.Err e) {
            if (e.locked()) ui(() -> showUnlock(() -> fill(id, matched, remember)));
            else ui(() -> busy(e.getMessage()));
        } catch (org.json.JSONException e) {
            ui(() -> busy("Something went wrong"));
        }
    }

    @SuppressWarnings("deprecation")
    private void finishWith(JSONObject v) {
        String user = v.optString("user"), pass = v.optString("pass"), otp = v.optString("otp");
        String title = v.optString("title", "ONISM");
        Dataset.Builder b = new Dataset.Builder(FillService.presentation(this, title, ""));
        boolean any = false;
        if (userId != null && !user.isEmpty()) { b.setValue(userId, AutofillValue.forText(user)); any = true; }
        if (passId != null && !pass.isEmpty()) { b.setValue(passId, AutofillValue.forText(pass)); any = true; }
        if (otpId != null && !otp.isEmpty()) { b.setValue(otpId, AutofillValue.forText(otp)); any = true; }
        if (!any) {
            busy(otpOnly ? title + " has no 2FA key. Add one in ONISM (Edit → 2FA key)." : title + " has nothing to fill here.");
            return;
        }
        setResult(RESULT_OK, new Intent().putExtra(AutofillManager.EXTRA_AUTHENTICATION_RESULT, b.build()));
        finish();
    }

    // ---------- screens ----------

    private void showPicker(JSONArray matches) {
        body.removeAllViews();
        say("");
        search = field("Search ONISM", "");
        search.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS);
        body.addView(search, wide(4));
        list = new LinearLayout(this);
        list.setOrientation(LinearLayout.VERTICAL);
        body.addView(list, wide(8));
        search.addTextChangedListener(new TextWatcher() {
            public void beforeTextChanged(CharSequence s, int a, int b, int c) {}
            public void onTextChanged(CharSequence s, int a, int b, int c) {}
            public void afterTextChanged(Editable s) { runSearch(s.toString()); }
        });
        fillList(matches);
        if (matches.length() == 0) search.requestFocus();
    }

    private void fillList(JSONArray items) {
        list.removeAllViews();
        if (items.length() == 0) {
            list.addView(text(search.getText().length() == 0
                    ? "Nothing saved for " + targetName(domain, app) + " yet. Search for the login."
                    : "No login matches.", 14, false));
            return;
        }
        for (int i = 0; i < items.length(); i++) {
            JSONObject it = items.optJSONObject(i);
            if (it == null) continue;
            if (otpOnly && !it.optBoolean("has_totp")) continue;
            String sub = it.optString("user");
            sub = (sub.isEmpty() ? "" : sub + " · ") + it.optString("where");
            if (otpOnly) sub = "2FA code · " + sub;
            View r = card(it.optString("title"), sub);
            r.setOnClickListener(v -> {
                if (it.optBoolean("matched")) { busy("Filling…"); bg.execute(() -> fill(it.optString("id"), true, false)); }
                else confirm(it);
            });
            list.addView(r, wide(6));
        }
    }

    /** A login that isn't saved for this site or app: say so plainly before filling. */
    private void confirm(JSONObject it) {
        body.removeAllViews();
        say("");
        body.addView(text("Fill “" + it.optString("title") + "” into " + targetName(domain, app) + "?", 17, true));
        TextView warn = text(!domain.isEmpty()
                ? "This login isn't saved for " + domain + ". Check the address: a look-alike website can steal passwords."
                : "This login isn't saved for this app yet.", 14, false);
        warn.setTextColor(0xFFE5484D);
        body.addView(warn, wide(8));
        CheckBox remember = new CheckBox(this);
        remember.setText(!domain.isEmpty() ? "Remember for " + domain : "Remember for this app");
        remember.setChecked(domain.isEmpty()); // apps only match once remembered
        remember.setTextColor(fg());
        body.addView(remember, wide(10));
        Button yes = button("Fill", true), no = button("Back", false);
        body.addView(yes, wide(10));
        body.addView(no, wide(6));
        yes.setOnClickListener(v -> {
            boolean rem = remember.isChecked();
            busy("Filling…");
            bg.execute(() -> fill(it.optString("id"), false, rem));
        });
        no.setOnClickListener(v -> { busy("…"); bg.execute(this::loadMatches); });
    }
}
