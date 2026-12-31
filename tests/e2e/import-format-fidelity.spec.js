import {test, expect} from '../fixtures/isolated-fixture.js';
import {readFile} from 'node:fs/promises';
import {api, createActor, pointRows, unwrap} from '../utils/ingestion-contracts.js';
import {TestConfig} from '../config/test-config.js';
import {GeocodingFactory} from '../utils/geocoding-factory.js';
import {TestSetupHelper} from '../utils/test-setup-helper.js';

/**
 * Imports and portable backups must preserve the actual records, including units, UTC instants and nullable fields.
 * Golden tuples and complete round trips catch data loss that count-only checks would miss.
 */

test.setTimeout(180000);

const row = (timestamp, lat, lon, source_type, device_id, extras = {}) => ({
  timestamp: new Date(timestamp).toISOString(), lat, lon, source_type, device_id,
  accuracy: null, velocity: null, altitude: null, battery: null, telemetry: null, ...extras,
});
const google = (time, lat, lon, velocity = null) => row(time, lat, lon, 'GOOGLE_TIMELINE', 'google-timeline-import', {velocity});
const addMinutes = (time, minutes) => new Date(Date.parse(time) + minutes * 60000).toISOString();

const goldens = [
  {format: 'gpx', file: 'gpx-sample.gpx', points: [
    row('2025-08-04T11:50Z', 50.448, 30.521, 'GPX', 'gpx-waypoint-import', {altitude: 95, velocity: 0}),
    ...[[50.4501, 30.5234, 100, 0], [50.452, 30.525, 105, 18], [50.454, 30.527, 110, 17.28],
      [50.456, 30.529, 115, 18.72], [50.459, 30.532, 122, 0]].map(([lat, lon, altitude, velocity], i) =>
      row(addMinutes('2025-08-04T12:00Z', i * 10), lat, lon, 'GPX', 'gpx-import', {altitude, velocity})),
    row('2025-08-04T12:50Z', 50.461, 30.534, 'GPX', 'gpx-waypoint-import', {altitude: 128, velocity: 0}),
  ]},
  {format: 'owntracks', file: 'owntracks-sample.json', points:
    [[50.4501, 30.5234, 5, 0, 100], [50.451, 30.524, 6, 5.2, 102], [50.452, 30.525, 5.5, 4.8, 105],
      [50.453, 30.526, 7, 6.1, 108], [50.454, 30.527, 5.8, 5.5, 110], [50.455, 30.528, 6.2, 4.9, 112],
      [50.456, 30.529, 5.9, 5.3, 115], [50.457, 30.530, 6.5, 6, 118], [50.458, 30.531, 5.7, 5.1, 120],
      [50.459, 30.532, 6.1, 4.7, 122]].map(([lat, lon, accuracy, velocity, altitude], i) =>
      row(addMinutes('2024-08-04T12:00Z', i * 5), lat, lon, 'OWNTRACKS', 'test-device', {accuracy, velocity, altitude, battery: 95 - i}))},
  {format: 'geojson', file: 'geojson-sample.geojson', points:
    [[50.4501, 30.5234], [50.451, 30.524], [50.452, 30.525], [50.453, 30.526], [50.454, 30.527], [50.455, 30.528]]
      .map(([lat, lon], i) => row(addMinutes('2025-08-05T09:00Z', i * 5), lat, lon, 'GEOJSON', 'geojson-test-device',
        [{altitude: 101, accuracy: 5, velocity: 0, battery: 90}, {altitude: 103, accuracy: 6, velocity: 5.2}][i]))},
  {format: 'csv', file: 'csv-sample.csv', points:
    [[50.4501, 30.5234], [50.451, 30.524], [50.452, 30.525], [50.453, 30.526], [50.454, 30.527], [50.455, 30.528]]
      .map(([lat, lon], i) => row(addMinutes('2025-08-06T10:00Z', i * 5), lat, lon, 'CSV', i < 4 ? 'csv-test-device' : null,
        [{accuracy: 5, velocity: 0, altitude: 100, battery: 95}, {accuracy: 6, velocity: 5.2, altitude: 102, battery: 94},
          {accuracy: 5.5, velocity: 4.8, altitude: 105, battery: 93}][i]))},
  {format: 'google-timeline', file: 'google-timeline-sample.json', points: [
    google('2025-08-04T12:00Z', 50.4501, 30.5234, 9),
    google('2025-08-04T12:30Z', 50.454, 30.527, 9),
    ...Array.from({length: 13}, (_, i) => google(addMinutes('2025-08-04T13:00Z', i * 5), 50.456, 30.529, 0)),
    google('2025-08-04T14:15Z', 50.456, 30.529, 7.6),
    google('2025-08-04T14:45Z', 50.459, 30.532, 7.6),
  ]},
  {format: 'google-timeline', file: 'google-timeline-new.json', points: [
    google('2015-09-20T16:14:46Z', 40.7128, -74.006, Number((212.17379760742188 / 231 * 3.6).toFixed(8))),
    google('2015-09-20T16:15Z', 40.7128, -74.006),
    google('2015-09-20T16:18:37Z', 40.713, -74.0062, Number((212.17379760742188 / 231 * 3.6).toFixed(8))),
    google('2015-09-20T16:19Z', 40.7129, -74.0061),
    google('2015-09-20T16:23:37Z', 40.713, -74.0062, 0),
    google('2015-09-20T16:28:37Z', 40.713, -74.0062, 0),
    google('2015-09-20T16:29Z', 40.713, -74.0062),
    google('2015-09-20T16:29:17Z', 40.713, -74.0062, 0),
  ]},
];

async function seedPlaces(db, actor, points) {
  for (const {lat, lon} of points) {
    await GeocodingFactory.insertOrGetGeocodingLocation(db, `POINT(${lon} ${lat})`, 'Fidelity place', 'Test city', 'Test country', actor.id);
  }
}

async function importFile(request, actor, format, name, buffer) {
  const response = await request.post(api('/imports'), {headers: actor.headers, multipart: {
    format, file: {name, mimeType: 'application/octet-stream', buffer},
  }});
  expect(response.status(), await response.text()).toBe(200);
  const job = unwrap(await response.json());
  let completed;
  await expect.poll(async () => {
    const status = await request.get(api(`/imports/${job.importJobId}`), {headers: actor.headers});
    expect(status.status()).toBe(200);
    completed = unwrap(await status.json());
    return completed.status;
  }, {timeout: 120000, intervals: [250, 500, 1000]}).toMatch(/^(completed|failed)$/);
  expect(completed, JSON.stringify(completed)).toMatchObject({status: 'completed', phase: 'completed', progress: 100, uploadedFileName: name});
  return completed;
}

for (const {format, file, points} of goldens) {
  test(`imports every ${file} point with exact coordinates, UTC time, units and nullable fields`, async ({page, request, isolatedUsers, dbManager}) => {
    const fixtures = {page, request, isolatedUsers, dbManager};
    const actor = await createActor(fixtures);
    const other = await createActor(fixtures);
    await seedPlaces(dbManager, actor, points);
    await importFile(request, actor, format, file, await readFile(new URL(`../fixtures/import-samples/${file}`, import.meta.url)));
    expect(await pointRows(dbManager, actor.id)).toEqual(points);
    expect(await pointRows(dbManager, other.id)).toEqual([]);
  });
}

async function favorites(db, userId) {
  const result = await db.client.query(`SELECT name, city, country, type, ST_AsGeoJSON(geometry)::json AS geometry
    FROM favorite_locations WHERE user_id=$1 ORDER BY name`, [userId]);
  return result.rows;
}

async function exportFile(request, actor, format) {
  const response = await request.post(api('/exports'), {headers: actor.headers, data: {
    format, dataTypes: ['rawgps', 'favorites'], startTime: '2025-08-01T00:00:00Z', endTime: '2025-09-01T00:00:00Z',
    owntracksLayout: 'ocat',
  }});
  expect(response.status(), await response.text()).toBe(200);
  const job = unwrap(await response.json());
  let complete;
  await expect.poll(async () => {
    const status = await request.get(api(`/exports/${job.exportJobId}`), {headers: actor.headers});
    expect(status.status()).toBe(200);
    complete = unwrap(await status.json());
    return complete.status;
  }, {timeout: 60000, intervals: [250, 500, 1000]}).toMatch(/^(completed|failed)$/);
  expect(complete, JSON.stringify(complete)).toMatchObject({status: 'completed', progress: 100});
  const download = await request.get(`${new URL(api('/')).origin}${complete.downloadUrl}`, {headers: actor.headers});
  expect(download.status()).toBe(200);
  return download.body();
}

async function assertRoundTrip(fixtures, format, telemetry = null, knownNativeTelemetryBug = false) {
  const {request, dbManager} = fixtures;
  const owner = await createActor(fixtures);
  const target = await createActor(fixtures);
  const expected = [
    row('2025-08-06T08:00Z', 50.4501234, 30.5234567, 'OWNTRACKS', 'Phone α',
      {accuracy: 4.25, velocity: 12.75, altitude: 102.5, battery: 81, telemetry}),
    row('2025-08-06T08:05Z', 50.4520123, 30.5250456, 'OWNTRACKS', 'Phone α'),
    row('2025-08-06T09:00Z', 50.4540234, 30.5270567, 'OWNTRACKS', 'Second device',
      {accuracy: 0, velocity: 0, altitude: -12.5, battery: 0}),
  ];
  for (const p of expected) {
    await dbManager.client.query(`INSERT INTO gps_points
      (user_id, device_id, coordinates, timestamp, accuracy, velocity, altitude, battery, source_type, telemetry, created_at)
      VALUES ($1,$2,ST_SetSRID(ST_MakePoint($3,$4),4326),$5,$6,$7,$8,$9,$10,$11::jsonb,NOW())`,
    [owner.id, p.device_id, p.lon, p.lat, p.timestamp, p.accuracy, p.velocity, p.altitude, p.battery, p.source_type, JSON.stringify(p.telemetry)]);
  }
  await TestSetupHelper.createFavoritePoint(dbManager, owner.id, {name: 'Кав’ярня "Дім"', city: 'Київ', country: 'Україна',
    latitude: 50.4501234, longitude: 30.5234567});
  await TestSetupHelper.createFavoriteArea(dbManager, owner.id, {name: 'Park, north', city: 'Kyiv', country: 'Ukraine',
    southWestLat: 50.452, southWestLon: 30.525, northEastLat: 50.455, northEastLon: 30.529});
  const originalPoints = await pointRows(dbManager, owner.id);
  const originalFavorites = await favorites(dbManager, owner.id);
  expect(originalPoints).toEqual(expected);
  expect(originalFavorites).toHaveLength(2);
  await seedPlaces(dbManager, target, expected);
  const buffer = await exportFile(request, owner, format);
  await importFile(request, target, format, `round-trip.${format === 'geopulse' ? 'zip' : 'json'}`, buffer);
  expect(await favorites(dbManager, target.id)).toEqual(format === 'geopulse' ? originalFavorites : []);
  expect(await pointRows(dbManager, owner.id)).toEqual(originalPoints);
  expect(await favorites(dbManager, owner.id)).toEqual(originalFavorites);
  const importedPoints = await pointRows(dbManager, target.id);
  // Annotate only after successful setup/jobs and all unaffected fields, so unrelated failures stay failures.
  if (knownNativeTelemetryBug) {
    const withoutTelemetry = (points) => points.map(({telemetry, ...point}) => point);
    expect(withoutTelemetry(importedPoints)).toEqual(withoutTelemetry(expected));
    test.fail(!TestConfig.IS_GO_BACKEND, 'RawGpsDataDto/ExportDataMapper omit GPS telemetry from native archives');
  }
  expect(importedPoints).toEqual(expected);
}

for (const format of ['geopulse', 'owntracks']) {
  test(`${format} export/import preserves complete GPS tuples and supported favorite geometry`, async ({page, request, isolatedUsers, dbManager}) => {
    await assertRoundTrip({page, request, isolatedUsers, dbManager}, format);
  });
}

test('OwnTracks round trip preserves non-null telemetry', async ({page, request, isolatedUsers, dbManager}) => {
  await assertRoundTrip({page, request, isolatedUsers, dbManager}, 'owntracks', {motion: 'walking', charging: false});
});

// Bug of the Java backend: RawGpsDataDto/ExportDataMapper omit telemetry; remove test.fail once native archives preserve it.
test('GeoPulse round trip preserves non-null telemetry', async ({page, request, isolatedUsers, dbManager}) => {
  await assertRoundTrip({page, request, isolatedUsers, dbManager}, 'geopulse', {motion: 'walking', charging: false}, true);
});
