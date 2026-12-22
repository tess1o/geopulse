import { createHash } from 'crypto';
import { test, expect } from '../fixtures/oidc-fixture.js';
import { signInAtMockIdp } from '../utils/mock-oidc.js';

/**
 * Account linking with auto-link off: signing in with a new provider identity whose email matches an existing
 * account opens the linking dialog, and the identity is linked only after the user proves they own the account,
 * by password or by signing in with the provider identity already linked to it.
 *
 * Runs in the chromium-oidc project only: these tests switch global auth settings.
 */

/** The subject the mock provider gives an email (demo-integrations/cmd/fake-oidc). */
const mockSubject = (email) => `mock-${createHash('sha256').update(email.toLowerCase()).digest('hex').slice(0, 24)}`;

const waitForCallback = (page) => page.waitForResponse(
  (response) => response.url().includes('/auth/oidc/callbacks') && response.request().method() === 'POST'
);

const linkingDialog = (page) => page.getByRole('dialog', { name: 'Link Your Account' });

/** Button the dialog shows for verifying with a linked provider; it is labelled with the provider name. */
const verifyWithButton = (page, provider) => linkingDialog(page).getByRole('button', {
  name: `Continue with ${provider.name.charAt(0).toUpperCase()}${provider.name.slice(1)}`,
});

/**
 * Two providers: the user's account is already linked to `linked`, and signs in with `other` for the first time.
 */
async function setUpLinking(oidc) {
  await oidc.setSetting('auth.oidc.auto-link-accounts', 'false');
  await oidc.setSetting('auth.oidc.auto-launch.enabled', 'false');
  const linked = oidc.provider;
  const other = await oidc.addProvider({ displayName: 'Other IdP' });
  const user = await oidc.createUser();
  await oidc.db.query(
    `INSERT INTO user_oidc_connections (user_id, provider_name, external_user_id, display_name, last_login_at)
     SELECT id, $1, $2, email, NOW() FROM users WHERE email = $3`,
    [linked.name, mockSubject(user.email), user.email]
  );
  return { linked, other, user };
}

/** Signs in at `provider` with `email` from the login page; GeoPulse asks for linking. */
async function signInExpectingLinking(page, provider, email) {
  await page.goto('/login');
  const callback = waitForCallback(page);
  await page.getByRole('button', { name: `Continue with ${provider.displayName}` }).click();
  await signInAtMockIdp(page, email);
  expect((await callback).status()).toBe(409);
  await expect(linkingDialog(page)).toBeVisible();
}

async function connections(oidc, user) {
  const result = await oidc.db.query(
    `SELECT c.provider_name, c.external_user_id FROM user_oidc_connections c
     JOIN users u ON u.id = c.user_id WHERE u.email = $1 ORDER BY c.provider_name`,
    [user.email]
  );
  return result.rows.map((row) => `${row.provider_name}:${row.external_user_id}`);
}

test.describe('OIDC account linking', () => {
  test('the dialog offers the password and the linked provider', async ({ page, oidc }) => {
    const { linked, other, user } = await setUpLinking(oidc);

    await signInExpectingLinking(page, other, user.email);

    const dialog = linkingDialog(page);
    await expect(dialog).toContainText(user.email);
    await expect(dialog).toContainText(other.name);
    await expect(dialog.getByText('Verify with Password')).toBeVisible();
    await expect(dialog.getByPlaceholder('Enter your password')).toBeVisible();
    await expect(dialog.getByText('Verify with Linked Account')).toBeVisible();
    await expect(verifyWithButton(page, linked)).toBeVisible();
  });

  test('the password links the new provider and signs the user in', async ({ page, oidc }) => {
    const { linked, other, user } = await setUpLinking(oidc);
    await signInExpectingLinking(page, other, user.email);

    await linkingDialog(page).getByPlaceholder('Enter your password').fill(user.password);
    await linkingDialog(page).getByRole('button', { name: 'Link Account & Continue' }).click();

    await page.waitForURL((url) => url.pathname.startsWith('/app/'));
    await expect(linkingDialog(page)).toHaveCount(0);
    expect(await connections(oidc, user)).toEqual([
      `${linked.name}:${mockSubject(user.email)}`,
      `${other.name}:${mockSubject(user.email)}`,
    ].sort());
  });

  test('signing in with the linked provider identity links the new provider', async ({ page, oidc }) => {
    const { linked, other, user } = await setUpLinking(oidc);
    await signInExpectingLinking(page, other, user.email);

    const callback = waitForCallback(page);
    await verifyWithButton(page, linked).click();
    await signInAtMockIdp(page, user.email);

    expect((await callback).status()).toBe(200);
    await page.waitForURL((url) => url.pathname === '/app/timeline');
    expect(await connections(oidc, user)).toEqual([
      `${linked.name}:${mockSubject(user.email)}`,
      `${other.name}:${mockSubject(user.email)}`,
    ].sort());
  });

  test('signing in with someone else\'s account at the linked provider is rejected', async ({ page, oidc }) => {
    const { linked, other, user } = await setUpLinking(oidc);
    // The attacker gets the victim's email into a token from `other`, then verifies with their own account.
    await signInExpectingLinking(page, other, user.email);

    const callback = waitForCallback(page);
    await verifyWithButton(page, linked).click();
    await signInAtMockIdp(page, `attacker-${user.email}`);

    const response = await callback;
    expect(response.status()).toBe(400);
    expect((await response.json()).code).toBe('OIDC_ACCOUNT_LINKING_FAILED');
    await expect(page.getByText('Authentication Failed')).toBeVisible();
    await expect(page.getByText(`Sign in with the ${linked.name} account already linked to this account`)).toBeVisible();
    await expect(page.getByRole('button', { name: 'Return to Login' })).toBeVisible();
    expect((await page.request.get('/api/v1/users/me')).status()).toBe(401);
    expect(await connections(oidc, user)).toEqual([`${linked.name}:${mockSubject(user.email)}`]);
  });
});
