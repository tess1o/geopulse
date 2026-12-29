package org.github.tess1o.geopulse.search.model;

import com.fasterxml.jackson.annotation.JsonInclude;
import org.github.tess1o.geopulse.streaming.model.shared.TripType;

import java.util.List;

@JsonInclude(JsonInclude.Include.NON_NULL)
public record TimelineSearchQuery(Integer version, String fromDate, String toDate, String text,
                                  List<Place> places, Stay stay, Trip trip, List<Long> labelIds,
                                  Boolean hasNote, Weather weather, Photos photos) {

    public enum PlaceType {
        FAVORITE, GEOCODING, CITY, COUNTRY
    }

    @JsonInclude(JsonInclude.Include.NON_NULL)
    public record Place(PlaceType type, Long id, String name, String country) {
    }

    @JsonInclude(JsonInclude.Include.NON_NULL)
    public record Stay(Long minDurationSeconds) {
    }

    @JsonInclude(JsonInclude.Include.NON_NULL)
    public record Trip(List<TripType> types, Long minDistanceMeters, Long minDurationSeconds) {
    }

    /**
     * RAIN and SNOW match when one sample records them; SUNNY, PARTLY_CLOUDY and CLOUDY when most of the day's
     * daylight samples have that sky. Listed conditions are alternatives.
     */
    public enum WeatherCondition {
        SUNNY, PARTLY_CLOUDY, CLOUDY, RAIN, SNOW;

        public boolean sky() {
            return this == SUNNY || this == PARTLY_CLOUDY || this == CLOUDY;
        }
    }

    @JsonInclude(JsonInclude.Include.NON_NULL)
    public record Weather(List<WeatherCondition> conditions, Double minTempC, Double maxTempC) {
    }

    @JsonInclude(JsonInclude.Include.NON_NULL)
    public record Photos(Boolean hasPhotos, String text) {
    }
}
