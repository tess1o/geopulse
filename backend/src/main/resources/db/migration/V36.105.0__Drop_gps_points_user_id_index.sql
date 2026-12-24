-- Stale statistics during imports can make trip lookups scan the user's entire history through this index.
DROP INDEX IF EXISTS idx_gps_points_user_id;
