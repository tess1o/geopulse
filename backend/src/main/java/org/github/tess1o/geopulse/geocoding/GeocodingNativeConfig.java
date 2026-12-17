package org.github.tess1o.geopulse.geocoding;

import io.quarkus.runtime.annotations.RegisterForReflection;
import org.eclipse.microprofile.faulttolerance.exceptions.CircuitBreakerOpenException;
import org.github.tess1o.geopulse.geocoding.client.GeoapifyRestClient;
import org.github.tess1o.geopulse.geocoding.client.GoogleMapsRestClient;
import org.github.tess1o.geopulse.geocoding.client.MapboxRestClient;
import org.github.tess1o.geopulse.geocoding.client.NominatimRestClient;
import org.github.tess1o.geopulse.geocoding.client.PhotonRestClient;
import org.github.tess1o.geopulse.geocoding.config.GeocodingConfigurationService;
import org.github.tess1o.geopulse.geocoding.dto.*;
import org.github.tess1o.geopulse.geocoding.model.GeonamesCityRecord;
import org.github.tess1o.geopulse.geocoding.model.GeonamesCountryRecord;
import org.github.tess1o.geopulse.geocoding.model.GeonamesNearestCity;
import org.github.tess1o.geopulse.geocoding.model.GeonamesNormalizedLocation;
import org.github.tess1o.geopulse.geocoding.model.NormalizationRuleType;
import org.github.tess1o.geopulse.geocoding.model.ReconciliationJobProgress;
import org.github.tess1o.geopulse.geocoding.model.ReverseGeocodingLocationEntity;
import org.github.tess1o.geopulse.geocoding.model.UserLocationNormalizationRuleEntity;
import org.github.tess1o.geopulse.geocoding.model.common.FormattableGeocodingResult;
import org.github.tess1o.geopulse.geocoding.model.common.GeocodingCandidate;
import org.github.tess1o.geopulse.geocoding.model.common.GeocodingSearchResult;
import org.github.tess1o.geopulse.geocoding.model.common.SimpleFormattableResult;
import org.github.tess1o.geopulse.geocoding.model.geoapify.GeoapifyResponse;
import org.github.tess1o.geopulse.geocoding.model.googlemaps.*;
import org.github.tess1o.geopulse.geocoding.model.mapbox.*;
import org.github.tess1o.geopulse.geocoding.model.nominatim.NominatimAddress;
import org.github.tess1o.geopulse.geocoding.model.nominatim.NominatimResponse;
import org.github.tess1o.geopulse.geocoding.model.photon.PhotonResponse;
import org.github.tess1o.geopulse.geocoding.rest.AdminGeocodingCacheResource;
import org.github.tess1o.geopulse.geocoding.rest.ReverseGeocodingResource;
import org.github.tess1o.geopulse.geocoding.service.ReverseGeocodingManagementService;
import org.github.tess1o.geopulse.geocoding.service.UserLocationNormalizationService;

@RegisterForReflection(targets = {
        ReverseGeocodingLocationEntity.class,
        FormattableGeocodingResult.class,
        SimpleFormattableResult.class,
        GeocodingCandidate.class,
        GeocodingSearchResult.class,
        GoogleMapsAddressComponent.class,
        GoogleMapsGeometry.class,
        GoogleMapsLocation.class,
        GoogleMapsPlusCode.class,
        GoogleMapsResponse.class,
        GoogleMapsResult.class,
        GoogleMapsViewport.class,

        GeoapifyResponse.class,
        GeoapifyResponse.Result.class,
        GeoapifyResponse.Bbox.class,
        GeoapifyResponse.Feature.class,
        GeoapifyResponse.Geometry.class,

        MapboxContext.class,
        MapboxFeature.class,
        MapboxGeometry.class,
        MapboxProperties.class,
        MapboxResponse.class,

        NominatimAddress.class,
        NominatimResponse.class,

        GeocodingConfigurationService.class,
        MapboxRestClient.class,
        GeoapifyRestClient.class,
        GoogleMapsRestClient.class,
        NominatimRestClient.class,
        PhotonRestClient.class,

        PhotonResponse.class,
        PhotonResponse.Feature.class,
        PhotonResponse.Geometry.class,
        PhotonResponse.Properties.class,

        // Health DTOs
        GeocodingHealthResponse.class,
        GeocodingHealthResponse.Status.class,
        GeocodingProviderHealthResponse.class,
        GeocodingProviderHealthResponse.Status.class,

        // Management DTOs
        ReverseGeocodingDTO.class,
        ReverseGeocodingUpdateDTO.class,
        ReverseGeocodingReconcileRequest.class,
        GeocodingCandidateRequest.class,
        GeocodingCandidateSelection.class,
        GeocodingCandidatePreview.class,
        GeocodingCandidatePreview.Candidate.class,
        ReverseGeocodingSummaryDTO.class,
        GeocodingProviderDTO.class,
        CustomGeocodingProviderRequest.class,
        CustomGeocodingProviderResponse.class,
        ReverseGeocodingReconcileResult.class,
        ReverseGeocodingReconcileResult.ReconcileError.class,
        AdminGeocodingCacheResource.CacheCount.class,

        // Management REST and Service
        ReverseGeocodingResource.class,
        ReverseGeocodingManagementService.class,
        ReconciliationJobProgress.class,
        GeonamesCityRecord.class,
        GeonamesCountryRecord.class,
        GeonamesNormalizedLocation.class,
        GeonamesNearestCity.class,

        // Location-local times (geocoding.dto.* is imported above)
        LocationTimezoneDTO.class,
        LocationTimezoneDTO.Status.class,
        LocationTimezoneStatusDTO.class,

        BulkUpdateGeocodingDto.class,
        BulkUpdateGeocodingResult.class,
        DistinctValuesDto.class,
        NormalizationRuleDto.class,
        CreateNormalizationRuleRequest.class,
        UpdateNormalizationRuleRequest.class,
        ApplyNormalizationRulesRequest.class,
        UserLocationNormalizationRuleEntity.class,
        NormalizationRuleType.class,
        UserLocationNormalizationService.class,
        UserLocationNormalizationService.NormalizedLocation.class,
        CircuitBreakerOpenException.class,
})
public class GeocodingNativeConfig {
}
