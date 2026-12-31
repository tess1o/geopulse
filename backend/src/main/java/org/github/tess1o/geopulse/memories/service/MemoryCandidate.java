package org.github.tess1o.geopulse.memories.service;

import org.github.tess1o.geopulse.memories.model.dto.MemoryVisitDto;

import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.time.Instant;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * One possible memory before clustering: an event inferred from stays, a note, a named trip or label, a first
 * recorded visit, or a place to rediscover. Built in steps, so its fields are filled as the facts become known.
 */
final class MemoryCandidate {

    /** How the geocoding formatter writes a named place: "Name (road number)". */
    private static final Pattern NAME_WITH_ADDRESS = Pattern.compile("^(.+?) \\(([^()]+)\\)$");

    enum Kind {
        NAMED_TRIP, LABEL, JOURNEY, CITY_VISIT, LONG_TRIP, NOTE, FIRST_COUNTRY, FIRST_CITY, REDISCOVER, WEEK;

        /** Inferred from the timeline, with no id of its own that survives a rebuild. */
        boolean inferred() {
            return this == JOURNEY || this == CITY_VISIT || this == LONG_TRIP;
        }

        boolean userAuthored() {
            return this == NAMED_TRIP || this == LABEL || this == NOTE;
        }
    }

    final Kind kind;
    final long id;
    final Instant start;
    /** Exclusive; equal to {@link #start} for a moment such as a note. */
    final Instant end;
    String headline;
    /** The address of a provider's "Name (address)" headline, shown under the name. */
    String addressLine;

    /** Where the user was when it started, for its local dates; null when unknown. */
    Double anchorLatitude;
    Double anchorLongitude;
    ZoneId zone;
    boolean zoneFallback;
    LocalDate localStart;
    LocalDate localEnd;

    /** Whether it matched the edition by itself; one that did not can only enrich another. */
    boolean qualifies;
    int yearsAgo;
    boolean startsInWeek;

    /** MEMORY hide subject, for those with an id of their own. */
    String memoryKey;
    /** EVENT hide target of an inferred event: its city, else its place. */
    String eventTarget;
    /** PLACE, CITY and COUNTRY hide subjects, with their labels. */
    final Map<String, String> locations = new LinkedHashMap<>();
    String placeKey;
    String placeLabel;
    String city;
    String country;

    /** Straight-line distance from the home at the time, where it is known. */
    Long distanceFromHomeMeters;
    /** A few named places of the event, by time spent there. */
    List<String> places = List.of();
    /** Whether time not spent at routine places reaches a story of its own. */
    long notRoutineSeconds;
    Integer nights;
    boolean nightsAtLeast;
    long distanceMeters;
    String movementType;
    long durationSeconds;
    Integer visitDays;
    LocalDate firstVisit;
    LocalDate lastVisit;
    Instant focusTime;
    Long labelId;
    String noteTitle;
    String noteSnippet;
    /** WEEK: how many places other than home were visited, and the longest visit that was not routine. */
    Integer placeCount;
    MemoryVisitDto longestVisit;
    String placeType;
    Long placeId;
    /** Rank among journeys and other events: nights, then distance or duration. */
    long weight;
    long secondaryWeight;

    MemoryCandidate(Kind kind, long id, Instant start, Instant end) {
        this.kind = kind;
        this.id = id;
        this.start = start;
        this.end = end.isBefore(start) ? start : end;
    }

    boolean contains(Instant instant) {
        return !instant.isBefore(start) && (instant.isBefore(end) || instant.equals(start));
    }

    boolean overlaps(Instant otherStart, Instant otherEnd) {
        return start.isBefore(otherEnd.equals(otherStart) ? otherEnd.plusNanos(1) : otherEnd)
                && otherStart.isBefore(end.equals(start) ? end.plusNanos(1) : end);
    }

    /** The last instant covered: an interval ending at midnight does not cover the next day. */
    Instant lastInstant() {
        return end.isAfter(start) ? end.minusNanos(1) : start;
    }

    void setLocation(String placeKey, String placeLabel, String city, String country) {
        this.placeKey = placeKey;
        this.placeLabel = placeLabel;
        this.city = city;
        this.country = country;
        if (placeKey != null) {
            locations.put(placeKey, placeLabel);
        }
        if (city != null && country != null) {
            locations.put(cityKey(country, city), city);
        }
        if (country != null) {
            locations.put(countryKey(country), country);
        }
    }

    Set<String> locationKeys() {
        return new LinkedHashSet<>(locations.keySet());
    }

    /**
     * A name and its address, split from a provider's "Name (address)" form when {@code personal} is false; a name
     * the user chose is kept whole. Returns {name, address-or-null}.
     */
    static String[] splitName(String name, boolean personal) {
        if (name == null || personal) {
            return new String[]{name, null};
        }
        Matcher matcher = NAME_WITH_ADDRESS.matcher(name);
        return matcher.matches() ? new String[]{matcher.group(1).trim(), matcher.group(2).trim()} : new String[]{name, null};
    }

    /** Whether a provider's name holds a place name rather than only an address. */
    static boolean namesAPlace(String name, boolean personal) {
        return name != null && !name.isBlank() && (personal || NAME_WITH_ADDRESS.matcher(name).matches());
    }

    static String cityKey(String country, String city) {
        return "city:" + encode(country) + ":" + encode(city);
    }

    static String countryKey(String country) {
        return "country:" + encode(country);
    }

    static String encode(String component) {
        return URLEncoder.encode(component, StandardCharsets.UTF_8);
    }
}
