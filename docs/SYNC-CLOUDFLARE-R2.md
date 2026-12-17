# Sync your devices with Cloudflare R2

ONISM works without sync. Everything is on your device. Set up sync when you want the same notes, passwords and servers on two or more devices.

ONISM has no server of its own. Your devices meet in a storage space that **you** own: a Cloudflare R2 bucket. A bucket is a folder on the internet. ONISM encrypts everything before it goes there.

This guide starts from zero. Plan about 15 minutes.

> Checked against Cloudflare's own pages on **17 December 2026**. Cloudflare sometimes moves a button or changes a price. The [sources](#sources) are at the end.

**Contents**

1. [What you need](#1-what-you-need)
2. [Make a Cloudflare account](#2-make-a-cloudflare-account)
3. [Turn on R2](#3-turn-on-r2)
4. [Create a bucket](#4-create-a-bucket)
5. [Create a token](#5-create-a-token)
6. [The four values](#6-the-four-values)
7. [Connect your first device](#7-connect-your-first-device)
8. [Add a second device](#8-add-a-second-device)
9. [Check that it works](#9-check-that-it-works)
10. [If it doesn't work](#10-if-it-doesnt-work)

More: [costs](#what-it-costs) · [what Cloudflare can see](#what-cloudflare-can-and-cant-see) · [bucket in the EU or the US](#keep-the-data-in-the-eu-or-the-us) · [bucket lock](#optional-bucket-lock) · [a leaked token](#if-your-token-leaks) · [other S3 services](#other-s3-services) · [remove everything](#remove-it-all)

## 1. What you need

- ONISM on one device, already set up with a passphrase. See [Linux](INSTALL-LINUX.md) or [Android](INSTALL-ANDROID.md).
- An email address.
- **A payment card, or PayPal.** Cloudflare asks for a payment method before it turns on R2, even if you only use the free part. [What it costs](#what-it-costs) explains when you would pay. With ONISM alone, most people stay inside the free part. If you don't want to give Cloudflare a card, use ONISM without sync and make [backups](manual/backups.md).

## 2. Make a Cloudflare account

Skip this if you have one.

1. Open <https://dash.cloudflare.com/sign-up>.
2. Type your **Email** and a **Password**.
3. Select **Create Account**.
4. Cloudflare sends you an email. Open it and select the link to verify your address.

**You should see** the Cloudflare dashboard. If it asks you to add a website or a domain, skip that. ONISM doesn't need one.

Turn on two-step login for this account too. Someone who can log in to your Cloudflare account can delete your bucket.

## 3. Turn on R2

1. In the menu on the left, open **Storage & databases** → **R2** → **Overview**.
2. Cloudflare shows a checkout page. Add a payment method (card, PayPal, or another one it offers) and finish the checkout.

**You should see** the R2 page with a **Create bucket** button.

R2 has no fixed monthly fee. You pay only if you use more than the free amount in a month.

## 4. Create a bucket

Use a bucket **only for ONISM**. Don't put other files in it.

1. On the R2 page select **Create bucket**.
2. Type a name, for example `onism-7f3k`. Use only small letters, numbers and `-`, between 3 and 63 characters. Write the name down.
3. **Location:** leave it as it is. If your data must stay in the EU or the US, read [this part](#keep-the-data-in-the-eu-or-the-us) first. You can't change it later.
4. **Default storage class:** leave it on **Standard**. The free amount is only for Standard.
5. Select **Create bucket**.

**You should see** your new, empty bucket.

Don't turn on public access for this bucket (the **r2.dev** address or a custom domain, in the bucket's **Settings**). It is off when you create a bucket. ONISM doesn't need it.

## 5. Create a token

A token is a key that lets ONISM use this one bucket. It can't do anything else in your Cloudflare account.

1. Go back to **Storage & databases** → **R2** → **Overview**.
2. Find **Account Details**. Next to **API Tokens**, select **Manage**.
3. Select **Create Account API token**. (**Create User API token** works too. It stops working if your user is removed from the account.)
4. Give it a name you will know later, for example `onism`.
5. **Permissions:** choose **Object Read & Write**.
   - Not "Object Read only": ONISM could not save anything.
   - Not "Admin": that is more than ONISM needs.
6. Choose **Apply to specific buckets only**, and select your bucket.
7. If there is an end date (TTL), choose one that doesn't end. If the token ends, sync stops until you make a new one.
8. Select the **Create** button.

**You should see** a page with the new token's values.

**Don't close this page yet.** Cloudflare shows the **Secret Access Key** only this one time.

## 6. The four values

Copy these. ONISM asks for the same four on every device.

| ONISM asks for | Where it is | What it looks like |
|---|---|---|
| **Account ID** | On the R2 **Overview** page, under **Account Details**. It is also in the address on the token page: `https://THIS-PART.r2.cloudflarestorage.com`. Or press `Ctrl`+`K` in the dashboard, type `Copy account ID`, and select the result. | 32 letters and numbers |
| **Bucket name** | The name from step 4. | `onism-7f3k` |
| **Access Key ID** | On the token page. | 32 letters and numbers |
| **Secret Access Key** | On the token page. **Shown once.** | 64 letters and numbers |

Good to know:

- In the **Account ID** box you can also paste the whole address, `https://….r2.cloudflarestorage.com`. ONISM takes the part it needs.
- The token page also shows a **Token value**. ONISM doesn't use it.
- Save the four values where your other devices can get them. A good place is a **Secret key** or **Note** item inside ONISM. If you lose the secret, make a new token. Nothing is lost.
- Never send them in a chat or an email.

Now you can close the page.

## 7. Connect your first device

Do this on the device that **already has your data**.

### In the app, on Linux or Android

1. Open ONISM and unlock it.
2. Select the **Settings** button (the sliders, top right).
3. Under **Sync**, select **Set up**.
4. The page shows the same steps as this guide, in short. Fill in **Bucket name**, **Account ID**, **Access Key ID** and **Secret Access Key**.
5. Select **Test connection**.

   **You should see** `It works. The bucket is empty and ready.` If not, see [step 10](#10-if-it-doesnt-work). The test saves nothing.

6. Select **Connect sync**.

**You should see** `Sync is on · ↑12 ↓0`. The first number is how many entries went up.

### Linux, in a terminal

```
onism unlock
onism remote set
```

ONISM shows a link to this guide and asks:

```
R2 account ID (or full endpoint URL):
Bucket name:
Access key ID:
Secret access key:
```

The secret doesn't show while you paste it. That is normal. Press Enter.

**You should see:**

```
sync set up; first sync…
synced · pushed 12 · pulled 0
```

## 8. Add a second device

The second device must **join**. Don't make a new, empty ONISM on it.

You need the four values and your ONISM **passphrase** (the one from your first device, not the Cloudflare password).

### In the app, on Android or Linux

1. Install ONISM and open it.
2. Choose **I already use ONISM on another device**.
3. Fill in the four values. Select **Test connection**. **You should see** `It works, and your ONISM is there.`
4. Under **Your passphrase**, type the passphrase of your first device.
5. Select **Bring my items here**.

**You should see** `Everything is here · 12 items`, and then your data.

### Linux, in a terminal

```
onism init --join
```

It asks for the four values, then for your passphrase.

**You should see** `joined · 12 items · device …`.

### Already chose "Start fresh" on the second device?

Then that device has its own, different key, and the two can't be joined. If it holds nothing you need, start it again:

- **Android:** phone **Settings** → **Apps** → **ONISM** → **Storage** (or **Storage & cache**) → **Clear storage**. This deletes ONISM's data on that phone. Then open ONISM and choose **I already use ONISM on another device**.
- **Linux:** rename its data folder, then join. The old folder stays as a copy.

  ```
  onism lock
  systemctl --user stop vault-serve.service
  mv ~/.local/share/vault ~/.local/share/vault-old
  onism init --join
  systemctl --user start vault-serve.service
  ```

## 9. Check that it works

1. On device A, add a note called `sync test`.
2. On device A, select the sync button at the top (two arrows). It says `Synced`.
3. On device B, select the sync button.
4. The note is there. Delete it.

In a terminal:

```
onism sync           sync now
onism status         the last line is the last sync
onism remote show    the bucket this device uses
```

In Cloudflare, your bucket now has a folder `v1/` with files that have names like `0000000001.ve`. You can't read them. That is right.

**After this, sync runs by itself:** a few seconds after each change, every 5 minutes on Linux, and about every 15 minutes on Android (Android chooses the exact moment). After you restart a computer, unlock ONISM once. Then it syncs also while it is locked.

## 10. If it doesn't work

**When you connect (the four values)**

| You see | Do this |
|---|---|
| `all four are needed: …` | A box is empty. Fill in all four. |
| `Cloudflare doesn't know this Account ID` | Copy the Account ID again. It is 32 letters and numbers. |
| `there is no bucket named "…" in this Cloudflare account` | Compare the name letter by letter with your bucket list. Is the Account ID from the same Cloudflare account? |
| `that isn't a bucket name` | Use the name only: small letters, numbers and `-`. |
| `that isn't an Access Key ID` | You copied another value, often the **Token value** or the secret. Copy the one called **Access Key ID**. |
| `Cloudflare doesn't accept this Access Key ID` | Copy it again. If it still fails, the token was deleted or is from another account: [make a new one](#5-create-a-token). |
| `the Secret Access Key doesn't belong to this Access Key ID` | The two values must come from the same token. If you can't see the secret any more, make a new token. |
| `this token isn't allowed to use this bucket` | The token is for another bucket. Make a new one, and select this bucket in step 5.6. |
| `this token can only read the bucket` | Make a new token with **Object Read & Write**. |
| `R2 isn't turned on in this Cloudflare account yet` | Do [step 3](#3-turn-on-r2). |
| `this device's clock is wrong` | Turn on automatic date and time on the device. |
| `can't reach Cloudflare` or `no answer from … in time` | Check the internet connection. Try another network. Is Cloudflare itself down? See <https://www.cloudflarestatus.com>. |
| `this bucket already has another ONISM vault in it` | This device and the bucket have different keys. To use the one in the bucket, [join](#8-add-a-second-device). To keep the one on this device, make a new, empty bucket for it. |

**When you join a second device**

| You see | Do this |
|---|---|
| `there's no ONISM in this bucket yet`, or `this bucket is empty` | Do [step 7](#7-connect-your-first-device) on the device that has your data. Then try again. |
| `Wrong passphrase` | Type the passphrase of your **first device**. It isn't your Cloudflare password. |

**Later**

| You see | Do this |
|---|---|
| `sync is not set up` | This device has no token: [step 7](#7-connect-your-first-device). |
| `sync credentials are locked: unlock once` | The computer was restarted. Unlock ONISM once. |
| `another computer syncs with this device's id` | The data folder was copied from another computer. Each device needs its own setup. On one of them, start again and **join**. |
| `ObjectLockedByBucketPolicy` | A bucket lock rule covers `v1/keys/` or the whole bucket. Delete that rule: see [bucket lock](#optional-bucket-lock). |

Still stuck? Open an [issue](https://github.com/iammhador/onism/issues). Write what you did and the message you saw. **Never** paste your keys, your passphrase or a file from your ONISM folder.

---

## What it costs

Cloudflare's prices for Standard storage, in US dollars:

| | Free each month | After that |
|---|---|---|
| Storage | 10 GB | $0.015 per GB a month. From 2027 it is $0.0185, see below. |
| Writes and listings ("Class A") | 1 million | $4.50 per million |
| Reads ("Class B") | 10 million | $0.36 per million |
| Download traffic | free | free |

- **The storage price goes up.** Accounts that turn on R2 on or after 1 January 2027 pay $0.0185 from the start. Older ones pay it from 15 March 2027. The free amounts stay.
- Cloudflare rounds up. With 10.1 GB you pay for 1 full extra GB.

**How much does ONISM use?**

- **Storage:** very little. A note or a password takes less than 1 KB in most cases. Ten thousand of them are a few MB. Photos and files take their own size, up to 15 MB each.
- **Requests:** ONISM asks for a list each time it syncs. Two computers that are always on and one phone make about 160,000 "Class A" requests a month, and a few more while you use the app. That is well under the free million. The number grows with more devices, and when you have many thousands of entries. Look at your bucket's **Metrics** tab after the first month.

**Get an email before it costs something:** Cloudflare → **Manage Account** → **Billing** → **Billable Usage** → **Create budget alert**. Set it to 1 dollar. The alert only tells you. It doesn't stop the use.

## What Cloudflare can and can't see

| Cloudflare can't see | Cloudflare can see |
|---|---|
| Your notes, passwords, 2FA keys, servers and files | That you have a bucket, your email and your payment details |
| Titles, tags, file names | How many devices you have, as random numbers |
| The names of your places (workspaces and projects) | How many entries and files each one wrote, and when |
| Your passphrase | Sizes, rounded up: in steps of 256 bytes for entries, 4 KB for files |
| | The name of a passphrase group, for example `daily`. Don't put a secret in a group's name. |
| | The internet address (IP) of your devices |

Cloudflare also encrypts what it stores, with its own keys. ONISM doesn't depend on that. Your data is already encrypted before it leaves your device.

**Your passphrase is what protects the data.** A person who gets a copy of your bucket can try passphrases on their own computer, as many as they like. ONISM makes each try slow. That helps only if the passphrase is long. Use six or more **random** words.

## Keep the data in the EU or the US

Cloudflare can promise that a bucket's data stays in one region. You choose this when you create the bucket. **It can't be changed later.**

1. In [step 4](#4-create-a-bucket), under **Location**, select **Specify jurisdiction**.
2. Choose **European Union (EU)** or **United States (US)**.
3. In ONISM, paste the **whole address** in the **Account ID** box:

   ```
   EU   https://YOUR-ACCOUNT-ID.eu.r2.cloudflarestorage.com
   US   https://YOUR-ACCOUNT-ID.us.r2.cloudflarestorage.com
   ```

If you paste only the account ID and Cloudflare answers "no such bucket", ONISM looks in the EU and the US by itself.

There is also a FedRAMP region for Cloudflare's enterprise customers. It works only with the whole address.

## Optional: bucket lock

**You don't need this.** It is extra protection against one thing: a person or a program that has your token and deletes or overwrites your data in the bucket.

Without it you are already fairly safe. Each device keeps its own full copy, and puts back anything that is missing in the bucket at the next sync. A lock also helps when all your devices are lost at the same time.

1. In Cloudflare open your bucket → **Settings**.
2. Scroll to **Bucket lock rules** and select **Add rule**.
3. Name: `onism-log`. Prefix: `v1/log/`. Retention: **Indefinite**.
4. Select **Save changes**.
5. If you keep photos and files in ONISM, add a second rule the same way with the prefix `v1/files/`.

**Never lock these:**

- `v1/keys/`: ONISM must change files there when you change your passphrase, delete a workspace, or run `onism rekey`.
- The whole bucket (an empty prefix), because that includes `v1/keys/`.

With a lock, the bucket only grows, and you must delete the rules before you can empty it.

## If your token leaks

Somebody with your token can download the encrypted files, delete them, or add rubbish. They **can't read** your data without your passphrase. Act quickly anyway.

1. **Stop the old token.** Cloudflare → **R2** → **Overview** → **API Tokens** → **Manage**. Find the token and delete it. Your devices stop syncing. Nothing on them is lost.
2. **Make a new token**: [step 5](#5-create-a-token).
3. **On each device**, give the new values: **Settings** → **Sync** → **Change the sync details** → **Save**. In a terminal: `onism remote set`.
4. Unlock ONISM on each device and select **Sync now**. This puts back what was deleted, and replaces files that aren't genuine.

**Was your passphrase short, or used somewhere else too?** Then think of the stored passwords as known. Change the passphrase with `onism passwd`, and change the important passwords on the websites themselves. A new ONISM passphrase doesn't protect copies that were already taken.

**Lost a phone or a computer?** It has the token too. Do the same steps, and run `onism rekey` for each workspace, for example `onism rekey personal`. See [You lost a device](manual/backups.md#you-lost-a-device).

## Other S3 services

ONISM is made for and tested with Cloudflare R2. The **Account ID** box also takes the address of another service that speaks the S3 language, for example `https://s3.example.com`. It can work, but nobody has tested it, and there are limits in the code:

- The address must start with `https://`. Only the server name is used. Anything after it is cut off.
- The bucket name goes after the address (`https://s3.example.com/my-bucket`), not in front of it.
- The region is always sent as `auto`. **Services that check the region, such as Amazon S3, refuse this.** There is no setting for it.
- The service must support conditional uploads (`If-None-Match` and `If-Match`). Without them, two devices can overwrite each other's files.

If you try one, keep backups, and tell us in an [issue](https://github.com/iammhador/onism/issues) how it went.

## Remove it all

**Stop syncing one computer** (the bucket stays):

```
onism remote rm
```

You see `sync credentials removed from this device (the bucket is untouched)`. Your data stays on the computer. On Android, uninstall the app or clear its storage. This deletes the data on that phone.

**Delete everything at Cloudflare.** First check that one device has all your data, and make a [backup](manual/backups.md#make-a-backup-now).

1. Run `onism remote rm` on each computer. If you don't, a computer puts the files back.
2. Open the bucket → **Settings**. Delete all **Bucket lock rules**, if you have any.
3. Scroll to **Empty Bucket** and select **Empty**. Confirm. **This can't be undone.**
4. Scroll to **Delete Bucket** and select **Delete**. Confirm.
5. **R2** → **Overview** → **API Tokens** → **Manage**: delete the token.
6. To end the R2 subscription: **Billing** → **Subscriptions**, find R2, then **Cancel**.

## Sources

Cloudflare's pages, read on 17 December 2026:

- [R2: get started](https://developers.cloudflare.com/r2/get-started/) and [with the S3 API](https://developers.cloudflare.com/r2/get-started/s3/)
- [Prices](https://developers.cloudflare.com/r2/pricing/)
- [API tokens](https://developers.cloudflare.com/r2/api/tokens/)
- [Buckets: create](https://developers.cloudflare.com/r2/buckets/create-buckets/), [empty and delete](https://developers.cloudflare.com/r2/buckets/delete-buckets/), [lock](https://developers.cloudflare.com/r2/buckets/bucket-locks/)
- [Where the data is](https://developers.cloudflare.com/r2/reference/data-location/) and [how it is protected](https://developers.cloudflare.com/r2/reference/data-security/)
- [Find your account ID](https://developers.cloudflare.com/fundamentals/account/find-account-and-zone-ids/)
- [Payment methods](https://developers.cloudflare.com/billing/get-started/create-billing-profile/), [budget alerts](https://developers.cloudflare.com/billing/manage/budget-alerts/), [cancel a subscription](https://developers.cloudflare.com/billing/manage/cancel-subscription/)
