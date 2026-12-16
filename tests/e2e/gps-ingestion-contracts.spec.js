import {test, expect} from '../fixtures/isolated-fixture.js';
import {api, createActor, createSource, expectedPoint, expectProblem, ingest, instant,
  locationPayload, pointRows, protocols, unwrap} from '../utils/ingestion-contracts.js';

/**
 * Tracker wire formats must keep working across backend changes: credentials, acknowledgements, stored units,
 * filtering and replay behavior are checked through real HTTP ingestion with isolated users.
 */

for (const protocol of protocols) {
  test.describe(`${protocol.type} ingestion`, () => {
    test('preserves the complete point, converts speed, rejects replay and isolates users', async ({page, request, isolatedUsers, dbManager}) => {
      const fixtures = {page, request, isolatedUsers, dbManager};
      const owner = await createActor(fixtures);
      const other = await createActor(fixtures);
      const source = await createSource(request, owner, protocol);
      const otherSource = await createSource(request, other, protocol);

      await ingest(request, source);
      const original = [expectedPoint(protocol)];
      expect(await pointRows(dbManager, owner.id)).toEqual(original);
      expect(await pointRows(dbManager, other.id)).toEqual([]);
      await ingest(request, source);
      expect(await pointRows(dbManager, owner.id)).toEqual(original);

      await ingest(request, otherSource, {lat: 50.46, lon: 30.54});
      expect(await pointRows(dbManager, other.id)).toEqual([expectedPoint(protocol, {lat: 50.46, lon: 30.54})]);
      expect(await pointRows(dbManager, owner.id)).toEqual(original);
    });

    test('rejects wrong credentials and a disabled source without inserting any points', async ({page, request, isolatedUsers, dbManager}) => {
      const fixtures = {page, request, isolatedUsers, dbManager};
      const owner = await createActor(fixtures);
      const source = await createSource(request, owner, protocol);
      const send = (headers) => request.post(api(`/gps/ingest/${protocol.path}`), {
        headers, data: locationPayload(protocol),
      });
      await expectProblem(await send(source.wrongHeaders), 401, 'AUTHENTICATION_REQUIRED');
      expect(await pointRows(dbManager, owner.id)).toEqual([]);
      const disabled = await request.patch(api(`/gps/sources/${source.id}/status`), {
        headers: owner.headers, data: {status: false},
      });
      expect(disabled.status(), await disabled.text()).toBe(204);
      await expectProblem(await send(source.headers), 401, 'AUTHENTICATION_REQUIRED');
      expect(await pointRows(dbManager, owner.id)).toEqual([]);
    });

    test('applies accuracy and converted speed limits inclusively', async ({page, request, isolatedUsers, dbManager}) => {
      const fixtures = {page, request, isolatedUsers, dbManager};
      const owner = await createActor(fixtures);
      // Integer source limits, with wire values that multiply to an exact boundary for each protocol.
      const limit = protocol.type === 'TRACCAR' ? 1852 : 3600;
      const boundarySpeed = protocol.type === 'TRACCAR' ? 1000 : limit / protocol.factor;
      const source = await createSource(request, owner, protocol, {
        filterInaccurateData: true, maxAllowedAccuracy: 50, maxAllowedSpeed: limit,
      });
      const boundary = {seconds: 0, accuracy: 50, speed: boundarySpeed};
      await ingest(request, source, boundary);
      await ingest(request, source, {seconds: 60, accuracy: 50.1, speed: 0});
      await ingest(request, source, {seconds: 120, accuracy: 8, speed: boundarySpeed + 1});
      await ingest(request, source, {seconds: 180, accuracy: -1, speed: 0});
      expect(await pointRows(dbManager, owner.id)).toEqual([expectedPoint(protocol, boundary)]);
    });

    test('deduplicates nearby points inside the two-minute window in both time directions', async ({page, request, isolatedUsers, dbManager}) => {
      const fixtures = {page, request, isolatedUsers, dbManager};
      const owner = await createActor(fixtures);
      const source = await createSource(request, owner, protocol, {
        enableDuplicateDetection: true, duplicateDetectionThresholdMinutes: 2,
      });
      await ingest(request, source, {seconds: 180});
      await ingest(request, source, {seconds: 60, lat: 50.45015});
      await ingest(request, source, {seconds: 300});
      await ingest(request, source, {seconds: 301});
      await ingest(request, source, {seconds: 181, lat: 50.46});
      expect(await pointRows(dbManager, owner.id)).toEqual([
        expectedPoint(protocol, {seconds: 180}),
        expectedPoint(protocol, {seconds: 181, lat: 50.46}),
        expectedPoint(protocol, {seconds: 301}),
      ]);
    });
  });
}

test('Home Assistant batch reports every saved, duplicate and skipped point and enforces the 1000-point limit', async ({page, request, isolatedUsers, dbManager}) => {
  const fixtures = {page, request, isolatedUsers, dbManager};
  const actor = await createActor(fixtures);
  const protocol = protocols.find(p => p.type === 'HOME_ASSISTANT');
  const source = await createSource(request, actor, protocol, {filterInaccurateData: true, maxAllowedAccuracy: 50});
  const valid = locationPayload(protocol);
  const denied = await request.post(api('/gps/ingest/home-assistant/batch'), {headers: source.wrongHeaders, data: [valid]});
  await expectProblem(denied, 401, 'AUTHENTICATION_REQUIRED');
  expect(await pointRows(dbManager, actor.id)).toEqual([]);
  const missingTime = locationPayload(protocol, {seconds: 120});
  delete missingTime.timestamp;
  const response = await request.post(api('/gps/ingest/home-assistant/batch'), {headers: source.headers, data: [
    locationPayload(protocol, {seconds: 60, accuracy: 51}), valid, valid, missingTime,
  ]});
  expect(response.status(), await response.text()).toBe(200);
  expect(await response.json()).toEqual({accepted: 4, saved: 1, duplicate: 1, filtered: 2});
  const before = await pointRows(dbManager, actor.id);
  expect(before).toEqual([expectedPoint(protocol)]);

  const empty = await request.post(api('/gps/ingest/home-assistant/batch'), {headers: source.headers, data: []});
  expect(empty.status()).toBe(200);
  expect(await empty.json()).toEqual({accepted: 0, saved: 0, duplicate: 0, filtered: 0});
  const oversized = await request.post(api('/gps/ingest/home-assistant/batch'), {
    headers: source.headers, data: Array.from({length: 1001}, (_, seconds) => locationPayload(protocol, {seconds: seconds + 3600})),
  });
  await expectProblem(oversized, 413, 'PAYLOAD_TOO_LARGE');
  expect((await oversized.json()).parameters).toEqual({maxPoints: 1000, received: 1001});
  expect(await pointRows(dbManager, actor.id)).toEqual(before);
  const disabled = await request.patch(api(`/gps/sources/${source.id}/status`), {headers: actor.headers, data: {status: false}});
  expect(disabled.status()).toBe(204);
  const disabledBatch = await request.post(api('/gps/ingest/home-assistant/batch'), {headers: source.headers,
    data: [locationPayload(protocol, {seconds: 3600})]});
  await expectProblem(disabledBatch, 401, 'AUTHENTICATION_REQUIRED');
  expect(await pointRows(dbManager, actor.id)).toEqual(before);
});

test('Home Assistant requires gps:ingest, uses its connected source and immediately honors disabling and revocation', async ({page, request, isolatedUsers, dbManager}) => {
  const fixtures = {page, request, isolatedUsers, dbManager};
  const actor = await createActor(fixtures);
  const protocol = protocols.find(p => p.type === 'HOME_ASSISTANT');
  const readResponse = await request.post(api('/api-tokens'), {headers: actor.headers, data: {name: 'Read only', scopes: ['read']}});
  expect(readResponse.status(), await readResponse.text()).toBe(201);
  const readToken = unwrap(await readResponse.json());
  const sourceResponse = await request.post(api('/gps/sources'), {headers: actor.headers, data: {
    type: 'HOME_ASSISTANT', connectionType: 'HTTP', newApiToken: {name: 'GPS integration'},
    filterInaccurateData: false, enableDuplicateDetection: false,
  }});
  expect(sourceResponse.status(), await sourceResponse.text()).toBe(201);
  const source = unwrap(await sourceResponse.json());
  const send = (headers, seconds = 0) => request.post(api('/gps/ingest/home-assistant'), {
    headers, data: locationPayload(protocol, {seconds}),
  });
  await expectProblem(await send({Authorization: `Bearer ${readToken.token}`}), 403, 'API_TOKEN_SCOPE_REQUIRED');
  expect(await pointRows(dbManager, actor.id)).toEqual([]);
  const accepted = await send({'X-API-Key': source.apiTokenSecret});
  expect(accepted.status(), await accepted.text()).toBe(200);
  expect(await accepted.text()).toBe('');
  expect(await pointRows(dbManager, actor.id)).toEqual([expectedPoint(protocol)]);
  const tokenHeaders = {Authorization: `Bearer ${source.apiTokenSecret}`};
  const connected = await request.get(api('/gps/sources/current'), {headers: tokenHeaders});
  expect(connected.status()).toBe(200);
  expect(unwrap(await connected.json())).toMatchObject({id: source.id});
  const disabled = await request.patch(api(`/gps/sources/${source.id}/status`), {headers: actor.headers, data: {status: false}});
  expect(disabled.status()).toBe(204);
  await expectProblem(await send(tokenHeaders, 60), 403, 'GPS_SOURCE_DISABLED');
  const enabled = await request.patch(api(`/gps/sources/${source.id}/status`), {headers: actor.headers, data: {status: true}});
  expect(enabled.status()).toBe(204);
  expect((await send(tokenHeaders, 60)).status()).toBe(200);
  const before = await pointRows(dbManager, actor.id);
  expect(before).toEqual([expectedPoint(protocol), expectedPoint(protocol, {seconds: 60})]);
  const revoked = await request.delete(api(`/api-tokens/${source.apiTokenId}`), {headers: actor.headers});
  expect(revoked.status()).toBe(204);
  await expectProblem(await send(tokenHeaders, 120), 401, 'AUTHENTICATION_REQUIRED');
  expect(await pointRows(dbManager, actor.id)).toEqual(before);
});

test('OwnTracks skips non-location messages without creating GPS data', async ({page, request, isolatedUsers, dbManager}) => {
  const fixtures = {page, request, isolatedUsers, dbManager};
  const actor = await createActor(fixtures);
  // OwnTracksResource deliberately checks _type before authentication, so status messages need no credentials.
  const response = await fixtures.request.post(api('/gps/ingest/owntracks'), {data: {_type: 'status', tst: Date.parse(instant()) / 1000}});
  expect(response.status()).toBe(200);
  expect(await response.json()).toEqual([]);
  expect(await pointRows(fixtures.dbManager, actor.id)).toEqual([]);
});

test('negative accuracy is rejected with optional filtering disabled; Overland missing accuracy is filtered when configured', async ({page, request, isolatedUsers, dbManager}) => {
  const actor = await createActor({page, request, isolatedUsers, dbManager});
  const owntracks = await createSource(request, actor, protocols[0]);
  await ingest(request, owntracks, {accuracy: -1});
  expect(await pointRows(dbManager, actor.id)).toEqual([]);
  await ingest(request, owntracks, {seconds: 60, accuracy: 500, speed: 500});
  const expected = [expectedPoint(protocols[0], {seconds: 60, accuracy: 500, speed: 500})];
  expect(await pointRows(dbManager, actor.id)).toEqual(expected);
  const protocol = protocols.find(p => p.type === 'OVERLAND');
  const overland = await createSource(request, actor, protocol, {filterInaccurateData: true, maxAllowedAccuracy: 50});
  const payload = locationPayload(protocol);
  delete payload.locations[0].properties.horizontal_accuracy;
  const response = await request.post(api('/gps/ingest/overland'), {headers: overland.headers, data: payload});
  expect(response.status()).toBe(200);
  expect(await response.json()).toEqual({result: 'ok'});
  expect(await pointRows(dbManager, actor.id)).toEqual(expected);
});

test('Dawarich health retains its compatibility body and authentication headers', async ({page, request, isolatedUsers, dbManager}) => {
  const actor = await createActor({page, request, isolatedUsers, dbManager});
  const protocol = protocols.find(p => p.type === 'DAWARICH');
  const source = await createSource(request, actor, protocol);
  for (const [headers, message] of [[source.headers, "Hey, I'm alive and authenticated!"], [source.wrongHeaders, "Hey, I'm alive!"]]) {
    const response = await request.get(api('/gps/ingest/dawarich/health'), {headers});
    expect(response.status()).toBe(200);
    expect(await response.json()).toEqual({status: 'ok'});
    expect(response.headers()['x-dawarich-response']).toBe(message);
    expect(response.headers()['x-dawarich-version']).toBe('0.30.8');
  }
  expect(await pointRows(dbManager, actor.id)).toEqual([]);
});
