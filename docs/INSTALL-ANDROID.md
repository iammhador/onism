# Install ONISM on Android

ONISM is a normal Android app in one file, `onism.apk`. It isn't in the Play Store. You download it from this project's page on GitHub.

**Contents:** [What you need](#what-you-need) · [Install](#install) · [First start](#first-start) · [Good settings](#good-settings) · [Updating](#updating) · [Uninstall](#uninstall) · [If it doesn't work](#if-it-doesnt-work) · [With Termux](#advanced-with-termux)

## What you need

- **Android 10 or newer.** See **Settings** → **About phone**.
- **A 64-bit ARM processor** (`arm64-v8a`). Nearly every phone of the last years has one.

The names of buttons can be a little different on your phone. Each maker changes them.

## Install

1. On the phone, open this link in your browser:

   <https://github.com/iammhador/onism/releases/latest/download/onism.apk>

2. The browser may warn that this kind of file can be harmful. That warning comes with every APK file. Select **Download anyway**.
3. Open the downloaded file.
4. The first time, Android says that your browser may not install unknown apps. Select **Settings**, turn on **Allow from this source**, and go back.
5. Select **Install**.
6. **Play Protect** may say that it doesn't know the developer or the app. This is because the app isn't in the Play Store. To go on, open **More details** and select **Install anyway**. Do this only if you downloaded the file from the link above.
7. Select **Open**.

**You should see** the ONISM logo, with **Start fresh**, **I already use ONISM on another device** and **I have a backup file**.

You can now turn **Allow from this source** off again: phone **Settings** → **Apps** → **Special app access** → **Install unknown apps**.

> **From 2027, Android will be stricter.** Google is starting to ask developers of all apps to register, also outside the Play Store. Installing an app that isn't registered will then need more steps. Google's plan is at <https://developer.android.com/developer-verification>. (Read on 17 December 2026.)

## First start

1. Android asks if ONISM may send you notifications. Select **Allow**. Reminders need this.
2. Choose one:
   - **Start fresh**: ONISM is new for you. The page shows six random words that make a good passphrase. Use them, or your own (at least 12 characters). Type it twice, write it down, tick **I wrote it down**, and select **Create**.
   - **I already use ONISM on another device**: you need the four values of your bucket and your passphrase. See [Add a second device](SYNC-CLOUDFLARE-R2.md#8-add-a-second-device).
   - **I have a backup file**: for a new device without sync. See [On a new device](manual/backups.md#on-a-new-device).
3. **Keep the paper with the passphrase in a safe place.** Nobody can reset it.
4. ONISM asks if you want to unlock with your fingerprint next time. Select **Turn on** if you want that.

**You should see** the **TODAY** page.

## Good settings

**Battery: do this one.** Many phones stop apps in the background. Then reminders and sync come late or not at all.

1. Phone **Settings** → **Apps** → **ONISM** → **Battery** (or **App battery usage**).
2. Select **Unrestricted** (or **Don't optimise**).

Some makers have more switches, such as "Autostart". <https://dontkillmyapp.com> explains them for each maker.

**Autofill: ONISM fills in your passwords.**

1. In ONISM: **Settings** (the sliders, top right) → **Autofill** → **Turn on**.
2. Choose **ONISM** in the list that Android shows.
3. For Chrome: in ONISM's **Autofill** settings select **Open Chrome**. Or in Chrome: **Settings** → **Autofill services** → **Autofill using another service**. Then restart Chrome.

**Widget.** In ONISM: **Settings** → **Home screen** → **Add**. It shows the next reminder or meeting.

**Sync.** [Connect your own Cloudflare R2 bucket](SYNC-CLOUDFLARE-R2.md). Without sync, make a backup now and then: **Settings** → **Backups** → **Back up now**, then the save button. Keep the file somewhere else than on the phone.

## Updating

When there is a new version, ONISM tells you.

1. Select **Download**. The release page on GitHub opens.
2. Download `onism.apk` there.
3. Open it and select **Update** (or **Install**).

**Your data stays.** Don't uninstall the old app first.

To look yourself: **Settings** → **App** → **Check now**. To stop ONISM from looking, turn off **Check for updates** there.

Android installs an update only when it comes from the same maker. A copy that you built yourself can't be updated with the official file, and the other way round.

## Uninstall

**Uninstalling deletes ONISM's data on this phone.** Android's own cloud backup doesn't include it.

Before you uninstall, do one of these:

- **With sync:** select the sync button at the top and wait for **Synced**. Your other devices and your bucket then have everything.
- **Without sync:** **Settings** → **Backups** → **Back up now**, then the save button. Put the file on another device. You need your passphrase to open it.

Then uninstall it like any other app.

## If it doesn't work

| Problem | What to do |
|---|---|
| "There was a problem parsing the package" | Your Android is older than 10, or the download is not complete. Check the version, then download again. |
| "App not installed as app isn't compatible with your phone" | The phone has a 32-bit or an Intel processor. ONISM has no version for it. |
| "App not installed as package conflicts with an existing package" | The ONISM on your phone comes from another maker, for example your own build. **Back up or sync first.** Then uninstall the old one and install again. |
| There is no **Install anyway** | Your phone or your company blocks apps from outside the Play Store. On Samsung, look at **Settings** → **Security and privacy** → **Auto Blocker**. |
| Reminders come late or never | Check notifications: phone **Settings** → **Apps** → **ONISM** → **Notifications**. Then set the [battery](#good-settings) to **Unrestricted**. |
| A reminder from another device doesn't arrive | The phone syncs about every 15 minutes, and takes over new reminders while ONISM is unlocked. Open ONISM once. |
| Autofill shows nothing | Is ONISM chosen as the autofill service? In Chrome, is the [Chrome setting](#good-settings) on? Does the login in ONISM have the website's address? |
| The fingerprint doesn't work any more | After you add a fingerprint to the phone or change the passphrase, type the passphrase once and turn the fingerprint on again. |
| Sync shows an error | See [the sync guide](SYNC-CLOUDFLARE-R2.md#10-if-it-doesnt-work). |

Something else? Open an [issue](https://github.com/iammhador/onism/issues). Write your phone's model, your Android version and the ONISM version (**Settings** → **App**). Never paste a password, a key or a backup file.

## Build the app yourself

See [android/README.md](../android/README.md).

## Advanced: with Termux

Before there was an app, ONISM ran in Termux, a terminal for Android. This still works. You only need it if you want the `onism` command on the phone. The app has more: autofill, fingerprint, widget, exact reminders.

1. Install **Termux**, **Termux:API** and **Termux:Widget** from F-Droid, all three from there.
2. On a computer with the source code: `make phone`. Send `dist/vault-phone.tar.gz` to the phone.
3. In Termux:

   ```
   termux-setup-storage
   tar xzf ~/storage/downloads/vault-phone.tar.gz
   bash vault-phone/install.sh
   onism init --join
   ```

4. Set Termux's battery use to **Unrestricted**.

The app and Termux keep separate data. The phone then counts as two devices.
