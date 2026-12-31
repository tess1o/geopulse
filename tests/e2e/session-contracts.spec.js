import {test, expect} from '../fixtures/isolated-fixture.js';
import {TestConfig} from '../config/test-config.js';

/**
 * The server side of signing in: the cookies a browser gets, that signing out and password changes end sessions on
 * the server (not just in the browser), CSRF checks, and the rotating refresh tokens API and mobile clients use.
 * Every check talks to the backend directly with its own request context, so no browser state can hide a session
 * that the server still accepts.
 */

const API = `${TestConfig.API_BASE_URL}/api/v1`;
const SESSION_COOKIE = 'gp_session';
const CSRF_COOKIE = 'csrf-token';

const unwrap = (payload) => payload?.data ?? payload;
const bearer = (token) => ({Authorization: `Bearer ${token}`});

/** A request context with no cookies of its own. */
async function withClient(playwright, run) {
  const client = await playwright.request.newContext();
  try {
    return await run(client);
  } finally {
    await client.dispose();
  }
}

async function browserSignIn(client, user) {
  const response = await client.post(`${API}/auth/sessions`, {data: {email: user.email, password: user.password}});
  expect(response.status(), `browser sign-in for ${user.email}`).toBe(200);
  return response;
}

async function apiSignIn(client, user) {
  const response = await client.post(`${API}/auth/api-sessions`, {data: {email: user.email, password: user.password}});
  expect(response.status(), `API sign-in for ${user.email}`).toBe(200);
  return unwrap(await response.json());
}

/** The status of GET /users/me sent with only the given session cookie. */
async function statusWithSessionCookie(playwright, sessionSecret) {
  return withClient(playwright, async (client) => {
    const response = await client.get(`${API}/users/me`, {headers: {Cookie: `${SESSION_COOKIE}=${sessionSecret}`}});
    return response.status();
  });
}

async function statusWithAccessToken(client, accessToken) {
  return (await client.get(`${API}/users/me`, {headers: bearer(accessToken)})).status();
}

async function cookieValue(client, name) {
  const {cookies} = await client.storageState();
  return cookies.find(cookie => cookie.name === name)?.value;
}

/** The `code` of an RFC 7807 problem response. */
async function errorCode(response) {
  return (await response.json()).code;
}

/** Codes live 5 seconds by default; give the exchange room on a slow runner. Expiry has its own test. */
async function extendCode(dbManager, code) {
  const result = await dbManager.client.query(
    `UPDATE mobile_auth_codes SET expires_at = NOW() + INTERVAL '5 minutes' WHERE code = $1`, [code]);
  expect(result.rowCount).toBe(1);
}

async function sessionRows(dbManager, userId) {
  const result = await dbManager.client.query(
    `SELECT client_type, auth_method, revoked_reason FROM user_sessions WHERE user_id = $1 ORDER BY created_at`,
    [userId]);
  return result.rows;
}

test.describe('Session contracts', () => {

  test('browser sign-in sets an HttpOnly session cookie and a readable CSRF cookie, and returns no secrets', async ({page, playwright, isolatedUsers, dbManager}) => {
    const user = await isolatedUsers.create(page);

    await withClient(playwright, async (client) => {
      const response = await browserSignIn(client, user);
      const body = unwrap(await response.json());
      expect(body.user.email).toBe(user.email);
      expect(body.user.role).toBe('USER');
      expect(JSON.stringify(body)).not.toMatch(/gp_(bs|at|rt)_/);

      const {cookies} = await client.storageState();
      const session = cookies.find(cookie => cookie.name === SESSION_COOKIE);
      expect(session, 'session cookie').toBeDefined();
      expect(session).toMatchObject({httpOnly: true, sameSite: 'Lax', path: '/', secure: false});
      // The CSRF cookie is issued by the first safe request and must be readable by the frontend.
      expect((await client.get(`${API}/users/me`)).status()).toBe(200);
      const csrf = (await client.storageState()).cookies.find(cookie => cookie.name === CSRF_COOKIE);
      expect(csrf, 'CSRF cookie').toBeDefined();
      expect(csrf).toMatchObject({httpOnly: false, sameSite: 'Lax', path: '/'});
      expect(csrf.value).not.toBe(session.value);
    });

    const dbUser = await dbManager.getUserByEmail(user.email);
    expect(await sessionRows(dbManager, dbUser.id)).toEqual([
      {client_type: 'BROWSER', auth_method: 'PASSWORD', revoked_reason: null},
    ]);
  });

  test('requests without a session are rejected and wrong credentials create no session', async ({page, playwright, isolatedUsers, dbManager}) => {
    const user = await isolatedUsers.create(page);
    const dbUser = await dbManager.getUserByEmail(user.email);

    await withClient(playwright, async (client) => {
      expect((await client.get(`${API}/users/me`)).status()).toBe(401);
      expect((await client.get(`${API}/users/me`, {headers: {Cookie: `${SESSION_COOKIE}=gp_bs_not-a-real-session`}})).status()).toBe(401);
      expect((await client.get(`${API}/users/me`, {headers: bearer('gp_at_not-a-real-token')})).status()).toBe(401);

      const wrongPassword = await client.post(`${API}/auth/sessions`, {data: {email: user.email, password: `${user.password}x`}});
      expect(wrongPassword.status()).toBe(401);
      const wrongApiPassword = await client.post(`${API}/auth/api-sessions`, {data: {email: user.email, password: `${user.password}x`}});
      expect(wrongApiPassword.status()).toBe(401);
      expect(await cookieValue(client, SESSION_COOKIE)).toBeUndefined();
    });

    expect(await sessionRows(dbManager, dbUser.id)).toEqual([]);
  });

  test('signing out ends the session on the server, while another session of the same user keeps working', async ({page, playwright, isolatedUsers, dbManager}) => {
    const user = await isolatedUsers.create(page);

    await withClient(playwright, async (laptop) => {
      await withClient(playwright, async (phone) => {
        await browserSignIn(laptop, user);
        await browserSignIn(phone, user);
        const laptopSecret = await cookieValue(laptop, SESSION_COOKIE);
        const phoneSecret = await cookieValue(phone, SESSION_COOKIE);
        expect(laptopSecret).not.toBe(phoneSecret);

        const logout = await laptop.delete(`${API}/auth/sessions/current`);
        expect(logout.status()).toBe(200);
        expect(logout.headers()['cache-control']).toBe('no-store');
        expect(unwrap(await logout.json())).toEqual({idpLogoutUrl: null});
        expect(await cookieValue(laptop, SESSION_COOKIE)).toBeUndefined();

        // Replaying the old cookie, as a stolen copy would, no longer works.
        expect(await statusWithSessionCookie(playwright, laptopSecret)).toBe(401);
        expect(await statusWithSessionCookie(playwright, phoneSecret)).toBe(200);
        expect((await phone.get(`${API}/users/me`)).status()).toBe(200);
      });
    });

    const dbUser = await dbManager.getUserByEmail(user.email);
    expect((await sessionRows(dbManager, dbUser.id)).map(row => row.revoked_reason)).toEqual(['LOGOUT', null]);
  });

  test('a session past its idle expiry is rejected', async ({page, playwright, isolatedUsers, dbManager}) => {
    const user = await isolatedUsers.create(page);
    const dbUser = await dbManager.getUserByEmail(user.email);

    await withClient(playwright, async (client) => {
      await browserSignIn(client, user);
      const secret = await cookieValue(client, SESSION_COOKIE);
      expect(await statusWithSessionCookie(playwright, secret)).toBe(200);

      await dbManager.client.query(
        `UPDATE user_sessions SET idle_expires_at = NOW() - INTERVAL '1 second' WHERE user_id = $1`, [dbUser.id]);
      expect(await statusWithSessionCookie(playwright, secret)).toBe(401);
    });
  });

  test('a CSRF header that does not match the CSRF cookie blocks a cookie-authenticated write', async ({page, playwright, isolatedUsers, dbManager}) => {
    const user = await isolatedUsers.create(page, {fullName: 'Csrf Original'});
    const dbUser = await dbManager.getUserByEmail(user.email);
    const fullName = async () =>
      (await dbManager.client.query('SELECT full_name FROM users WHERE id = $1', [dbUser.id])).rows[0].full_name;

    await withClient(playwright, async (client) => {
      await browserSignIn(client, user);
      await client.get(`${API}/users/me`);
      const csrf = await cookieValue(client, CSRF_COOKIE);
      expect(csrf).toBeTruthy();

      const forged = await client.patch(`${API}/users/me`, {
        headers: {'X-CSRF-Token': `${csrf}x`}, data: {fullName: 'Csrf Forged'}});
      expect(forged.status()).toBe(400);
      expect(await errorCode(forged)).toBe('CSRF_TOKEN_INVALID');
      expect(await fullName()).toBe('Csrf Original');

      const matching = await client.patch(`${API}/users/me`, {
        headers: {'X-CSRF-Token': csrf}, data: {fullName: 'Csrf Matching'}});
      expect(matching.status()).toBe(200);
      expect(await fullName()).toBe('Csrf Matching');

      // A form post with a session cookie must always carry the header: browsers send forms cross-site.
      const codeCount = async () => Number((await dbManager.client.query(
        'SELECT COUNT(*) FROM mobile_auth_codes WHERE user_id = $1', [dbUser.id])).rows[0].count);
      const form = await client.post(`${API}/auth/mobile-codes`, {form: {unused: '1'}});
      expect(form.status()).toBe(400);
      expect(await errorCode(form)).toBe('CSRF_TOKEN_INVALID');
      expect(await codeCount()).toBe(0);
      const formWithToken = await client.post(`${API}/auth/mobile-codes`, {headers: {'X-CSRF-Token': csrf}, form: {unused: '1'}});
      expect(formWithToken.status()).toBe(200);
      expect(unwrap(await formWithToken.json()).code).toBeTruthy();
      expect(await codeCount()).toBe(1);
    });
  });

  test('a bearer-token client needs no CSRF token', async ({page, playwright, isolatedUsers, dbManager}) => {
    const user = await isolatedUsers.create(page, {fullName: 'Bearer Original'});
    const dbUser = await dbManager.getUserByEmail(user.email);

    await withClient(playwright, async (client) => {
      const {accessToken} = await apiSignIn(client, user);
      const response = await client.patch(`${API}/users/me`, {headers: bearer(accessToken), data: {fullName: 'Bearer Changed'}});
      expect(response.status()).toBe(200);
    });

    const row = await dbManager.client.query('SELECT full_name FROM users WHERE id = $1', [dbUser.id]);
    expect(row.rows[0].full_name).toBe('Bearer Changed');
  });

  test('refreshing an API session rotates both tokens; reusing an old refresh token after the grace window revokes the session', async ({page, playwright, isolatedUsers, dbManager}) => {
    const user = await isolatedUsers.create(page);
    const dbUser = await dbManager.getUserByEmail(user.email);

    await withClient(playwright, async (client) => {
      const first = await apiSignIn(client, user);
      expect(first.accessToken).toMatch(/^gp_at_/);
      expect(first.refreshToken).toMatch(/^gp_rt_/);
      expect(first.expiresIn).toBe(1800);
      expect(await statusWithAccessToken(client, first.accessToken)).toBe(200);

      const refreshResponse = await client.post(`${API}/auth/api-sessions/current/refresh`, {data: {refreshToken: first.refreshToken}});
      expect(refreshResponse.status()).toBe(200);
      const second = unwrap(await refreshResponse.json());
      expect(second.accessToken).toMatch(/^gp_at_/);
      expect(second.refreshToken).toMatch(/^gp_rt_/);
      expect(second.accessToken).not.toBe(first.accessToken);
      expect(second.refreshToken).not.toBe(first.refreshToken);
      expect(second.expiresIn).toBe(1800);

      expect(await statusWithAccessToken(client, first.accessToken)).toBe(401);
      expect(await statusWithAccessToken(client, second.accessToken)).toBe(200);

      // Within the grace window a reused refresh token is a client race: it fails but the session survives.
      const raced = await client.post(`${API}/auth/api-sessions/current/refresh`, {data: {refreshToken: first.refreshToken}});
      expect(raced.status()).toBe(400);
      expect(await errorCode(raced)).toBe('INVALID_REFRESH_TOKEN');
      expect(await statusWithAccessToken(client, second.accessToken)).toBe(200);

      // After the window it is treated as a stolen token and the whole session ends.
      await dbManager.client.query(
        `UPDATE user_sessions SET refresh_rotated_at = NOW() - INTERVAL '31 seconds' WHERE user_id = $1`, [dbUser.id]);
      const reused = await client.post(`${API}/auth/api-sessions/current/refresh`, {data: {refreshToken: first.refreshToken}});
      expect(reused.status()).toBe(400);
      expect(await errorCode(reused)).toBe('INVALID_REFRESH_TOKEN');
      expect(await statusWithAccessToken(client, second.accessToken)).toBe(401);
      const latest = await client.post(`${API}/auth/api-sessions/current/refresh`, {data: {refreshToken: second.refreshToken}});
      expect(latest.status()).toBe(400);
      expect(await errorCode(latest)).toBe('INVALID_REFRESH_TOKEN');
    });

    expect(await sessionRows(dbManager, dbUser.id)).toEqual([
      {client_type: 'API', auth_method: 'PASSWORD', revoked_reason: 'REFRESH_TOKEN_REUSE'},
    ]);
  });

  test('an expired access token is rejected but its refresh token still renews the session', async ({page, playwright, isolatedUsers, dbManager}) => {
    const user = await isolatedUsers.create(page);
    const dbUser = await dbManager.getUserByEmail(user.email);

    await withClient(playwright, async (client) => {
      const first = await apiSignIn(client, user);
      await dbManager.client.query(
        `UPDATE user_sessions SET access_expires_at = NOW() - INTERVAL '1 second' WHERE user_id = $1`, [dbUser.id]);
      expect(await statusWithAccessToken(client, first.accessToken)).toBe(401);

      const refreshResponse = await client.post(`${API}/auth/api-sessions/current/refresh`, {data: {refreshToken: first.refreshToken}});
      expect(refreshResponse.status()).toBe(200);
      const second = unwrap(await refreshResponse.json());
      expect(await statusWithAccessToken(client, second.accessToken)).toBe(200);
    });
  });

  test('signing out an API session with its bearer token ends both of its tokens', async ({page, playwright, isolatedUsers, dbManager}) => {
    const user = await isolatedUsers.create(page);
    const dbUser = await dbManager.getUserByEmail(user.email);

    await withClient(playwright, async (client) => {
      const session = await apiSignIn(client, user);
      const logout = await client.delete(`${API}/auth/sessions/current`, {headers: bearer(session.accessToken)});
      expect(logout.status()).toBe(200);

      expect(await statusWithAccessToken(client, session.accessToken)).toBe(401);
      const refresh = await client.post(`${API}/auth/api-sessions/current/refresh`, {data: {refreshToken: session.refreshToken}});
      expect(refresh.status()).toBe(400);
      expect(await errorCode(refresh)).toBe('INVALID_REFRESH_TOKEN');
    });

    expect((await sessionRows(dbManager, dbUser.id)).map(row => row.revoked_reason)).toEqual(['LOGOUT']);
  });

  test('changing the password signs out every other session but keeps the current one', async ({page, playwright, isolatedUsers, dbManager}) => {
    const user = await isolatedUsers.create(page);
    const newPassword = `${user.password}-changed`;

    await withClient(playwright, async (current) => {
      await withClient(playwright, async (other) => {
        await browserSignIn(current, user);
        await browserSignIn(other, user);
        const api = await apiSignIn(other, user);
        await current.get(`${API}/users/me`);

        const change = await current.put(`${API}/users/me/password`, {
          headers: {'X-CSRF-Token': await cookieValue(current, CSRF_COOKIE)},
          data: {oldPassword: user.password, newPassword}});
        expect(change.status()).toBe(200);

        expect((await current.get(`${API}/users/me`)).status()).toBe(200);
        expect((await other.get(`${API}/users/me`)).status()).toBe(401);
        expect(await statusWithAccessToken(other, api.accessToken)).toBe(401);

        const oldLogin = await other.post(`${API}/auth/sessions`, {data: {email: user.email, password: user.password}});
        expect(oldLogin.status()).toBe(401);
        const newLogin = await other.post(`${API}/auth/sessions`, {data: {email: user.email, password: newPassword}});
        expect(newLogin.status()).toBe(200);
      });
    });

    const dbUser = await dbManager.getUserByEmail(user.email);
    expect((await sessionRows(dbManager, dbUser.id)).map(row => row.revoked_reason))
      .toEqual([null, 'PASSWORD_CHANGED', 'PASSWORD_CHANGED', null]);
  });

  test('a mobile sign-in code exchanges once for a working, uncached API session', async ({page, playwright, isolatedUsers, dbManager}) => {
    const user = await isolatedUsers.create(page);
    const dbUser = await dbManager.getUserByEmail(user.email);

    await withClient(playwright, async (browser) => {
      await browserSignIn(browser, user);
      await browser.get(`${API}/users/me`);
      const codeResponse = await browser.post(`${API}/auth/mobile-codes`, {
        headers: {'X-CSRF-Token': await cookieValue(browser, CSRF_COOKIE)}});
      expect(codeResponse.status()).toBe(200);
      const {code, deeplinkUrl} = unwrap(await codeResponse.json());
      expect(code).toBeTruthy();
      expect(deeplinkUrl).toBe('app://auth/code/exchange');
      await extendCode(dbManager, code);

      await withClient(playwright, async (phone) => {
        const exchange = await phone.post(`${API}/auth/mobile-sessions`, {data: {sessionCode: code}});
        expect(exchange.status()).toBe(200);
        expect(exchange.headers()['cache-control']).toBe('no-store');
        expect(exchange.headers()['pragma']).toBe('no-cache');
        const session = unwrap(await exchange.json());
        expect(session.email).toBe(user.email);
        expect(session.accessToken).toMatch(/^gp_at_/);
        expect(session.refreshToken).toMatch(/^gp_rt_/);
        expect(await statusWithAccessToken(phone, session.accessToken)).toBe(200);

        const replay = await phone.post(`${API}/auth/mobile-sessions`, {data: {sessionCode: code}});
        expect(replay.status()).toBe(410);
        expect(await errorCode(replay)).toBe('MOBILE_SESSION_CODE_INVALID');
      });
    });

    expect(await sessionRows(dbManager, dbUser.id)).toEqual([
      {client_type: 'BROWSER', auth_method: 'PASSWORD', revoked_reason: null},
      {client_type: 'API', auth_method: 'MOBILE_CODE', revoked_reason: null},
    ]);
  });

  test('two simultaneous exchanges of one mobile sign-in code create exactly one session', async ({page, playwright, isolatedUsers, dbManager}) => {
    const user = await isolatedUsers.create(page);
    const dbUser = await dbManager.getUserByEmail(user.email);

    await withClient(playwright, async (browser) => {
      await browserSignIn(browser, user);
      await browser.get(`${API}/users/me`);
      const codeResponse = await browser.post(`${API}/auth/mobile-codes`, {
        headers: {'X-CSRF-Token': await cookieValue(browser, CSRF_COOKIE)}});
      const {code} = unwrap(await codeResponse.json());
      await extendCode(dbManager, code);

      await withClient(playwright, async (first) => {
        await withClient(playwright, async (second) => {
          const responses = await Promise.all([first, second].map(client =>
            client.post(`${API}/auth/mobile-sessions`, {data: {sessionCode: code}})));
          expect(responses.map(response => response.status())).toContain(200);
          // Known bug of the Java backend: consumeAuthenticationCode reads the unused code with a plain SELECT and then marks it deleted,
          // so both concurrent exchanges pass the check and each gets a session. Remove test.fail once the code is
          // consumed atomically (UPDATE ... WHERE deleted_at IS NULL and check the row count).
          test.fail(!TestConfig.IS_GO_BACKEND, 'a mobile sign-in code can be exchanged twice concurrently');
          expect(responses.map(response => response.status()).sort()).toEqual([200, 410]);
        });
      });
    });

    expect((await sessionRows(dbManager, dbUser.id)).map(row => row.auth_method)).toEqual(['PASSWORD', 'MOBILE_CODE']);
  });

  test('an expired or unknown mobile sign-in code creates no session', async ({page, playwright, isolatedUsers, dbManager}) => {
    const user = await isolatedUsers.create(page);
    const dbUser = await dbManager.getUserByEmail(user.email);

    await withClient(playwright, async (client) => {
      await browserSignIn(client, user);
      await client.get(`${API}/users/me`);
      const codeResponse = await client.post(`${API}/auth/mobile-codes`, {
        headers: {'X-CSRF-Token': await cookieValue(client, CSRF_COOKIE)}});
      const {code} = unwrap(await codeResponse.json());
      await dbManager.client.query(
        `UPDATE mobile_auth_codes SET expires_at = NOW() - INTERVAL '1 second' WHERE code = $1`, [code]);

      for (const sessionCode of [code, 'no-such-code']) {
        const exchange = await client.post(`${API}/auth/mobile-sessions`, {data: {sessionCode}});
        expect(exchange.status(), sessionCode).toBe(410);
        expect(await errorCode(exchange)).toBe('MOBILE_SESSION_CODE_INVALID');
      }
    });

    expect((await sessionRows(dbManager, dbUser.id)).map(row => row.client_type)).toEqual(['BROWSER']);
  });
});
