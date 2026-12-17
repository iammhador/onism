package io.github.iammhador.vault;

import android.app.assist.AssistStructure;
import android.text.InputType;
import android.util.Pair;
import android.view.View;
import android.view.autofill.AutofillId;
import android.view.ViewStructure;

import java.util.List;
import java.util.Locale;

/**
 * The username, password and one-time-code boxes on the screen that asked
 * for autofill, plus where that screen comes from: the web page's domain (in
 * a browser) and the app's package name.
 */
final class FillFields {
    AutofillId user, pass, otp;
    /** A "new password" box (sign-up, change password): what to save. On a
     *  change-password form pass is the current one (what to fill). */
    AutofillId newPass;
    String domain = "";
    String app = "";
    /** The last plain text box seen before the password, for pages without hints. */
    private AutofillId lastText;
    private boolean passIsNew;

    /** The box whose text is worth saving: the new password when there is one. */
    AutofillId saveId() { return newPass != null ? newPass : pass; }

    boolean empty() { return user == null && pass == null && otp == null; }

    /** True when the screen is for a one-time code only (a 2FA page). */
    boolean otpOnly() { return otp != null && user == null && pass == null; }

    /** The text in box id on the latest screen (visible or not), or "". */
    static String textOf(java.util.List<android.service.autofill.FillContext> ctxs, AutofillId id) {
        if (id == null) return "";
        for (int i = ctxs.size() - 1; i >= 0; i--) {
            AssistStructure st = ctxs.get(i).getStructure();
            for (int w = 0; w < st.getWindowNodeCount(); w++) {
                String v = find(st.getWindowNodeAt(w).getRootViewNode(), id);
                if (v != null) return v;
            }
        }
        return "";
    }

    private static String find(AssistStructure.ViewNode n, AutofillId id) {
        if (n == null) return null;
        if (id.equals(n.getAutofillId())) {
            android.view.autofill.AutofillValue v = n.getAutofillValue();
            return v != null && v.isText() ? v.getTextValue().toString() : "";
        }
        for (int i = 0; i < n.getChildCount(); i++) {
            String v = find(n.getChildAt(i), id);
            if (v != null) return v;
        }
        return null;
    }

    /** Browsers: the only apps whose claim "this page is example.com" is
     *  believed. Any app can label its own screen with a web domain, so for
     *  the others the domain is dropped and the app itself is matched (an
     *  unknown app gets the search, with a confirm that names it). Keep in
     *  step with `browsers` in internal/cli/api_autofill.go. */
    private static final java.util.Set<String> BROWSERS = new java.util.HashSet<>(java.util.Arrays.asList(
            "com.android.chrome", "com.chrome.beta", "com.chrome.dev", "com.chrome.canary",
            "org.mozilla.firefox", "org.mozilla.firefox_beta", "org.mozilla.fenix", "org.mozilla.focus",
            "com.brave.browser", "com.microsoft.emmx", "com.opera.browser", "com.opera.mini.native",
            "com.sec.android.app.sbrowser", "com.duckduckgo.mobile.android", "com.kiwibrowser.browser",
            "com.vivaldi.browser", "app.vanadium.browser", "org.bromite.bromite", "com.nothing.browser",
            "com.android.browser"));

    static FillFields parse(AssistStructure st) {
        FillFields f = new FillFields();
        if (st.getActivityComponent() != null) f.app = st.getActivityComponent().getPackageName();
        for (int i = 0; i < st.getWindowNodeCount(); i++) {
            f.walk(st.getWindowNodeAt(i).getRootViewNode());
        }
        // A page over plain http, or a domain claimed by an app that isn't a
        // browser: not trusted to pick a login on its own.
        if (!BROWSERS.contains(f.app) || "http".equals(f.scheme)) f.domain = "";
        return f;
    }

    private String scheme = "";

    private void walk(AssistStructure.ViewNode n) {
        if (n == null || n.getVisibility() != View.VISIBLE) return;
        if (domain.isEmpty() && n.getWebDomain() != null && !n.getWebDomain().isEmpty()) {
            domain = n.getWebDomain().toLowerCase(Locale.ROOT);
            if (android.os.Build.VERSION.SDK_INT >= 28 && n.getWebScheme() != null) scheme = n.getWebScheme().toLowerCase(Locale.ROOT);
        }
        if (n.getAutofillId() != null && n.getAutofillType() == View.AUTOFILL_TYPE_TEXT) classify(n);
        for (int i = 0; i < n.getChildCount(); i++) walk(n.getChildAt(i));
    }

    private void classify(AssistStructure.ViewNode n) {
        AutofillId id = n.getAutofillId();
        String kind = fromHints(n.getAutofillHints());
        if (kind == null) kind = fromHtml(n.getHtmlInfo());
        // An app's own box: its id and label speak before its type. A hidden
        // box labelled "CVV" or "PIN" is not a password; one labelled "New
        // password" or "Confirm" is what to save, not what to fill.
        String words = (n.getIdEntry() == null ? "" : n.getIdEntry()) + " " + (n.getHint() == null ? "" : n.getHint());
        if (kind == null && n.getHtmlInfo() == null && cardWords(words)) kind = "skip";
        if (kind == null) kind = fromInputType(n.getInputType());
        if ("pass".equals(kind) && n.getHtmlInfo() == null && newWords(words)) kind = "newpass";
        if (kind == null) kind = fromWords(n.getIdEntry(), n.getHint());
        if ("skip".equals(kind)) return; // a PIN or a card's number or code: never filled or saved
        if (kind == null) {
            // A visible text box we can't name: maybe the username of a
            // page without hints (it usually comes right before the password).
            int cls = n.getInputType() & InputType.TYPE_MASK_CLASS;
            if (cls == InputType.TYPE_CLASS_TEXT || n.getHtmlInfo() != null) lastText = id;
            return;
        }
        switch (kind) {
            case "user":
                if (user == null) user = id;
                break;
            case "newpass":
                if (newPass == null) newPass = id; // the first: "confirm" comes after
                if (pass == null) { pass = id; passIsNew = true; }
                break;
            case "pass":
                if (pass == null || passIsNew) { pass = id; passIsNew = false; }
                if (user == null && lastText != null) user = lastText;
                break;
            case "otp":
                if (otp == null) otp = id;
                break;
        }
    }

    private static String fromHints(String[] hints) {
        if (hints == null) return null;
        for (String h : hints) {
            if (h == null) continue;
            String x = h.toLowerCase(Locale.ROOT);
            // Android's own guess from the box's type (any hidden box,
            // a PIN or a card code too), not the app's word: the label and
            // the type decide below.
            if (x.equals("passwordauto")) continue;
            if (x.contains("creditcard") || x.startsWith("cc-") || x.equals("pin") || x.contains("giftcard")) return "skip";
            if (x.contains("otp") || x.contains("one-time-code") || x.contains("onetimecode") || x.contains("2fa")) return "otp";
            if (x.equals("new-password") || x.equals("newpassword")) return "newpass";
            if (x.contains("password")) return "pass";
            if (x.contains("username") || x.contains("email") || x.equals("phone") || x.contains("phonenumber")) return "user";
        }
        return null;
    }

    private static String fromHtml(ViewStructure.HtmlInfo html) {
        if (html == null || !"input".equalsIgnoreCase(html.getTag())) return null;
        List<Pair<String, String>> attrs = html.getAttributes();
        if (attrs == null) return null;
        String type = "", ac = "", words = "";
        for (Pair<String, String> a : attrs) {
            if (a.first == null || a.second == null) continue;
            String k = a.first.toLowerCase(Locale.ROOT), v = a.second.toLowerCase(Locale.ROOT);
            switch (k) {
                case "type": type = v; break;
                case "autocomplete": ac = v; break;
                case "name": case "id": case "placeholder": case "aria-label": words += " " + v; break;
            }
        }
        if (ac.startsWith("cc-") || ac.contains(" cc-") || cardWords(words)) return "skip";
        if (ac.contains("one-time-code")) return "otp";
        if (ac.contains("new-password")) return "newpass";
        if (ac.contains("current-password")) return "pass";
        if (type.equals("password")) return newWords(words) ? "newpass" : "pass";
        if (ac.contains("username") || ac.equals("email") || type.equals("email")) return "user";
        if (type.equals("hidden") || type.equals("submit") || type.equals("checkbox") || type.equals("search")) return null;
        return fromWords(words, null);
    }

    private static String fromInputType(int t) {
        int cls = t & InputType.TYPE_MASK_CLASS, var = t & InputType.TYPE_MASK_VARIATION;
        if (cls == InputType.TYPE_CLASS_TEXT) {
            if (var == InputType.TYPE_TEXT_VARIATION_PASSWORD || var == InputType.TYPE_TEXT_VARIATION_WEB_PASSWORD
                    || var == InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD) return "pass";
            if (var == InputType.TYPE_TEXT_VARIATION_EMAIL_ADDRESS || var == InputType.TYPE_TEXT_VARIATION_WEB_EMAIL_ADDRESS) return "user";
        }
        // A hidden number box is a PIN (an app lock, a card): not a login.
        if (cls == InputType.TYPE_CLASS_NUMBER && var == InputType.TYPE_NUMBER_VARIATION_PASSWORD) return "skip";
        return null;
    }

    private static final java.util.regex.Pattern CARD = java.util.regex.Pattern.compile(
            "(^|[^a-z])(cvc|cvv|cvn|csc|cvc2|cvv2|pin|pincode|upi ?pin|card ?number|cardnumber|card ?code|expiry|exp ?date)([^a-z]|$)|card[ _-]?(number|no|code|cvc|cvv|pin)|credit ?card|debit ?card|pin[_-]?code");

    /** Words of a card form or a PIN box. "pin" only as its own word: not "shipping". */
    static boolean cardWords(String w) {
        return w != null && CARD.matcher(w.toLowerCase(Locale.ROOT)).find();
    }

    private static final java.util.regex.Pattern NEW = java.util.regex.Pattern.compile(
            "new[ _-]?pass|newpass|pass(word)?[ _-]?new|confirm|repeat|retype|re-enter|reenter|again|verify[ _-]?pass|create[ _-]?pass|choose[ _-]?pass|set[ _-]?pass");

    /** Words of a box for a new password (sign-up, change, confirm). */
    static boolean newWords(String w) {
        return w != null && NEW.matcher(w.toLowerCase(Locale.ROOT)).find();
    }

    private static String fromWords(String idEntry, CharSequence hint) {
        String w = ((idEntry == null ? "" : idEntry) + " " + (hint == null ? "" : hint)).toLowerCase(Locale.ROOT);
        if (w.trim().isEmpty()) return null;
        if (cardWords(w)) return "skip";
        if (w.contains("otp") || w.contains("2fa") || w.contains("totp") || w.contains("one-time") || w.contains("verification code")
                || w.contains("authenticator") || w.contains("security code")) return "otp";
        if (w.contains("search")) return null;
        if (w.contains("pass") || w.contains("pwd")) return newWords(w) ? "newpass" : "pass";
        if (w.contains("user") || w.contains("email") || w.contains("e-mail") || w.contains("login") || w.contains("account")) return "user";
        return null;
    }
}
