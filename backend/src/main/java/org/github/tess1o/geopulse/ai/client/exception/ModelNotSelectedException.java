package org.github.tess1o.geopulse.ai.client.exception;

/**
 * The provider rejected a request sent without a model. Settings may have no model because servers that serve a
 * single model ignore the field, so this is only raised once the provider has refused.
 */
public class ModelNotSelectedException extends RuntimeException {

    public ModelNotSelectedException(String message, Throwable cause) {
        super(message, cause);
    }
}
