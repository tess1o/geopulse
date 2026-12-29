package org.github.tess1o.geopulse.shared.service;

import java.time.DateTimeException;
import java.time.Instant;
import java.time.LocalDate;
import java.time.LocalDateTime;
import java.time.OffsetDateTime;
import java.time.ZoneId;
import java.time.ZoneOffset;
import java.time.ZonedDateTime;

/**
 * Utility class for handling timestamp conversions from various types.
 * Particularly useful for Hibernate query results that may return different timestamp types.
 */
public final class TimestampUtils {

    private TimestampUtils() {
        // Utility class
    }

    /**
     * Safely convert various timestamp types to Instant.
     * Handles common cases from Hibernate query results.
     * 
     * @param date Object that might be a timestamp in various formats
     * @return Instant representation or null if conversion fails
     */
    public static Instant getInstantSafe(Object date) {
        if (date == null) return null;
        if (date instanceof Instant) return (Instant) date;
        if (date instanceof java.sql.Timestamp) {
            return ((java.sql.Timestamp) date).toInstant();
        }
        if (date instanceof OffsetDateTime) return ((OffsetDateTime) date).toInstant();
        if (date instanceof ZonedDateTime) return ((ZonedDateTime) date).toInstant();
        if (date instanceof java.util.Date) return ((java.util.Date) date).toInstant();
        if (date instanceof Long) return Instant.ofEpochMilli((Long) date);
        if (date instanceof LocalDateTime) return ((LocalDateTime) date).toInstant(ZoneOffset.UTC);
        if (date instanceof String) {
            try {
                return Instant.parse((String) date);
            } catch (Exception e) {
                // Return null for unparseable strings
                return null;
            }
        }
        return null;
    }

    // A rollback across midnight can revisit the previous date after the next search day has started.
    public static LocalDate localDayByMidnight(Instant instant, ZoneId zone) {
        LocalDate date = instant.atZone(zone).toLocalDate();
        LocalDate next = date.plusDays(1);
        return instant.isBefore(next.atStartOfDay(zone).toInstant()) ? date : next;
    }

    /**
     * Resolve a user's stored timezone, falling back to UTC when it is missing or not a valid zone id.
     */
    public static ZoneId resolveZone(String timezone) {
        if (timezone == null || timezone.isBlank()) {
            return ZoneOffset.UTC;
        }
        try {
            return ZoneId.of(timezone);
        } catch (DateTimeException e) {
            return ZoneOffset.UTC;
        }
    }
}
