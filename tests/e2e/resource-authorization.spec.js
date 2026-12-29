import {test, expect} from '../fixtures/isolated-fixture.js';
import {TestConfig} from '../config/test-config.js';

/**
 * Every user resource is addressed by id, so the server, not the UI, has to stop one user reaching another's. Each test
 * has an owner create resources and a second signed-in user try to read, change and delete them by id. The intruder
 * must get the pinned status, must not see the owner's data in their own lists, and the owner's rows must be exactly
 * as they were.
 */

const API = `${TestConfig.API_BASE_URL}/api/v1`;

const unwrap = (payload) => payload?.data ?? payload;

/** A cookie-authenticated client for one user that sends the CSRF header on writes, like the frontend. */
async function signIn(playwright, user) {
  const context = await playwright.request.newContext();
  const login = await context.post(`${API}/auth/sessions`, {data: {email: user.email, password: user.password}});
  expect(login.status(), `sign-in for ${user.email}`).toBe(200);
  await context.get(`${API}/users/me`);
  const csrf = (await context.storageState()).cookies.find(cookie => cookie.name === 'csrf-token')?.value;
  expect(csrf, 'CSRF cookie').toBeTruthy();

  const call = (method, path, data) => context.fetch(`${API}${path}`, {
    method, headers: {'X-CSRF-Token': csrf}, ...(data === undefined ? {} : {data})});
  const json = async (method, path, data, expectedStatus) => {
    const response = await call(method, path, data);
    const text = await response.text();
    expect(response.status(), `${method} ${path}: ${text}`).toBe(expectedStatus);
    return text ? unwrap(JSON.parse(text)) : null;
  };
  return {call, json, dispose: () => context.dispose()};
}

/** Signs in an owner and an intruder, runs the test, and always disposes both clients. */
async function withOwnerAndIntruder({page, playwright, isolatedUsers, dbManager}, run) {
  const ownerUser = await isolatedUsers.create(page);
  const intruderUser = await isolatedUsers.create(page);
  const owner = await signIn(playwright, ownerUser);
  const intruder = await signIn(playwright, intruderUser);
  try {
    await run({
      owner, intruder,
      ownerId: (await dbManager.getUserByEmail(ownerUser.email)).id,
      intruderId: (await dbManager.getUserByEmail(intruderUser.email)).id,
    });
  } finally {
    await owner.dispose();
    await intruder.dispose();
  }
}

/** Sends every attempt as the intruder and collects `METHOD path -> status code` lines, so one run shows every mismatch. */
async function attemptAll(client, attempts) {
  const results = [];
  for (const {method, path, data} of attempts) {
    const response = await client.call(method, path, data);
    const text = await response.text();
    let code = '';
    try { code = JSON.parse(text).code ?? ''; } catch { /* Not a problem body. */ }
    results.push(`${method} ${path} -> ${response.status()} ${code}`.trim());
  }
  return results;
}

const expected = (attempts) => attempts.map(({method, path, status}) => `${method} ${path} -> ${status}`);

async function rows(dbManager, sql, params) {
  return (await dbManager.client.query(sql, params)).rows;
}

test.describe('Resource authorization between users', () => {

  test('favorites and GPS points of another user cannot be read, changed or deleted', async ({page, playwright, isolatedUsers, dbManager}) => {
    await withOwnerAndIntruder({page, playwright, isolatedUsers, dbManager}, async ({intruder, ownerId, intruderId}) => {
      const [favorite] = await rows(dbManager, `
        INSERT INTO favorite_locations (user_id, name, city, country, type, geometry)
        VALUES ($1, 'Owner Home', 'Kyiv', 'Ukraine', 'POINT', ST_GeomFromText('POINT(30.5234 50.4501)', 4326))
        RETURNING id`, [ownerId]);
      const pointSql = `
        INSERT INTO gps_points (device_id, user_id, coordinates, timestamp, accuracy, velocity, source_type, created_at)
        VALUES ('phone', $1, ST_SetSRID(ST_MakePoint($2, $3), 4326), $4, 5, 1, 'OWNTRACKS', NOW()) RETURNING id`;
      const [ownerPoint] = await rows(dbManager, pointSql, [ownerId, 30.5234, 50.4501, '2025-03-01T10:00:00Z']);
      const [intruderPoint] = await rows(dbManager, pointSql, [intruderId, 24.0316, 49.8397, '2025-03-01T10:00:00Z']);

      const favoriteBefore = await rows(dbManager,
        'SELECT name, city, ST_AsText(geometry) AS geometry FROM favorite_locations WHERE user_id = $1', [ownerId]);
      const pointsBefore = await rows(dbManager,
        'SELECT id, ST_AsText(coordinates) AS coordinates, accuracy, velocity FROM gps_points WHERE user_id = $1', [ownerId]);

      const attempts = [
        {method: 'PUT', path: `/favorites/${favorite.id}`, data: {name: 'Stolen', city: 'Kyiv', country: 'Ukraine'}, status: '403 FAVORITE_ACCESS_DENIED'},
        {method: 'DELETE', path: `/favorites/${favorite.id}`, status: '403 FAVORITE_ACCESS_DENIED'},
        {method: 'GET', path: `/gps/points/${ownerPoint.id}/location`, status: '403 GPS_POINT_ACCESS_DENIED'},
        {method: 'PUT', path: `/gps/points/${ownerPoint.id}`, data: {coordinates: {lat: 1, lng: 1}, velocity: 0, accuracy: 1}, status: '403 GPS_POINT_ACCESS_DENIED'},
        {method: 'DELETE', path: `/gps/points/${ownerPoint.id}`, status: '403 GPS_POINT_ACCESS_DENIED'},
      ];
      expect(await attemptAll(intruder, attempts)).toEqual(expected(attempts));

      // A bulk delete that slips in a foreign id is refused as a whole: not even the caller's own point is deleted.
      const bulk = [{method: 'POST', path: '/gps/points/bulk', data: {gpsPointIds: [ownerPoint.id, intruderPoint.id]},
        status: '403 GPS_POINT_ACCESS_DENIED'}];
      expect(await attemptAll(intruder, bulk)).toEqual(expected(bulk));
      expect(await rows(dbManager, 'SELECT id FROM gps_points WHERE user_id = $1', [intruderId])).toEqual([intruderPoint]);

      const favorites = await intruder.json('GET', '/favorites', undefined, 200);
      expect(JSON.stringify(favorites)).not.toContain('Owner Home');
      const points = await intruder.json('GET', '/gps/points?from=2025-03-01T00:00:00Z&to=2025-03-02T00:00:00Z', undefined, 200);
      expect(points.items.map(point => String(point.id))).toEqual([String(intruderPoint.id)]);

      expect(await rows(dbManager,
        'SELECT name, city, ST_AsText(geometry) AS geometry FROM favorite_locations WHERE user_id = $1', [ownerId])).toEqual(favoriteBefore);
      expect(await rows(dbManager,
        'SELECT id, ST_AsText(coordinates) AS coordinates, accuracy, velocity FROM gps_points WHERE user_id = $1', [ownerId])).toEqual(pointsBefore);
    });
  });

  test('timeline labels and notes of another user cannot be changed or deleted', async ({page, playwright, isolatedUsers, dbManager}) => {
    await withOwnerAndIntruder({page, playwright, isolatedUsers, dbManager}, async ({owner, intruder, ownerId}) => {
      const label = await owner.json('POST', '/timeline-labels', {
        name: 'Owner Holiday', startTime: '2025-04-01T00:00:00Z', endTime: '2025-04-05T00:00:00Z', color: '#ff0000'}, 201);
      const note = await owner.json('POST', '/notes', {
        destination: 'GEOPULSE', title: 'Owner note', contentMarkdown: 'Private owner text',
        eventTime: '2025-04-02T12:00:00Z', anchorType: 'TIMESTAMP', latitude: 50.4501, longitude: 30.5234}, 201);

      const labelBefore = await rows(dbManager, 'SELECT id, name, color, start_time, end_time FROM timeline_labels WHERE user_id = $1', [ownerId]);
      const noteBefore = await rows(dbManager, 'SELECT id, title, content_markdown FROM timeline_notes WHERE user_id = $1', [ownerId]);
      expect(labelBefore).toHaveLength(1);
      expect(noteBefore).toHaveLength(1);

      const attempts = [
        {method: 'PUT', path: `/timeline-labels/${label.id}`, data: {name: 'Stolen', startTime: '2025-04-01T00:00:00Z', endTime: '2025-04-05T00:00:00Z'}, status: '400 INVALID_TIMELINE_LABEL'},
        {method: 'DELETE', path: `/timeline-labels/${label.id}`, status: '400 INVALID_TIMELINE_LABEL'},
        {method: 'PATCH', path: `/notes/${note.id}`, data: {title: 'Stolen', contentMarkdown: 'Stolen'}, status: '404 NOTE_NOT_FOUND'},
        {method: 'DELETE', path: `/notes/${note.id}`, status: '404 NOTE_NOT_FOUND'},
      ];
      expect(await attemptAll(intruder, attempts)).toEqual(expected(attempts));

      expect(JSON.stringify(await intruder.json('GET', '/timeline-labels', undefined, 200))).not.toContain('Owner Holiday');
      const notes = await intruder.json('GET', '/notes/search?startTime=2025-04-01T00:00:00Z&endTime=2025-04-05T00:00:00Z', undefined, 200);
      expect(JSON.stringify(notes)).not.toContain('Private owner text');

      expect(await rows(dbManager, 'SELECT id, name, color, start_time, end_time FROM timeline_labels WHERE user_id = $1', [ownerId])).toEqual(labelBefore);
      expect(await rows(dbManager, 'SELECT id, title, content_markdown FROM timeline_notes WHERE user_id = $1', [ownerId])).toEqual(noteBefore);
    });
  });

  test('hidden memories of another user cannot be listed or unhidden', async ({page, playwright, isolatedUsers, dbManager}) => {
    await withOwnerAndIntruder({page, playwright, isolatedUsers, dbManager}, async ({owner, intruder, ownerId}) => {
      const rule = await owner.json('POST', '/memories/hidden', {
        kind: 'CITY', subjectKey: 'city:Portugal:Lisbon', label: 'Owner Lisbon'}, 201);
      const rulesBefore = await rows(dbManager, 'SELECT id, kind, subject_key, label FROM memory_hidden WHERE user_id = $1', [ownerId]);
      expect(rulesBefore).toHaveLength(1);

      const attempts = [
        {method: 'DELETE', path: `/memories/hidden/${rule.id}`, status: '404 HIDDEN_MEMORY_NOT_FOUND'},
      ];
      expect(await attemptAll(intruder, attempts)).toEqual(expected(attempts));

      expect(await intruder.json('GET', '/memories/hidden', undefined, 200)).toEqual([]);
      // Hiding the same city is the intruder's own rule, not a change to the owner's.
      await intruder.json('POST', '/memories/hidden', {kind: 'CITY', subjectKey: 'city:Portugal:Lisbon', label: 'Lisbon'}, 201);
      expect(await rows(dbManager, 'SELECT id, kind, subject_key, label FROM memory_hidden WHERE user_id = $1', [ownerId])).toEqual(rulesBefore);
    });
  });

  test('trips and plan items of another user cannot be read or changed, not even through the intruder\'s own trip', async ({page, playwright, isolatedUsers, dbManager}) => {
    await withOwnerAndIntruder({page, playwright, isolatedUsers, dbManager}, async ({owner, intruder, ownerId}) => {
      const trip = await owner.json('POST', '/trips', {
        name: 'Owner Trip', startTime: '2025-05-01T00:00:00Z', endTime: '2025-05-03T00:00:00Z', color: '#00ff00'}, 201);
      const item = await owner.json('POST', `/trips/${trip.id}/plan-items`, {
        title: 'Owner Museum', latitude: 48.8606, longitude: 2.3376, plannedDay: '2025-05-02'}, 201);
      const ownTrip = await intruder.json('POST', '/trips', {
        name: 'Intruder Trip', startTime: '2025-05-01T00:00:00Z', endTime: '2025-05-03T00:00:00Z'}, 201);

      const tripsBefore = await rows(dbManager, 'SELECT id, name, start_time, end_time FROM trips WHERE user_id = $1', [ownerId]);
      const itemsBefore = await rows(dbManager,
        'SELECT id, trip_id, title, latitude, longitude FROM trip_plan_items WHERE trip_id = $1', [trip.id]);
      expect(itemsBefore).toHaveLength(1);

      const itemUpdate = {title: 'Stolen', latitude: 0, longitude: 0};
      const attempts = [
        {method: 'GET', path: `/trips/${trip.id}`, status: '404 TRIP_NOT_FOUND'},
        {method: 'PUT', path: `/trips/${trip.id}`, data: {name: 'Stolen', startTime: '2025-05-01T00:00:00Z', endTime: '2025-05-03T00:00:00Z'}, status: '404 TRIP_NOT_FOUND'},
        {method: 'DELETE', path: `/trips/${trip.id}`, status: '404 TRIP_NOT_FOUND'},
        {method: 'GET', path: `/trips/${trip.id}/plan-items`, status: '404 TRIP_NOT_FOUND'},
        {method: 'POST', path: `/trips/${trip.id}/plan-items`, data: {title: 'Injected', latitude: 1, longitude: 1}, status: '404 TRIP_NOT_FOUND'},
        {method: 'PUT', path: `/trips/${trip.id}/plan-items/${item.id}`, data: itemUpdate, status: '404 TRIP_NOT_FOUND'},
        {method: 'DELETE', path: `/trips/${trip.id}/plan-items/${item.id}`, status: '404 TRIP_NOT_FOUND'},
        // Read-only views of a trip have their own handlers and must check ownership too.
        {method: 'GET', path: `/trips/${trip.id}/summary`, status: '404 TRIP_NOT_FOUND'},
        {method: 'GET', path: `/trips/${trip.id}/timeline?from=2025-05-01T00:00:00Z&to=2025-05-03T00:00:00Z`, status: '404 TRIP_NOT_FOUND'},
        {method: 'GET', path: `/trips/${trip.id}/timeline/classification`, status: '404 TRIP_NOT_FOUND'},
        {method: 'GET', path: `/trips/${trip.id}/path?from=2025-05-01T00:00:00Z&to=2025-05-03T00:00:00Z`, status: '404 TRIP_NOT_FOUND'},
        {method: 'GET', path: `/trips/${trip.id}/visit-suggestions`, status: '404 TRIP_NOT_FOUND'},
        {method: 'GET', path: `/trips/${trip.id}/plan-items/route`, status: '404 TRIP_NOT_FOUND'},
        // The owner's item addressed through the intruder's own trip.
        {method: 'PUT', path: `/trips/${ownTrip.id}/plan-items/${item.id}`, data: itemUpdate, status: '404 TRIP_PLAN_ITEM_NOT_FOUND'},
        {method: 'DELETE', path: `/trips/${ownTrip.id}/plan-items/${item.id}`, status: '404 TRIP_PLAN_ITEM_NOT_FOUND'},
      ];
      expect(await attemptAll(intruder, attempts)).toEqual(expected(attempts));

      for (const path of [`/trips/${trip.id}/summary`, `/trips/${trip.id}/visit-suggestions`, `/trips/${trip.id}/plan-items/route`]) {
        expect((await owner.call('GET', path)).status(), `owner ${path}`).toBe(200);
      }
      expect(JSON.stringify(await intruder.json('GET', '/trips', undefined, 200))).not.toContain('Owner Trip');
      expect(await rows(dbManager, 'SELECT id, name, start_time, end_time FROM trips WHERE user_id = $1', [ownerId])).toEqual(tripsBefore);
      expect(await rows(dbManager,
        'SELECT id, trip_id, title, latitude, longitude FROM trip_plan_items WHERE trip_id = $1', [trip.id])).toEqual(itemsBefore);
    });
  });

  test('geofence rules and share links of another user cannot be changed or deleted', async ({page, playwright, isolatedUsers, dbManager}) => {
    await withOwnerAndIntruder({page, playwright, isolatedUsers, dbManager}, async ({owner, intruder, ownerId}) => {
      const rule = await owner.json('POST', '/geofences/rules', {
        name: 'Owner Office', northEastLat: 50.46, northEastLon: 30.53, southWestLat: 50.44, southWestLon: 30.51,
        monitorEnter: true, monitorLeave: true, cooldownSeconds: 60, subjectUserIds: [ownerId]}, 201);
      const link = await owner.json('POST', '/share-links', {
        name: 'Owner Link', shareType: 'LIVE_LOCATION', showHistory: false, historyHours: 0,
        expiresAt: '2099-01-01T00:00:00Z'}, 201);

      const rulesBefore = await rows(dbManager,
        'SELECT id, name, status, monitor_enter, monitor_leave FROM geofence_rules WHERE owner_user_id = $1', [ownerId]);
      const linksBefore = await rows(dbManager, 'SELECT id, name, expires_at, share_type, show_history, history_hours, password FROM shared_link WHERE user_id = $1', [ownerId]);
      expect(rulesBefore).toHaveLength(1);
      expect(linksBefore).toHaveLength(1);

      const attempts = [
        {method: 'PATCH', path: `/geofences/rules/${rule.id}`, data: {name: 'Stolen', status: 'PAUSED'}, status: '404 GEOFENCE_RULE_NOT_FOUND'},
        {method: 'DELETE', path: `/geofences/rules/${rule.id}`, status: '404 GEOFENCE_RULE_NOT_FOUND'},
        {method: 'PUT', path: `/share-links/${link.id}`, data: {name: 'Stolen', shareType: 'LIVE_LOCATION', showHistory: true, historyHours: 24}, status: '404 SHARED_LINK_NOT_FOUND'},
        {method: 'DELETE', path: `/share-links/${link.id}`, status: '404 SHARED_LINK_NOT_FOUND'},
      ];
      expect(await attemptAll(intruder, attempts)).toEqual(expected(attempts));

      expect(JSON.stringify(await intruder.json('GET', '/geofences/rules', undefined, 200))).not.toContain('Owner Office');
      expect(JSON.stringify(await intruder.json('GET', '/share-links', undefined, 200))).not.toContain('Owner Link');

      expect(await rows(dbManager,
        'SELECT id, name, status, monitor_enter, monitor_leave FROM geofence_rules WHERE owner_user_id = $1', [ownerId])).toEqual(rulesBefore);
      expect(await rows(dbManager, 'SELECT id, name, expires_at, share_type, show_history, history_hours, password FROM shared_link WHERE user_id = $1', [ownerId])).toEqual(linksBefore);
    });
  });

  test('timeline GPX exports and data export jobs of another user cannot be downloaded or deleted', async ({page, playwright, isolatedUsers, dbManager}) => {
    await withOwnerAndIntruder({page, playwright, isolatedUsers, dbManager}, async ({owner, intruder, ownerId}) => {
      const [stay] = await rows(dbManager, `
        INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, created_at, last_updated)
        VALUES ($1, '2025-06-01T08:00:00Z', 3600, ST_SetSRID(ST_MakePoint(30.5234, 50.4501), 4326), 'Owner Stay', NOW(), NOW())
        RETURNING id`, [ownerId]);
      const [trip] = await rows(dbManager, `
        INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, movement_type, start_point, end_point,
                                    created_at, last_updated)
        VALUES ($1, '2025-06-01T09:00:00Z', 1200, 5000, 'CAR', ST_SetSRID(ST_MakePoint(30.5234, 50.4501), 4326),
                ST_SetSRID(ST_MakePoint(30.6000, 50.4000), 4326), NOW(), NOW()) RETURNING id`, [ownerId]);

      const job = await owner.json('POST', '/exports', {
        format: 'geopulse', dataTypes: ['rawgps'], startTime: '2025-06-01T00:00:00Z', endTime: '2025-06-02T00:00:00Z'}, 200);
      const jobId = job.exportJobId;
      expect(jobId, JSON.stringify(job)).toBeTruthy();

      const attempts = [
        {method: 'GET', path: `/exports/stays/${stay.id}/gpx`, status: '404 STAY_NOT_FOUND'},
        {method: 'GET', path: `/exports/trips/${trip.id}/gpx`, status: '404 TRIP_NOT_FOUND'},
        {method: 'GET', path: `/exports/${jobId}`, status: '404 EXPORT_NOT_FOUND'},
        {method: 'GET', path: `/exports/${jobId}/content`, status: '404 EXPORT_NOT_FOUND'},
        {method: 'DELETE', path: `/exports/${jobId}`, status: '404 EXPORT_NOT_FOUND'},
      ];
      expect(await attemptAll(intruder, attempts)).toEqual(expected(attempts));

      // The owner can still see the job the intruder tried to delete.
      expect((await owner.call('GET', `/exports/${jobId}`)).status()).toBe(200);
      expect(JSON.stringify(await intruder.json('GET', '/exports', undefined, 200))).not.toContain(jobId);
    });
  });

  test('notifications and geofence events of another user cannot be marked as read', async ({page, playwright, isolatedUsers, dbManager}) => {
    await withOwnerAndIntruder({page, playwright, isolatedUsers, dbManager}, async ({owner, intruder, ownerId}) => {
      const [notification] = await rows(dbManager, `
        INSERT INTO user_notifications (owner_user_id, source, type, title, message, occurred_at, created_at)
        VALUES ($1, 'SYSTEM', 'SYSTEM', 'Owner alert', 'Private message', NOW(), NOW()) RETURNING id`, [ownerId]);
      const rule = await owner.json('POST', '/geofences/rules', {
        name: 'Owner Gate', northEastLat: 50.46, northEastLon: 30.53, southWestLat: 50.44, southWestLon: 30.51,
        monitorEnter: true, monitorLeave: true, cooldownSeconds: 60, subjectUserIds: [ownerId]}, 201);
      const [event] = await rows(dbManager, `
        INSERT INTO geofence_events (owner_user_id, subject_user_id, rule_id, event_type, occurred_at, message,
                                     subject_display_name, created_at)
        VALUES ($1, $1, $2, 'ENTER', NOW(), 'Owner entered', 'Owner', NOW()) RETURNING id`, [ownerId, rule.id]);

      const attempts = [
        {method: 'PATCH', path: `/notifications/${notification.id}/read-status`, status: '404 NOTIFICATION_NOT_FOUND'},
        {method: 'PATCH', path: `/geofences/events/${event.id}/read-status`, status: '404 GEOFENCE_EVENT_NOT_FOUND'},
      ];
      expect(await attemptAll(intruder, attempts)).toEqual(expected(attempts));

      expect(JSON.stringify(await intruder.json('GET', '/notifications', undefined, 200))).not.toContain('Owner alert');
      expect(JSON.stringify(await intruder.json('GET', '/geofences/events', undefined, 200))).not.toContain('Owner entered');
      expect(await rows(dbManager, 'SELECT seen_at FROM user_notifications WHERE id = $1', [notification.id]))
        .toEqual([{seen_at: null}]);
      expect(await rows(dbManager, 'SELECT seen_at FROM geofence_events WHERE id = $1', [event.id])).toEqual([{seen_at: null}]);
    });
  });
});
