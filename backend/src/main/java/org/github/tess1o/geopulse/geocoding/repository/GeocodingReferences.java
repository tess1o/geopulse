package org.github.tess1o.geopulse.geocoding.repository;

import java.util.List;
import java.util.stream.Collectors;

/**
 * Every place timeline data points at a {@code reverse_geocoding_location} row. A shared row (user_id NULL) is kept by
 * the cache purge while anything references it, and is visible to a user only while their own data references it, so
 * a new reference added here is protected and shown by both at once.
 */
public final class GeocodingReferences {
    private record Reference(String table, String column, String jsonKey) {
        String matches(String alias, String id) {
            return jsonKey == null
                    ? alias + "." + column + " = " + id
                    : alias + "." + column + " ->> '" + jsonKey + "' = CAST(" + id + " AS text)";
        }
    }

    private static final List<Reference> REFERENCES = List.of(
            new Reference("timeline_stays", "geocoding_id", null),
            new Reference("timeline_edits", "place_geocoding_id", null),
            new Reference("timeline_edits", "payload", "geocodingId"),
            new Reference("timeline_edits", "payload", "startGeocodingId"),
            new Reference("timeline_edits", "payload", "endGeocodingId"),
            new Reference("timeline_edits", "payload", "rightGeocodingId"),
            new Reference("timeline_edits", "before_values", "geocodingId"));

    private GeocodingReferences() {
    }

    /** SQL condition: no stay or correction of any user points at the row whose id is {@code id}. */
    public static String unreferenced(String id) {
        return REFERENCES.stream()
                .map(reference -> "NOT EXISTS (SELECT 1 FROM " + reference.table() + " r WHERE "
                        + reference.matches("r", id) + ")")
                .collect(Collectors.joining(" AND ", "(", ")"));
    }

    /** SQL condition: a stay or correction of the user {@code :userId} points at the row whose id is {@code id}. */
    public static String referencedByUser(String id) {
        return REFERENCES.stream()
                .map(reference -> "EXISTS (SELECT 1 FROM " + reference.table() + " r WHERE r.user_id = :userId AND "
                        + reference.matches("r", id) + ")")
                .collect(Collectors.joining(" OR ", "(", ")"));
    }
}
