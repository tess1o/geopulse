package org.github.tess1o.geopulse.ai.tools;

import org.github.tess1o.geopulse.search.model.TimelineSearchQuery.PlaceType;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery.WeatherCondition;
import org.github.tess1o.geopulse.streaming.model.shared.TripType;

import java.util.Arrays;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

import static java.util.Map.entry;
import static org.github.tess1o.geopulse.ai.service.AIContextTools.DEFAULT_TIMELINE_SEARCH_LIMIT;
import static org.github.tess1o.geopulse.ai.service.AIContextTools.MAX_TIMELINE_SEARCH_LIMIT;

public final class TimelineSearchToolSpec {
    public static final String NAME = "searchTimeline";
    public static final String DESCRIPTION = "Finds days in the authenticated user's timeline by what happened. "
            + "Search text in place names, visit names, notes and labels. Filter by place, stay duration, trip type, "
            + "trip distance and duration, labels, notes, weather and photos. Resolve place names with searchVisitedPlaces and labels with listTimelineLabels "
            + "first to get IDs. Dates use the user's profile timezone. There is no HIKE type. Use WALK with a minimum distance. "
            + "Use queryTimeline, searchNotes, searchPhotos or getWeather for details.";

    private TimelineSearchToolSpec() {
    }

    public static Map<String, Object> parameters() {
        var place = object("One place filter.", Map.of(
                "type", enumeration("string", "Place type.", Arrays.stream(PlaceType.values()).map(Enum::name).toList()),
                "id", property("integer", "Required for FAVORITE and GEOCODING."),
                "name", property("string", "Exact name required for CITY and COUNTRY."),
                "country", property("string", "Optional country to disambiguate a CITY.")), "type");
        var trip = object("All constraints must match the same trip.", Map.of(
                "types", array("Match any of these trip types. For hikes, use WALK and a minimum distance.",
                        enumeration("string", "Trip type.", Arrays.stream(TripType.values()).map(Enum::name).toList())),
                "minDistanceMeters", property("integer", "Minimum trip distance in meters."),
                "minDurationSeconds", property("integer", "Minimum trip duration in seconds.")));
        var weather = object("Weather recorded that day. Temperature bounds must hold on one sample.", Map.of(
                "conditions", array("Match any of these. RAIN and SNOW: one sample recorded it, within the temperature bounds. "
                                + "SUNNY, PARTLY_CLOUDY, CLOUDY: most of the day's daylight samples had that sky.",
                        enumeration("string", "Weather condition.",
                                Arrays.stream(WeatherCondition.values()).map(Enum::name).toList())),
                "minTempC", property("number", "Minimum temperature in Celsius."),
                "maxTempC", property("number", "Maximum temperature in Celsius.")));
        var photos = object("Requires the user's Immich integration.", Map.of(
                "hasPhotos", property("boolean", "True for days with the user's own photos, false for days without. Do not combine false with text."),
                "text", property("string", "Approximate smart search over the user's Immich photos (1–200 characters).")));
        var query = object("All filters are optional and combine with AND per day. An empty object lists days with timeline data.",
                Map.ofEntries(
                        entry("version", enumeration("integer", "Query version. Defaults to 1.", List.of(1))),
                        entry("fromDate", property("string", "Start date (YYYY-MM-DD), inclusive.")),
                        entry("toDate", property("string", "End date (YYYY-MM-DD), inclusive.")),
                        entry("text", property("string", "Literal case-insensitive substring in places, visits, notes or labels (1–200 characters).")),
                        entry("places", array("Match a stay at any of these places.", place)),
                        entry("stay", object("Stay requirements apply to the same stay as the place filter when both are used.",
                                Map.of("minDurationSeconds", property("integer", "Minimum stay duration in seconds.")))),
                        entry("trip", trip),
                        entry("labelIds", array("Match any of these timeline label IDs.",
                                property("integer", "ID from listTimelineLabels."))),
                        entry("hasNote", property("boolean", "True for days with local notes, false for days without local notes.")),
                        entry("weather", weather),
                        entry("photos", photos)));
        return object(null, Map.of(
                "query", query,
                "cursor", property("string", "Use nextCursor or retryCursor with the same query."),
                "limit", Map.of("type", "integer", "description", "Maximum days to return per call.",
                        "default", DEFAULT_TIMELINE_SEARCH_LIMIT, "minimum", 1, "maximum", MAX_TIMELINE_SEARCH_LIMIT)), "query");
    }

    private static Map<String, Object> object(String description, Map<String, Object> properties, String... required) {
        Map<String, Object> schema = new LinkedHashMap<>();
        schema.put("type", "object");
        if (description != null) {
            schema.put("description", description);
        }
        schema.put("properties", properties);
        schema.put("additionalProperties", false);
        if (required.length > 0) {
            schema.put("required", List.of(required));
        }
        return schema;
    }

    private static Map<String, Object> property(String type, String description) {
        return Map.of("type", type, "description", description);
    }

    private static Map<String, Object> array(String description, Map<String, Object> items) {
        return Map.of("type", "array", "description", description, "items", items);
    }

    private static Map<String, Object> enumeration(String type, String description, List<?> values) {
        return Map.of("type", type, "description", description, "enum", values);
    }
}
