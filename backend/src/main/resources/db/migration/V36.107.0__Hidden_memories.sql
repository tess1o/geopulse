-- What a user chose not to see in Memories. Memories themselves are computed from the timeline when asked; only these
-- rules are stored. A rule hides one memory (MEMORY), an inferred event by its place and dates (EVENT), a place, a city
-- or a country (PLACE, CITY, COUNTRY), or every event overlapping a range of local dates (DATES). Keys use only ids
-- that survive a timeline rebuild and local dates; city names can be long, so uniqueness uses a hash of the key.
CREATE TABLE memory_hidden (
    id          BIGSERIAL PRIMARY KEY,
    user_id     UUID         NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind        VARCHAR(16)  NOT NULL,
    subject_key TEXT         NOT NULL,
    label       VARCHAR(500) NOT NULL,
    date_from   DATE,
    date_to     DATE,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_memory_hidden_kind
        CHECK (kind IN ('MEMORY', 'EVENT', 'PLACE', 'CITY', 'COUNTRY', 'DATES')),
    CONSTRAINT chk_memory_hidden_dates CHECK (
        (kind IN ('EVENT', 'DATES') AND date_from IS NOT NULL AND date_to IS NOT NULL AND date_from <= date_to)
        OR (kind NOT IN ('EVENT', 'DATES') AND date_from IS NULL AND date_to IS NULL))
);

CREATE UNIQUE INDEX uq_memory_hidden ON memory_hidden (user_id, kind, md5(subject_key));
