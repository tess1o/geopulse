package org.github.tess1o.geopulse.geocoding.client;

import io.quarkus.proxy.ProxyType;
import io.quarkus.rest.client.reactive.QuarkusRestClientBuilder;
import io.quarkus.runtime.StartupEvent;
import io.smallrye.mutiny.Uni;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.enterprise.event.Observes;
import jakarta.inject.Inject;
import lombok.extern.slf4j.Slf4j;
import org.github.tess1o.geopulse.geocoding.config.GeocodingConfigurationService;
import org.github.tess1o.geopulse.geocoding.exception.GeocodingException;
import org.github.tess1o.geopulse.geocoding.proxy.GeocodingProxySettings;

import java.net.URI;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.function.Function;

/**
 * The only place geocoding provider REST clients are built, so the geocoding SOCKS5 proxy (issue #713)
 * applies to every provider call.
 *
 * <p>Each call gets its own client, built when the returned {@link Uni} is subscribed and closed when it
 * terminates (item, failure or cancellation). Runtime changes to provider URLs, headers or the proxy apply
 * to the next call, and a {@code @Retry} resubscription gets a fresh client instead of a closed one.
 *
 * <p>The proxy is set with an explicit address and type on the builder. Quarkus's named proxy configurations
 * ({@code quarkus.proxy.*}) cannot be used here: the REST client only accepts HTTP proxies from them.
 *
 * <p>SOCKS4 is not offered because it cannot work with the Netty/Vert.x versions Quarkus ships: Netty's
 * {@code ProxyHandler} fires its connection event before removing the SOCKS4 decoder, Vert.x strips every
 * handler from the pipeline on that event, and {@code Socks4ProxyHandler.removeDecoder} (unlike the SOCKS5
 * handler) does not tolerate the decoder being gone, so Netty closes the connection right after the request
 * is written.
 */
@ApplicationScoped
@Slf4j
public class GeocodingRestClientFactory {

    private final GeocodingConfigurationService configService;

    @Inject
    public GeocodingRestClientFactory(GeocodingConfigurationService configService) {
        this.configService = configService;
    }

    void logProxyOnStartup(@Observes StartupEvent event) {
        try {
            GeocodingProxySettings proxy = currentProxySettings();
            if (proxy.enabled()) {
                log.info("Geocoding provider requests go through proxy: {}", proxy);
            }
        } catch (IllegalArgumentException e) {
            log.error("Geocoding proxy is enabled but its settings are invalid; geocoding requests will fail until "
                    + "this is fixed: {}", e.getMessage());
        }
    }

    public <C, T> Uni<T> withClient(Class<C> api, GeocodingClientOptions options, Function<C, Uni<T>> call) {
        GeocodingProxySettings proxy;
        try {
            // Read before subscription: settings may hit the database, which must not happen on an I/O thread.
            proxy = currentProxySettings();
        } catch (IllegalArgumentException e) {
            return Uni.createFrom().failure(new GeocodingException("Geocoding proxy settings are invalid: " + e.getMessage(), e));
        }
        return Uni.createFrom().deferred(() -> {
            C client = create(api, options, proxy);
            // A failure can be followed by a cancellation (e.g. from a retry), so close at most once.
            AtomicBoolean closed = new AtomicBoolean();
            Runnable closeOnce = () -> {
                if (closed.compareAndSet(false, true)) {
                    close(client);
                }
            };
            Uni<T> request;
            try {
                request = call.apply(client);
            } catch (RuntimeException e) {
                closeOnce.run();
                throw e;
            }
            return request.onTermination().invoke(closeOnce);
        });
    }

    protected GeocodingProxySettings currentProxySettings() {
        return configService.getProxySettings();
    }

    protected <C> C create(Class<C> api, GeocodingClientOptions options, GeocodingProxySettings proxy) {
        URI baseUri = URI.create(options.baseUrl());
        QuarkusRestClientBuilder builder = QuarkusRestClientBuilder.newBuilder()
                .baseUri(baseUri)
                .connectTimeout(options.connectTimeout().toMillis(), TimeUnit.MILLISECONDS)
                .readTimeout(options.readTimeout().toMillis(), TimeUnit.MILLISECONDS);
        options.properties().forEach(builder::property);
        options.providers().forEach(builder::register);

        if (proxy.appliesTo(baseUri.getHost())) {
            builder.proxyAddress(proxy.host(), proxy.port())
                    .proxyType(ProxyType.SOCKS5);
            if (proxy.username() != null) {
                builder.proxyUser(proxy.username())
                        .proxyPassword(proxy.password());
            }
        }
        return builder.build(api);
    }

    private void close(Object client) {
        if (client instanceof AutoCloseable closeable) { // NOPMD - quiet-close helper: closing is the whole point
            try {
                closeable.close();
            } catch (Exception e) {
                log.debug("Failed to close geocoding REST client: {}", e.getMessage());
            }
        }
    }
}
