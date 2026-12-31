package org.github.tess1o.geopulse.streaming.repository;

/**
 * HQL conditions for the events of a time range, including the ones already under way when it starts.
 * <p>
 * {@code timestamp < start and timestamp + duration > start} alone makes PostgreSQL read the user's whole history up to
 * the range. Looking only at the latest event before the range would be cheap, but events can overlap (a restored
 * snapshot next to an existing timeline) and a zero-duration trip can lie inside another event. No event reaches into
 * the range from further back than the user's longest one lasts, so that is where these conditions start; an index on
 * the length finds it with one lookup.
 */
final class TimelineOverlap {

    private TimelineOverlap() {
    }

    /** Stays {@code s} starting in the range, both ends included, or before it and ending after its start. */
    static String stays(String user, String start, String end) {
        return "(s.timestamp >= " + earliestStay(user, start) + " and s.timestamp <= " + end
                + " and (s.timestamp >= " + start
                + " or timestampadd(second, s.stayDuration, s.timestamp) > " + start + "))";
    }

    /** Trips {@code t} starting in the range, both ends included, or before it and ending after its start. */
    static String trips(String user, String start, String end) {
        return "(t.timestamp >= " + earliestTrip(user, start) + " and t.timestamp <= " + end
                + " and (t.timestamp >= " + start
                + " or timestampadd(second, t.tripDuration, t.timestamp) > " + start + "))";
    }

    /** Data gaps {@code g} sharing any instant with the range, both ends included. */
    static String gaps(String user, String start, String end) {
        // The length of the gap itself: an imported duration_seconds may disagree with the gap's end
        return "(g.startTime >= timestampadd(second, -(select coalesce(max((longest.endTime - longest.startTime) by second), 0)"
                + " from TimelineDataGapEntity longest where longest.user.id = " + user + "), " + start + ")"
                + " and g.startTime <= " + end + " and g.endTime >= " + start + ")";
    }

    /** No stay starting earlier than this lasts until {@code start}. */
    static String earliestStay(String user, String start) {
        return "timestampadd(second, -(select coalesce(max(longest.stayDuration), 0) from TimelineStayEntity longest"
                + " where longest.user.id = " + user + "), " + start + ")";
    }

    /** No trip starting earlier than this lasts until {@code start}. */
    static String earliestTrip(String user, String start) {
        return "timestampadd(second, -(select coalesce(max(longest.tripDuration), 0) from TimelineTripEntity longest"
                + " where longest.user.id = " + user + "), " + start + ")";
    }
}
