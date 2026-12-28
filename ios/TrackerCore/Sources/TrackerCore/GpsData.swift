import Foundation

// GPS Data (`/api/v1/gps/points`), like the web's TechnicalDataPage.vue: every recorded point, filtered and paged,
// with corrections and deletions (each makes GeoPulse rebuild the timeline from that point on).

/// A recorded point as the list shows it. Speed in km/h, accuracy and altitude in metres, battery in percent.
public struct GpsPointRow: Decodable, Hashable, Sendable, Identifiable {
    public struct Coordinates: Decodable, Hashable, Sendable {
        public var lat: Double
        public var lng: Double
    }
    public var id: Int64
    public var timestamp: Date
    public var coordinates: Coordinates
    public var accuracy: Double?
    public var battery: Double?
    public var velocity: Double?
    public var altitude: Double?
    public var sourceType: String?
    public var locationTimezone: LocationZone?

    public var latitude: Double { coordinates.lat }
    public var longitude: Double { coordinates.lng }

    /// How far and how long since the point before it in time (the web's "delta" columns); nil for the first.
    public struct Delta: Equatable, Sendable {
        public var meters: Double
        public var seconds: Double
    }

    /// The delta of each row to its neighbour earlier in time, for rows in either order (newest or oldest first).
    public static func deltas(_ rows: [GpsPointRow]) -> [Int64: Delta] {
        let byTime = rows.sorted { $0.timestamp < $1.timestamp }
        var result: [Int64: Delta] = [:]
        for (previous, row) in zip(byTime, byTime.dropFirst()) {
            let meters = Geo.distance(previous.latitude, previous.longitude, row.latitude, row.longitude)
            result[row.id] = Delta(meters: meters, seconds: row.timestamp.timeIntervalSince(previous.timestamp))
        }
        return result
    }
}

/// Point counts (`/gps/points/summary`).
public struct GpsSummary: Decodable, Equatable, Sendable {
    public var totalPoints: Int
    public var pointsToday: Int
    public var firstPointDate: Date?
    public var lastPointDate: Date?
    /// Only with filters: how many match.
    public var filteredPoints: Int?
}

/// Which points the list shows, like the web's filter panel. Speeds in km/h, accuracy in metres.
public struct GpsFilter: Equatable, Sendable {
    public var from: Date?
    public var to: Date?
    public var accuracyMin: Double?
    public var accuracyMax: Double?
    public var speedMin: Double?
    public var speedMax: Double?
    public var sourceTypes: Set<String> = []

    public init(
        from: Date? = nil, to: Date? = nil, accuracyMin: Double? = nil, accuracyMax: Double? = nil,
        speedMin: Double? = nil, speedMax: Double? = nil, sourceTypes: Set<String> = []
    ) {
        self.from = from
        self.to = to
        self.accuracyMin = accuracyMin
        self.accuracyMax = accuracyMax
        self.speedMin = speedMin
        self.speedMax = speedMax
        self.sourceTypes = sourceTypes
    }

    /// The sources GeoPulse knows (`GpsSourceType`).
    public static let allSources = [
        "MOBILE_APP", "OWNTRACKS", "GPSLOGGER", "OVERLAND", "TRACCAR", "HOME_ASSISTANT", "COLOTA",
        "DAWARICH", "GOOGLE_TIMELINE", "GPX", "GEOJSON", "CSV", "IMMICH", "MANUAL"
    ]

    public var isActive: Bool { self != GpsFilter() }

    var query: [URLQueryItem] {
        let format = Date.ISO8601FormatStyle(includingFractionalSeconds: true)
        var items: [URLQueryItem] = []
        if let from { items.append(URLQueryItem(name: "from", value: from.formatted(format))) }
        if let to { items.append(URLQueryItem(name: "to", value: to.formatted(format))) }
        func number(_ name: String, _ value: Double?) {
            if let value { items.append(URLQueryItem(name: name, value: String(value))) }
        }
        number("accuracyMin", accuracyMin)
        number("accuracyMax", accuracyMax)
        number("speedMin", speedMin)
        number("speedMax", speedMax)
        if !sourceTypes.isEmpty { items.append(URLQueryItem(name: "sourceTypes", value: sourceTypes.sorted().joined(separator: ","))) }
        return items
    }
}

/// How the list is ordered (`sortBy`, `sortDirection`).
public enum GpsSort: String, CaseIterable, Sendable {
    case newest, oldest, leastAccurate, fastest

    /// Ordered by time: the point before in the list is the one before in time.
    public var byTime: Bool { self == .newest || self == .oldest }

    var query: [URLQueryItem] {
        let (field, direction): (String, String)
        switch self {
        case .newest: (field, direction) = ("timestamp", "desc")
        case .oldest: (field, direction) = ("timestamp", "asc")
        case .leastAccurate: (field, direction) = ("accuracy", "desc")
        case .fastest: (field, direction) = ("velocity", "desc")
        }
        return [URLQueryItem(name: "sortBy", value: field), URLQueryItem(name: "sortDirection", value: direction)]
    }
}

/// What a correction or deletion answers: how many points, and the timeline rebuild it started.
public struct GpsChange: Decodable, Equatable, Sendable {
    public var deletedCount: Int?
    public var updatedCount: Int?
    public var timelineJobId: String?
    public var timelineRegenerationScheduled: Bool?
}

extension GeoPulseClient {
    public func gpsSummary(_ filter: GpsFilter = GpsFilter()) async throws -> GpsSummary {
        try await authorizedJSON("api/v1/gps/points/summary", query: filter.query)
    }

    /// One page of points. `page` counts from 0 like the other pages here; the server counts from 1.
    public func gpsPoints(
        page: Int, size: Int = 50, sort: GpsSort = .newest, filter: GpsFilter = GpsFilter(),
        locationTimezones: Bool = false
    ) async throws -> Page<GpsPointRow> {
        // Descending, the database puts points without the value first: those orders list only points that have it.
        var filter = filter
        if sort == .leastAccurate, filter.accuracyMin == nil { filter.accuracyMin = 0 }
        if sort == .fastest, filter.speedMin == nil { filter.speedMin = 0 }
        var query =
            [URLQueryItem(name: "page", value: String(page + 1)), URLQueryItem(name: "size", value: String(size))]
            + sort.query + filter.query
        if locationTimezones { query.append(URLQueryItem(name: "includeLocationTimezones", value: "true")) }
        var result: Page<GpsPointRow> = try await authorizedJSON("api/v1/gps/points", query: query)
        result.page -= 1
        return result
    }

    /// Corrects a point: its position, speed (km/h) and accuracy (m). The server stores all of them as sent, so pass the
    /// stored values to keep them; nil makes one unknown.
    public func updateGpsPoint(id: Int64, latitude: Double, longitude: Double, velocity: Double?, accuracy: Double?) async throws
        -> GpsChange
    {
        let body: [String: Any] = [
            "coordinates": ["lat": latitude, "lng": longitude],
            "velocity": velocity ?? NSNull(), "accuracy": accuracy ?? NSNull()
        ]
        return try await authorizedJSON(
            "api/v1/gps/points/\(id)", method: "PUT",
            body: try JSONSerialization.data(withJSONObject: body, options: [.sortedKeys]))
    }

    /// Deletes points (one or several).
    public func deleteGpsPoints(ids: [Int64]) async throws -> GpsChange {
        if ids.count == 1, let id = ids.first {
            return try await authorizedJSON("api/v1/gps/points/\(id)", method: "DELETE")
        }
        return try await authorizedJSON(
            "api/v1/gps/points/bulk", method: "POST",
            body: try JSONSerialization.data(withJSONObject: ["gpsPointIds": ids]))
    }
}

// MARK: - Typed numbers

/// A number typed into a field: empty, a number of 0 or more (comma or dot decimals), or something else. "inf",
/// "nan" and negative numbers are something else: the server must never get them.
public enum NumberInput: Equatable, Sendable {
    case blank
    case value(Double)
    case invalid

    public init(_ text: String) {
        let trimmed = text.trimmingCharacters(in: .whitespaces).replacingOccurrences(of: ",", with: ".")
        if trimmed.isEmpty {
            self = .blank
        } else if let value = Double(trimmed), value.isFinite, value >= 0 {
            self = .value(value)
        } else {
            self = .invalid
        }
    }

    /// The text a field starts with: at most one decimal, no grouping.
    public static func text(_ value: Double?) -> String {
        guard let value, value.isFinite else { return "" }
        return value.formatted(.number.precision(.fractionLength(0...1)).grouping(.never).locale(Locale(identifier: "en_US_POSIX")))
    }
}

/// The speed and accuracy of a point being corrected, in the user's units. A field left as it opened sends the
/// stored value back exactly (the field shows it rounded); a cleared one sends nothing.
public struct GpsPointDraft: Equatable, Sendable {
    public var speed: String
    public var accuracy: String
    private let velocity: Double?
    private let storedAccuracy: Double?
    private let openedSpeed: String
    private let openedAccuracy: String
    private let preferences: DisplayPreferences

    /// `velocity` in km/h (negative: unknown), `accuracy` in metres.
    public init(velocity: Double?, accuracy: Double?, preferences: DisplayPreferences) {
        self.velocity = velocity
        storedAccuracy = accuracy
        self.preferences = preferences
        openedSpeed = NumberInput.text(velocity.flatMap { $0 >= 0 ? preferences.speedValue(kmh: $0) : nil })
        openedAccuracy = NumberInput.text(accuracy.map(preferences.lengthValue(meters:)))
        speed = openedSpeed
        self.accuracy = openedAccuracy
    }

    public var problem: String? {
        if NumberInput(speed) == .invalid { return "The speed must be a number of 0 or more." }
        if NumberInput(accuracy) == .invalid { return "The accuracy must be a number of 0 or more." }
        return nil
    }

    /// What to save: speed in km/h, accuracy in metres; nil while `problem` says why not.
    public var values: (velocity: Double?, accuracy: Double?)? {
        guard problem == nil else { return nil }
        func value(_ text: String, opened: String, stored: Double?, convert: (Double) -> Double) -> Double? {
            if text == opened { return stored }
            guard case let .value(number) = NumberInput(text) else { return nil }
            return convert(number)
        }
        return (
            value(speed, opened: openedSpeed, stored: velocity, convert: preferences.kmh(fromSpeed:)),
            value(accuracy, opened: openedAccuracy, stored: storedAccuracy, convert: preferences.meters(fromLength:))
        )
    }
}

/// The accuracy and speed limits of the points filter, typed in the user's units.
public struct GpsLimitsDraft: Equatable, Sendable {
    public var accuracyMin: String
    public var accuracyMax: String
    public var speedMin: String
    public var speedMax: String
    private let preferences: DisplayPreferences

    public init(_ filter: GpsFilter, preferences: DisplayPreferences) {
        self.preferences = preferences
        accuracyMin = NumberInput.text(filter.accuracyMin.map(preferences.lengthValue(meters:)))
        accuracyMax = NumberInput.text(filter.accuracyMax.map(preferences.lengthValue(meters:)))
        speedMin = NumberInput.text(filter.speedMin.map(preferences.speedValue(kmh:)))
        speedMax = NumberInput.text(filter.speedMax.map(preferences.speedValue(kmh:)))
    }

    public var problem: String? {
        func range(_ name: String, _ min: String, _ max: String) -> String? {
            let low = NumberInput(min)
            let high = NumberInput(max)
            if low == .invalid || high == .invalid { return "The \(name) limits must be numbers of 0 or more." }
            if case let .value(a) = low, case let .value(b) = high, a > b { return "The lowest \(name) is above the highest." }
            return nil
        }
        return range("accuracy", accuracyMin, accuracyMax) ?? range("speed", speedMin, speedMax)
    }

    /// `filter` with these limits (metres, km/h); nil while `problem` says why not.
    public func applied(to filter: GpsFilter) -> GpsFilter? {
        guard problem == nil else { return nil }
        func value(_ text: String, _ convert: (Double) -> Double) -> Double? {
            if case let .value(number) = NumberInput(text) { return convert(number) }
            return nil
        }
        var result = filter
        result.accuracyMin = value(accuracyMin, preferences.meters(fromLength:))
        result.accuracyMax = value(accuracyMax, preferences.meters(fromLength:))
        result.speedMin = value(speedMin, preferences.kmh(fromSpeed:))
        result.speedMax = value(speedMax, preferences.kmh(fromSpeed:))
        return result
    }
}
