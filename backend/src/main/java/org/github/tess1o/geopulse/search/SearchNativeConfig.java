package org.github.tess1o.geopulse.search;

import io.quarkus.runtime.annotations.RegisterForReflection;
import org.github.tess1o.geopulse.search.model.TimelineSearchCapabilities;
import org.github.tess1o.geopulse.search.model.TimelineSearchCursor;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery;
import org.github.tess1o.geopulse.search.model.TimelineSearchRequest;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse;
import org.github.tess1o.geopulse.search.model.TimelineSearchTextMatch;
import org.github.tess1o.geopulse.streaming.model.shared.TripType;

@RegisterForReflection(targets = {
        TimelineSearchQuery.class,
        TimelineSearchQuery.Place.class,
        TimelineSearchQuery.PlaceType.class,
        TimelineSearchQuery.Stay.class,
        TimelineSearchQuery.Trip.class,
        TimelineSearchQuery.Weather.class,
        TimelineSearchQuery.WeatherCondition.class,
        TimelineSearchQuery.Photos.class,
        TripType.class,
        TimelineSearchRequest.class,
        TimelineSearchCapabilities.class,
        TimelineSearchTextMatch.class,
        TimelineSearchCursor.class,
        TimelineSearchResponse.class,
        TimelineSearchResponse.Day.class,
        TimelineSearchResponse.Counts.class,
        TimelineSearchResponse.Evidence.class,
        TimelineSearchResponse.EvidenceKind.class,
        TimelineSearchResponse.SourceStatus.class,
        TimelineSearchResponse.WeatherStatus.class,
        TimelineSearchResponse.PhotoStatus.class,
        TimelineSearchRequestReader.class
})
public class SearchNativeConfig {
}
