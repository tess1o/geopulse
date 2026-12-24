import http from 'node:http';
import https from 'node:https';
import {test, expect} from '../fixtures/isolated-fixture.js';
import {LoginPage} from '../pages/LoginPage.js';
import {UserProfilePage} from '../pages/UserProfilePage.js';
import {TestConfig} from '../config/test-config.js';

// Endpoints chosen from ApiTokenScopeFilter: safe methods need `read`, other methods need `write`,
// and /api/v1/api-tokens needs full access (`all`).
const CURRENT_USER_URL = `${TestConfig.API_BASE_URL}/api/v1/users/me`;
const API_TOKENS_URL = `${TestConfig.API_BASE_URL}/api/v1/api-tokens`;

const unwrap = (payload) => payload?.data ?? payload;

async function loginAndOpenApiTokens(page, user) {
  const loginPage = new LoginPage(page);
  const userProfilePage = new UserProfilePage(page);
  await loginPage.loginViaApi(user.email, user.password);
  await openApiTokens(page, userProfilePage);
  return userProfilePage;
}

async function openApiTokens(page, userProfilePage) {
  await page.goto('/app/profile?tab=security');
  await expect(page.locator(userProfilePage.selectors.apiTokens.heading)).toBeVisible();
}

async function getApiTokensFromDb(dbManager, userId) {
  const result = await dbManager.client.query(
    'SELECT * FROM user_api_tokens WHERE user_id = $1 ORDER BY created_at', [userId]);
  return result.rows;
}

async function getFullNameFromDb(dbManager, userId) {
  const result = await dbManager.client.query('SELECT full_name FROM users WHERE id = $1', [userId]);
  return result.rows[0].full_name;
}

/** A request context with no session cookies, so only the API token authenticates requests. */
async function withTokenClient(playwright, run) {
  const client = await playwright.request.newContext();
  try {
    return await run(client);
  } finally {
    await client.dispose();
  }
}

const bearer = (secret) => ({Authorization: `Bearer ${secret}`});

/**
 * Sends a request with the path exactly as written. Playwright and fetch parse URLs with the WHATWG parser,
 * which turns `/a/%2e%2e/b` into `/b` before sending, so they cannot send the paths an attacker would.
 */
function rawRequest(origin, method, path, {headers = {}, body} = {}) {
  const url = new URL(origin);
  const transport = url.protocol === 'https:' ? https : http;
  const payload = body === undefined ? undefined : JSON.stringify(body);
  const payloadHeaders = payload === undefined ? {}
    : {'Content-Type': 'application/json', 'Content-Length': Buffer.byteLength(payload)};
  return new Promise((resolve, reject) => {
    const request = transport.request({
      host: url.hostname,
      port: url.port || (url.protocol === 'https:' ? 443 : 80),
      method,
      path,
      headers: {...headers, ...payloadHeaders},
    }, (response) => {
      let text = '';
      response.setEncoding('utf8');
      response.on('data', (chunk) => { text += chunk; });
      response.on('end', () => resolve({status: response.statusCode, headers: response.headers, text}));
    });
    request.on('error', reject);
    if (payload !== undefined) {
      request.write(payload);
    }
    request.end();
  });
}

test.describe('API Tokens', () => {

  test('shows a new token secret once and lists read-only and full-access tokens', async ({page, isolatedUsers, dbManager}) => {
    const testUser = await isolatedUsers.create(page);
    const userProfilePage = await loginAndOpenApiTokens(page, testUser);
    const sel = userProfilePage.selectors.apiTokens;

    await expect(page.locator(sel.rows)).toContainText('No API tokens created.');

    const readSecret = await userProfilePage.createApiToken('E2E read only', 'readOnly');
    const fullSecret = await userProfilePage.createApiToken('E2E full access', 'full');

    expect(readSecret).toMatch(/^gp_sa_/);
    expect(fullSecret).toMatch(/^gp_sa_/);
    expect(fullSecret).not.toBe(readSecret);

    const readRow = page.locator(sel.rows, {hasText: 'E2E read only'});
    const fullRow = page.locator(sel.rows, {hasText: 'E2E full access'});
    await expect(readRow).toContainText('Read only');
    await expect(readRow).toContainText('Active');
    await expect(fullRow).toContainText('Full access');
    await expect(fullRow).toContainText('Active');

    // After the dialog is closed, and again after a reload, only the short preview is shown
    const secretShown = (secrets) => page.evaluate((values) =>
      values.some(value => document.body.innerText.includes(value)
        || Array.from(document.querySelectorAll('input')).some(input => input.value === value)), secrets);
    expect(await secretShown([readSecret, fullSecret])).toBe(false);

    await page.reload();
    await expect(page.locator(sel.heading)).toBeVisible();
    await expect(page.locator(sel.rows)).toHaveCount(2);
    await expect(page.locator(sel.createdDialog)).toHaveCount(0);
    expect(await secretShown([readSecret, fullSecret])).toBe(false);

    // Stored with the chosen scopes; the secret itself is never stored
    const user = await dbManager.getUserByEmail(testUser.email);
    const tokens = await getApiTokensFromDb(dbManager, user.id);
    expect(tokens.map(token => [token.name, token.scopes])).toEqual([
      ['E2E read only', 'read'],
      ['E2E full access', 'all'],
    ]);
    for (const token of tokens) {
      expect(token.revoked_at).toBeNull();
      expect(token.token_hash).not.toContain(readSecret);
      expect(token.token_hash).not.toContain(fullSecret);
    }
  });

  test('allows reads with a read-only token and writes only with a full-access token', async ({page, playwright, isolatedUsers, dbManager}) => {
    const testUser = await isolatedUsers.create(page);
    const userProfilePage = await loginAndOpenApiTokens(page, testUser);
    const readSecret = await userProfilePage.createApiToken('E2E scope read', 'readOnly');
    const fullSecret = await userProfilePage.createApiToken('E2E scope full', 'full');
    const user = await dbManager.getUserByEmail(testUser.email);
    const originalName = await getFullNameFromDb(dbManager, user.id);

    await withTokenClient(playwright, async (client) => {
      // Read-only token: GET works and acts as the token's owner
      const readResponse = await client.get(CURRENT_USER_URL, {headers: bearer(readSecret)});
      expect(readResponse.status()).toBe(200);
      expect(unwrap(await readResponse.json()).email).toBe(testUser.email);

      // ...but cannot change data
      const deniedWrite = await client.patch(CURRENT_USER_URL, {
        headers: bearer(readSecret),
        data: {fullName: 'Changed by read-only token'}
      });
      expect(deniedWrite.status()).toBe(403);
      expect(await getFullNameFromDb(dbManager, user.id)).toBe(originalName);

      // ...and cannot manage API tokens, which needs full access even for reading
      const deniedTokenList = await client.get(API_TOKENS_URL, {headers: bearer(readSecret)});
      expect(deniedTokenList.status()).toBe(403);

      // Full-access token: the same write succeeds
      const allowedWrite = await client.patch(CURRENT_USER_URL, {
        headers: bearer(fullSecret),
        data: {fullName: 'Changed by full token'}
      });
      expect(allowedWrite.status()).toBe(200);
      expect(unwrap(await allowedWrite.json()).fullName).toBe('Changed by full token');
      expect(await getFullNameFromDb(dbManager, user.id)).toBe('Changed by full token');

      const tokenList = await client.get(API_TOKENS_URL, {headers: bearer(fullSecret)});
      expect(tokenList.status()).toBe(200);
      expect(unwrap(await tokenList.json()).map(token => token.name).sort())
        .toEqual(['E2E scope full', 'E2E scope read']);
    });
  });

  test('rejects a token as soon as it is revoked in the UI', async ({page, playwright, isolatedUsers, dbManager}) => {
    const testUser = await isolatedUsers.create(page);
    const userProfilePage = await loginAndOpenApiTokens(page, testUser);
    const sel = userProfilePage.selectors.apiTokens;
    const secret = await userProfilePage.createApiToken('E2E to revoke', 'full');

    await withTokenClient(playwright, async (client) => {
      const before = await client.get(CURRENT_USER_URL, {headers: bearer(secret)});
      expect(before.status()).toBe(200);

      await userProfilePage.revokeApiToken('E2E to revoke');
      const row = page.locator(sel.rows, {hasText: 'E2E to revoke'});
      await expect(row).toContainText('Revoked');
      await expect(row.locator(sel.revokeButton)).toBeDisabled();

      const user = await dbManager.getUserByEmail(testUser.email);
      const [token] = await getApiTokensFromDb(dbManager, user.id);
      expect(token.revoked_at).not.toBeNull();

      const afterRead = await client.get(CURRENT_USER_URL, {headers: bearer(secret)});
      expect(afterRead.status()).toBe(401);
      const afterWrite = await client.patch(CURRENT_USER_URL, {
        headers: bearer(secret),
        data: {fullName: 'Changed by revoked token'}
      });
      expect(afterWrite.status()).toBe(401);
    });

    // The revoked token stays listed as revoked after a reload
    await openApiTokens(page, userProfilePage);
    await expect(page.locator(sel.rows, {hasText: 'E2E to revoke'})).toContainText('Revoked');
  });

  test("does not let another user's token reach the first user's data", async ({page, playwright, isolatedUsers, dbManager}) => {
    const owner = await isolatedUsers.create(page);
    const otherUser = await isolatedUsers.create(page);

    const userProfilePage = await loginAndOpenApiTokens(page, owner);
    const ownerSecret = await userProfilePage.createApiToken('E2E owner token', 'full');
    const ownerDbUser = await dbManager.getUserByEmail(owner.email);
    const [ownerToken] = await getApiTokensFromDb(dbManager, ownerDbUser.id);
    const ownerName = await getFullNameFromDb(dbManager, ownerDbUser.id);

    // The other user signs in on their own and creates a full-access token through the API
    const otherSecret = await withTokenClient(playwright, async (client) => {
      const login = await client.post(TestConfig.API_ENDPOINTS.login, {
        data: {email: otherUser.email, password: otherUser.password}
      });
      expect(login.ok()).toBe(true);
      const created = await client.post(API_TOKENS_URL, {data: {name: 'E2E other token', scopes: ['all']}});
      expect(created.status()).toBe(201);
      return unwrap(await created.json()).token;
    });
    expect(otherSecret).toMatch(/^gp_sa_/);

    await withTokenClient(playwright, async (client) => {
      // The other user's token resolves to the other user, never to the owner
      const me = await client.get(CURRENT_USER_URL, {headers: bearer(otherSecret)});
      expect(me.status()).toBe(200);
      const meBody = unwrap(await me.json());
      expect(meBody.email).toBe(otherUser.email);
      expect(meBody.userId).not.toBe(ownerDbUser.id);

      // Its writes change the other user's profile only
      const write = await client.patch(CURRENT_USER_URL, {
        headers: bearer(otherSecret),
        data: {fullName: 'Changed by other user'}
      });
      expect(write.status()).toBe(200);
      expect(await getFullNameFromDb(dbManager, ownerDbUser.id)).toBe(ownerName);

      // The owner's tokens are not listed for it and cannot be revoked with it
      const list = await client.get(API_TOKENS_URL, {headers: bearer(otherSecret)});
      expect(list.status()).toBe(200);
      const listedIds = unwrap(await list.json()).map(token => token.id);
      expect(listedIds).not.toContain(ownerToken.id);

      const revoke = await client.delete(`${API_TOKENS_URL}/${ownerToken.id}`, {headers: bearer(otherSecret)});
      expect(revoke.ok()).toBe(false);
      const [ownerTokenAfter] = await getApiTokensFromDb(dbManager, ownerDbUser.id);
      expect(ownerTokenAfter.revoked_at).toBeNull();

      // The owner's token still works for the owner
      const ownerMe = await client.get(CURRENT_USER_URL, {headers: bearer(ownerSecret)});
      expect(ownerMe.status()).toBe(200);
      expect(unwrap(await ownerMe.json()).email).toBe(owner.email);
    });
  });

  // GHSA-r3m9-95fw-whmm: the router resolves encoded dot segments, so the scope check must too.
  // Runs against the backend directly and through the UI's nginx, which forwards the raw path.
  test('a limited token cannot create or list tokens through dot segments in the path', async ({page, playwright, isolatedUsers, dbManager, baseURL}) => {
    const testUser = await isolatedUsers.create(page);
    const {limitedSecret, fullSecret, homeAssistantSecret} = await withTokenClient(playwright, async (client) => {
      const login = await client.post(TestConfig.API_ENDPOINTS.login, {
        data: {email: testUser.email, password: testUser.password}
      });
      expect(login.ok()).toBe(true);
      const createToken = async (name, scopes) => {
        const created = await client.post(API_TOKENS_URL, {data: {name, scopes}});
        expect(created.status()).toBe(201);
        return unwrap(await created.json()).token;
      };
      // The token of a Home Assistant source: the "Home Assistant" preset (read, gps:ingest) from the advisory
      const source = await client.post(`${TestConfig.API_BASE_URL}/api/v1/gps/sources/`, {
        data: {type: 'HOME_ASSISTANT', connectionType: 'HTTP', newApiToken: {name: 'E2E Home Assistant'}}
      });
      expect(source.status()).toBe(201);
      return {
        limitedSecret: await createToken('E2E every limited scope', ['read', 'write', 'gps:ingest', 'export', 'import']),
        fullSecret: await createToken('E2E full access', ['all']),
        homeAssistantSecret: unwrap(await source.json()).apiTokenSecret,
      };
    });
    const user = await dbManager.getUserByEmail(testUser.email);

    const homeAssistantToken = await rawRequest(new URL(TestConfig.API_BASE_URL).origin, 'GET',
      '/api/v1/api-tokens/current', {headers: bearer(homeAssistantSecret)});
    expect(homeAssistantToken.status).toBe(200);
    expect(unwrap(JSON.parse(homeAssistantToken.text)).scopes.sort()).toEqual(['gps:ingest', 'read']);

    const escalation = {name: 'E2E escalated', scopes: ['all']};
    const disguisedTokenPaths = [
      '/api/homeassistant/%2e%2e/v1/api-tokens',
      '/api/v1/exports/%2e%2e/api-tokens',
      '/api/v1/%2e/api-tokens',
    ];
    const origins = [['backend', new URL(TestConfig.API_BASE_URL).origin], ['nginx', new URL(baseURL).origin]];
    const expectScopeDenied = (response, label) => {
      expect(response.status, `${label} -> ${response.text}`).toBe(403);
      expect(response.headers['x-geopulse-required-scope'], label).toBe('all');
    };

    for (const [via, origin] of origins) {
      for (const path of disguisedTokenPaths) {
        // Control: the disguised path really reaches the token endpoint, so a 403 below is the scope check
        const routed = await rawRequest(origin, 'POST', path,
          {headers: bearer(fullSecret), body: {name: 'E2E routing control', scopes: ['read']}});
        expect(routed.status, `${via}: full-access token, POST ${path} -> ${routed.text}`).toBe(201);

        expectScopeDenied(await rawRequest(origin, 'POST', path, {headers: bearer(limitedSecret), body: escalation}),
          `${via}: limited token, POST ${path}`);
      }
      expectScopeDenied(await rawRequest(origin, 'POST', '/api/v1/api-tokens',
        {headers: bearer(limitedSecret), body: escalation}), `${via}: limited token, POST /api/v1/api-tokens`);
      expectScopeDenied(await rawRequest(origin, 'POST', '/api/homeassistant/%2e%2e/v1/api-tokens',
        {headers: bearer(homeAssistantSecret), body: escalation}), `${via}: Home Assistant token, POST via /api/homeassistant`);
      expectScopeDenied(await rawRequest(origin, 'GET', '/api/v1/%2e/api-tokens', {headers: bearer(limitedSecret)}),
        `${via}: limited token, GET /api/v1/%2e/api-tokens`);
    }

    const tokenNames = (await getApiTokensFromDb(dbManager, user.id)).map(token => token.name);
    expect(tokenNames).not.toContain('E2E escalated');
    expect(tokenNames.filter(name => name === 'E2E routing control')).toHaveLength(origins.length * disguisedTokenPaths.length);

    // The tokens still work where their scopes allow it, including the legacy Home Assistant URL
    const timestamps = ['2026-05-29T12:00:00Z', '2026-05-29T12:05:00Z'];
    for (const [index, [via, origin]] of origins.entries()) {
      const current = await rawRequest(origin, 'GET', '/api/v1/api-tokens/current', {headers: bearer(limitedSecret)});
      expect(current.status, `${via}: GET /api/v1/api-tokens/current`).toBe(200);

      const me = await rawRequest(origin, 'GET', '/api/v1/users/me', {headers: bearer(limitedSecret)});
      expect(me.status, `${via}: GET /api/v1/users/me`).toBe(200);

      const ingest = await rawRequest(origin, 'POST', '/api/homeassistant', {
        headers: bearer(homeAssistantSecret),
        body: {device_id: 'phone', timestamp: timestamps[index],
          location: {latitude: 50.45, longitude: 30.52, accuracy: 6.0}},
      });
      expect(ingest.status, `${via}: POST /api/homeassistant -> ${ingest.text}`).toBe(200);
    }
    const points = await dbManager.client.query('SELECT count(*)::int AS count FROM gps_points WHERE user_id = $1', [user.id]);
    expect(points.rows[0].count).toBe(origins.length);
  });
});
