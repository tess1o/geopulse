package org.github.tess1o.geopulse.geocoding.client;

import org.github.tess1o.geopulse.geocoding.proxy.GeocodingProxySettings;

/** Hands every geocoding service the same (usually mocked) REST client, with no proxy. */
public class FixedClientFactory extends GeocodingRestClientFactory {

    private final Object client;

    public FixedClientFactory(Object client) {
        super(null);
        this.client = client;
    }

    @Override
    protected GeocodingProxySettings currentProxySettings() {
        return GeocodingProxySettings.DISABLED;
    }

    @Override
    protected <C> C create(Class<C> api, GeocodingClientOptions options, GeocodingProxySettings proxy) {
        return api.cast(client);
    }
}
