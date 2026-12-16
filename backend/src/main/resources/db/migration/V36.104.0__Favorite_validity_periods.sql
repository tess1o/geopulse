-- A favorite can apply for a period only, so a place that changed (a shop replaced by another at the same address)
-- keeps its old name for past visits. The period is half-open, [valid_from, valid_until); NULL means unbounded, so
-- every existing favorite keeps applying at all times. Stays pick the favorite valid when they start.
ALTER TABLE favorite_locations ADD COLUMN IF NOT EXISTS valid_from TIMESTAMPTZ;
ALTER TABLE favorite_locations ADD COLUMN IF NOT EXISTS valid_until TIMESTAMPTZ;
ALTER TABLE favorite_locations ADD CONSTRAINT chk_favorite_locations_validity
    CHECK (valid_from IS NULL OR valid_until IS NULL OR valid_from < valid_until);

-- The versions of one place over time form its history: each favorite row is one version. A history's periods never
-- overlap; gaps are allowed. Its revision changes with every edit of the history, so a stale edit is refused.
-- Histories group versions for display and editing only: stays still belong to a version, never to a history.
CREATE TABLE favorite_history
(
    id         UUID PRIMARY KEY,
    user_id    UUID        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    revision   BIGINT      NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT uq_favorite_history_owner UNIQUE (id, user_id)
);

CREATE INDEX idx_favorite_history_owner ON favorite_history (user_id);

ALTER TABLE favorite_locations ADD COLUMN IF NOT EXISTS history_id UUID;

-- Every existing favorite is a history of its own
UPDATE favorite_locations SET history_id = gen_random_uuid() WHERE history_id IS NULL;
INSERT INTO favorite_history (id, user_id) SELECT history_id, user_id FROM favorite_locations;

-- A favorite saved without a history (an import, an older writer) starts one of its own
CREATE OR REPLACE FUNCTION favorite_locations_assign_history() RETURNS trigger AS
$$
BEGIN
    IF NEW.history_id IS NULL THEN
        NEW.history_id := gen_random_uuid();
        INSERT INTO favorite_history (id, user_id) VALUES (NEW.history_id, NEW.user_id);
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_favorite_locations_assign_history
    BEFORE INSERT ON favorite_locations
    FOR EACH ROW EXECUTE FUNCTION favorite_locations_assign_history();

-- A history whose last version was deleted or moved to another history goes with it
CREATE OR REPLACE FUNCTION favorite_locations_drop_empty_history() RETURNS trigger AS
$$
BEGIN
    IF (TG_OP = 'DELETE' OR NEW.history_id IS DISTINCT FROM OLD.history_id)
        AND NOT EXISTS (SELECT 1 FROM favorite_locations WHERE history_id = OLD.history_id) THEN
        DELETE FROM favorite_history WHERE id = OLD.history_id;
    END IF;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_favorite_locations_drop_empty_history
    AFTER DELETE OR UPDATE OF history_id ON favorite_locations
    FOR EACH ROW EXECUTE FUNCTION favorite_locations_drop_empty_history();

ALTER TABLE favorite_locations ALTER COLUMN history_id SET NOT NULL;
-- Same owner as the history
ALTER TABLE favorite_locations ADD CONSTRAINT fk_favorite_locations_history
    FOREIGN KEY (history_id, user_id) REFERENCES favorite_history (id, user_id);
-- Periods of one history never overlap. Checked at commit: moving the date between two versions passes through an
-- overlap before both are saved.
ALTER TABLE favorite_locations ADD CONSTRAINT excl_favorite_locations_history_periods
    EXCLUDE USING gist (history_id WITH =, tstzrange(valid_from, valid_until, '[)') WITH &&)
    DEFERRABLE INITIALLY DEFERRED;
CREATE INDEX IF NOT EXISTS idx_favorite_locations_history ON favorite_locations (history_id, valid_from);

-- A renamed favorite whose stays still carry its old name: a rename made while the timeline is being generated is
-- written to the stays once generation is done. Rarely set, so its index holds only the pending ones.
ALTER TABLE favorite_locations ADD COLUMN IF NOT EXISTS name_refresh_pending BOOLEAN NOT NULL DEFAULT false;
CREATE INDEX IF NOT EXISTS idx_favorite_locations_name_refresh ON favorite_locations (user_id)
    WHERE name_refresh_pending;
