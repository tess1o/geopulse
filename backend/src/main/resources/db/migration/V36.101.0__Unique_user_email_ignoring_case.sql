-- An email identifies one account whatever its letter case. Registration used to compare emails exactly,
-- while the configured admin email (GEOPULSE_ADMIN_EMAIL) matched without case, so a case variant of the
-- admin email registered as a second admin.
--
-- Accounts that already differ only in case cannot be merged here: the index is skipped for such a database,
-- and the application keeps rejecting new case variants on its own.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM users GROUP BY LOWER(email) HAVING COUNT(*) > 1) THEN
        RAISE WARNING 'Some user accounts have emails that differ only in letter case. '
            'Skipping the unique index on LOWER(users.email). '
            'List them with: SELECT id, email, role, created_at FROM users WHERE LOWER(email) IN '
            '(SELECT LOWER(email) FROM users GROUP BY 1 HAVING COUNT(*) > 1) ORDER BY LOWER(email), created_at;';
    ELSE
        CREATE UNIQUE INDEX uq_users_email_lower ON users (LOWER(email));
    END IF;
END $$;
