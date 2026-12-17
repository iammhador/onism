package io.github.iammhador.vault;

import android.app.Activity;
import android.content.Context;
import android.content.SharedPreferences;
import android.hardware.biometrics.BiometricManager;
import android.hardware.biometrics.BiometricPrompt;
import android.os.Build;
import android.os.CancellationSignal;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyPermanentlyInvalidatedException;
import android.security.keystore.KeyProperties;
import android.util.Base64;

import java.nio.charset.StandardCharsets;
import java.security.KeyStore;
import java.util.Arrays;

import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

/**
 * Fingerprint unlock. The passphrase is encrypted with an AES key that lives
 * in the phone's secure hardware (Android Keystore) and can only be used right
 * after a strong biometric check; the key is destroyed if a new fingerprint is
 * enrolled. The app keeps only the encrypted passphrase.
 */
final class Biometric {
    interface Done { void ok(String value); void err(String why); }

    private static final String KEY = "vault-bio";
    private static final String PREFS = "bio";

    private Biometric() {}

    static boolean available(Context c) {
        BiometricManager bm = c.getSystemService(BiometricManager.class);
        if (bm == null) return false;
        int r = Build.VERSION.SDK_INT >= 30
                ? bm.canAuthenticate(BiometricManager.Authenticators.BIOMETRIC_STRONG)
                : bm.canAuthenticate();
        return r == BiometricManager.BIOMETRIC_SUCCESS;
    }

    static boolean enabled(Context c) {
        return prefs(c).contains("ct");
    }

    static void disable(Context c) {
        prefs(c).edit().clear().apply();
        try {
            KeyStore ks = KeyStore.getInstance("AndroidKeyStore");
            ks.load(null);
            ks.deleteEntry(KEY);
        } catch (Exception ignored) {
        }
    }

    private static SharedPreferences prefs(Context c) {
        return c.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
    }

    private static SecretKey key(boolean create) throws Exception {
        KeyStore ks = KeyStore.getInstance("AndroidKeyStore");
        ks.load(null);
        if (ks.containsAlias(KEY)) return (SecretKey) ks.getKey(KEY, null);
        if (!create) return null;
        KeyGenParameterSpec.Builder b = new KeyGenParameterSpec.Builder(KEY,
                KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .setUserAuthenticationRequired(true)
                .setInvalidatedByBiometricEnrollment(true);
        if (Build.VERSION.SDK_INT >= 30) {
            b.setUserAuthenticationParameters(0, KeyProperties.AUTH_BIOMETRIC_STRONG);
        }
        KeyGenerator g = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore");
        g.init(b.build());
        return g.generateKey();
    }

    /** Asks for a fingerprint, then stores pass encrypted. */
    static void enable(Activity a, String pass, Done done) {
        try {
            // Keep the current setting until the new fingerprint check succeeds.
            Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
            try {
                c.init(Cipher.ENCRYPT_MODE, key(true));
            } catch (KeyPermanentlyInvalidatedException e) {
                disable(a); // fingerprints changed: make a fresh key
                c.init(Cipher.ENCRYPT_MODE, key(true));
            }
            prompt(a, a.getString(R.string.bio_enable_title), "Touch the sensor to turn it on", c, (cipher) -> {
                byte[] pt = pass.getBytes(StandardCharsets.UTF_8);
                try {
                    byte[] ct = cipher.doFinal(pt);
                    prefs(a).edit()
                            .putString("iv", Base64.encodeToString(cipher.getIV(), Base64.NO_WRAP))
                            .putString("ct", Base64.encodeToString(ct, Base64.NO_WRAP))
                            .apply();
                    done.ok("");
                } catch (Exception e) {
                    disable(a);
                    done.err("could not save: " + e.getMessage());
                } finally {
                    Arrays.fill(pt, (byte) 0);
                }
            }, done);
        } catch (Exception e) {
            done.err(e.getMessage() == null ? "fingerprint is not available" : e.getMessage());
        }
    }

    /** Asks for a fingerprint and returns the stored passphrase. */
    static void unlock(Activity a, Done done) {
        try {
            SharedPreferences p = prefs(a);
            SecretKey k = key(false);
            if (k == null || !p.contains("ct")) {
                disable(a);
                done.err("off");
                return;
            }
            byte[] iv = Base64.decode(p.getString("iv", ""), Base64.NO_WRAP);
            Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
            try {
                c.init(Cipher.DECRYPT_MODE, k, new GCMParameterSpec(128, iv));
            } catch (KeyPermanentlyInvalidatedException e) {
                // A fingerprint was added or removed: the key is gone by design.
                disable(a);
                done.err("changed");
                return;
            }
            prompt(a, a.getString(R.string.bio_title), "", c, (cipher) -> {
                try {
                    byte[] pt = cipher.doFinal(Base64.decode(p.getString("ct", ""), Base64.NO_WRAP));
                    String s = new String(pt, StandardCharsets.UTF_8);
                    Arrays.fill(pt, (byte) 0);
                    done.ok(s);
                } catch (Exception e) {
                    done.err("could not read: " + e.getMessage());
                }
            }, done);
        } catch (Exception e) {
            done.err(e.getMessage() == null ? "fingerprint failed" : e.getMessage());
        }
    }

    private interface WithCipher { void run(Cipher c); }

    private static void prompt(Activity a, String title, String sub, Cipher c, WithCipher then, Done done) {
        BiometricPrompt.Builder b = new BiometricPrompt.Builder(a)
                .setTitle(title)
                .setNegativeButton(a.getString(R.string.bio_cancel), a.getMainExecutor(), (d, w) -> done.err("cancel"));
        if (!sub.isEmpty()) b.setSubtitle(sub);
        if (Build.VERSION.SDK_INT >= 30) b.setAllowedAuthenticators(BiometricManager.Authenticators.BIOMETRIC_STRONG);
        b.build().authenticate(new BiometricPrompt.CryptoObject(c), new CancellationSignal(), a.getMainExecutor(),
                new BiometricPrompt.AuthenticationCallback() {
                    @Override
                    public void onAuthenticationSucceeded(BiometricPrompt.AuthenticationResult r) {
                        then.run(r.getCryptoObject().getCipher());
                    }

                    @Override
                    public void onAuthenticationError(int code, CharSequence msg) {
                        done.err(code == BiometricPrompt.BIOMETRIC_ERROR_USER_CANCELED || code == BiometricPrompt.BIOMETRIC_ERROR_CANCELED
                                ? "cancel" : String.valueOf(msg));
                    }
                });
    }
}
