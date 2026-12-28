import Foundation

/// Splitting a trip where it stopped (the web's TripStaySplitDialog and utils/tripStaySplitSelection.js): the
/// user points at the stop on the trip's path; the stay covers the GPS points around it.
public enum TripSplit {
    public static let defaultRadius: Double = 150
    static let singlePointPadding: TimeInterval = 300
    static let minimumStay: TimeInterval = 60

    /// The search radius: the user's stay radius, at least 150 m.
    public static func radius(staypointRadius: Double?) -> Double { max(defaultRadius, staypointRadius ?? 0) }

    public struct Window: Equatable, Sendable {
        /// The path point nearest the chosen spot: where the stay is.
        public var point: PathPoint
        public var start: Date
        public var end: Date
        public var distance: Double
    }

    public enum Failure: Error, Equatable, Sendable {
        case noPath
        case tooFar(meters: Double, radius: Double)
        case endpoint

        public var message: String {
            switch self {
            case .noPath: return "This trip has no GPS points to split at."
            case let .tooFar(meters, radius):
                return "Choose a spot on the trip's path (\(Int(meters.rounded())) m away; up to \(Int(radius)) m)."
            case .endpoint: return "Choose a stop along the way, not where the trip starts or ends."
            }
        }
    }

    /// The stay around the path point nearest `latitude, longitude`: the run of points within `radius` of it, at
    /// least a minute, strictly inside the trip. A single point gets five minutes either side.
    public static func window(
        points: [PathPoint], latitude: Double, longitude: Double, radius: Double = defaultRadius,
        tripStart: Date, tripEnd: Date
    ) -> Result<Window, Failure> {
        let spot = PathPoint(latitude: latitude, longitude: longitude, timestamp: .distantPast)
        let sorted = points.sorted { $0.timestamp < $1.timestamp }
        guard let nearestIndex = sorted.indices.min(by: { SpeedBand.haversine(sorted[$0], spot) < SpeedBand.haversine(sorted[$1], spot) })
        else { return .failure(.noPath) }
        let center = sorted[nearestIndex]
        let distance = SpeedBand.haversine(center, spot)
        guard distance <= radius else { return .failure(.tooFar(meters: distance, radius: radius)) }
        guard center.timestamp > tripStart, center.timestamp < tripEnd else { return .failure(.endpoint) }
        var first = nearestIndex
        var last = nearestIndex
        while first > 0, SpeedBand.haversine(sorted[first - 1], center) <= radius { first -= 1 }
        while last < sorted.count - 1, SpeedBand.haversine(sorted[last + 1], center) <= radius { last += 1 }
        var start = sorted[first].timestamp
        var end = sorted[last].timestamp
        if end.timeIntervalSince(start) < minimumStay {
            start = center.timestamp.addingTimeInterval(-singlePointPadding)
            end = center.timestamp.addingTimeInterval(singlePointPadding)
        }
        let earliest = tripStart.addingTimeInterval(1)
        let latest = tripEnd.addingTimeInterval(-1)
        start = max(start, earliest)
        end = min(end, latest)
        if end.timeIntervalSince(start) < minimumStay {
            start = max(center.timestamp.addingTimeInterval(-minimumStay / 2), earliest)
            end = min(center.timestamp.addingTimeInterval(minimumStay / 2), latest)
        }
        return .success(Window(point: center, start: start, end: end, distance: distance))
    }

    /// The batch that puts the stay into the trip (the trip becomes trip, stay, trip).
    public static func request(tripStart: Date, tripEnd: Date, start: Date, end: Date, place: TimelineCorrections.Place) -> [String: Any] {
        var stay: [String: Any] = [
            "segmentType": "STAY", "startTime": TimelineCorrections.instant(start),
            "endTime": TimelineCorrections.instant(end)
        ]
        stay.merge(place.reference) { $1 }
        return [
            "contextStart": TimelineCorrections.instant(tripStart), "contextEnd": TimelineCorrections.instant(tripEnd),
            "activities": [stay]
        ]
    }
}

/// A trip's route being drawn: the points between its start and end.
public struct RouteDraft: Equatable, Sendable {
    public struct Point: Equatable, Sendable {
        public var latitude: Double
        public var longitude: Double
        public init(latitude: Double, longitude: Double) {
            self.latitude = latitude
            self.longitude = longitude
        }
    }

    public var start: Point
    public var end: Point
    public var via: [Point]

    public init(start: Point, end: Point, via: [Point] = []) {
        self.start = start
        self.end = end
        self.via = via
    }

    /// Start, via points, end.
    public var line: [Point] { [start] + via + [end] }

    /// A drawn route keeps its points; otherwise the GPS path between the ends, at most 200 points (the web's).
    public static func initialVia(manualRoute: [Point], path: [PathPoint]) -> [Point] {
        if manualRoute.count > 2 { return Array(manualRoute.dropFirst().dropLast()) }
        guard path.count > 2 else { return [] }
        let inner = Array(path.dropFirst().dropLast())
        let step = max(1, Int((Double(inner.count) / 200).rounded(.up)))
        return inner.enumerated().filter { $0.offset % step == 0 }.map {
            Point(latitude: $0.element.latitude, longitude: $0.element.longitude)
        }
    }

    /// Adds a point where it bends the route least: between the two consecutive points of the line it is
    /// closest to.
    public mutating func insert(_ point: Point) {
        let line = line
        var best = 0
        var bestCost = Double.infinity
        for index in 0..<(line.count - 1) {
            let cost =
                Self.distance(line[index], point) + Self.distance(point, line[index + 1]) - Self.distance(line[index], line[index + 1])
            if cost < bestCost {
                bestCost = cost
                best = index
            }
        }
        via.insert(point, at: best)
    }

    /// The via point nearest `point` within `meters`, if any.
    public func nearestVia(to point: Point, within meters: Double) -> Int? {
        via.indices.min { Self.distance(via[$0], point) < Self.distance(via[$1], point) }
            .flatMap { Self.distance(via[$0], point) <= meters ? $0 : nil }
    }

    static func distance(_ a: Point, _ b: Point) -> Double {
        SpeedBand.haversine(
            PathPoint(latitude: a.latitude, longitude: a.longitude, timestamp: .distantPast),
            PathPoint(latitude: b.latitude, longitude: b.longitude, timestamp: .distantPast))
    }
}
