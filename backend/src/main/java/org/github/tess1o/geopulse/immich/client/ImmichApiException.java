package org.github.tess1o.geopulse.immich.client;

/** A non-200 response from an Immich server. Only the status is kept: the body is never shown to the user. */
public class ImmichApiException extends RuntimeException {

    private final int statusCode;

    public ImmichApiException(int statusCode) {
        super("Immich API error: " + statusCode);
        this.statusCode = statusCode;
    }

    public int statusCode() {
        return statusCode;
    }
}
