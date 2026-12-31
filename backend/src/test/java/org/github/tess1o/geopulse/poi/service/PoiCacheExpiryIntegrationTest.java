package org.github.tess1o.geopulse.poi.service;

import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import io.quarkus.test.junit.QuarkusMock;
import io.smallrye.mutiny.Uni;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.poi.model.PoiCandidate;
import org.github.tess1o.geopulse.poi.model.entity.PoiImageCacheEntity;
import org.github.tess1o.geopulse.poi.repository.PoiImageCacheRepository;
import org.github.tess1o.geopulse.poi.client.wikidata.WikidataPoiClient;
import io.quarkus.narayana.jta.QuarkusTransaction;

import java.time.Instant;
import java.util.List;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.ArgumentMatchers.anyDouble;
import static org.mockito.ArgumentMatchers.anyInt;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.when;

/** What the sights feature has cached must be replaced once it has expired. */
@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class PoiCacheExpiryIntegrationTest {

    @Inject PoiDiscoveryService discovery;
    @Inject EntityManager em;
    @Inject PoiImageCacheRepository images;

    private double latitude;

    @BeforeEach
    void setUp() {
        latitude = 10 + Math.random() * 50; // an area of its own for each run
        WikidataPoiClient wikidata = mock(WikidataPoiClient.class);
        when(wikidata.providerName()).thenReturn("wikidata");
        when(wikidata.searchBox(anyDouble(), anyDouble(), anyDouble(), anyDouble(), anyInt())).thenAnswer(call ->
                Uni.createFrom().item(List.of(new PoiCandidate("Q" + latitude, "Castle", null, latitude, 20, null))));
        QuarkusMock.installMockForType(wikidata, WikidataPoiClient.class);
    }

    @Test
    void anAreaCanBeSearchedAgainAfterItsCacheHasExpired() {
        assertThat(discovery.search(latitude, 20, 1000, 5).cached()).isFalse();
        assertThat(discovery.search(latitude, 20, 1000, 5).cached()).isTrue();
        QuarkusTransaction.requiringNew().run(() ->
                em.createNativeQuery("UPDATE poi_area_query SET expires_at = now() - interval '1 day'").executeUpdate());

        assertThat(discovery.search(latitude, 20, 1000, 5).cached()).isFalse();
        assertThat(discovery.search(latitude, 20, 1000, 5).cached()).isTrue();
    }

    @Test
    void anImageThatHasExpiredIsReplaced() {
        String key = "Castle " + latitude + ".jpg@320";
        for (String content : List.of("old", "new")) {
            QuarkusTransaction.requiringNew().run(() -> images.save(PoiImageCacheEntity.builder().imageKey(key).fileName("Castle.jpg")
                    .remoteUrl("https://upload.wikimedia.org/castle").contentType("image/jpeg").contentLength(3L).imageBytes(content.getBytes())
                    .licenseName("CC0").fetchedAt(Instant.now()).expiresAt(Instant.now()).build()));
        }
        assertThat(QuarkusTransaction.requiringNew().call(() -> images.findByImageKey(key)).orElseThrow().getImageBytes()).isEqualTo("new".getBytes());
    }
}
