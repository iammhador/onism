package io.github.iammhador.vault;

import android.content.ContentProvider;
import android.content.ContentValues;
import android.content.Context;
import android.database.Cursor;
import android.database.MatrixCursor;
import android.net.Uri;
import android.os.ParcelFileDescriptor;
import android.provider.OpenableColumns;

import java.io.File;
import java.io.FileNotFoundException;
import java.io.FileOutputStream;
import java.io.IOException;
import java.security.SecureRandom;
import java.util.List;

/**
 * Lends a decrypted attachment to the app that opens it ("Open" in the file
 * viewer) without putting a copy in shared storage: the file lives in the
 * app's private cache, other apps get read access to that one URI only, and
 * copies older than an hour are deleted.
 */
public class OpenProvider extends ContentProvider {
    static final String AUTH = "io.github.iammhador.vault.open";
    private static final long KEEP_MS = 60 * 60_000L;

    static File dir(Context c) { return new File(c.getCacheDir(), "open"); }

    /** Deletes lent copies older than an hour. */
    static void clean(Context c) {
        File[] ds = dir(c).listFiles();
        if (ds == null) return;
        long cut = System.currentTimeMillis() - KEEP_MS;
        for (File d : ds) {
            if (d.lastModified() > cut) continue;
            File[] fs = d.listFiles();
            if (fs != null) for (File f : fs) f.delete();
            d.delete();
        }
    }

    /** Writes data to the private cache and returns a content URI for it. */
    static Uri put(Context c, String name, String mime, byte[] data) throws IOException {
        clean(c);
        byte[] r = new byte[12];
        new SecureRandom().nextBytes(r);
        StringBuilder tok = new StringBuilder();
        for (byte b : r) tok.append(String.format("%02x", b));
        File d = new File(dir(c), tok.toString());
        if (!d.mkdirs()) throw new IOException("cache");
        String safe = name.replaceAll("[\\\\/:*?\"<>|\\u0000-\\u001f]", "_");
        if (safe.isEmpty() || safe.startsWith(".")) safe = "file" + safe;
        File f = new File(d, safe);
        try (FileOutputStream os = new FileOutputStream(f)) { os.write(data); }
        c.getSharedPreferences("open_mime", Context.MODE_PRIVATE).edit().putString(tok.toString(), mime).apply();
        return new Uri.Builder().scheme("content").authority(AUTH).appendPath(tok.toString()).appendPath(safe).build();
    }

    private File fileFor(Uri uri) throws FileNotFoundException {
        List<String> seg = uri.getPathSegments();
        if (seg.size() != 2 || !seg.get(0).matches("[0-9a-f]{24}")) throw new FileNotFoundException();
        try {
            File base = dir(getContext()).getCanonicalFile();
            File f = new File(new File(base, seg.get(0)), seg.get(1)).getCanonicalFile();
            if (!f.getPath().startsWith(base.getPath() + File.separator) || !f.isFile()) throw new FileNotFoundException();
            return f;
        } catch (IOException e) {
            throw new FileNotFoundException();
        }
    }

    @Override public boolean onCreate() { return true; }

    @Override
    public ParcelFileDescriptor openFile(Uri uri, String mode) throws FileNotFoundException {
        if (!"r".equals(mode)) throw new FileNotFoundException("read only");
        return ParcelFileDescriptor.open(fileFor(uri), ParcelFileDescriptor.MODE_READ_ONLY);
    }

    @Override
    public String getType(Uri uri) {
        List<String> seg = uri.getPathSegments();
        if (seg.isEmpty()) return null;
        return getContext().getSharedPreferences("open_mime", Context.MODE_PRIVATE).getString(seg.get(0), "application/octet-stream");
    }

    @Override
    public Cursor query(Uri uri, String[] projection, String selection, String[] args, String sort) {
        File f;
        try { f = fileFor(uri); } catch (FileNotFoundException e) { return null; }
        MatrixCursor c = new MatrixCursor(new String[]{OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE});
        c.addRow(new Object[]{f.getName(), f.length()});
        return c;
    }

    @Override public Uri insert(Uri uri, ContentValues v) { return null; }
    @Override public int delete(Uri uri, String s, String[] a) { return 0; }
    @Override public int update(Uri uri, ContentValues v, String s, String[] a) { return 0; }
}
