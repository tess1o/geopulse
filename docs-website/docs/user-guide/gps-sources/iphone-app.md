---
title: Connecting the GeoPulse iPhone App
description: Connect the GeoPulse iPhone app to your account with a QR code or a link, without typing a server address or password.
---

# Connecting the GeoPulse iPhone App

The GeoPulse app for iPhone records your location and shows your timeline. It is not in the App Store yet: see
[how to build and install it](https://github.com/tess1o/geopulse/blob/main/ios/README.md#install-on-your-iphone).

You connect it from GeoPulse in the browser. There is no server address, email or password to type.

## From a computer

1. Open **Location Sources** and choose **Connect iPhone** (also in **Profile → Security**).
2. Scan the QR code with the iPhone's Camera and tap **Open in GeoPulse**. Or, in the app, tap **Scan QR Code** on the sign-in screen.
3. Check the server on the iPhone and tap **Connect**.
4. The iPhone and the browser show the same number. Choose **Allow** in the browser. If your iPhone shows another number or none, choose **Deny**.
5. On the iPhone, tap **Start Recording** if you want it to record your location.

A QR code works once and for 5 minutes. **New QR code** makes another one.

## In the iPhone's browser

1. Sign in to GeoPulse in the browser, open **Location Sources** and choose **Connect iPhone**.
2. Tap **Open in GeoPulse**, then **Continue** when iOS asks.
3. Tap **Connect**. If the window doesn't know your GeoPulse sign-in, it asks you to sign in first.

## The server address

The QR code contains the address the iPhone uses. GeoPulse suggests `GEOPULSE_PUBLIC_BASE_URL` when it is set, otherwise the
address in your browser. Change it in the dialog when the iPhone needs another one:

- `localhost` only works on the computer itself. Use the address you open GeoPulse at from other devices.
- An address in your home network (`http://192.168.…`) only works at home or over a VPN. Points wait on the iPhone until the server can be reached.
- HTTP addresses work, but nothing is encrypted: others on the same network could read the sign-in and your data. Use HTTPS when you can. Apple also plans to drop HTTP for the sign-in window of **Open in GeoPulse**; the QR code doesn't use that window.

## Checking the connection

**Location Sources** shows whether an iPhone is connected and when it last contacted GeoPulse. After 24 hours without contact it
shows a warning: open GeoPulse on the iPhone and check that recording is on. After an
update from an older GeoPulse version, a connected iPhone appears once it uploads again.

## Changing or removing the connection

- Connecting to another server or account asks first and shows both. Points that were not uploaded yet stay on the iPhone until you send or delete them in **Library → Tracking**.
- To disconnect, sign out in the app (**Library → Profile**) and revoke its token (usually named "GeoPulse iPhone app") in **Profile → Security → API tokens**.

## If it doesn't connect

- **"This code was already used or has expired"**: make a new QR code.
- **The iPhone can't reach the server**: open the same address in Safari on the iPhone. Allow GeoPulse access to the local network when iOS asks.
- **A sign-in proxy in front of GeoPulse** (for example Authelia) must let `/api/` requests of the app through.
- You can always sign in by hand: enter the server address in the app, then your email and password or your single sign-on provider.
