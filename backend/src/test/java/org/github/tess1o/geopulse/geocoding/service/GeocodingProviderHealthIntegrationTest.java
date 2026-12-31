package org.github.tess1o.geopulse.geocoding.service;

import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.junit.jupiter.api.Test;
import io.quarkus.test.junit.QuarkusMock;
import io.smallrye.mutiny.Uni;
import org.github.tess1o.geopulse.geocoding.dto.GeocodingProviderHealthResponse;
import org.github.tess1o.geopulse.geocoding.exception.GeocodingException;
import org.github.tess1o.geopulse.geocoding.service.external.NominatimGeocodingService;
import org.github.tess1o.geopulse.shared.geo.GeoUtils;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.when;

/** The dashboard of the administrators shows what the last requests to a provider have told. */
@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class GeocodingProviderHealthIntegrationTest {

    @Inject GeocodingProviderFactory providers;
    @Inject ReverseGeocodingManagementService management;

    @Test
    void aBuiltInProviderThatFailsIsShownAsFailing() {
        NominatimGeocodingService nominatim = mock(NominatimGeocodingService.class);
        when(nominatim.isEnabled()).thenReturn(true);
        when(nominatim.reverseGeocode(any())).thenReturn(Uni.createFrom().failure(new GeocodingException("down")));
        QuarkusMock.installMockForType(nominatim, NominatimGeocodingService.class);

        // As it is named in the settings, and without a fallback, which would ask a real server
        assertThatThrownBy(() -> providers.reconcileWithProvider("nominatim", GeoUtils.createPoint(30.0, 50.0)).await().indefinitely());

        assertThat(management.getProviderHealth().providers())
                .filteredOn(provider -> provider.name().equalsIgnoreCase("nominatim"))
                .singleElement().satisfies(provider -> assertThat(provider.status())
                        .isNotIn(GeocodingProviderHealthResponse.Status.UNKNOWN, GeocodingProviderHealthResponse.Status.HEALTHY));
    }
}
