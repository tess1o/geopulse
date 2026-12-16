package org.github.tess1o.geopulse.geocoding.client;

import io.smallrye.mutiny.Uni;
import jakarta.enterprise.inject.Vetoed;
import org.github.tess1o.geopulse.geocoding.exception.GeocodingException;
import org.github.tess1o.geopulse.geocoding.proxy.GeocodingProxySettings;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;

import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.atomic.AtomicInteger;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

@Tag("unit")
class GeocodingRestClientFactoryTest {

    interface Api {
    }

    static final class TrackedClient implements Api, AutoCloseable {
        final AtomicInteger closes = new AtomicInteger();

        @Override
        public void close() {
            closes.incrementAndGet();
        }
    }

    @Vetoed // not a bean: the inherited @ApplicationScoped would make the factory type ambiguous in Quarkus tests
    static final class RecordingFactory extends GeocodingRestClientFactory {
        final List<TrackedClient> created = new ArrayList<>();
        GeocodingProxySettings proxy = GeocodingProxySettings.DISABLED;
        RuntimeException proxyFailure;

        RecordingFactory() {
            super(null);
        }

        @Override
        protected GeocodingProxySettings currentProxySettings() {
            if (proxyFailure != null) {
                throw proxyFailure;
            }
            return proxy;
        }

        @Override
        protected <C> C create(Class<C> api, GeocodingClientOptions options, GeocodingProxySettings proxy) {
            TrackedClient client = new TrackedClient();
            created.add(client);
            return api.cast(client);
        }
    }

    private static final GeocodingClientOptions OPTIONS = GeocodingClientOptions.runtimeUrl("http://provider.test");

    @Test
    void buildsTheClientOnSubscriptionAndClosesItAfterAnItem() {
        RecordingFactory factory = new RecordingFactory();

        Uni<String> call = factory.withClient(Api.class, OPTIONS, client -> Uni.createFrom().item("ok"));
        assertThat(factory.created).as("nothing is built until the call runs").isEmpty();

        assertThat(call.await().indefinitely()).isEqualTo("ok");
        assertThat(factory.created).singleElement().satisfies(client -> assertThat(client.closes).hasValue(1));
    }

    @Test
    void closesTheClientAfterAFailure() {
        RecordingFactory factory = new RecordingFactory();

        Uni<String> call = factory.withClient(Api.class, OPTIONS,
                client -> Uni.createFrom().failure(new IllegalStateException("provider down")));

        assertThatThrownBy(() -> call.await().indefinitely()).hasMessage("provider down");
        assertThat(factory.created).singleElement().satisfies(client -> assertThat(client.closes).hasValue(1));
    }

    @Test
    void closesTheClientWhenTheCallItselfThrows() {
        RecordingFactory factory = new RecordingFactory();

        Uni<String> call = factory.withClient(Api.class, OPTIONS, client -> {
            throw new IllegalStateException("bad request");
        });

        assertThatThrownBy(() -> call.await().indefinitely()).hasMessage("bad request");
        assertThat(factory.created).singleElement().satisfies(client -> assertThat(client.closes).hasValue(1));
    }

    @Test
    void closesTheClientOnCancellation() {
        RecordingFactory factory = new RecordingFactory();

        factory.withClient(Api.class, OPTIONS, client -> Uni.createFrom().<String>nothing())
                .subscribe().with(item -> { }, failure -> { })
                .cancel();

        assertThat(factory.created).singleElement().satisfies(client -> assertThat(client.closes).hasValue(1));
    }

    @Test
    void everyResubscriptionGetsItsOwnClient() {
        RecordingFactory factory = new RecordingFactory();
        AtomicInteger attempts = new AtomicInteger();

        String result = factory.withClient(Api.class, OPTIONS, client -> attempts.incrementAndGet() < 3
                        ? Uni.createFrom().<String>failure(new IllegalStateException("transient"))
                        : Uni.createFrom().item("ok"))
                .onFailure().retry().atMost(5)
                .await().indefinitely();

        assertThat(result).isEqualTo("ok");
        assertThat(factory.created).hasSize(3).allSatisfy(client -> assertThat(client.closes).hasValue(1));
    }

    @Test
    void invalidProxySettingsFailTheCallWithoutBuildingAClient() {
        RecordingFactory factory = new RecordingFactory();
        factory.proxyFailure = new IllegalArgumentException("Geocoding proxy host is required when the proxy is enabled.");

        Uni<String> call = factory.withClient(Api.class, OPTIONS, client -> Uni.createFrom().item("ok"));

        assertThatThrownBy(() -> call.await().indefinitely())
                .isInstanceOf(GeocodingException.class)
                .hasMessageContaining("host is required");
        assertThat(factory.created).isEmpty();
    }
}
