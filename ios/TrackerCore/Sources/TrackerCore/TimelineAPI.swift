import Foundation

public struct Timeline: Decodable, Equatable, Sendable {
    public var stays: [Stay]
    public var trips: [Trip]
    public var dataGaps: [DataGap]

    public struct Stay: Decodable, Equatable, Sendable {
        public var id: Int64?
        public var timestamp: Date
        public var favoriteId: Int64?
        public var geocodingId: Int64?
        public var locationName: String?
        public var visitName: String?
        public var city: String?
        public var country: String?
        /// Seconds.
        public var stayDuration: Double
        public var latitude: Double
        public var longitude: Double
        /// With `includeLocationTimezones`: the place's local timezone.
        public var locationTimezone: LocationZone?
        /// Corrections the user made to it.
        public var activeEditCount: Int?
        public var explanation: Explanation?
    }

    public struct Trip: Decodable, Equatable, Sendable {
        public var id: Int64?
        public var timestamp: Date
        public var latitude: Double
        public var longitude: Double
        public var endLatitude: Double
        public var endLongitude: Double
        /// Seconds.
        public var tripDuration: Double
        public var distanceMeters: Double
        public var movementType: String?
        /// "MANUAL" when the user set the movement type.
        public var movementTypeSource: String?
        /// The route the user drew by hand (waypoints); it isn't matched to roads.
        public var manualRoute: [Waypoint]?

        public struct Waypoint: Decodable, Equatable, Sendable {
            public var latitude: Double?
            public var longitude: Double?
        }
        public var startLocationTimezone: LocationZone?
        public var endLocationTimezone: LocationZone?
        /// Corrections the user made to it.
        public var activeEditCount: Int?
        public var explanation: Explanation?
    }

    public struct DataGap: Decodable, Equatable, Sendable {
        public var id: Int64?
        public var startTime: Date
        public var endTime: Date
        public var durationSeconds: Double
        public var ongoing: Bool?
        /// Ongoing gap: the place of the stay before it, where the user most likely still is.
        public var likelyPlaceName: String?
        public var startLocationTimezone: LocationZone?
        public var endLocationTimezone: LocationZone?
        /// Corrections the user made to it.
        public var activeEditCount: Int?
        public var explanation: Explanation?
    }

    public init(stays: [Stay] = [], trips: [Trip] = [], dataGaps: [DataGap] = []) {
        self.stays = stays
        self.trips = trips
        self.dataGaps = dataGaps
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        stays = try container.decodeIfPresent([Stay].self, forKey: .stays) ?? []
        trips = try container.decodeIfPresent([Trip].self, forKey: .trips) ?? []
        dataGaps = try container.decodeIfPresent([DataGap].self, forKey: .dataGaps) ?? []
    }

    private enum CodingKeys: String, CodingKey { case stays, trips, dataGaps }
}

/// One weather observation (`GET /api/v1/weather/samples`); WMO weather code, °C, mm, km/h.
public struct WeatherSample: Decodable, Equatable, Sendable {
    public var latitude: Double
    public var longitude: Double
    public var observedAt: Date
    public var weatherCode: Int?
    public var temperature: Double?
    public var precipitation: Double?
    public var windSpeed: Double?

    public init(
        latitude: Double, longitude: Double, observedAt: Date, weatherCode: Int? = nil,
        temperature: Double? = nil, precipitation: Double? = nil, windSpeed: Double? = nil
    ) {
        self.latitude = latitude
        self.longitude = longitude
        self.observedAt = observedAt
        self.weatherCode = weatherCode
        self.temperature = temperature
        self.precipitation = precipitation
        self.windSpeed = windSpeed
    }
}

/// Why the timeline engine made a stay, trip or gap the way it is: how it starts, notes, how it ends.
public struct Explanation: Decodable, Equatable, Sendable {
    public struct Reason: Decodable, Equatable, Sendable {
        public var code: String
        public var params: [String: ReasonValue]

        public init(code: String, params: [String: ReasonValue] = [:]) {
            self.code = code
            self.params = params
        }

        public init(from decoder: Decoder) throws {
            let container = try decoder.container(keyedBy: CodingKeys.self)
            code = try container.decode(String.self, forKey: .code)
            params = try container.decodeIfPresent([String: ReasonValue].self, forKey: .params) ?? [:]
        }

        private enum CodingKeys: String, CodingKey { case code, params }
    }

    public var start: Reason?
    public var notes: [Reason]
    public var end: Reason?

    public init(start: Reason? = nil, notes: [Reason] = [], end: Reason? = nil) {
        self.start = start
        self.notes = notes
        self.end = end
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        start = try container.decodeIfPresent(Reason.self, forKey: .start)
        notes = try container.decodeIfPresent([Reason].self, forKey: .notes) ?? []
        end = try container.decodeIfPresent(Reason.self, forKey: .end)
    }

    private enum CodingKeys: String, CodingKey { case start, notes, end }
}

/// A reason parameter: a number, text or flag.
public enum ReasonValue: Decodable, Equatable, Sendable {
    case number(Double)
    case text(String)
    case flag(Bool)
    case none

    public init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        if container.decodeNil() {
            self = .none
        } else if let flag = try? container.decode(Bool.self) {
            self = .flag(flag)
        } else if let number = try? container.decode(Double.self) {
            self = .number(number)
        } else if let text = try? container.decode(String.self) {
            self = .text(text)
        } else {
            self = .none
        }
    }
}

/// `GET /api/v1/timeline/{stays|trips|data-gaps}/{id}/explanation`: the event's GPS points and decisions.
public struct ExplanationDetails: Decodable, Equatable, Sendable {
    public struct Coordinates: Decodable, Equatable, Sendable {
        public var latitude: Double
        public var longitude: Double
    }

    public struct Point: Decodable, Equatable, Sendable {
        public var timestamp: Date
        public var latitude: Double
        public var longitude: Double
        public var accuracyMeters: Double?
        /// BEFORE, EVENT or AFTER.
        public var part: String
        /// False when the point was left out for its accuracy.
        public var used: Bool
        public var outsideRadius: Bool?
        public var reasons: [String]?
    }

    public var kind: String
    public var startTime: Date
    public var endTime: Date
    public var explanation: Explanation?
    public var centre: Coordinates?
    public var radiusMeters: Double?
    public var startPoint: Coordinates?
    public var endPoint: Coordinates?
    public var points: [Point]
}

/// Which explanation endpoint a timeline item uses.
public enum TimelineKind: String, Sendable {
    case stay = "stays"
    case trip = "trips"
    case dataGap = "data-gaps"
}

public struct PathPoint: Decodable, Equatable, Sendable {
    public var latitude: Double
    public var longitude: Double
    public var timestamp: Date

    public init(latitude: Double, longitude: Double, timestamp: Date) {
        self.latitude = latitude
        self.longitude = longitude
        self.timestamp = timestamp
    }

    /// Cuts recorded segments into pieces per day of `dayStarts` (sorted), for day colors. A piece starts
    /// with the previous point, so the line across midnight has no gap and takes the new day's color.
    /// Pieces have at least two points.
    public static func splitByDay(_ segments: [[PathPoint]], dayStarts: [Date]) -> [(day: Int, points: [PathPoint])] {
        guard !dayStarts.isEmpty else { return [] }
        func dayIndex(_ date: Date) -> Int { max(0, (dayStarts.lastIndex { $0 <= date }) ?? 0) }
        var pieces: [(day: Int, points: [PathPoint])] = []
        for segment in segments {
            var current: (day: Int, points: [PathPoint])?
            var previous: PathPoint?
            for point in segment {
                let day = dayIndex(point.timestamp)
                if current?.day != day {
                    if let current, current.points.count >= 2 { pieces.append(current) }
                    current = (day, previous.map { [$0] } ?? [])
                }
                current?.points.append(point)
                previous = point
            }
            if let current, current.points.count >= 2 { pieces.append(current) }
        }
        return pieces
    }
}

/// One recorded GPS point as stored on the server (`GET /api/v1/gps/points/map`).
public struct RawGpsPoint: Decodable, Equatable, Sendable {
    public var id: Int64?
    public var timestamp: Date
    public var latitude: Double
    public var longitude: Double
    /// Meters.
    public var accuracy: Double?
    /// Percent.
    public var battery: Double?
    /// km/h, as the tracking app sent it.
    public var velocity: Double?
    public var altitude: Double?
    public var sourceType: String?
}

/// The points of a range, capped at `limit`; `limited` says the range had more.
public struct RawGpsPoints: Decodable, Equatable, Sendable {
    public var points: [RawGpsPoint]
    public var totalCount: Int
    public var limited: Bool

    public init(points: [RawGpsPoint], totalCount: Int, limited: Bool) {
        self.points = points
        self.totalCount = totalCount
        self.limited = limited
    }

    private enum CodingKeys: String, CodingKey { case points, totalCount, limited }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        points = try container.decodeIfPresent([RawGpsPoint].self, forKey: .points) ?? []
        totalCount = try container.decodeIfPresent(Int.self, forKey: .totalCount) ?? points.count
        limited = try container.decodeIfPresent(Bool.self, forKey: .limited) ?? false
    }
}

/// What a change to favorites (or the timeline) answers: the rebuild it started.
public struct TimelineMutation: Decodable, Equatable, Sendable {
    public var jobId: String?
    /// Another rebuild is running; this one waits for it.
    public var queued: Bool?
    public var favoriteId: Int64?
    /// Favorite changes: the histories they touched, as they are now.
    public var histories: [FavoriteHistory]?

    public init(jobId: String? = nil, queued: Bool? = nil, favoriteId: Int64? = nil, histories: [FavoriteHistory]? = nil) {
        self.jobId = jobId
        self.queued = queued
        self.favoriteId = favoriteId
        self.histories = histories
    }
}

/// A timeline rebuild (`GET /api/v1/timeline/jobs/{id}`).
public struct TimelineJob: Decodable, Equatable, Sendable {
    public struct Step: Decodable, Equatable, Sendable {
        public var key: String?
        public var fallback: String?
    }

    public var jobId: String?
    /// QUEUED, RUNNING, COMPLETED or FAILED.
    public var status: String
    public var progressPercentage: Int?
    public var currentStep: Step?
    public var errorMessage: String?

    public var isFinished: Bool { status == "COMPLETED" || status == "FAILED" }
}

/// "Was I here?" (`GET /api/v1/timeline/location-lookup`).
public struct LocationLookup: Decodable, Equatable, Sendable {
    public struct FavoriteMatch: Decodable, Equatable, Sendable, Identifiable {
        public var id: Int64
        public var name: String?
        /// "point" or "area".
        public var type: String?
        /// e.g. "inside area", "nearby point".
        public var relation: String?
        public var distanceMeters: Double?
    }

    public struct Visit: Decodable, Equatable, Sendable, Identifiable {
        public var id: Int64
        public var timestamp: Date
        public var stayDuration: Double?
        public var locationName: String?
    }

    public struct Place: Decodable, Equatable, Sendable, Identifiable {
        public var favoriteId: Int64?
        public var geocodingId: Int64?
        public var name: String?
        public var matchReason: String?
        public var nearestDistanceMeters: Double?
        public var visitCount: Int?
        public var firstVisit: Date?
        public var lastVisit: Date?
        public var visits: [Visit]?

        public var id: String { favoriteId.map { "favorite-\($0)" } ?? geocodingId.map { "geocoding-\($0)" } ?? name ?? "place" }
    }

    public var latitude: Double?
    public var longitude: Double?
    public var matchRadiusMeters: Double?
    public var favoriteMatches: [FavoriteMatch]?
    public var visitMatches: [Place]?
}

public struct HeatmapPoint: Decodable, Equatable, Sendable {
    public var lat: Double
    public var lng: Double
    public var durationSeconds: Double?
    public var visits: Int?
}

extension GeoPulseClient {
    /// `locationTimezones`: also the local timezone of each place (for the location time display).
    public func timeline(from: Date, to: Date, locationTimezones: Bool = false) async throws -> Timeline {
        try await authorizedJSON(
            "api/v1/timeline",
            query: Self.range(from, to)
                + (locationTimezones ? [URLQueryItem(name: "includeLocationTimezones", value: "true")] : []))
    }

    /// The recorded path, split where recording had gaps (each segment is drawn as its own line).
    public func path(from: Date, to: Date) async throws -> [[PathPoint]] {
        struct Path: Decodable { var segments: [[PathPoint]]? }
        let path: Path = try await authorizedJSON("api/v1/gps/points/path", query: Self.range(from, to))
        return path.segments ?? []
    }

    /// Every recorded point of the range, up to `limit` (the server allows 1…25,000).
    public func rawPoints(from: Date, to: Date, limit: Int = 10_000) async throws -> RawGpsPoints {
        try await authorizedJSON(
            "api/v1/gps/points/map",
            query: Self.range(from, to) + [URLQueryItem(name: "limit", value: String(limit))])
    }

    /// Road-snapped paths of trips (up to 100 per request); trips not matched yet are queued.
    public func mapMatching(tripIds: [Int64]) async throws -> MapMatchingResolution {
        try await authorizedJSON(
            "api/v1/map-matching-jobs", method: "POST",
            body: try JSONSerialization.data(withJSONObject: ["tripIds": tripIds]))
    }

    /// The state of queued matches (up to 100 targets).
    public func mapMatchingStatus(targetIds: [Int64]) async throws -> [MapMatchedTrip] {
        try await authorizedJSON(
            "api/v1/map-matching-jobs/searches", method: "POST",
            body: try JSONSerialization.data(withJSONObject: ["targetIds": targetIds]))
    }

    /// Where the user spent time (`stays`) or moved (`trips`) in a range, for the heatmap.
    public func heatmap(from: Date, to: Date, layer: String) async throws -> [HeatmapPoint] {
        try await authorizedJSON(
            "api/v1/digest-heatmaps/range",
            query: Self.range(from, to) + [URLQueryItem(name: "layer", value: layer)])
    }

    /// The user's stay radius in meters (timeline preferences).
    public func staypointRadius() async throws -> Double? {
        struct Preferences: Decodable { var staypointRadiusMeters: Double? }
        let preferences: Preferences = try await authorizedJSON("api/v1/timeline/preferences")
        return preferences.staypointRadiusMeters
    }

    /// Every recorded point of a range in time order, not simplified (a trip's path for splitting it).
    public func fullPath(from: Date, to: Date) async throws -> [PathPoint] {
        struct Path: Decodable {
            var points: [PathPoint]?
            var segments: [[PathPoint]]?
        }
        let path: Path = try await authorizedJSON(
            "api/v1/gps/points/path",
            query: Self.range(from, to) + [URLQueryItem(name: "simplify", value: "false")])
        return (path.points ?? path.segments?.flatMap { $0 } ?? []).sorted { $0.timestamp < $1.timestamp }
    }

    /// What a correction would make of the affected time.
    public func previewCorrection(_ request: CorrectionRequest) async throws -> CorrectionPreview {
        try await authorizedJSON("api/v1/timeline/corrections/preview", method: "POST", body: request.body)
    }

    /// Saves a correction: the previewed request with its preview's token (`CorrectionPreviewState.saveBody`); the
    /// timeline rebuilds.
    public func saveCorrection(_ body: Data) async throws -> CorrectionSaved {
        try await authorizedJSON("api/v1/timeline/corrections", method: "POST", body: body)
    }

    /// The user's corrections touching a time range, oldest first.
    public func corrections(from: Date, to: Date) async throws -> [TimelineCorrection] {
        try await authorizedJSON("api/v1/timeline/corrections", query: Self.range(from, to))
    }

    public func undoCorrection(groupId: String) async throws -> CorrectionSaved {
        try await authorizedJSON("api/v1/timeline/corrections/\(groupId)/undo", method: "POST", body: Data("{}".utf8))
    }

    public func restoreCorrection(groupId: String) async throws -> CorrectionSaved {
        try await authorizedJSON("api/v1/timeline/corrections/\(groupId)/restore", method: "POST", body: Data("{}".utf8))
    }

    /// The rebuild running now, if any (the server answers 204 when none is).
    public func currentTimelineJob() async throws -> TimelineJob? {
        let result = try await authorized("api/v1/timeline/jobs/current", method: "GET", query: [], body: nil)
        guard result.status != 204, !result.body.isEmpty else { return nil }
        return try Self.decode(result.body)
    }

    /// A timeline rebuild's progress.
    public func timelineJob(id: String) async throws -> TimelineJob {
        try await authorizedJSON("api/v1/timeline/jobs/\(id)")
    }

    /// "Was I here?": favorites near a point and earlier stays there.
    public func locationLookup(latitude: Double, longitude: Double) async throws -> LocationLookup {
        try await authorizedJSON(
            "api/v1/timeline/location-lookup",
            query: [
                URLQueryItem(name: "latitude", value: String(latitude)),
                URLQueryItem(name: "longitude", value: String(longitude))
            ])
    }

    /// Weather observed in the area and time range. Empty when weather is off on the server.
    public func weather(
        from: Date, to: Date, minLatitude: Double, minLongitude: Double,
        maxLatitude: Double, maxLongitude: Double
    ) async throws -> [WeatherSample] {
        struct Samples: Decodable { var samples: [WeatherSample]? }
        let query =
            Self.range(from, to) + [
                URLQueryItem(name: "minLat", value: String(minLatitude)),
                URLQueryItem(name: "minLon", value: String(minLongitude)),
                URLQueryItem(name: "maxLat", value: String(maxLatitude)),
                URLQueryItem(name: "maxLon", value: String(maxLongitude))
            ]
        let samples: Samples = try await authorizedJSON("api/v1/weather/samples", query: query)
        return samples.samples ?? []
    }

    public func explanation(kind: TimelineKind, id: Int64) async throws -> ExplanationDetails {
        try await authorizedJSON("api/v1/timeline/\(kind.rawValue)/\(id)/explanation")
    }

    /// A stay's or trip's GPS points as a GPX file.
    public func gpx(kind: TimelineKind, id: Int64) async throws -> Data {
        guard kind != .dataGap else { throw APIError.invalidResponse("data gaps have no GPX") }
        return try await authorized(
            "api/v1/exports/\(kind.rawValue)/\(id)/gpx", method: "GET", query: [], body: nil,
            accept: "application/gpx+xml, application/problem+json"
        ).body
    }
}
