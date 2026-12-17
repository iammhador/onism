package io.github.iammhador.vault;

import android.content.Context;

import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;

/**
 * Calls the engine's web API (docs/SERVE_API.md) from Java, with the same
 * sign-in token as the screens. Used by autofill, which runs outside the
 * WebView. Never call it on the main thread.
 */
final class Api {
    private Api() {}

    /** A non-2xx answer: HTTP status and the API's error code ("locked", …). */
    static final class Err extends Exception {
        private static final long serialVersionUID = 1L;
        final int status;
        final String code;
        Err(int status, String code, String msg) { super(msg); this.status = status; this.code = code; }
        boolean locked() { return status == 423; }
    }

    static JSONObject get(Context c, String pathAndQuery) throws Err {
        return call(c, "GET", pathAndQuery, null);
    }

    static JSONObject post(Context c, String path, JSONObject body) throws Err {
        return call(c, "POST", path, body == null ? new JSONObject() : body);
    }

    /** When the engine last proved it holds the token (see Engine.healthy). */
    private static volatile long provenAt;

    private static JSONObject call(Context c, String method, String path, JSONObject body) throws Err {
        String tok = Engine.token(c);
        if (tok.isEmpty()) throw new Err(0, "offline", "ONISM isn't set up");
        // The token goes only to a listener that just answered the challenge
        // with it: if the engine isn't running, another app could be
        // listening on its port, waiting for exactly this header.
        long now = System.currentTimeMillis();
        if (now - provenAt > 5000) {
            if (!Engine.healthy(c)) throw new Err(0, "offline", "can't reach ONISM");
            provenAt = now;
        }
        HttpURLConnection h = null;
        try {
            h = (HttpURLConnection) new URL(Engine.ORIGIN + path).openConnection();
            h.setRequestMethod(method);
            h.setConnectTimeout(1500);
            h.setReadTimeout(20000);
            h.setInstanceFollowRedirects(false);
            h.setUseCaches(false);
            h.setRequestProperty("Authorization", "Bearer " + tok);
            if (body != null) {
                byte[] b = body.toString().getBytes(StandardCharsets.UTF_8);
                h.setDoOutput(true);
                h.setRequestProperty("Content-Type", "application/json");
                h.setFixedLengthStreamingMode(b.length);
                try (OutputStream os = h.getOutputStream()) { os.write(b); }
            }
            int st = h.getResponseCode();
            InputStream in = st >= 400 ? h.getErrorStream() : h.getInputStream();
            String text = in == null ? "" : read(in);
            JSONObject j = text.isEmpty() ? new JSONObject() : new JSONObject(text);
            if (st < 200 || st > 299) throw new Err(st, j.optString("code", "error"), j.optString("error", "HTTP " + st));
            return j;
        } catch (Err e) {
            throw e;
        } catch (Exception e) {
            throw new Err(0, "offline", "can't reach ONISM");
        } finally {
            if (h != null) h.disconnect();
        }
    }

    private static String read(InputStream in) throws java.io.IOException {
        try (InputStream s = in) {
            ByteArrayOutputStream b = new ByteArrayOutputStream();
            byte[] buf = new byte[8192];
            int n;
            while ((n = s.read(buf)) > 0) {
                if (b.size() < (1 << 20)) b.write(buf, 0, n);
            }
            return new String(b.toByteArray(), StandardCharsets.UTF_8);
        }
    }
}
