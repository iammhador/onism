package io.github.iammhador.vault;

import android.Manifest;
import android.app.Activity;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.res.Configuration;
import android.graphics.Color;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.text.TextUtils;
import android.view.View;
import android.view.Window;
import android.view.WindowInsetsController;
import android.webkit.ValueCallback;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;

/** Hosts the vault screens in a WebView talking to the engine on 127.0.0.1. */
public class AppActivity extends Activity {
    TermWebView web;
    private String startFrag; // "view=add&type=note" or "share=…": appended to the page's #fragment
    private boolean starting;
    private static final int PICK_FILES = 41;
    // The page background (style.css --bg), so the system bars and a cold start match it.
    private static final int BG_DARK = 0xFF141828, BG_LIGHT = 0xFFF2F4F9;
    /** ONISM is on screen (the Glyph lights are only allowed then). */
    static volatile boolean inFront;
    private ValueCallback<Uri[]> fileCb;
    /** URL of the page being shown (read by the JS bridge to refuse other pages). */
    volatile String pageUrl = "";  // a start() is running: don't begin another (it would drop startFrag)

    @Override
    protected void onCreate(Bundle saved) {
        super.onCreate(saved);
        NativeBridge.fixIcon(getApplicationContext());
        boolean night = (getResources().getConfiguration().uiMode & Configuration.UI_MODE_NIGHT_MASK) == Configuration.UI_MODE_NIGHT_YES;
        web = new TermWebView(this);
        // The page's last White/Dark choice, so a cold start doesn't flash.
        android.content.SharedPreferences look = getSharedPreferences("look", MODE_PRIVATE);
        final boolean light = look.contains("light") ? look.getBoolean("light", false) : !night;
        web.setBackgroundColor(light ? BG_LIGHT : BG_DARK);
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);           // the sign-in token and filters
        s.setAllowFileAccess(false);
        s.setAllowContentAccess(false);
        s.setSupportMultipleWindows(false);
        s.setTextZoom(100);
        web.addJavascriptInterface(new NativeBridge(this), "VaultNative");
        web.setWebViewClient(new WebViewClient() {
            @Override
            public void onPageStarted(WebView v, String url, android.graphics.Bitmap icon) {
                pageUrl = url;
            }

            @Override
            public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest req) {
                Uri u = req.getUrl();
                // Only our engine's page stays in the app (it has the JS bridge).
                if (Engine.ORIGIN.equals(u.getScheme() + "://" + u.getHost() + ":" + u.getPort())) return false;
                if ("127.0.0.1".equals(u.getHost()) || "localhost".equals(u.getHost())) return true; // other local ports: never
                // Links in notes (meeting URLs, client sites) open in the browser.
                try { startActivity(new Intent(Intent.ACTION_VIEW, u)); } catch (Exception ignored) {}
                return true;
            }
        });
        // <input type=file>: Android's picker (photos, files) for attachments,
        // backups and imports.
        web.setWebChromeClient(new WebChromeClient() {
            @Override
            public boolean onShowFileChooser(WebView v, ValueCallback<Uri[]> cb, FileChooserParams params) {
                if (fileCb != null) fileCb.onReceiveValue(null);
                fileCb = cb;
                Intent i = params.createIntent();
                if (params.getMode() == FileChooserParams.MODE_OPEN_MULTIPLE) i.putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true);
                try {
                    startActivityForResult(i, PICK_FILES);
                } catch (Exception e) {
                    fileCb = null;
                    return false;
                }
                return true;
            }
        });
        setContentView(web);
        applyLook(light);

        if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
            requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, 1);
        }
        SyncJob.schedule(this);
        startFrag = fragFrom(getIntent());
        start();
    }

    /** What to open: a shortcut or widget (vault://view/add?type=note) or shared text. */
    private static String fragFrom(Intent i) {
        if (i == null) return null;
        if (Intent.ACTION_SEND.equals(i.getAction())) {
            CharSequence t = i.getCharSequenceExtra(Intent.EXTRA_TEXT);
            if (t == null || t.toString().trim().isEmpty()) return null;
            String text = t.toString();
            if (text.length() > 20000) text = text.substring(0, 20000);
            String f = "share=" + Uri.encode(text);
            String subj = i.getStringExtra(Intent.EXTRA_SUBJECT);
            if (subj != null && !subj.trim().isEmpty()) f += "&subject=" + Uri.encode(subj.trim());
            return f;
        }
        Uri d = i.getData();
        if (d != null && "vault".equals(d.getScheme()) && "item".equals(d.getHost())) {
            String id = d.getLastPathSegment();
            return id != null && id.matches("[a-z0-9]{6,32}") ? "item=" + id : null;
        }
        if (d != null && "vault".equals(d.getScheme()) && "view".equals(d.getHost())) {
            String v = d.getLastPathSegment();
            if (v == null || !v.matches("[a-z]{2,12}")) return null;
            String f = "view=" + v;
            String t = d.getQueryParameter("type");
            if (t != null && t.matches("[a-z]{2,12}")) f += "&type=" + t;
            return f;
        }
        return null;
    }

    /** Runs JavaScript in the page (for the fingerprint callbacks). */
    /** Settings → Appearance: white or black system bars to match the page. */
    @SuppressWarnings("deprecation")
    void applyLook(boolean light) {
        int bg = light ? BG_LIGHT : BG_DARK;
        Window w = getWindow();
        w.setStatusBarColor(bg);
        w.setNavigationBarColor(bg);
        if (web != null) web.setBackgroundColor(bg);
        getSharedPreferences("look", MODE_PRIVATE).edit().putBoolean("light", light).apply();
        if (Build.VERSION.SDK_INT >= 30) {
            WindowInsetsController c = w.getInsetsController();
            int m = WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS | WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS;
            if (c != null) c.setSystemBarsAppearance(light ? m : 0, m);
        } else {
            View d = w.getDecorView();
            int m = View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR | View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR;
            int f = d.getSystemUiVisibility();
            d.setSystemUiVisibility(light ? (f | m) : (f & ~m));
        }
    }

    /** The page shows a computer's screen: no sleep, no system bars (a swipe brings them back). */
    @SuppressWarnings("deprecation")
    void screenView(boolean on, boolean sideways) {
        Window w = getWindow();
        if (on) w.addFlags(android.view.WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        else w.clearFlags(android.view.WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        setRequestedOrientation(on && sideways ? android.content.pm.ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
                : android.content.pm.ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED);
        if (Build.VERSION.SDK_INT < 30) {
            View d = w.getDecorView();
            int m = View.SYSTEM_UI_FLAG_FULLSCREEN | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION | View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY;
            int f = d.getSystemUiVisibility();
            d.setSystemUiVisibility(on ? (f | m) : (f & ~m));
            return;
        }
        WindowInsetsController c = w.getInsetsController();
        if (c == null) return;
        c.setSystemBarsBehavior(WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE);
        if (on) c.hide(android.view.WindowInsets.Type.systemBars());
        else c.show(android.view.WindowInsets.Type.systemBars());
    }

    void js(String code) {
        if (web != null) web.evaluateJavascript(code, null);
    }

    private void start() {
        if (starting) return;
        starting = true;
        new Thread(() -> {
            boolean up = Engine.ensureServer(getApplicationContext());
            String tok = Engine.token(getApplicationContext());
            runOnUiThread(() -> {
                starting = false;
                if (web == null || isDestroyed()) return; // this screen closed meanwhile
                if (!up || tok.isEmpty()) {
                    // The engine log has the sign-in URL; never show it.
                    showError();
                    return;
                }
                String url = "http://127.0.0.1:" + Engine.PORT + "/#token=" + tok;
                if (startFrag != null) url += "&" + startFrag;
                startFrag = null;
                web.loadUrl(url);
            });
        }).start();
    }

    private void showError() {
        if (web == null) return;
        String html = "<html><body style='background:#000;color:#fff;font:15px sans-serif;padding:24px'>"
                + "<h2 style='color:#E5484D'>Onism could not start</h2>"
                + (Engine.serveLog(this).contains("address already in use")
                    ? "<p>Another app is using Onism's network port (127.0.0.1:" + Engine.PORT + "), so Onism refused to open it: it could be pretending to be Onism. Restart the phone, or uninstall apps you don't trust, then open Onism again.</p>"
                    : "<p>Close the app and open it again. If it keeps failing, this is the engine's log:</p>")
                + "<pre style='white-space:pre-wrap;font-size:12px;color:#aaa'>" + TextUtils.htmlEncode(Engine.serveLog(this)) + "</pre>"
                + "</body></html>";
        web.loadDataWithBaseURL(null, html, "text/html", "utf-8", null);
    }

    @Override
    protected void onActivityResult(int req, int res, Intent data) {
        super.onActivityResult(req, res, data);
        if (req != PICK_FILES || fileCb == null) return;
        Uri[] out = null;
        if (res == RESULT_OK && data != null) {
            if (data.getClipData() != null) {
                int n = data.getClipData().getItemCount();
                out = new Uri[n];
                for (int i = 0; i < n; i++) out[i] = data.getClipData().getItemAt(i).getUri();
            } else if (data.getData() != null) {
                out = new Uri[]{data.getData()};
            }
        }
        fileCb.onReceiveValue(out);
        fileCb = null;
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        String f = fragFrom(intent);
        if (f != null) {
            startFrag = f;
            start();
        }
    }

    @Override
    protected void onResume() {
        super.onResume();
        inFront = true;
        GlyphLights.resume(this); // meeting countdown on the Glyph lights
        // "Claude live" on, but its service was stopped (a reboot, an update):
        // it starts again now that ONISM is in front, where Android allows it.
        if (SessionService.claudeLive(this)) SessionService.kick(this);
        final android.content.Context appCtx = getApplicationContext();
        new Thread(() -> OpenProvider.clean(appCtx)).start();
        // The engine may have been stopped while the app was in the background.
        // The check talks to 127.0.0.1, so it runs off the UI thread (on it,
        // Android refuses the network call and every return reloaded the page,
        // closing whatever was open).
        new Thread(() -> {
            if (!Engine.healthy(appCtx)) runOnUiThread(this::start);
        }).start();
    }

    @Override
    protected void onDestroy() {
        // The page's timers and terminal sockets stop with it (a new screen
        // builds its own WebView).
        if (web != null) {
            web.stopLoading();
            web.destroy();
            web = null;
        }
        super.onDestroy();
    }

    @Override
    protected void onPause() {
        super.onPause();
        inFront = false;
        GlyphLights.pause();
        // Anything added or changed may move a reminder: refresh the alarms.
        final android.content.Context app = getApplicationContext();
        new Thread(() -> Reminders.schedule(app)).start();
    }

    @SuppressWarnings("deprecation")
    @Override
    public void onBackPressed() {
        if (web == null) { moveTaskToBack(true); return; }
        // A dialog on the page closes first: the page says whether it had one.
        web.evaluateJavascript("(function(){try{return !!(window.OnismBack&&window.OnismBack())}catch(e){return false}})()", r -> {
            if ("true".equals(r)) return;
            if (web.canGoBack()) web.goBack();
            else moveTaskToBack(true);
        });
    }
}
