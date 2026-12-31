import {TestSetupHelper} from './test-setup-helper.js';

/**
 * Seed data for the Memories specs. Times are UTC; the spec users have the UTC profile timezone.
 *
 * Fixed histories are built around the past edition of Sunday 14 Dec 2025 (14–20 Dec), so those tests do not depend
 * on today's date. Memories finds "home" as the place with the most nights within 90 days, and a journey as stays
 * more than 50 km from it, so a history with a journey needs a home with nights around it (livesAt).
 *
 * The seeded places are all more than 200 km from the GeoNames cities that location-time-display.spec.js inserts
 * while other specs run, so their dates always stay in the profile timezone.
 */
export const EDITION = '2025-12-14';

export const HOME = Object.freeze({name: 'Home', city: 'Kyiv', country: 'Ukraine', latitude: 50.4501, longitude: 30.5234});
export const LISBON_HOTEL = Object.freeze({name: 'Hotel Lisbon', city: 'Lisbon', country: 'Portugal', latitude: 38.7223, longitude: -9.1393});
export const BUCHA_CAFE = Object.freeze({name: 'Pushka Cafe', city: 'Bucha', country: 'Ukraine', latitude: 50.5436, longitude: 30.2125});

const HOUR_MS = 60 * 60 * 1000;
const DAY_MS = 24 * HOUR_MS;

/** `YYYY-MM-DD` moved by whole days. */
export const addDays = (isoDate, days) => new Date(Date.parse(`${isoDate}T00:00:00Z`) + days * DAY_MS).toISOString().slice(0, 10);

/** Today in UTC, as `YYYY-MM-DD`. */
export const todayUtc = () => new Date().toISOString().slice(0, 10);

/** The Sunday on or before a date: the edition it belongs to. */
export const editionOf = (isoDate) => addDays(isoDate, -new Date(`${isoDate}T00:00:00Z`).getUTCDay());

/** The same calendar date `years` earlier. Only for dates that exist then: see isLeapDay. */
export const yearsBefore = (isoDate, years) => `${Number(isoDate.slice(0, 4)) - years}${isoDate.slice(4)}`;

export const isLeapDay = (isoDate) => isoDate.endsWith('-02-29');

export class MemoriesSeeder {
  constructor(dbManager, userId) {
    this.dbManager = dbManager;
    this.userId = userId;
  }

  async favorite(place) {
    return {...place, favoriteId: await TestSetupHelper.createFavoritePoint(this.dbManager, this.userId, place)};
  }

  /** A geocoded place the user made their own, one row for all its stays. */
  async geocoded(place) {
    const geocodingId = await TestSetupHelper.createGeocodingResult(this.dbManager, this.userId, {
      coords: `POINT(${place.longitude} ${place.latitude})`, displayName: place.name, city: place.city, country: place.country,
      nameEdited: true
    });
    return {...place, geocodingId};
  }

  /** @param {Array<{start: string, hours: number}>} visits */
  async stays(place, visits) {
    await this.dbManager.client.query(`
      INSERT INTO timeline_stays (user_id, favorite_id, geocoding_id, timestamp, stay_duration, location, location_name,
                                  location_source, created_at, last_updated)
      SELECT $1, $2, $3, visit.start, visit.seconds, ST_SetSRID(ST_MakePoint($4, $5), 4326), $6, $7, NOW(), NOW()
      FROM unnest($8::timestamptz[], $9::bigint[]) AS visit(start, seconds)
    `, [this.userId, place.favoriteId ?? null, place.geocodingId ?? null, place.longitude, place.latitude, place.name,
      place.favoriteId ? 'FAVORITE' : 'GEOCODING', visits.map(visit => visit.start), visits.map(visit => visit.hours * 3600)]);
  }

  /** Evenings and nights (19:00 to 08:00) at a place on every day of [from, to], both inclusive. */
  async nights(place, from, to, {except = () => false} = {}) {
    const visits = [];
    for (let day = from; day <= to; day = addDays(day, 1)) {
      if (!except(day)) visits.push({start: `${day}T19:00:00Z`, hours: 13});
    }
    await this.stays(place, visits);
  }

  async trip({start, hours = 3, from, to, km, mode}) {
    await this.dbManager.client.query(`
      INSERT INTO timeline_trips (user_id, timestamp, trip_duration, start_point, end_point, distance_meters,
                                  movement_type, created_at, last_updated)
      VALUES ($1, $2, $3, ST_SetSRID(ST_MakePoint($4, $5), 4326), ST_SetSRID(ST_MakePoint($6, $7), 4326), $8, $9,
              NOW(), NOW())
    `, [this.userId, start, hours * 3600, from.longitude, from.latitude, to.longitude, to.latitude, km * 1000, mode]);
  }

  /** A note without a place, or at `at` when given. */
  async note(text, eventTime, at = null) {
    const result = await this.dbManager.client.query(`
      INSERT INTO timeline_notes (user_id, title, content_markdown, snippet, event_time, location, location_source,
                                  anchor_type, created_at, updated_at)
      VALUES ($1, $2::text, $2::text, $2::text, $3,
              CASE WHEN $4::float8 IS NULL THEN NULL ELSE ST_SetSRID(ST_MakePoint($4::float8, $5::float8), 4326) END, $6,
              'TIMESTAMP', NOW(), NOW())
      RETURNING id
    `, [this.userId, text, eventTime, at?.longitude ?? null, at?.latitude ?? null, at ? 'EXPLICIT' : 'NONE']);
    return Number(result.rows[0].id);
  }

  async label(name, startTime, endTime) {
    return TestSetupHelper.createTimelineLabel(this.dbManager, this.userId, {name, startTime, endTime});
  }

  async namedTrip(name, startTime, endTime, status = 'COMPLETED') {
    return TestSetupHelper.createTrip(this.dbManager, this.userId, {name, startTime, endTime, status});
  }

  /** Winter nights at home around the tested week of each year. */
  async homeInDecember(years, {home = null, except} = {}) {
    const place = home ?? await this.favorite(HOME);
    for (const year of years) {
      await this.nights(place, `${year}-11-15`, `${year + 1}-01-15`, {except});
    }
    return place;
  }

  /** Four nights in Lisbon, 15–19 Dec of a year, flying there and back from home. */
  async lisbonJourney(year = 2022, {hotel = null, home = HOME} = {}) {
    const place = hotel ?? await this.geocoded(LISBON_HOTEL);
    await this.nights(place, `${year}-12-15`, `${year}-12-18`);
    await this.trip({start: `${year}-12-15T09:00:00Z`, from: home, to: place, km: 3500, mode: 'FLIGHT'});
    await this.trip({start: `${year}-12-19T09:00:00Z`, from: place, to: home, km: 3500, mode: 'FLIGHT'});
    return place;
  }

  /** Home around December 2022 with the Lisbon journey in the tested week. */
  async homeAndLisbon() {
    const home = await this.homeInDecember([2022], {except: day => day >= '2022-12-15' && day <= '2022-12-18'});
    return {home, hotel: await this.lisbonJourney(2022, {home})};
  }

  async hiddenRules() {
    const result = await this.dbManager.client.query(`
      SELECT kind, subject_key, label, date_from::text, date_to::text FROM memory_hidden WHERE user_id = $1 ORDER BY id
    `, [this.userId]);
    return result.rows;
  }

  /** The notification MemoriesNotificationService publishes on Sunday: generic English text, counts in the metadata. */
  async readyNotification({editionDate, count}) {
    const result = await this.dbManager.client.query(`
      INSERT INTO user_notifications (owner_user_id, source, type, title, message, occurred_at, delivery_status,
                                      metadata, dedupe_key, created_at)
      VALUES ($1, 'MEMORIES', 'MEMORIES_READY', $2, 'Open GeoPulse to see them.', NOW(), 'SKIPPED', $3::jsonb, $4, NOW())
      RETURNING id
    `, [this.userId, count === 1 ? 'You have 1 memory this week' : `You have ${count} memories this week`,
      JSON.stringify({editionDate, count, targetRoute: `/app/memories?edition=${editionDate}`}),
      `memories:${this.userId}:${editionDate}`]);
    return Number(result.rows[0].id);
  }

  async setLanguage(language) {
    await this.dbManager.client.query(
      "UPDATE users SET ui_preferences = ui_preferences || jsonb_build_object('language', $2::text) WHERE id = $1",
      [this.userId, language]);
  }
}
