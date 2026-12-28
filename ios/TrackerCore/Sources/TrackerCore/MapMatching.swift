import Foundation

/// What the server did with a trip's road matching (`POST /api/v1/map-matching-jobs`).
public struct MapMatchedTrip: Decodable, Equatable, Sendable {
    public struct Point: Decodable, Equatable, Sendable {
        public var latitude: Double
        public var longitude: Double

        public init(latitude: Double, longitude: Double) {
            self.latitude = latitude
            self.longitude = longitude
        }
    }

    public struct Message: Decodable, Equatable, Sendable {
        public var key: String?
        public var fallback: String?
    }

    public var tripId: Int64
    /// QUEUED, PROCESSING, COMPLETED, FAILED, SKIPPED or UNAVAILABLE.
    public var status: String
    public var targetId: Int64?
    public var pollAfterMs: Int?
    public var segments: [[Point]]?
    public var error: Message?

    public init(
        tripId: Int64, status: String, targetId: Int64? = nil, pollAfterMs: Int? = nil,
        segments: [[Point]]? = nil, error: Message? = nil
    ) {
        self.tripId = tripId
        self.status = status
        self.targetId = targetId
        self.pollAfterMs = pollAfterMs
        self.segments = segments
        self.error = error
    }

    public var isPending: Bool { status == "QUEUED" || status == "PROCESSING" }
    public var isMatched: Bool { status == "COMPLETED" && !(segments ?? []).allSatisfy(\.isEmpty) }
}

public struct MapMatchingResolution: Decodable, Equatable, Sendable {
    public var enabled: Bool
    public var trips: [MapMatchedTrip]
}

/// Road matching on the timeline, ported from the web (frontend/src/utils/mapMatchingPathData.js,
/// mapMatchingPolling.js, composables/useTimelineMapMatching.js).
public enum MapMatching {
    public static let batchSize = 100
    public static let terminal: Set<String> = ["COMPLETED", "FAILED", "SKIPPED", "UNAVAILABLE"]

    /// A trip of the shown days.
    public struct Trip: Equatable, Sendable {
        public var id: Int64
        public var start: Date
        public var end: Date
        public var movement: String

        public init(id: Int64, start: Date, end: Date, movement: String) {
            self.id = id
            self.start = start
            self.end = end
            self.movement = movement
        }
    }

    /// The user's movement names in the web's spelling ("WALKING" → "WALK").
    public static func normalizedMovement(_ value: String) -> String {
        let upper = value.trimmingCharacters(in: .whitespaces).uppercased()
        return ["WALKING": "WALK", "RUN": "RUNNING", "CYCLING": "BICYCLE", "BIKE": "BICYCLE", "DRIVING": "CAR"][upper] ?? upper
    }

    /// The trips to match: all but the movement types the user excluded.
    public static func eligible(_ trips: [Trip], excluded: [String]) -> [Trip] {
        let skip = Set(excluded.map(normalizedMovement))
        return trips.filter { !skip.contains(normalizedMovement($0.movement)) }
    }

    /// Newer answers replace older ones per trip.
    public static func merge(_ existing: [Int64: MapMatchedTrip], _ incoming: [MapMatchedTrip]) -> [Int64: MapMatchedTrip] {
        var merged = existing
        for trip in incoming {
            var next = trip
            // A status answer may leave out what the first answer said (e.g. no segments while queued).
            if next.segments == nil { next.segments = merged[trip.tripId]?.segments }
            merged[trip.tripId] = next
        }
        return merged
    }

    /// Every trip has a final answer: only then the matched routes are drawn (no reshuffling while some wait).
    public static func settled(_ tripIds: [Int64], _ resolved: [Int64: MapMatchedTrip]) -> Bool {
        !tripIds.isEmpty && tripIds.allSatisfy { resolved[$0].map { terminal.contains($0.status) } ?? false }
    }

    /// When to ask again: what the server suggests, else 2.5 s growing to 15 s.
    public static func pollDelay(_ pending: [MapMatchedTrip], attempt: Int) -> TimeInterval {
        let server = pending.compactMap(\.pollAfterMs).filter { $0 > 0 }.min()
        if let server { return Double(server) / 1000 }
        return min(15, 2.5 * pow(1.5, Double(max(0, attempt))))
    }

    /// Matched vertices get times spread evenly over the trip, so speed and day colors still work on them.
    public static func timestamped(_ segments: [[MapMatchedTrip.Point]], start: Date, end: Date) -> [[PathPoint]] {
        let total = segments.reduce(0) { $0 + $1.count }
        guard total > 0 else { return [] }
        let duration = max(0, end.timeIntervalSince(start))
        let last = Double(max(1, total - 1))
        var index = 0.0
        return segments.filter { !$0.isEmpty }.map { segment in
            segment.map { point in
                defer { index += 1 }
                return PathPoint(
                    latitude: point.latitude, longitude: point.longitude,
                    timestamp: start.addingTimeInterval(duration * index / last))
            }
        }
    }

    /// The path to draw with matched routes, like the web: each trip as matched (or its own GPS points when it
    /// has no match), plus the recorded points between consecutive trips; time order.
    public static func activePath(raw: [[PathPoint]], trips: [Trip], matched: [Int64: MapMatchedTrip]) -> [[PathPoint]] {
        let sortedTrips = trips.sorted { $0.start < $1.start }
        var matchedSegments: [[PathPoint]] = []
        var endpoints: [Int64: (first: PathPoint, last: PathPoint)] = [:]
        for trip in sortedTrips {
            guard let result = matched[trip.id], result.isMatched, let segments = result.segments else { continue }
            let stamped = timestamped(segments, start: trip.start, end: trip.end)
            if let first = stamped.first?.first, let last = stamped.last?.last { endpoints[trip.id] = (first, last) }
            matchedSegments += stamped
        }
        guard !matchedSegments.isEmpty else { return raw }
        let points = raw.flatMap { $0 }.sorted { $0.timestamp < $1.timestamp }
        var fallback: [[PathPoint]] = []
        for trip in sortedTrips where matched[trip.id]?.isMatched != true {
            let own = points.filter { $0.timestamp >= trip.start && $0.timestamp <= trip.end }
            guard own.count >= 2 else { continue }
            fallback.append(own)
            endpoints[trip.id] = (own[0], own[own.count - 1])
        }
        var connectors: [[PathPoint]] = []
        for (current, next) in zip(sortedTrips, sortedTrips.dropFirst()) where current.end <= next.start {
            guard let from = endpoints[current.id], let to = endpoints[next.id] else { continue }
            let between = points.filter { $0.timestamp > current.end && $0.timestamp < next.start }
            guard !between.isEmpty else { continue }
            connectors.append([from.last] + between + [to.first])
        }
        return (fallback + connectors + matchedSegments)
            .filter { !$0.isEmpty }
            .sorted { ($0.first?.timestamp ?? .distantPast) < ($1.first?.timestamp ?? .distantPast) }
    }
}

extension MapMatching {
    /// The trips of the shown items, once each (an overnight trip shows on two days).
    public static func trips(of entries: [TimelineEntry]) -> [Trip] {
        var seen = Set<Int64>()
        return entries.compactMap { entry in
            guard case let .trip(movement, _, _, _, _, _) = entry.kind, let id = entry.serverId,
                seen.insert(id).inserted
            else { return nil }
            return Trip(id: id, start: entry.start, end: entry.end, movement: movement)
        }
    }

    /// The trips to match: not routes drawn by hand, and not the excluded movement types (like the web).
    public static func eligible(_ entries: [TimelineEntry], excluded: [String]) -> [Trip] {
        let manual = Set(entries.filter(\.manualRoute).compactMap(\.serverId))
        return eligible(trips(of: entries).filter { !manual.contains($0.id) }, excluded: excluded)
    }
}
