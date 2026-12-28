-- How far the background repair has classified a user's GPS points. Only the repair writes this row.
CREATE TABLE boat_water_evidence_state (
    user_id UUID PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    dataset_version TEXT,
    next_timestamp TIMESTAMPTZ,
    next_point_id BIGINT,
    through_timestamp TIMESTAMPTZ
);

-- GPS ranges written since the repair last looked. Writers only append, so two GPS writes of one user never wait
-- for each other or for the repair. The writing transaction is recorded so it can mark the rows it classified itself
-- with the dataset version it used; only the repair, holding the user's progress row, removes rows.
CREATE TABLE boat_water_evidence_changes (
    id BIGSERIAL PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    from_timestamp TIMESTAMPTZ NOT NULL,
    through_timestamp TIMESTAMPTZ NOT NULL,
    written_by XID8 NOT NULL DEFAULT pg_current_xact_id(),
    classified_version TEXT
);

CREATE INDEX idx_boat_water_evidence_changes_user
    ON boat_water_evidence_changes (user_id, through_timestamp);

-- Without a water dataset nothing is logged, so servers that never use Boat pay nothing. That loses nothing: evidence
-- is only ever saved for an installed dataset, and a dataset that gets installed has a version no progress row has
-- seen yet (its import time is part of it), so the repair goes through every user's whole history once anyway.
-- Mirrors GpsPointEnvironmentService.CURRENT_DATASET_VERSION.
CREATE FUNCTION boat_water_dataset_installed() RETURNS BOOLEAN LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM geo_dataset_metadata
        WHERE dataset_name LIKE 'water_surface_polygons:%' AND feature_count > 0
    );
$$;

CREATE FUNCTION boat_log_inserted_gps_points() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    IF NOT boat_water_dataset_installed() THEN
        RETURN NULL;
    END IF;
    INSERT INTO boat_water_evidence_changes (user_id, from_timestamp, through_timestamp)
    SELECT n.user_id, min(n.timestamp), max(n.timestamp)
    FROM new_points n
    WHERE n.timestamp >= TIMESTAMPTZ '1970-01-01 00:00:00+00'
      AND n.coordinates IS NOT NULL
    GROUP BY n.user_id;
    RETURN NULL;
END;
$$;

CREATE TRIGGER gps_points_boat_evidence_insert
    AFTER INSERT ON gps_points REFERENCING NEW TABLE AS new_points
    FOR EACH STATEMENT EXECUTE FUNCTION boat_log_inserted_gps_points();

-- A moved point loses its evidence in the same transaction, and its range is logged for classification.
CREATE FUNCTION boat_log_updated_gps_points() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    IF boat_water_dataset_installed() THEN
        INSERT INTO boat_water_evidence_changes (user_id, from_timestamp, through_timestamp)
        SELECT n.user_id, min(n.timestamp), max(n.timestamp)
        FROM new_points n JOIN old_points o ON o.id = n.id
        WHERE n.timestamp >= TIMESTAMPTZ '1970-01-01 00:00:00+00'
          AND n.coordinates IS NOT NULL
          AND (n.user_id, n.timestamp, n.coordinates) IS DISTINCT FROM (o.user_id, o.timestamp, o.coordinates)
        GROUP BY n.user_id;
    END IF;

    DELETE FROM gps_point_environment env USING old_points o JOIN new_points n ON n.id = o.id
    WHERE env.gps_point_id = n.id AND n.coordinates IS DISTINCT FROM o.coordinates;
    RETURN NULL;
END;
$$;

CREATE TRIGGER gps_points_boat_evidence_update
    AFTER UPDATE ON gps_points REFERENCING OLD TABLE AS old_points NEW TABLE AS new_points
    FOR EACH STATEMENT EXECUTE FUNCTION boat_log_updated_gps_points();
