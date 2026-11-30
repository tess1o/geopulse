-- Run before V36.99.0 validates coverage foreign keys; out-of-order migration also covers upgraded installations.
DELETE FROM coverage_cells c
WHERE NOT EXISTS (SELECT 1 FROM users u WHERE u.id = c.user_id);

DELETE FROM coverage_state c
WHERE NOT EXISTS (SELECT 1 FROM users u WHERE u.id = c.user_id);
