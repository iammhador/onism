package io.github.iammhador.vault;

import android.content.ClipData;
import android.content.Intent;
import android.content.ClipDescription;
import android.content.ClipboardManager;
import android.content.Context;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.os.PersistableBundle;
import android.webkit.JavascriptInterface;

import org.json.JSONObject;

/** window.VaultNative in the web screens. */
final class NativeBridge {
    private static final String LABEL = ClipClearReceiver.LABEL;
    private final Context ctx;
    private final AppActivity act;
    private final Handler main = new Handler(Looper.getMainLooper());

    NativeBridge(AppActivity a) { act = a; ctx = a.getApplicationContext(); }

    /** Only the engine's own page may use the bridge. */
    private boolean ours() {
        String u = act.pageUrl;
        return u != null && u.startsWith(Engine.ORIGIN + "/");
    }

    /** Calls window.vaultBio(kind, value) in the page. */
    private void toPage(String kind, String value) {
        main.post(() -> act.js("window.vaultBio && window.vaultBio(" + JSONObject.quote(kind) + "," + JSONObject.quote(value) + ")"));
    }

    /**
     * Save: writes a file (base64) to Downloads/Onism. Open: lends it to
     * another app from the private cache (no copy in shared storage), for
     * PDFs and documents. Returns false on failure.
     */
    @JavascriptInterface
    public boolean saveFile(final String name, final String mime, final String b64, final boolean open) {
        if (!ours()) return false;
        try {
            byte[] data = android.util.Base64.decode(b64, android.util.Base64.DEFAULT);
            if (open) {
                final android.net.Uri u = OpenProvider.put(ctx, name, mime == null || mime.isEmpty() ? "application/octet-stream" : mime, data);
                main.post(() -> {
                    Intent i = new Intent(Intent.ACTION_VIEW).setDataAndType(u, mime).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
                    try { act.startActivity(Intent.createChooser(i, null)); } catch (Exception ignored) {}
                });
                return true;
            }
            android.content.ContentValues cv = new android.content.ContentValues();
            String safe = name.replaceAll("[\\/:*?\"<>|\u0000-\u001f]", "_");
            cv.put(android.provider.MediaStore.MediaColumns.DISPLAY_NAME, safe.isEmpty() ? "file" : safe);
            cv.put(android.provider.MediaStore.MediaColumns.MIME_TYPE, mime == null || mime.isEmpty() ? "application/octet-stream" : mime);
            cv.put(android.provider.MediaStore.MediaColumns.RELATIVE_PATH, android.os.Environment.DIRECTORY_DOWNLOADS + "/Onism");
            android.content.ContentResolver cr = ctx.getContentResolver();
            final android.net.Uri uri = cr.insert(android.provider.MediaStore.Downloads.EXTERNAL_CONTENT_URI, cv);
            if (uri == null) return false;
            try (java.io.OutputStream os = cr.openOutputStream(uri)) {
                if (os == null) return false;
                os.write(data);
            }
            return true;
        } catch (Exception e) {
            return false;
        }
    }

    /** Glyph lights (Nothing phones): available, on/off, and a test blink. */
    @JavascriptInterface
    public boolean glyphSupported() { return ours() && GlyphLights.supported(); }

    @JavascriptInterface
    public boolean glyphEnabled() { return ours() && GlyphLights.enabled(ctx); }

    @JavascriptInterface
    public void setGlyph(boolean on) { if (ours()) GlyphLights.setEnabled(ctx, on); }

    @JavascriptInterface
    public void glyphTest() { if (ours()) GlyphLights.blink(ctx); }

    @JavascriptInterface
    public boolean glyphCountdown() { return ours() && GlyphLights.countdownOn(ctx); }

    @JavascriptInterface
    public void setGlyphCountdown(boolean on) { if (ours()) GlyphLights.setCountdown(ctx, on); }

    /** Opens the phone's settings (Glyph Interface lives there on Nothing phones). */
    @JavascriptInterface
    public void openGlyphSettings() {
        if (!ours()) return;
        main.post(() -> {
            try { act.startActivity(new Intent(android.provider.Settings.ACTION_SETTINGS)); } catch (Exception ignored) {}
        });
    }

    /**
     * Opens ssh://user@host:port in an SSH app (Termius, JuiceSSH,
     * ConnectBot…). False when no app on the phone handles ssh links.
     */
    @JavascriptInterface
    public boolean openSsh(final String uri) {
        if (!ours() || uri == null || !uri.matches("ssh://[A-Za-z0-9._-]+@[A-Za-z0-9.:\\[\\]-]+:[0-9]{1,5}")) return false;
        final Intent i = new Intent(Intent.ACTION_VIEW, android.net.Uri.parse(uri)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        if (i.resolveActivity(ctx.getPackageManager()) == null) return false;
        main.post(() -> { try { act.startActivity(i); } catch (Exception ignored) {} });
        return true;
    }

    /** The page's light/dark choice, for the status and navigation bars. */
    @JavascriptInterface
    public void setLook(final boolean light) {
        if (!ours()) return;
        main.post(() -> act.applyLook(light));
    }

    /** Opens Android's share sheet (LocalSend, chat apps…) with plain text. */
    @JavascriptInterface
    public void share(final String title, final String text) {
        if (!ours()) return;
        main.post(() -> {
            Intent i = new Intent(Intent.ACTION_SEND).setType("text/plain")
                    .putExtra(Intent.EXTRA_SUBJECT, title).putExtra(Intent.EXTRA_TEXT, text);
            act.startActivity(Intent.createChooser(i, title));
        });
    }

    /** The launcher icons this build ships; the first is the usual one. */
    private static final String[] ICONS = {"oni", "cat", "sunset", "owl", "fox", "bear", "dog", "robot", "knight", "shield"};

    private static android.content.ComponentName iconAlias(Context ctx, String name) {
        String cls = ICONS[0].equals(name) ? "MainActivity" : "Icon" + Character.toUpperCase(name.charAt(0)) + name.substring(1);
        return new android.content.ComponentName(ctx, "io.github.iammhador.vault." + cls);
    }

    private static boolean iconOn(Context ctx, String name) {
        int st = ctx.getPackageManager().getComponentEnabledSetting(iconAlias(ctx, name));
        return st == android.content.pm.PackageManager.COMPONENT_ENABLED_STATE_ENABLED
                || (st == android.content.pm.PackageManager.COMPONENT_ENABLED_STATE_DEFAULT && ICONS[0].equals(name));
    }

    /**
     * Makes sure ONISM has a launcher icon: if the chosen one is no longer in
     * this build (an update dropped it), the usual one comes back. Run when
     * the app opens and after every update.
     */
    static void fixIcon(Context ctx) {
        try {
            for (String n : ICONS) if (iconOn(ctx, n)) return;
            ctx.getPackageManager().setComponentEnabledSetting(iconAlias(ctx, ICONS[0]),
                    android.content.pm.PackageManager.COMPONENT_ENABLED_STATE_DEFAULT, android.content.pm.PackageManager.DONT_KILL_APP);
        } catch (Exception e) {
            // nothing more to try
        }
    }

    /** Settings → App icon: which launcher icon is on. */
    @JavascriptInterface
    public String appIcon() {
        if (!ours()) return "";
        for (String n : ICONS) if (iconOn(ctx, n)) return n;
        return ICONS[0];
    }

    /** Switches the launcher icon: the chosen entry goes on first, then the others off. */
    @JavascriptInterface
    public boolean setAppIcon(String name) {
        if (!ours() || name == null || !java.util.Arrays.asList(ICONS).contains(name)) return false;
        android.content.pm.PackageManager pm = ctx.getPackageManager();
        try {
            pm.setComponentEnabledSetting(iconAlias(ctx, name), android.content.pm.PackageManager.COMPONENT_ENABLED_STATE_ENABLED, android.content.pm.PackageManager.DONT_KILL_APP);
            for (String n : ICONS) {
                if (!n.equals(name)) pm.setComponentEnabledSetting(iconAlias(ctx, n), android.content.pm.PackageManager.COMPONENT_ENABLED_STATE_DISABLED, android.content.pm.PackageManager.DONT_KILL_APP);
            }
            return true;
        } catch (Exception e) {
            return false;
        }
    }

    /**
     * Your own picture as an ONISM icon: Android only lets an app switch
     * between icons it ships, so this asks the launcher to add a home screen
     * shortcut that opens ONISM and shows the picture (a square PNG, base64).
     */
    @JavascriptInterface
    public boolean pinIcon(String b64, String label) {
        if (!ours() || b64 == null) return false;
        try {
            android.content.pm.ShortcutManager sm = ctx.getSystemService(android.content.pm.ShortcutManager.class);
            if (sm == null || !sm.isRequestPinShortcutSupported() || b64.length() > 4_000_000) return false;
            byte[] raw = android.util.Base64.decode(b64, android.util.Base64.DEFAULT);
            android.graphics.Bitmap bmp = android.graphics.BitmapFactory.decodeByteArray(raw, 0, raw.length);
            if (bmp == null) return false;
            String name = label == null || label.trim().isEmpty() ? "ONISM" : label.trim();
            if (name.length() > 24) name = name.substring(0, 24);
            android.content.pm.ShortcutInfo si = new android.content.pm.ShortcutInfo.Builder(ctx, "own-" + System.currentTimeMillis())
                    .setShortLabel(name)
                    .setIcon(android.graphics.drawable.Icon.createWithAdaptiveBitmap(bmp))
                    .setIntent(new Intent(ctx, AppActivity.class).setAction(Intent.ACTION_MAIN))
                    .build();
            return sm.requestPinShortcut(si, null);
        } catch (Exception e) {
            return false;
        }
    }

    /** Asks the launcher to put the Onism widget on the home screen. */
    @JavascriptInterface
    public boolean addWidget() {
        if (!ours()) return false;
        android.appwidget.AppWidgetManager m = android.appwidget.AppWidgetManager.getInstance(ctx);
        if (m == null || !m.isRequestPinAppWidgetSupported()) return false;
        return m.requestPinAppWidget(new android.content.ComponentName(ctx, VaultWidget.class), null, null);
    }

    /** Autofill: can this phone use an autofill service, and is it ONISM? */
    @JavascriptInterface
    public boolean autofillSupported() {
        if (!ours()) return false;
        android.view.autofill.AutofillManager m = ctx.getSystemService(android.view.autofill.AutofillManager.class);
        return m != null && m.isAutofillSupported();
    }

    @JavascriptInterface
    public boolean autofillEnabled() {
        if (!ours()) return false;
        android.view.autofill.AutofillManager m = ctx.getSystemService(android.view.autofill.AutofillManager.class);
        return m != null && m.hasEnabledAutofillServices();
    }

    /** What happened on the last login screen (FillService.note), or "". */
    @JavascriptInterface
    public String autofillLast() { return ours() ? FillService.lastNote(ctx) : ""; }

    /**
     * A short haptic tick ("tick": copy, "confirm": saved or unlocked,
     * "reject": wrong passphrase). Uses the phone's own haptic setting.
     */
    @JavascriptInterface
    public void haptic(String kind) {
        if (!ours()) return;
        main.post(() -> {
            android.view.View v = act.getWindow() == null ? null : act.getWindow().getDecorView();
            if (v == null) return;
            int c = android.view.HapticFeedbackConstants.CLOCK_TICK;
            if (Build.VERSION.SDK_INT >= 30) {
                if ("confirm".equals(kind)) c = android.view.HapticFeedbackConstants.CONFIRM;
                else if ("reject".equals(kind)) c = android.view.HapticFeedbackConstants.REJECT;
            } else if (!"tick".equals(kind)) {
                c = android.view.HapticFeedbackConstants.LONG_PRESS;
            }
            v.performHapticFeedback(c);
        });
    }

    /** Opens Chrome (to turn on "Autofill using another service"). False when it isn't installed. */
    @JavascriptInterface
    public boolean openChrome() {
        if (!ours()) return false;
        final Intent i = ctx.getPackageManager().getLaunchIntentForPackage("com.android.chrome");
        if (i == null) return false;
        main.post(() -> { try { act.startActivity(i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)); } catch (Exception ignored) {} });
        return true;
    }

    /** Android's "choose autofill service" screen, with ONISM proposed. */
    @JavascriptInterface
    public void openAutofillSettings() {
        if (!ours()) return;
        main.post(() -> {
            try {
                act.startActivity(new Intent(android.provider.Settings.ACTION_REQUEST_SET_AUTOFILL_SERVICE)
                        .setData(android.net.Uri.parse("package:" + ctx.getPackageName())));
            } catch (Exception e) {
                try { act.startActivity(new Intent(android.provider.Settings.ACTION_SETTINGS)); } catch (Exception ignored) {}
            }
        });
    }

    @JavascriptInterface
    public boolean bioAvailable() { return ours() && Biometric.available(ctx); }

    @JavascriptInterface
    public boolean bioEnabled() { return ours() && Biometric.enabled(ctx); }

    @JavascriptInterface
    public void bioDisable() {
        if (!ours()) return; Biometric.disable(ctx); }

    /** Turns fingerprint unlock on for this passphrase (after a fingerprint). */
    @JavascriptInterface
    public void bioEnable(final String pass) {
        if (!ours()) return;
        main.post(() -> Biometric.enable(act, pass, new Biometric.Done() {
            public void ok(String v) { toPage("enabled", ""); }
            public void err(String why) { toPage("error", why); }
        }));
    }

    /** Fingerprint, then hands the passphrase to the page to unlock. */
    @JavascriptInterface
    public void bioUnlock() {
        if (!ours()) return;
        main.post(() -> Biometric.unlock(act, new Biometric.Done() {
            public void ok(String v) { toPage("pass", v); }
            public void err(String why) { toPage("error", why); }
        }));
    }

    /**
     * Copies a value. Secrets are marked sensitive, so the keyboard's
     * clipboard preview and history hide them. After `seconds` the clipboard
     * is cleared if it still holds what vault put there.
     */
    @JavascriptInterface
    public void copy(final String value, final boolean secret, final int seconds) {
        if (!ours()) return;
        main.post(() -> {
            ClipboardManager cm = ctx.getSystemService(ClipboardManager.class);
            if (cm == null) return;
            ClipData clip = ClipData.newPlainText(LABEL, value);
            if (secret) {
                PersistableBundle extras = new PersistableBundle();
                extras.putBoolean(Build.VERSION.SDK_INT >= 33 ? ClipDescription.EXTRA_IS_SENSITIVE : "android.content.extra.IS_SENSITIVE", true);
                clip.getDescription().setExtras(extras);
            }
            cm.setPrimaryClip(clip);
            int secs = seconds <= 0 ? 20 : Math.min(seconds, 600);
            // A system alarm too: it still clears the copy if Android closes
            // ONISM before the timer below runs.
            ClipClearReceiver.schedule(ctx, secs);
            main.postDelayed(() -> { ClipClearReceiver.clear(ctx.getApplicationContext()); ClipClearReceiver.cancel(ctx); }, secs * 1000L);
        });
    }

    // ---------- Servers screen ----------

    /** A terminal got (true) or lost the focus: plain keyboard while it has it. */
    @JavascriptInterface
    public void termFocus(final boolean on) {
        termMode(on ? TermWebView.PLAIN : TermWebView.PAGE);
    }

    /** The terminal's keyboard: 0 a normal page, 1 plain keys, 2 suggestions without autocorrect. */
    @JavascriptInterface
    public void termMode(final int mode) {
        if (!ours()) return;
        main.post(() -> { if (act.web != null) act.web.setMode(mode); });
    }

    /**
     * Opens a web address outside the app (a port forward's page in Chrome:
     * the WebView itself never loads other local ports).
     */
    @JavascriptInterface
    public boolean openExternal(final String url) {
        if (!ours() || url == null || !url.matches("https?://[^\\s]{1,2000}")) return false;
        final Intent i = new Intent(Intent.ACTION_VIEW, android.net.Uri.parse(url)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        if (ctx.getPackageManager().getLaunchIntentForPackage("com.android.chrome") != null) i.setPackage("com.android.chrome");
        main.post(() -> {
            try { act.startActivity(i); } catch (Exception e) {
                try { act.startActivity(i.setPackage(null)); } catch (Exception ignored) {}
            }
        });
        return true;
    }

    /** A computer's screen is open (screen.js): stay awake, hide the bars, and turn sideways if asked. */
    @JavascriptInterface
    public void screenView(final boolean on, final boolean sideways) {
        if (!ours()) return;
        main.post(() -> act.screenView(on, sideways));
    }

    /** Terminals or forwards opened: keep ONISM running while they're open. */
    @JavascriptInterface
    public void sessionsChanged() {
        if (!ours()) return;
        SessionService.kick(ctx);
    }

    /** Claude live: check the Claude computers every minute (ongoing notification). */
    @JavascriptInterface
    public boolean claudeLive() { return ours() && SessionService.claudeLive(ctx); }

    @JavascriptInterface
    public void setClaudeLive(boolean on) {
        if (!ours()) return;
        SessionService.setClaudeLive(ctx, on);
    }
}
