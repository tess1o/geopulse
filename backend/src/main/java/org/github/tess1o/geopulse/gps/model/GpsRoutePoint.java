package org.github.tess1o.geopulse.gps.model;

import org.github.tess1o.geopulse.shared.geo.GpsPoint;

import java.time.Instant;

/** A point of a drawn route: position, time and altitude only, without telemetry. */
public record GpsRoutePoint(double longitude, double latitude, Instant timestamp, Double altitude) implements GpsPoint {
    @Override
    public double getLatitude() {
        return latitude;
    }

    @Override
    public double getLongitude() {
        return longitude;
    }

    @Override
    public Instant getTimestamp() {
        return timestamp;
    }
}
