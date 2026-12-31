import {test, expect} from '../fixtures/isolated-fixture.js';
import {LoginPage} from '../pages/LoginPage.js';
import {DashboardPage} from '../pages/DashboardPage.js';
import {TestConfig} from '../config/test-config.js';

/**
 * Statistics are computed from timeline stays and trips. These tests seed a timeline whose every number is known and
 * check the exact values, so a backend that sums, groups or buckets differently fails here rather than on a user's
 * dashboard. The user lives in New York: some trips fall on a different calendar day in UTC than locally, which pins
 * that days and weekday labels follow the user's timezone.
 */

const STATS_URL = `${TestConfig.API_BASE_URL}/api/v1/statistics`;
const ZONE = 'America/New_York';

// Local days Mon 2 June and Tue 3 June 2025 (UTC-4), as an instant range.
const RANGE = {from: '2025-06-02T04:00:00Z', to: '2025-06-04T03:59:59Z'};

const HOME = {name: 'Home', lat: 40.7128, lon: -74.0060};
const OFFICE = {name: 'Office', lat: 40.7580, lon: -73.9855};
const GYM = {name: 'Gym', lat: 40.7306, lon: -73.9866};

// Stay order Home, Office, Home, Office, Gym: routes Home->Office twice, Office->Home and Office->Gym once.
const STAYS = [
  {place: HOME, start: '2025-06-02T12:00:00Z', seconds: 3600},
  {place: OFFICE, start: '2025-06-02T14:00:00Z', seconds: 7200},
  {place: HOME, start: '2025-06-03T01:00:00Z', seconds: 28800},   // 21:00 on Monday in New York
  {place: OFFICE, start: '2025-06-03T13:00:00Z', seconds: 7200},
  {place: GYM, start: '2025-06-03T20:00:00Z', seconds: 3600},
];

const TRIPS = [
  {start: '2025-06-02T13:00:00Z', seconds: 1800, meters: 12000, type: 'CAR'},
  {start: '2025-06-03T00:30:00Z', seconds: 1200, meters: 2000, type: 'WALK'},  // Tuesday in UTC, Monday locally
  {start: '2025-06-03T12:00:00Z', seconds: 2400, meters: 18000, type: 'CAR'},
  {start: '2025-06-03T19:00:00Z', seconds: 1800, meters: 6000, type: 'BICYCLE'},
];

// Outside the range by minutes on either side; they must not count.
const OUT_OF_RANGE_TRIPS = [
  {start: '2025-06-02T03:59:00Z', seconds: 600, meters: 50000, type: 'CAR'},
  {start: '2025-06-04T04:00:00Z', seconds: 600, meters: 70000, type: 'CAR'},
];
const OUT_OF_RANGE_STAYS = [
  {place: {name: 'Airport', lat: 40.6413, lon: -73.7781}, start: '2025-06-04T05:00:00Z', seconds: 3600},
];

async function insertStays(dbManager, userId, stays) {
  for (const {place, start, seconds} of stays) {
    await dbManager.client.query(`
      INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, created_at, last_updated)
      VALUES ($1, $2, $3, ST_SetSRID(ST_MakePoint($4, $5), 4326), $6, NOW(), NOW())`,
      [userId, start, seconds, place.lon, place.lat, place.name]);
  }
}

async function insertTrips(dbManager, userId, trips) {
  for (const {start, seconds, meters, type} of trips) {
    await dbManager.client.query(`
      INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, movement_type, start_point,
                                  end_point, created_at, last_updated)
      VALUES ($1, $2, $3, $4, $5, ST_SetSRID(ST_MakePoint(-74.0060, 40.7128), 4326),
              ST_SetSRID(ST_MakePoint(-73.9855, 40.7580), 4326), NOW(), NOW())`,
      [userId, start, seconds, meters, type]);
  }
}

async function getStatistics(page, query) {
  const response = await page.request.get(STATS_URL + query);
  expect(response.status(), await response.text()).toBe(200);
  const body = await response.json();
  return body?.data ?? body;
}

/** A chart as {label: km} pairs, in the order the server returns them. */
const chart = (data) => data.labels.map((label, index) => [label, data.data[index]]);

test.describe('Statistics contracts', () => {

  test('range statistics sum, rank and bucket a known timeline in the user\'s timezone', async ({page, isolatedUsers, dbManager}) => {
    const testUser = await isolatedUsers.create(page, {timezone: ZONE});
    const otherUser = await isolatedUsers.create(page, {timezone: ZONE});
    const user = await dbManager.getUserByEmail(testUser.email);
    const other = await dbManager.getUserByEmail(otherUser.email);

    await insertStays(dbManager, user.id, [...STAYS, ...OUT_OF_RANGE_STAYS]);
    await insertTrips(dbManager, user.id, [...TRIPS, ...OUT_OF_RANGE_TRIPS]);
    // Another user's timeline inside the same range must not leak in.
    await insertStays(dbManager, other.id, [{place: {name: 'Elsewhere', lat: 51.5, lon: -0.12}, start: '2025-06-02T15:00:00Z', seconds: 99999}]);
    await insertTrips(dbManager, other.id, [{start: '2025-06-02T15:00:00Z', seconds: 999, meters: 999999, type: 'TRAIN'}]);

    await new LoginPage(page).loginViaApi(testUser.email, testUser.password);
    const stats = await getStatistics(page, `?from=${RANGE.from}&to=${RANGE.to}`);

    expect(stats.totalDistanceMeters).toBe(38000);
    expect(stats.timeMoving).toBe(7200);
    // Monday 14 km (the late walk counts locally), Tuesday 24 km.
    expect(stats.dailyAverageDistanceMeters).toBe(19000);
    expect(stats.averageSpeed).toBeCloseTo(19.0, 10);
    expect(stats.uniqueLocationsCount).toBe(3);

    // mostActiveDay's totals are checked in their own test below; the day it picks and its places are right.
    expect(stats.mostActiveDay).toMatchObject({date: '06/03', day: 'Tuesday', locationsVisited: 2});

    expect(stats.places.map(({name, visits, duration, coordinates}) => ({name, visits, duration, coordinates}))).toEqual([
      {name: 'Home', visits: 2, duration: 32400, coordinates: [HOME.lat, HOME.lon]},
      {name: 'Office', visits: 2, duration: 14400, coordinates: [OFFICE.lat, OFFICE.lon]},
      {name: 'Gym', visits: 1, duration: 3600, coordinates: [GYM.lat, GYM.lon]},
    ]);

    expect(stats.routes).toEqual({
      uniqueRoutesCount: 3,
      longestTripDurationSeconds: 2400,
      avgTripDurationSeconds: 1800,
      longestTripDistanceMeters: 18000,
      mostCommonRoute: {name: 'Home -> Office', count: 2},
    });

    const charts = stats.distanceChartsByTripType;
    expect(chart(charts.CAR)).toEqual([['MON', 12], ['TUE', 18]]);
    expect(chart(charts.WALK)).toEqual([['MON', 2]]);
    expect(chart(charts.BICYCLE)).toEqual([['TUE', 6]]);
    expect(charts.CAR.sortKeys).toEqual(['2025-06-02', '2025-06-03']);
    expect(chart(charts.TRAIN)).toEqual([]);
    expect(charts.UNKNOWN).toBeUndefined();
  });

  // Known bug of the Java backend: getMostActiveDay joins every stay of the day onto every trip of that day before summing, so the day's
  // distance and travel time are multiplied by its number of stays (Tuesday has 2 stays: 48 km and 8400 s). Expected
  // to fail until StatisticsRepository.getMostActiveDay sums trips before joining stays; remove test.fail then.
  test('the most active day reports that day\'s own trip totals', async ({page, isolatedUsers, dbManager}) => {
    const testUser = await isolatedUsers.create(page, {timezone: ZONE});
    const user = await dbManager.getUserByEmail(testUser.email);
    await insertStays(dbManager, user.id, STAYS);
    await insertTrips(dbManager, user.id, TRIPS);

    await new LoginPage(page).loginViaApi(testUser.email, testUser.password);
    const stats = await getStatistics(page, `?from=${RANGE.from}&to=${RANGE.to}`);
    expect(stats.mostActiveDay).toMatchObject({date: '06/03', day: 'Tuesday', locationsVisited: 2});
    // Everything above must pass; only the totals below are the known failure.
    test.fail(!TestConfig.IS_GO_BACKEND, 'getMostActiveDay multiplies trip totals by the number of stays on that day');
    expect(stats.mostActiveDay).toEqual({
      date: '06/03', day: 'Tuesday', distanceTraveled: 24, travelTime: 4200, locationsVisited: 2});
  });

  test('ranges of 10 days or more group chart distances by local week', async ({page, isolatedUsers, dbManager}) => {
    const testUser = await isolatedUsers.create(page, {timezone: ZONE});
    const user = await dbManager.getUserByEmail(testUser.email);
    await insertTrips(dbManager, user.id, [
      ...TRIPS,
      // Sunday 8 June 23:30 in New York is still the week of 2 June, although it is Monday in UTC.
      {start: '2025-06-09T03:30:00Z', seconds: 600, meters: 4000, type: 'CAR'},
      {start: '2025-06-10T12:00:00Z', seconds: 600, meters: 5000, type: 'CAR'},
    ]);

    await new LoginPage(page).loginViaApi(testUser.email, testUser.password);
    const stats = await getStatistics(page, '?from=2025-06-02T04:00:00Z&to=2025-06-16T03:59:59Z');

    expect(chart(stats.distanceChartsByTripType.CAR)).toEqual([['06/02', 34], ['06/09', 5]]);
    expect(stats.distanceChartsByTripType.CAR.sortKeys).toEqual(['2025-06-02', '2025-06-09']);
    expect(chart(stats.distanceChartsByTripType.WALK)).toEqual([['06/02', 2]]);
    expect(stats.totalDistanceMeters).toBe(47000);
  });

  test('a range with no timeline returns zeros, not missing values', async ({page, isolatedUsers}) => {
    const testUser = await isolatedUsers.create(page, {timezone: ZONE});
    await new LoginPage(page).loginViaApi(testUser.email, testUser.password);

    const stats = await getStatistics(page, `?from=${RANGE.from}&to=${RANGE.to}`);
    expect(stats.totalDistanceMeters).toBe(0);
    expect(stats.timeMoving).toBe(0);
    expect(stats.dailyAverageDistanceMeters).toBe(0);
    expect(stats.averageSpeed).toBe(0);
    expect(stats.uniqueLocationsCount).toBe(0);
    expect(stats.mostActiveDay).toBeNull();
    expect(stats.places).toEqual([]);
    expect(stats.routes).toEqual({
      uniqueRoutesCount: 0, longestTripDurationSeconds: 0, avgTripDurationSeconds: 0, longestTripDistanceMeters: 0,
      mostCommonRoute: {name: '', count: 0}});
    for (const [type, data] of Object.entries(stats.distanceChartsByTripType)) {
      expect(chart(data), type).toEqual([]);
    }
  });

  test('an invalid range is rejected', async ({page, isolatedUsers}) => {
    const testUser = await isolatedUsers.create(page);
    await new LoginPage(page).loginViaApi(testUser.email, testUser.password);

    for (const query of [`?from=${RANGE.to}&to=${RANGE.from}`, '?from=yesterday&to=today']) {
      const response = await page.request.get(STATS_URL + query);
      expect(response.status(), query).toBe(400);
      const body = await response.json();
      expect(body.code, query).toBe('INVALID_STATISTICS_RANGE');
    }
  });

  test('the dashboard 7-day cards show the exact totals and routes of the last week', async ({page, isolatedUsers, dbManager}) => {
    const testUser = await isolatedUsers.create(page, {timezone: 'UTC'});
    const user = await dbManager.getUserByEmail(testUser.email);
    const twoDaysAgo = new Date(Date.UTC(new Date().getUTCFullYear(), new Date().getUTCMonth(), new Date().getUTCDate() - 2, 10));
    const at = (minutes) => new Date(twoDaysAgo.getTime() + minutes * 60000).toISOString();
    // Home, Office, Home, Office: routes Home -> Office twice and Office -> Home once.
    await insertStays(dbManager, user.id, [
      {place: HOME, start: at(-120), seconds: 3600},
      {place: OFFICE, start: at(60), seconds: 3600},
      {place: HOME, start: at(160), seconds: 3600},
      {place: OFFICE, start: at(240), seconds: 3600},
    ]);
    // 30 km in 90 minutes is 20 km/h. A trip 40 days ago is outside both the 7- and the 30-day card.
    await insertTrips(dbManager, user.id, [
      {start: at(0), seconds: 3600, meters: 24000, type: 'CAR'},
      {start: at(120), seconds: 1800, meters: 6000, type: 'WALK'},
      {start: new Date(twoDaysAgo.getTime() - 38 * 86400000).toISOString(), seconds: 3600, meters: 90000, type: 'CAR'},
    ]);

    await new LoginPage(page).loginViaApi(testUser.email, testUser.password);
    const weekly = await getStatistics(page, '/weekly');
    expect(weekly.totalDistanceMeters).toBe(30000);
    expect(weekly.timeMoving).toBe(5400);
    expect(weekly.averageSpeed).toBeCloseTo(20, 10);
    const monthly = await getStatistics(page, '/monthly');
    expect(monthly.totalDistanceMeters).toBe(30000);

    const dashboardPage = new DashboardPage(page);
    await dashboardPage.navigate();
    await dashboardPage.waitForPageLoad();
    await dashboardPage.waitForLoadingComplete();

    const card = dashboardPage.selectors.activitySummaryCards.sevenDays;
    expect(await dashboardPage.getMetricValue(card, 'totalDistance')).toBe('30 km');
    expect(await dashboardPage.getMetricValue(card, 'timeMoving')).toBe('1 hour 30 minutes');
    expect(await dashboardPage.getMetricValue(card, 'averageSpeed')).toBe('20.00 km/h');

    // Not anchored on the title's preposition: the English title currently reads "Route Stats or last 7 days".
    const routeCard = page.locator('.gp-card', {has: page.locator('.gp-card-title', {hasText: /^Route Stats \w+ last 7 days$/})});
    const routeMetric = (label) => routeCard.locator('.gp-metric-item', {hasText: label}).locator('.gp-metric-value');
    await expect(routeMetric('Unique Routes')).toHaveText('2');
    await expect(routeCard.locator('.route-name')).toHaveText('Home -> Office');
    await expect(routeCard.locator('.trips-count')).toHaveText('2 trips');
    await expect(routeMetric('Avg Trip Duration')).toHaveText('45 minutes');
    await expect(routeMetric('Longest Trip (duration)')).toHaveText('1 hour');
    await expect(routeMetric('Longest Trip (distance)')).toHaveText('24 km');
  });
});
