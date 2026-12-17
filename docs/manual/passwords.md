# Passwords and 2FA codes

![An open login: the username, the website, the password as dots, and a 2FA code](img/login.webp)

## Save a login

1. **Add** → **Login**.
2. Type the name of the site. If ONISM knows it, select it in the list, and the address is filled in.
3. Type the username, and the password or **Generate**.
4. **Save**.

**The website matters.** [Autofill](autofill.md) uses it to know where to offer this login.

## Use a login

Open it and select **Copy** next to the password. ONISM clears it from the clipboard after 20 seconds. **Reveal** shows it on the screen.

On Linux, copying needs a small helper program. See [Optional helpers](../INSTALL-LINUX.md#optional-helpers).

## Change a password

**With a password that you made up yourself:**

1. Change it on the website.
2. In ONISM, open the login and select **Edit**.
3. Select **Change** next to **Password**, type the same new password, and select **Save**.

**With a password that ONISM makes:**

1. Open the website's page for changing the password. It asks for the old password: copy it from ONISM and paste it there **first**.
2. In ONISM, select **Edit** → **Change** → **Generate**. This saves the new password at once and puts it on the clipboard for 20 seconds. The old one isn't shown any more.
3. Paste the new one on the website and save it there.

## 2FA codes

Many sites ask for a 6-digit code after the password. ONISM can make those codes.

1. On the website, turn on two-step login with an authenticator app. It shows a QR code.
2. Select the site's link that says something like "can't scan it?". You get a long key.
3. In ONISM, open the login, select **Edit**, and add the key under **2FA key**.
4. **Save**. The login now shows a code that changes every 30 seconds. Type it on the website to finish.

**Keep the website's backup codes in another place.** You need them if you lose all your devices.

> **One app or two?** With the password and the 2FA key in one app, somebody who opens ONISM has both. For your most important accounts, keep the 2FA key in a different app or on a hardware key.

## Check your passwords

**Settings** → **Password health** lists passwords that are weak, used twice, or in a login that you didn't change for a year. This check happens on your device.

**Check for leaks** asks the service Have I Been Pwned if a password is in a known list of stolen passwords. Your passwords don't leave the device. ONISM sends only the first 5 characters of a fingerprint (a SHA-1 hash) of each one, and compares the answers itself. It runs only when you select it.

## A second passphrase for the most important ones

You can keep some logins in a workspace with its own passphrase. Opening ONISM doesn't open that one. You make it in a Linux terminal:

```
onism ws add secure --group high
onism unlock high
onism add @secure login "Bank" user=me
```

`onism lock high` closes it again, and `onism passwd high` changes its passphrase.

**Know this before you use it:**

- You can open such a workspace **only in a Linux terminal**. The app has no place to type the second passphrase, so you can't open these logins on a phone, and autofill doesn't offer them.
- Reminders in it never notify, and servers in it aren't watched.
