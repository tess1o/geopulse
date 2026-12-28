-- Whether the tokens of the last refresh have been used. Until then the client may never have received them (a lost
-- answer), and may repeat the refresh with the old token. Existing sessions keep the strict rule until they refresh.
ALTER TABLE user_sessions ADD COLUMN refresh_confirmed BOOLEAN NOT NULL DEFAULT TRUE;
