# Autofill

## On Android

ONISM can fill in your username, password and 2FA code in apps and websites.

### Turn it on

1. In ONISM: **Settings** → **Autofill** → **Turn on**.
2. Choose **ONISM** in the list that Android shows.
3. **For Chrome:** open Chrome → **Settings** → **Autofill services** → **Autofill using another service**. Then close Chrome and open it again.

### Use it

Select the username or password box in an app or website. Your login shows above the keyboard or under the box. Select it. If ONISM is locked, it asks for your fingerprint or passphrase first.

- **On a website,** ONISM offers a login only on the address that is saved with it, and its subdomains. For well-known sites it also knows the company's other addresses and apps. A copy of your bank's page at a strange address gets nothing. If autofill offers nothing, look at the address first. Don't use **Search ONISM…** on a website unless you are sure: it can fill any login anywhere.
- **In an app,** select **Search ONISM…** the first time and pick the login. Keep **Remember for this app** ticked.

### Save new logins

When you log in somewhere new, Android asks if you want to save it to ONISM. Select **Save**. When you changed a password, ONISM offers to update the login you have.

### It shows nothing

- Is ONISM still chosen? Look in the phone's **Settings** and search for "autofill".
- In Chrome, is **Autofill using another service** on?
- Does the login in ONISM have a website? **Settings** → **Password health** → **Websites** lists the ones that don't.
- Some apps and banks block autofill. Then copy the password from ONISM.

## On Linux

There is no browser extension. You have two ways:

- **Copy** the password in the app, or with `onism get github`.
- **`onism fill github --delay 5s`** waits 5 seconds, then types the username, Tab and the password into the window that you are in. Click in the username box of the website in that time. It needs the program `wtype` and a desktop that allows it, such as Hyprland or Sway. It doesn't work on GNOME or on X11.

> **Without `--delay`, it types into the terminal where you started it,** and your password is there for everybody to read. Leave the delay out only when you start it from a keyboard shortcut of your desktop.

`onism fill` doesn't check the address of the page. Look at it yourself first.
