-- The length of a user's longest event bounds how far back the queries for a time range look for events reaching into it.
CREATE INDEX IF NOT EXISTS idx_timeline_stays_user_duration ON timeline_stays (user_id, stay_duration);
CREATE INDEX IF NOT EXISTS idx_timeline_trips_user_duration ON timeline_trips (user_id, trip_duration);
CREATE INDEX IF NOT EXISTS idx_timeline_data_gaps_user_length
    ON timeline_data_gaps (user_id, (EXTRACT(EPOCH FROM (end_time - start_time))));
