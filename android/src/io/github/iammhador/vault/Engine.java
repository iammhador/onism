package io.github.iammhador.vault;

import android.content.Context;
import android.net.ConnectivityManager;
import android.net.LinkProperties;
import android.net.Network;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileInputStream;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.InetAddress;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.TimeZone;
import java.util.concurrent.TimeUnit;

/**
 * The vault engine: the same Go program as on a computer, built for Android
 * and shipped as lib/arm64-v8a/libvault.so so Android extracts it with execute
 * permission. Everything (encryption, sync, the web screens) happens in it;
 * this class only starts it with the right environment and reads its output.
 */
final class Engine {
    static final int PORT = 8797;
    static final String ORIGIN = "http://127.0.0.1:" + PORT;
    private static Process server;

    private Engine() {}

    static String binary(Context c) {
        return c.getApplicationInfo().nativeLibraryDir + "/libvault.so";
    }

    static File home(Context c) { return new File(c.getFilesDir(), "vault"); }

    /** Environment for every engine run: all paths inside the app's private storage. */
    static void env(Context c, Map<String, String> e) {
        File files = c.getFilesDir();
        File run = new File(c.getNoBackupFilesDir(), "run");
        //noinspection ResultOfMethodCallIgnored
        run.mkdirs();
        e.put("HOME", files.getAbsolutePath());
        e.put("VAULT_HOME", home(c).getAbsolutePath());
        e.put("VAULT_CONFIG", new File(files, "config.toml").getAbsolutePath());
        e.put("TMPDIR", c.getCacheDir().getAbsolutePath());
        // Key cache (in-memory agent) and the agenda live here.
        e.put("XDG_RUNTIME_DIR", run.getAbsolutePath());
        e.put("VAULT_CACHE", "agent");
        e.put("VAULT_APP", "1");
        e.put("TZ", TimeZone.getDefault().getID());
        String dns = dns(c);
        if (!dns.isEmpty()) e.put("VAULT_DNS", dns);
    }

    /** The phone's DNS servers; a static Go binary can't find them by itself. */
    static String dns(Context c) {
        try {
            ConnectivityManager cm = c.getSystemService(ConnectivityManager.class);
            Network n = cm.getActiveNetwork();
            LinkProperties lp = n == null ? null : cm.getLinkProperties(n);
            if (lp == null) return "";
            List<String> out = new ArrayList<>();
            for (InetAddress a : lp.getDnsServers()) out.add(a.getHostAddress());
            return String.join(",", out);
        } catch (Exception e) {
            return "";
        }
    }

    /** Result of one engine command. */
    static final class Result {
        final int code;
        final String out;
        Result(int code, String out) { this.code = code; this.out = out; }
    }

    /** Runs `vault args…` and waits up to timeoutSec. Never throws. */
    static Result run(Context c, int timeoutSec, String... args) {
        List<String> cmd = new ArrayList<>();
        cmd.add(binary(c));
        for (String a : args) cmd.add(a);
        try {
            ProcessBuilder pb = new ProcessBuilder(cmd);
            env(c, pb.environment());
            pb.redirectError(new File(c.getCacheDir(), "engine-err.log"));
            Process p = pb.start();
            p.getOutputStream().close();
            // A watchdog ends a stuck engine: reading its output would
            // otherwise wait for ever, and the timeout below never be reached.
            java.util.concurrent.atomic.AtomicBoolean done = new java.util.concurrent.atomic.AtomicBoolean();
            Thread dog = new Thread(() -> {
                try { Thread.sleep(timeoutSec * 1000L); } catch (InterruptedException e) { return; }
                if (!done.get()) p.destroyForcibly();
            }, "engine-watchdog");
            dog.setDaemon(true);
            dog.start();
            byte[] out;
            try {
                out = readAll(p.getInputStream());
            } finally {
                done.set(true);
                dog.interrupt();
            }
            if (!p.waitFor(2, TimeUnit.SECONDS)) {
                p.destroyForcibly();
                return new Result(-1, "");
            }
            return new Result(p.exitValue(), new String(out, StandardCharsets.UTF_8));
        } catch (Exception e) {
            return new Result(-1, "");
        }
    }

    private static byte[] readAll(InputStream in) throws java.io.IOException {
        ByteArrayOutputStream b = new ByteArrayOutputStream();
        byte[] buf = new byte[8192];
        int n;
        while ((n = in.read(buf)) > 0) {
            if (b.size() < (4 << 20)) b.write(buf, 0, n);
        }
        return b.toByteArray();
    }

    /**
     * True when OUR engine answers on the port. Another app could listen on
     * 127.0.0.1:PORT while the engine is down, so a plain 200 isn't enough:
     * the engine must answer HMAC(serve.token, challenge), which only a
     * process that read the token from this app's private storage can do.
     */
    static boolean healthy(Context c) {
        String tok = token(c);
        if (tok.isEmpty()) return false;
        try {
            byte[] rnd = new byte[16];
            new java.security.SecureRandom().nextBytes(rnd);
            String ch = hex(rnd);
            HttpURLConnection h = (HttpURLConnection) new URL("http://127.0.0.1:" + PORT + "/healthz?c=" + ch).openConnection();
            h.setConnectTimeout(400);
            h.setReadTimeout(600);
            h.setInstanceFollowRedirects(false);
            if (h.getResponseCode() != 200) { h.disconnect(); return false; }
            byte[] body;
            try (InputStream in = h.getInputStream()) { body = readAll(in); }
            h.disconnect();
            javax.crypto.Mac mac = javax.crypto.Mac.getInstance("HmacSHA256");
            mac.init(new javax.crypto.spec.SecretKeySpec(tok.getBytes(StandardCharsets.UTF_8), "HmacSHA256"));
            String want = hex(mac.doFinal(("vault-healthz:" + ch).getBytes(StandardCharsets.UTF_8)));
            return java.security.MessageDigest.isEqual(want.getBytes(StandardCharsets.UTF_8),
                    new String(body, StandardCharsets.UTF_8).trim().getBytes(StandardCharsets.UTF_8));
        } catch (Exception e) {
            return false;
        }
    }

    private static String hex(byte[] b) {
        StringBuilder sb = new StringBuilder(b.length * 2);
        for (byte x : b) sb.append(String.format("%02x", x));
        return sb.toString();
    }

    /** Something (maybe not us) answers on the port. */
    private static boolean portBusy() {
        try (java.net.Socket s = new java.net.Socket()) {
            s.connect(new java.net.InetSocketAddress("127.0.0.1", PORT), 300);
            return true;
        } catch (Exception e) {
            return false;
        }
    }

    /** Starts `vault serve` if it isn't answering. Returns true when it is up. */
    static synchronized boolean ensureServer(Context c) {
        if (healthy(c)) return true;
        // The port is taken by something that can't prove it is our engine.
        if (server == null && portBusy()) return false;
        if (server != null) {
            server.destroy();
            server = null;
        }
        try {
            //noinspection ResultOfMethodCallIgnored
            home(c).mkdirs();
            ProcessBuilder pb = new ProcessBuilder(binary(c), "serve", "--port", String.valueOf(PORT));
            env(c, pb.environment());
            File log = new File(c.getCacheDir(), "serve.log");
            pb.redirectErrorStream(true);
            pb.redirectOutput(log);
            server = pb.start();
        } catch (Exception e) {
            return false;
        }
        for (int i = 0; i < 80; i++) {
            if (healthy(c)) return true;
            try { Thread.sleep(75); } catch (InterruptedException ignored) { return false; }
        }
        return false;
    }

    /** The web app's sign-in token (created by `vault serve`). */
    static String token(Context c) {
        File f = new File(home(c), "serve.token");
        try (FileInputStream in = new FileInputStream(f)) {
            return new String(readAll(in), StandardCharsets.UTF_8).trim();
        } catch (Exception e) {
            return "";
        }
    }

    /** Last lines of the server log, for the error screen. */
    static String serveLog(Context c) {
        File f = new File(c.getCacheDir(), "serve.log");
        try (FileInputStream in = new FileInputStream(f)) {
            String s = new String(readAll(in), StandardCharsets.UTF_8);
            s = s.replaceAll("token=[0-9a-fA-F]+", "token=…"); // never show the sign-in token
            return s.length() > 1500 ? s.substring(s.length() - 1500) : s;
        } catch (Exception e) {
            return "(no log)";
        }
    }
}
