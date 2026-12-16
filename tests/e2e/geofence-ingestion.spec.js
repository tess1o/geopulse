import {test, expect} from '../fixtures/isolated-fixture.js';
import {TestSetupHelper} from '../utils/test-setup-helper.js';
import {api, createActor, createSource, ingest, instant, pointRows, protocols, unwrap} from '../utils/ingestion-contracts.js';

/**
 * Real tracker updates must produce the right geofence events and in-app notifications exactly once.
 * Cooldown, late recordings and revoked friend permissions must not create spurious transitions.
 */

async function createRule(request, owner, subject, cooldownSeconds = 0) {
  const templateResponse = await request.post(api('/geofences/templates'), {headers: owner.headers, data: {
    name: 'Ingestion events', titleTemplate: '{{eventCode}} {{geofenceName}}',
    bodyTemplate: '{{subjectName}} {{eventVerb}} at {{timestampUtc}}',
    defaultForEnter: false, defaultForLeave: false, enabled: true, sendInApp: true,
  }});
  expect(templateResponse.status(), await templateResponse.text()).toBe(201);
  const template = unwrap(await templateResponse.json());
  const response = await request.post(api('/geofences/rules'), {headers: owner.headers, data: {
    name: 'Contract perimeter', subjectUserIds: [subject.id],
    northEastLat: 50.451, northEastLon: 30.525, southWestLat: 50.449, southWestLon: 30.522,
    monitorEnter: true, monitorLeave: true, cooldownSeconds,
    enterTemplateId: template.id, leaveTemplateId: template.id,
  }});
  expect(response.status(), await response.text()).toBe(201);
  return unwrap(await response.json());
}

async function events(request, owner) {
  const response = await request.get(api('/geofences/events'), {headers: owner.headers, params: {
    from: instant(-3600), to: instant(86400), sortDirection: 'asc',
  }});
  expect(response.status(), await response.text()).toBe(200);
  return unwrap(await response.json());
}

async function assertEventsAndNotifications(request, db, owner, subject, rule, expected) {
  let actual;
  await expect(async () => {
    actual = await checkEventsAndNotifications(request, db, owner, subject, rule, expected);
  }).toPass({timeout: 10000, intervals: [100, 250, 500]});
  return actual;
}

async function checkEventsAndNotifications(request, db, owner, subject, rule, expected) {
  const body = await events(request, owner);
  expect(body.totalElements).toBe(expected.length);
  const actual = body.items.map(event => ({
    ruleId: event.ruleId, subjectUserId: event.subjectUserId, eventType: event.eventType,
    occurredAt: new Date(event.occurredAt).toISOString(), title: event.title, message: event.message,
    pointLat: event.pointLat, pointLon: event.pointLon, seen: event.seen,
  }));
  expect(actual).toEqual(expected.map(({type, seconds, lat, lon}) => ({
    ruleId: rule.id, subjectUserId: subject.id, eventType: type, occurredAt: instant(seconds),
    title: `${type} Contract perimeter`,
    message: `${subject.full_name} ${type === 'ENTER' ? 'entered' : 'left'} at ${instant(seconds).replace('.000Z', 'Z')}`,
    pointLat: lat, pointLon: lon, seen: false,
  })));
  const notifications = await db.client.query(`SELECT type, title, message, occurred_at, object_ref, seen_at,
    metadata->>'subjectUserId' AS subject_id, metadata->>'ruleId' AS rule_id
    FROM user_notifications WHERE owner_user_id=$1 AND source='GEOFENCE' ORDER BY occurred_at, id`, [owner.id]);
  expect(notifications.rows.map(row => ({...row, occurred_at: row.occurred_at.toISOString()}))).toEqual(
    body.items.map(event => ({type: `GEOFENCE_${event.eventType}`, title: event.title, message: event.message,
      occurred_at: new Date(event.occurredAt).toISOString(), object_ref: String(event.id), seen_at: null,
      subject_id: subject.id, rule_id: String(rule.id)})));
  const notificationResponse = await request.get(api('/notifications'), {headers: owner.headers, params: {source: 'GEOFENCE'}});
  expect(notificationResponse.status()).toBe(200);
  const notificationPage = unwrap(await notificationResponse.json());
  expect(notificationPage.totalElements).toBe(expected.length);
  expect(notificationPage.items.map(item => ({type: item.type, title: item.title, message: item.message,
    objectRef: item.objectRef, seen: item.seen})).reverse()).toEqual(body.items.map(event => ({
    type: `GEOFENCE_${event.eventType}`, title: event.title, message: event.message, objectRef: String(event.id), seen: false,
  })));
  return body.items;
}

test('real GPS transitions produce one ENTER and LEAVE with matching notifications, ignoring replay and late points', async ({page, request, isolatedUsers, dbManager}) => {
  const owner = await createActor({page, request, isolatedUsers, dbManager}, {fullName: 'Geofence subject'});
  const source = await createSource(request, owner, protocols[0]);
  const rule = await createRule(request, owner, owner);
  await ingest(request, source, {seconds: 0, lat: 50.46});
  await ingest(request, source, {seconds: 60});
  await ingest(request, source, {seconds: 120});
  await ingest(request, source, {seconds: 120});
  await ingest(request, source, {seconds: 180, lat: 50.46});
  const expected = [
    {type: 'ENTER', seconds: 60, lat: 50.4501, lon: 30.5234},
    {type: 'LEAVE', seconds: 180, lat: 50.46, lon: 30.5234},
  ];
  const before = await assertEventsAndNotifications(request, dbManager, owner, owner, rule, expected);
  await ingest(request, source, {seconds: 90});
  await expect.poll(async () => (await pointRows(dbManager, owner.id)).map(p => p.timestamp)).toEqual([0, 60, 90, 120, 180].map(instant));
  expect(await assertEventsAndNotifications(request, dbManager, owner, owner, rule, expected)).toEqual(before);
});

test('cooldown suppresses a rapid transition and emits the pending LEAVE exactly at its boundary', async ({page, request, isolatedUsers, dbManager}) => {
  const owner = await createActor({page, request, isolatedUsers, dbManager}, {fullName: 'Cooldown subject'});
  const source = await createSource(request, owner, protocols[0]);
  const rule = await createRule(request, owner, owner, 300);
  await ingest(request, source, {seconds: 0, lat: 50.46});
  await ingest(request, source, {seconds: 60});
  await ingest(request, source, {seconds: 120, lat: 50.46});
  await ingest(request, source, {seconds: 359, lat: 50.46});
  await expect.poll(async () => (await pointRows(dbManager, owner.id)).map(p => p.timestamp)).toEqual([0, 60, 120, 359].map(instant));
  const enter = {type: 'ENTER', seconds: 60, lat: 50.4501, lon: 30.5234};
  await assertEventsAndNotifications(request, dbManager, owner, owner, rule, [enter]);
  await ingest(request, source, {seconds: 360, lat: 50.46});
  await ingest(request, source, {seconds: 420, lat: 50.46});
  await assertEventsAndNotifications(request, dbManager, owner, owner, rule, [enter,
    {type: 'LEAVE', seconds: 360, lat: 50.46, lon: 30.5234}]);
});

test('revoking a friend subject’s live permission stops event generation while GPS ingestion continues', async ({page, request, isolatedUsers, dbManager}) => {
  const fixtures = {page, request, isolatedUsers, dbManager};
  const owner = await createActor(fixtures, {fullName: 'Rule owner'});
  const friend = await createActor(fixtures, {fullName: 'Friend subject'});
  await TestSetupHelper.setupFriendship(dbManager, owner.id, friend.id, {
    userToFriend: {shareLive: false, shareTimeline: false},
    friendToUser: {shareLive: true, shareTimeline: false},
  });
  const source = await createSource(request, friend, protocols[0]);
  const rule = await createRule(request, owner, friend);
  await ingest(request, source, {seconds: 0, lat: 50.46});
  await ingest(request, source, {seconds: 60});
  const expected = [{type: 'ENTER', seconds: 60, lat: 50.4501, lon: 30.5234}];
  const before = await assertEventsAndNotifications(request, dbManager, owner, friend, rule, expected);
  const revoked = await request.put(api(`/friends/${owner.id}/permissions/live`), {
    headers: friend.headers, data: {shareLiveLocation: false},
  });
  expect(revoked.status(), await revoked.text()).toBe(200);
  expect(unwrap(await revoked.json())).toMatchObject({shareLiveLocation: false});
  await ingest(request, source, {seconds: 180, lat: 50.46});
  await ingest(request, source, {seconds: 240});
  await expect.poll(async () => (await pointRows(dbManager, friend.id)).map(p => p.timestamp)).toEqual([0, 60, 180, 240].map(instant));
  expect(await assertEventsAndNotifications(request, dbManager, owner, friend, rule, expected)).toEqual(before);
  expect(await pointRows(dbManager, owner.id)).toEqual([]);
  expect((await dbManager.client.query('SELECT id FROM user_notifications WHERE owner_user_id=$1 AND source=\'GEOFENCE\'', [friend.id])).rows).toEqual([]);
});
