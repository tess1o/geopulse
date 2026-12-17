package org.github.tess1o.geopulse.ai.client.exception;

import lombok.Getter;

/**
 * The provider says the configured model does not exist or the API key cannot use it, typically because the model
 * was retired.
 */
@Getter
public class ModelUnavailableException extends RuntimeException {

    private final String model;

    public ModelUnavailableException(String model, String message, Throwable cause) {
        super(message, cause);
        this.model = model;
    }
}
