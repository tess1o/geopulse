import Foundation

/// One location fix as delivered by Core Location, without any CoreLocation types.
public struct Fix: Equatable, Sendable {
    public var timestamp: Date
    public var latitude: Double
    public var longitude: Double
    /// Radius of uncertainty in meters. Negative means the fix is invalid.
    public var horizontalAccuracy: Double
    public var altitude: Double?
    public var verticalAccuracy: Double?
    /// Meters per second; nil when unknown.
    public var speed: Double?
    /// Degrees from true north; nil when unknown.
    public var course: Double?

    public init(
        timestamp: Date, latitude: Double, longitude: Double, horizontalAccuracy: Double,
        altitude: Double? = nil, verticalAccuracy: Double? = nil, speed: Double? = nil, course: Double? = nil
    ) {
        self.timestamp = timestamp
        self.latitude = latitude
        self.longitude = longitude
        self.horizontalAccuracy = horizontalAccuracy
        self.altitude = altitude
        self.verticalAccuracy = verticalAccuracy
        self.speed = speed
        self.course = course
    }

    /// Great-circle distance in meters.
    public func distance(to other: Fix) -> Double {
        let earthRadius = 6_371_000.0
        let lat1 = latitude * .pi / 180
        let lat2 = other.latitude * .pi / 180
        let dLat = lat2 - lat1
        let dLon = (other.longitude - longitude) * .pi / 180
        let a = sin(dLat / 2) * sin(dLat / 2) + cos(lat1) * cos(lat2) * sin(dLon / 2) * sin(dLon / 2)
        return 2 * earthRadius * asin(min(1, sqrt(a)))
    }
}

/// Why a point was stored.
public enum PointTrigger: String, Codable, Sendable {
    /// Recorded while moving (distance or time threshold reached).
    case moving
    /// The fix of a stationary heartbeat.
    case heartbeat
    /// The position at a stay with heartbeats off, taken when iOS woke the app.
    case wake
    /// The first fix after leaving a stay.
    case departure
    /// Sent on request ("Send Current Location"), whatever the tracker is doing.
    case manual
}

/// What the tracker is doing right now.
public enum TrackerPhase: String, Codable, Sendable {
    case idle
    case moving
    case stationary
    /// A stationary heartbeat: precise accuracy for a short burst.
    case heartbeat
}

/// What the engine should ask Core Location for.
public enum LocationProfile: Equatable, Sendable {
    /// Standard updates stopped; only the safety nets (significant changes, visits, stay region) remain.
    case off
    /// Standard updates at this accuracy, always without a Core Location distance filter
    /// (see docs/design/ios-native-app.md, "Keep-alive configuration").
    case updates(AccuracyLevel)
}

/// A point waiting in, or taken from, the local queue.
public struct StoredPoint: Equatable, Sendable {
    public var id: Int64
    public var fix: Fix
    public var trigger: PointTrigger
    /// Battery level in percent (0–100); nil when unknown.
    public var battery: Double?
    public var uploadedAt: Date?

    public init(id: Int64, fix: Fix, trigger: PointTrigger, battery: Double?, uploadedAt: Date?) {
        self.id = id
        self.fix = fix
        self.trigger = trigger
        self.battery = battery
        self.uploadedAt = uploadedAt
    }
}

public struct LogEvent: Equatable, Sendable, Identifiable {
    public var id: Int64
    public var timestamp: Date
    public var message: String

    public init(id: Int64, timestamp: Date, message: String) {
        self.id = id
        self.timestamp = timestamp
        self.message = message
    }
}
