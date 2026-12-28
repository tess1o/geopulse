-- One-time requests that connect the phone app from the web UI (docs/design/ios-connect-from-web.md).
-- Only hashes are stored: of the code the QR carries, and of the secret the app proves itself with (S256 challenge).
CREATE TABLE app_connection_requests (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    -- The browser session that made the request: only it can allow it, and signing it out ends the request.
    browser_session_id UUID NOT NULL REFERENCES user_sessions(id) ON DELETE CASCADE,
    code_hash VARCHAR(64) NOT NULL UNIQUE,
    code_challenge VARCHAR(43),
    confirmation_number VARCHAR(6),
    status VARCHAR(16) NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL,
    expires_at TIMESTAMP WITH TIME ZONE NOT NULL
);

CREATE INDEX idx_app_connection_requests_user_id ON app_connection_requests(user_id);
CREATE INDEX idx_app_connection_requests_browser_session ON app_connection_requests(browser_session_id);
CREATE INDEX idx_app_connection_requests_expires_at ON app_connection_requests(expires_at);
