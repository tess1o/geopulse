import {TestSetupHelper} from './test-setup-helper.js';

/** Seed data for the day search specs. Times are UTC; the spec users have the UTC profile timezone. */

export async function insertNote(dbManager, userId, {title, content = title, eventTime}) {
  const result = await dbManager.client.query(`
    INSERT INTO timeline_notes (user_id, title, content_markdown, snippet, event_time, location_source, anchor_type,
                                created_at, updated_at)
    VALUES ($1, $2, $3, $4, $5, 'NONE', 'TIMESTAMP', NOW(), NOW())
    RETURNING id
  `, [userId, title, content, content, eventTime]);
  return result.rows[0].id;
}

/** A one-hour stay at a geocoded place in the given city, starting at `start` (ISO instant). */
export async function insertCityStay(dbManager, userId, {city, country, locationName, start, latitude, longitude}) {
  const coords = `POINT(${longitude} ${latitude})`;
  const geocodingId = await TestSetupHelper.createGeocodingResult(dbManager, userId, {
    coords, displayName: locationName, city, country
  });
  const result = await dbManager.client.query(`
    INSERT INTO timeline_stays (user_id, geocoding_id, timestamp, stay_duration, location, location_name,
                                location_source, created_at, last_updated)
    VALUES ($1, $2, $3, 3600, ST_GeomFromText($4, 4326), $5, 'GEOCODING', NOW(), NOW())
    RETURNING id
  `, [userId, geocodingId, start, coords, locationName]);
  return result.rows[0].id;
}
