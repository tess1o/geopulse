package org.github.tess1o.geopulse.auth.appconnection.model;

/** Formats of RFC 7636 (PKCE, S256). */
final class AppConnectionFormats {
    static final String CHALLENGE = "[A-Za-z0-9_-]{43}";
    static final String VERIFIER = "[A-Za-z0-9._~-]{43,128}";
    static final int CODE_MAX_LENGTH = 64;

    private AppConnectionFormats() {
    }
}
