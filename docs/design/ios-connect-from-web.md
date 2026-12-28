# Connect the iOS app from the web UI

Status: implemented 2026-12-28 on `tess1o/ios-app`; the checks on a real iPhone below are open
Date: 2026-12-28
Reviewed by: Claude and Codex (gpt-6.2-sol), see [Review](#review)

## Goal

A signed-in user connects the iPhone app from the GeoPulse web UI without typing a server address, email or password.
Filling in only the server address is a fallback, not the feature (user's decision, 2026-12-28).

Today the web UI never mentions the app. The app registers no link scheme, has no QR scanner, and asks for the server
and a sign-in. The existing one-time mobile code lives 5 s and belongs to the single sign-on hand-over (`/app/mobile`).

## Entry points

- **Location Sources**: a "GeoPulse for iPhone" card above everything else, also when other sources exist. Once a phone is
  connected it shows that and the last contact instead of the invitation, and warns after 24 hours without contact, like any
  other source. The server notes which app install uses a token (`user_api_tokens.app_device_id`, from the app's
  `X-Device-Id` on uploads and when it connects). The token's name says nothing: a phone keeps its token when it signs in
  again, also an old, renamed or pasted one.
- **Profile → Security**: a "Connect iPhone" button beside API tokens, opening the same dialog.
- Demo users see it disabled with the reason. The server enforces that too.

## From a computer

1. The dialog shows install instructions, the server address, a QR code and **Copy setup link**. Text: "Scan with the
   iPhone's Camera, or with Scan QR Code in GeoPulse."
2. The QR is `{server}/connect-ios#<one-time code>`.
   - With the Camera: the page opens in Safari and shows **Open in GeoPulse**, plus install instructions if the app is
     missing.
   - With Scan QR Code on the app's sign-in screen: no Safari, no link scheme. A proxy that blocks only the page doesn't
     matter then; one that also blocks the API still does.
3. The app shows "Connect to geo.example.com?". The user taps **Connect**.
4. The app and the web dialog show the same six-digit number. The dialog: "An iPhone wants to connect. Does it show
   482 913?" **Allow** / **Deny**. One click, nothing to type.
5. The app signs in, creates its upload token and shows the account once both are saved. The dialog says "Signed in as
   anna@example.com. Finish in GeoPulse." when the server has issued the session; it can't know more than that.

**New QR** cancels the previous request. The dialog never replaces one by itself.

## In the iPhone's own browser

There is no second screen, so there is no QR and no Allow step.

1. The dialog shows **Open in GeoPulse**. The link carries only the server address.
2. The app opens the system's sign-in window (`ASWebAuthenticationSession`, sharing the browser's cookies) on
   `/app/connect-ios/authorize`: "Connect the GeoPulse app to geo.example.com as anna@example.com". The user taps
   **Connect**, and only then is a code issued.
3. The window closes and the app is signed in. The browser stays signed in.

iOS adds its own questions ("Open in GeoPulse?", "GeoPulse wants to use geo.example.com to sign in"). If the window has
no GeoPulse sign-in (another browser, private mode, an installed web app, another address of the same server), the normal
web sign-in shows there first, by password or single sign-on, and then returns to this page. The page is under `/app`
because the login's return path accepts only `/app` routes (`frontend/src/utils/loginRedirect.js`); `/connect-ios` is public.

## In the app

- A scanned code or link is only parsed on the phone. The app contacts the server after the user taps Connect. In the
  phone's own browser, Open in GeoPulse starts the sign-in window, which has to load the page to show its Connect button.
- **Already connected** (same server, same user by id, working session and upload token): says so, changes nothing, and
  ends a session issued only to find that out.
- **Signed out or tracking only** on the same server: offers to sign in, and keeps the upload token when it is the same
  user's.
- **Another server or account**: shows the current and the new one, Cancel as the default, and an explicit **Switch**. A
  cancelled or failed switch leaves the old connection working. Unsent points follow today's rules: they stay with their
  connection until the user sends or deletes them, except when the same user gets a new token on the same server.
- Connecting never starts recording. The app then shows the location permission and the recording switch as its next step.
- A used or expired code: "This code was already used or has expired. Make a new QR code on your computer."
- A link without a code always opens the sign-in window described above, also when the QR's code got lost on the way (a
  proxy's login page). Closing the window leaves the app's own sign-in with the server filled in.

## Server address

For the QR: `GEOPULSE_PUBLIC_BASE_URL` when it is set, else the base address GeoPulse is open at (with its port, and a path
prefix where the deployment supports one). It can be edited. `localhost` and other loopback addresses get a warning, because
the phone can't reach them. In the phone's own browser it is the address already open, so that its sign-in can be reused. The
app accepts only http(s) without user info, query or
fragment, and follows no redirect to another origin with credentials.

Plain HTTP works, with a "not encrypted" warning. Refusing it would send people to manual sign-in, which returns the same
session over the same connection and sends the password as well.

## Security

| Threat | Protection |
|---|---|
| QR photographed or seen on a shared screen | The code alone gives nothing. The first app to claim it binds it to its own secret, and the user compares that app's number with the dialog before Allow. The user's own phone then says the code was used, so there is no matching number: Deny. |
| Malicious link that repoints a configured phone's uploads | Connect or Switch screen naming the server and accounts; nothing changes before it. |
| Another app on the phone takes `geopulse://` links | In the phone's browser the link holds no code, and PKCE binds the result to the app that opened the sign-in window. (That does not prove which app it is.) **Accepted risk:** after a Camera scan the link carries the code, so such an app could claim it and show the right number itself. Scan QR Code avoids this. |
| Code in logs or history | It is in the URL fragment, which isn't part of the page request. The page reads it, clears it from the address bar at once, and never puts it in a query, a login redirect or a log. |
| Guessing, replay | Random, stored hashed, claimed once, redeemed once with the claimer's secret. 5 minutes to scan, 3 to allow, 2 to redeem. 30 wrong codes a minute per address, then 429. |

## Backend

New and separate from `mobile-codes` / `mobile-sessions`, which stay as they are for single sign-on.

- One table for connect requests: user, browser session, code hash, the app's S256
  challenge, number, state, expiry. A code from the phone's browser starts out allowed and bound to its app; a scanned one gets
  there only through claim and Allow. Every step locks its row, so two phones can't claim one code.
- Signed-in browser: create a request, read its status, allow, deny. Only the browser session that created a request can
  allow it, while that session is still valid. Browser writes keep the CSRF protection.
- Signed-in browser inside the app's sign-in window: issue a code for the app's challenge.
- App, no session: claim a request (code + challenge), then redeem it (code + verifier) for the usual API session. While the
  user hasn't pressed Allow, redeem answers "pending" and leaves the request alive. Approval, expiry and verifier
  are checked in the same step that issues the session.
- The public claim and redeem endpoints have a small limiter of their own (`AppConnectionAttemptLimiter`). It counts only wrong
  codes, so a waiting phone or several phones behind one proxy are never blocked.
- The demo guard must cover the anonymous endpoints too, by the request's user.

`AccountModel.complete` gets the session and the upload token first and then replaces the old connection as a whole. When the
Keychain refuses either, the old session and token stay and the new ones end on the server. This now holds for every sign-in.

## First version and later

**First version:** both paths above, Scan QR Code, the Switch screen, both entry points.

**Later:** "Not you? Disconnect" in the dialog (needs a link between a session and the upload token it created), showing the
first received location in the dialog. The `MOBILE_APP` GPS source stays skipped.

If the first version has to shrink, cut in this order: the Profile → Security entry, editing the address in the dialog.

## To check on a real iPhone (iOS 17 and newer)

Both paths, Switch and a second scan ran on an iOS 18.6 simulator against a real server on 2026-12-28.

- The sign-in window reuses Safari's GeoPulse sign-in. The simulator's window has a cookie store of its own and asked to sign
  in; a [developer report](https://developer.apple.com/forums/thread/801879) describes that as a simulator limit, with sharing
  working on a device. The session cookie is persistent, as sharing needs.
- iOS 18 logs that `ASWebAuthenticationSession` will stop supporting `http` addresses in a future version. The phone-browser path
  then needs HTTPS; the QR code doesn't use that window.
- Camera → page → app, with the app installed and missing.
- Behind an auth proxy: the fragment may get lost, and the sign-in window then takes over.

## Review

Claude and Codex agreed on this UX on 2026-12-28 after four rounds. Codex talked Claude into the page behind the QR and the
Allow step. The user's decision settled that connecting must sign in, not only fill in the server.

Two points are a recorded disagreement. The user decided both on 2026-12-28 as written above:

> Codex concurs with the v1 UX and recommends in-app scanning and trusted HTTPS for automatic sign-in because a competing app
> that receives the Camera handoff can claim it and display the correct number, and plain LAN HTTP can expose the issued
> refresh token and allow tampering with browser approval.

Claude's reasons: a Camera scan that passes only the address ends in the manual sign-in the user rejected, and the attack needs
a malicious app already on that iPhone. On plain HTTP, manual sign-in exposes the same session and the password too.
