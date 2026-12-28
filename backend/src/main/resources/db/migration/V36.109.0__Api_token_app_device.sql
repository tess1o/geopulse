-- The install of the GeoPulse iPhone app that uploads with this token (its X-Device-Id). Lets the web UI show that a phone
-- is connected whatever its token is called. Tokens in use get it with the phone's next request.
ALTER TABLE user_api_tokens ADD COLUMN app_device_id VARCHAR(64);
