import {test, expect} from '../fixtures/isolated-fixture.js';
import {LoginPage} from '../pages/LoginPage.js';
import {TestConfig} from '../config/test-config.js';

/**
 * Coverage turns GPS points into explored grid cells: consecutive points are joined into a path when they are close
 * enough in time, inaccurate points are skipped, and every grid size is kept. These tests enable coverage for users
 * with known GPS points, wait for the background processing, and check which cells exist and which do not.
 */

const COVERAGE = `${TestConfig.API_BASE_URL}/api/v1/coverage`;

// A walk east through central Kyiv: six points one minute and about 100 m apart, 500 m in total.
const WALK = Array.from({length: 6}, (_, index) => ({
  lat: 50.4501, lon: 30.5234 + index * 0.0014, time: `2025-07-01T10:0${index}:00Z`, accuracy: 5}));
const WALK_BBOX = '30.5200,50.4480,30.5340,50.4520';

// Two accurate points 8 km apart with an hour between them: each is covered, the land between them is not.
const GAP_POINTS = [
  {lat: 50.4000, lon: 30.4000, time: '2025-07-01T12:00:00Z', accuracy: 5},
  {lat: 50.4000, lon: 30.5130, time: '2025-07-01T13:00:00Z', accuracy: 5},
];
const GAP_MIDDLE_BBOX = '30.4400,50.3950,30.4700,50.4050';

// A point in Lviv that is too inaccurate to count.
const INACCURATE_POINT = {lat: 49.8397, lon: 24.0297, time: '2025-07-01T15:00:00Z', accuracy: 200};
const LVIV_BBOX = '24.0200,49.8350,24.0400,49.8450';

async function insertPoints(dbManager, userId, points) {
  for (const {lat, lon, time, accuracy} of points) {
    await dbManager.client.query(`
      INSERT INTO gps_points (device_id, user_id, coordinates, timestamp, accuracy, velocity, source_type, created_at)
      VALUES ('phone', $1, ST_SetSRID(ST_MakePoint($2, $3), 4326), $4, $5, 1.5, 'OWNTRACKS', NOW())`,
      [userId, lon, lat, time, accuracy]);
  }
}

const unwrap = async (response) => {
  const body = await response.json();
  return body?.data ?? body;
};

async function csrfHeaders(page) {
  const cookies = await page.context().cookies(TestConfig.API_BASE_URL);
  return {'X-CSRF-Token': cookies.find(cookie => cookie.name === 'csrf-token')?.value};
}

async function getJson(page, path, expectedStatus = 200) {
  const response = await page.request.get(COVERAGE + path);
  expect(response.status(), `GET ${path}: ${await response.text()}`).toBe(expectedStatus);
  return unwrap(response);
}

async function setEnabled(page, enabled) {
  const response = await page.request.put(`${COVERAGE}/settings`, {headers: await csrfHeaders(page), data: {enabled}});
  expect(response.status(), await response.text()).toBe(200);
  return unwrap(response);
}

/**
 * Waits for background processing to finish, then returns the final status. A small run can finish before the
 * enable or recalculation request even responds, so callers check the expected cells afterwards rather than relying
 * on having seen `processing: true`.
 */
async function waitForProcessing(page, done = () => true) {
  let status;
  await expect.poll(async () => {
    status = await getJson(page, '/status');
    return !status.processing && done(status);
  }, {timeout: 45000, intervals: [500, 1000, 2000]}).toBe(true);
  return status;
}

const hasCells = status => status.hasCells;

const cellsIn = async (page, bbox, extra = '') => (await getJson(page, `/cells?bbox=${bbox}${extra}`)).cells;

async function errorCode(response) {
  return (await response.json()).code;
}

test.describe('Coverage', () => {

  test('enabling coverage builds cells from accurate, connected GPS points only', async ({page, isolatedUsers, dbManager}) => {
    const testUser = await isolatedUsers.create(page);
    const user = await dbManager.getUserByEmail(testUser.email);
    await insertPoints(dbManager, user.id, [...WALK, ...GAP_POINTS, INACCURATE_POINT]);
    await new LoginPage(page).loginViaApi(testUser.email, testUser.password);

    expect(await getJson(page, '/status')).toMatchObject({userEnabled: false, processing: false, hasCells: false});
    const disabled = await page.request.get(`${COVERAGE}/cells?bbox=${WALK_BBOX}`);
    expect(disabled.status()).toBe(403);
    expect(await errorCode(disabled)).toBe('COVERAGE_DISABLED');

    expect(await setEnabled(page, true)).toMatchObject({userEnabled: true});
    const processed = await waitForProcessing(page, hasCells);
    expect(processed).toMatchObject({userEnabled: true, processing: false, hasCells: true});
    expect(processed.lastProcessed).not.toBeNull();

    // The walk is a 17 x 2 strip of 50 m cells (a 20 m radius around a 500 m line); seenCount is the number of path
    // samples, one every 10 m, that touched the cell. Pinned exactly: coverage must be the same after a rewrite.
    const walkSeen = [4, 9, 9, 11, 11, 9, 11, 12, 10, 11, 11, 9, 9, 11, 9, 10, 6];
    const walkCells = walkSeen.flatMap((seen, index) => [[67956 + index, 130491, seen], [67956 + index, 130492, seen]]);
    expect(await cellsIn(page, WALK_BBOX)).toEqual(walkCells);

    expect(await cellsIn(page, GAP_MIDDLE_BBOX), 'no path across an hour-long gap').toEqual([]);
    expect(await cellsIn(page, LVIV_BBOX), 'inaccurate point skipped').toEqual([]);
    expect(await cellsIn(page, '30.3980,50.3990,30.4020,50.4010'), 'isolated accurate point covered').toEqual([
      [67681, 130316, 1], [67681, 130317, 1], [67682, 130316, 1], [67682, 130317, 1]]);

    // 34 walk cells and 4 around each of the two gap points.
    expect(await getJson(page, '/summary?grid=50')).toEqual({gridMeters: 50, totalCells: 42, areaSquareKm: 0.105});
    expect(await getJson(page, '/summary?grid=20')).toEqual({gridMeters: 20, totalCells: 144, areaSquareKm: 0.0576});
    expect(await cellsIn(page, '20,45,35,55')).toHaveLength(42);
    expect(await cellsIn(page, WALK_BBOX, '&grid=1000')).toEqual([[3397, 6524, 21], [3398, 6524, 76]]);
  });

  test('a recalculation rebuilds exactly the same cells and the cell limit truncates', async ({page, isolatedUsers, dbManager}) => {
    const testUser = await isolatedUsers.create(page);
    const user = await dbManager.getUserByEmail(testUser.email);
    await insertPoints(dbManager, user.id, WALK);
    await new LoginPage(page).loginViaApi(testUser.email, testUser.password);

    await setEnabled(page, true);
    await waitForProcessing(page, hasCells);
    const before = await cellsIn(page, WALK_BBOX);
    const summaryBefore = await getJson(page, '/summary');
    expect(before.length).toBeGreaterThan(0);

    // Drop the stored month and lifetime tiles so only a real rebuild from the GPS points can bring them back.
    await dbManager.client.query('DELETE FROM coverage_tile_months WHERE user_id = $1', [user.id]);
    await dbManager.client.query('DELETE FROM coverage_tiles WHERE user_id = $1', [user.id]);
    expect(await cellsIn(page, WALK_BBOX)).toEqual([]);

    const recalc = await page.request.post(`${COVERAGE}/recalculations`, {headers: await csrfHeaders(page)});
    expect(recalc.status(), await recalc.text()).toBe(200);
    expect((await unwrap(recalc)).userEnabled).toBe(true);
    await expect.poll(async () => (await cellsIn(page, WALK_BBOX)).length, {timeout: 45000}).toBe(before.length);
    expect(await waitForProcessing(page)).toMatchObject({processing: false, hasCells: true});

    expect(await cellsIn(page, WALK_BBOX)).toEqual(before);
    expect(await getJson(page, '/summary')).toEqual(summaryBefore);

    const limited = await getJson(page, `/cells?bbox=${WALK_BBOX}&limit=2`);
    expect(limited.truncated).toBe(true);
    expect(limited.cells).toHaveLength(2);
    expect((await getJson(page, `/cells?bbox=${WALK_BBOX}`)).truncated).toBe(false);
  });

  test('another user\'s coverage is never returned', async ({page, browser, isolatedUsers, dbManager}) => {
    const testUser = await isolatedUsers.create(page);
    const otherUser = await isolatedUsers.create(page);
    const other = await dbManager.getUserByEmail(otherUser.email);
    await insertPoints(dbManager, other.id, WALK);

    const otherContext = await browser.newContext();
    try {
      const otherPage = await otherContext.newPage();
      await new LoginPage(otherPage).loginViaApi(otherUser.email, otherUser.password);
      await setEnabled(otherPage, true);
      await waitForProcessing(otherPage, hasCells);
      expect((await cellsIn(otherPage, WALK_BBOX)).length).toBeGreaterThan(0);
    } finally {
      await otherContext.close();
    }

    await new LoginPage(page).loginViaApi(testUser.email, testUser.password);
    await setEnabled(page, true);
    expect(await waitForProcessing(page)).toMatchObject({hasCells: false, lastProcessed: null});
    expect(await cellsIn(page, WALK_BBOX)).toEqual([]);
    expect(await getJson(page, '/summary')).toEqual({gridMeters: 50, totalCells: 0, areaSquareKm: 0});
  });

  test('invalid requests are rejected with specific errors, and disabling hides cells again', async ({page, isolatedUsers}) => {
    const testUser = await isolatedUsers.create(page);
    await new LoginPage(page).loginViaApi(testUser.email, testUser.password);

    const missingFlag = await page.request.put(`${COVERAGE}/settings`, {headers: await csrfHeaders(page), data: {}});
    expect(missingFlag.status()).toBe(400);
    expect(await errorCode(missingFlag)).toBe('COVERAGE_ENABLED_REQUIRED');

    const recalcDisabled = await page.request.post(`${COVERAGE}/recalculations`, {headers: await csrfHeaders(page)});
    expect(recalcDisabled.status()).toBe(403);
    expect(await errorCode(recalcDisabled)).toBe('COVERAGE_DISABLED');

    await setEnabled(page, true);
    await waitForProcessing(page);

    for (const [query, code] of [
      ['/cells', 'INVALID_BOUNDING_BOX'],
      ['/cells?bbox=1,2,3', 'INVALID_BOUNDING_BOX'],
      ['/cells?bbox=200,0,201,1', 'INVALID_BOUNDING_BOX'],
      ['/cells?bbox=a,b,c,d', 'INVALID_BOUNDING_BOX'],
      [`/cells?bbox=${WALK_BBOX}&grid=30`, 'UNSUPPORTED_COVERAGE_GRID'],
      ['/summary?grid=30', 'UNSUPPORTED_COVERAGE_GRID'],
    ]) {
      const response = await page.request.get(COVERAGE + query);
      expect(response.status(), query).toBe(400);
      expect(await errorCode(response), query).toBe(code);
    }

    expect((await setEnabled(page, false)).userEnabled).toBe(false);
    const summary = await page.request.get(`${COVERAGE}/summary`);
    expect(summary.status()).toBe(403);
    expect(await errorCode(summary)).toBe('COVERAGE_DISABLED');
  });
});
