package org.github.tess1o.geopulse.shared.http;

/** A configured integration URL that {@link OutboundUrlPolicy} does not allow GeoPulse to contact. */
public class OutboundUrlRejectedException extends IllegalArgumentException {

    public OutboundUrlRejectedException(String message) {
        super(message);
    }

    public OutboundUrlRejectedException(String message, Throwable cause) {
        super(message, cause);
    }
}
