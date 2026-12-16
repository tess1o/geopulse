import {expect} from '@playwright/test';
import {randomUUID} from 'node:crypto';
import {TestConfig} from '../config/test-config.js';

export const api = (path) => `${TestConfig.API_BASE_URL}/api/v1${path}`;
export const instant = (seconds = 0) => new Date(Date.parse('2025-08-06T10:00:00Z') + seconds * 1000).toISOString();
export const unwrap = (body) => body.data ?? body;

export async function createActor({page, request, isolatedUsers, dbManager}, overrides = {}) {
  const credentials = await isolatedUsers.create(page, {timezone: 'UTC', ...overrides});
  const user = await dbManager.getUserByEmail(credentials.email);
  const response = await request.post(api('/auth/api-sessions'), {data: credentials});
  expect(response.status(), await response.text()).toBe(200);
  const session = unwrap(await response.json());
  return {...user, headers: {Authorization: `Bearer ${session.accessToken}`}};
}

// factor converts wire speed to stored km/h; GpsPointMapper uses battery=-1 for Dawarich's battery-free payload.
export const protocols = [
  {type: 'OWNTRACKS', path: 'owntracks', basic: true, factor: 1, body: '[]', device: 'contract-phone', battery: 82},
  {type: 'GPSLOGGER', path: 'gpslogger', basic: true, factor: 3.6, body: '[]', device: 'contract-phone', battery: 82},
  {type: 'COLOTA', path: 'colota', basic: true, factor: 3.6, body: '[]', device: 'Colota', battery: 82},
  {type: 'OVERLAND', path: 'overland', factor: 3.6, body: '{"result":"ok"}', device: 'contract-phone', battery: 82},
  {type: 'TRACCAR', path: 'traccar', factor: 1.852, body: '', device: 'contract-phone', battery: 82},
  {type: 'HOME_ASSISTANT', path: 'home-assistant', factor: 3.6, body: '', device: 'contract-phone', battery: 82},
  {type: 'DAWARICH', path: 'dawarich/points', factor: 3.6, body: '', device: 'contract-phone', battery: -1},
];

export async function createSource(request, actor, protocol, overrides = {}) {
  const username = `ingest-${randomUUID()}`;
  const password = `secret-${randomUUID()}`;
  const token = `source-${randomUUID()}`;
  const data = {
    type: protocol.type, connectionType: 'HTTP',
    ...(protocol.basic ? {username, password} : {token}),
    filterInaccurateData: false, enableDuplicateDetection: false,
    ...overrides,
  };
  const response = await request.post(api('/gps/sources'), {headers: actor.headers, data});
  expect(response.status(), await response.text()).toBe(201);
  const source = unwrap(await response.json());
  return {
    ...source, protocol,
    headers: {Authorization: protocol.basic
      ? `Basic ${Buffer.from(`${username}:${password}`).toString('base64')}` : `Bearer ${token}`},
    wrongHeaders: {Authorization: protocol.basic
      ? `Basic ${Buffer.from(`${username}:wrong-password`).toString('base64')}` : `Bearer wrong-${token}`},
  };
}

export function locationPayload(protocol, {seconds = 0, lat = 50.4501, lon = 30.5234, accuracy = 8, speed = 10} = {}) {
  const timestamp = instant(seconds);
  const point = {
    _type: 'location', lat, lon, acc: accuracy, vel: speed, alt: 296, batt: 82,
    tst: Date.parse(timestamp) / 1000, topic: 'owntracks/contract/contract-phone',
  };
  switch (protocol.type) {
    case 'OWNTRACKS': return point;
    case 'GPSLOGGER': return Object.fromEntries(Object.entries(point).map(([key, value]) => [key, String(value)]));
    case 'COLOTA': return point;
    case 'HOME_ASSISTANT': return {
      device_id: 'contract-phone', timestamp,
      location: {latitude: lat, longitude: lon, accuracy, altitude: 296, speed}, battery: {level: 82},
    };
    case 'TRACCAR': return {
      position: {deviceId: 3, valid: true, fixTime: timestamp, deviceTime: timestamp, serverTime: timestamp,
        latitude: lat, longitude: lon, accuracy, altitude: 296, speed, attributes: {batteryLevel: 82}},
      device: {id: 3, uniqueId: 'contract-phone', name: 'Contract phone'},
    };
    default: return {locations: [{type: 'Feature', geometry: {type: 'Point', coordinates: [lon, lat]},
      properties: {timestamp, horizontal_accuracy: accuracy, altitude: 296, speed,
        battery_level: .82, device_id: 'contract-phone'}}]};
  }
}

export async function ingest(request, source, options = {}, headers = source.headers) {
  const response = await request.post(api(`/gps/ingest/${source.protocol.path}`), {
    headers: {...headers, 'X-Limit-D': 'contract-phone'}, data: locationPayload(source.protocol, options),
  });
  expect(response.status(), await response.text()).toBe(200);
  expect(await response.text()).toBe(source.protocol.body);
  return response;
}

export async function pointRows(db, userId) {
  const result = await db.client.query(`SELECT timestamp, ST_Y(coordinates) AS lat, ST_X(coordinates) AS lon,
    accuracy, velocity, altitude, battery, device_id, source_type, telemetry
    FROM gps_points WHERE user_id=$1 ORDER BY timestamp, id`, [userId]);
  return result.rows.map(({timestamp, ...row}) => ({timestamp: timestamp.toISOString(), ...row,
    velocity: row.velocity === null ? null : Number(row.velocity.toFixed(8))}));
}

export function expectedPoint(protocol, options = {}) {
  return {timestamp: instant(options.seconds), lat: options.lat ?? 50.4501, lon: options.lon ?? 30.5234,
    accuracy: options.accuracy ?? 8, velocity: Number(((options.speed ?? 10) * protocol.factor).toFixed(8)),
    altitude: 296, battery: protocol.battery, device_id: protocol.device, source_type: protocol.type, telemetry: null};
}

export async function expectProblem(response, status, code) {
  expect(response.status(), await response.text()).toBe(status);
  expect(response.headers()['content-type']).toContain('application/problem+json');
  expect(await response.json()).toMatchObject({status, code});
}
