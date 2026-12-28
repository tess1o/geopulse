import Foundation

/// Where a replayed trip is at a moment, like the web's trip replay (frontend/src/maps/shared/tripReplayMath.js):
/// the trip plays in its own time, sped up by one of a few presets. Points without time between them (two at
/// the same second) are passed through at once.
public struct TripReplay: Equatable, Sendable {
    public static let speeds = [2, 4, 8, 16, 32]
    public static let defaultSpeed = 4

    public struct Position: Equatable, Sendable {
        public var latitude: Double
        public var longitude: Double
        /// The moment of the trip the position is at.
        public var time: Date
    }

    public let points: [PathPoint]

    /// nil when fewer than two points are in time order with time between them.
    public init?(points: [PathPoint]) {
        let sorted = points.sorted { $0.timestamp < $1.timestamp }
        guard sorted.count >= 2, let first = sorted.first, let last = sorted.last,
            last.timestamp.timeIntervalSince(first.timestamp) > 0
        else { return nil }
        self.points = sorted
    }

    public var start: Date { points[0].timestamp }
    public var duration: TimeInterval { points[points.count - 1].timestamp.timeIntervalSince(start) }

    /// The position `elapsed` seconds of trip time after its start (clamped to the trip).
    public func position(at elapsed: TimeInterval) -> Position {
        let clamped = min(max(elapsed, 0), duration)
        let time = start.addingTimeInterval(clamped)
        // The last point not after `time`; binary search, as this runs every frame.
        var low = 0
        var high = points.count - 1
        while low < high {
            let middle = (low + high + 1) / 2
            if points[middle].timestamp <= time { low = middle } else { high = middle - 1 }
        }
        let from = points[low]
        guard low + 1 < points.count else { return Position(latitude: from.latitude, longitude: from.longitude, time: time) }
        let to = points[low + 1]
        let span = to.timestamp.timeIntervalSince(from.timestamp)
        let progress = span > 0 ? time.timeIntervalSince(from.timestamp) / span : 1
        var longitudeDelta = to.longitude - from.longitude
        // Across the antimeridian the short way round.
        if longitudeDelta > 180 { longitudeDelta -= 360 } else if longitudeDelta < -180 { longitudeDelta += 360 }
        var longitude = from.longitude + longitudeDelta * progress
        if longitude > 180 { longitude -= 360 } else if longitude < -180 { longitude += 360 }
        return Position(latitude: from.latitude + (to.latitude - from.latitude) * progress, longitude: longitude, time: time)
    }

    /// The next elapsed time after `delta` seconds of real time at `speed`.
    public func advance(_ elapsed: TimeInterval, by delta: TimeInterval, speed: Int) -> TimeInterval {
        min(duration, max(0, elapsed) + max(0, delta) * Double(speed))
    }

    /// "4:05" or "1:02:03", like the web's replay clock.
    public static func clock(_ seconds: TimeInterval) -> String {
        let total = max(0, Int(seconds))
        let hours = total / 3600
        let minutes = total / 60 % 60
        let rest = total % 60
        return hours > 0 ? String(format: "%d:%02d:%02d", hours, minutes, rest) : String(format: "%d:%02d", minutes, rest)
    }
}
