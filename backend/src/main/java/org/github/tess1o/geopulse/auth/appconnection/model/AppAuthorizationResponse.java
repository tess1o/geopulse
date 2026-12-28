package org.github.tess1o.geopulse.auth.appconnection.model;

import java.time.Instant;

/** A one-time code for the app whose challenge was sent. */
public record AppAuthorizationResponse(String code, Instant expiresAt) {
}
