import Foundation

/// Tests a server and upload token before they are used: an empty batch proves the URL, the token and its
/// `gps:ingest` scope without adding data. Only GeoPulse's own answer counts (a proxy's login page doesn't).
public enum IngestProbe {
    public struct Result: Equatable, Sendable {
        public var ok: Bool
        public var message: String

        public init(ok: Bool, message: String) {
            self.ok = ok
            self.message = message
        }
    }

    public static func request(serverURL: URL, token: String, deviceId: String) -> URLRequest {
        let config = UploadConfig(serverURL: serverURL, token: token, deviceId: deviceId, connectionId: "probe")
        return Uploader.ingestRequest(config: config, body: Data(#"{"points":[]}"#.utf8), timeout: 15)
    }

    public static func classify(_ result: HTTPResult) -> Result {
        switch result.status {
        case 200..<300 where UploadOutcome.isGeoPulseSuccess(result.body):
            return Result(ok: true, message: "Connected. The token can send points.")
        case 200..<300:
            return Result(
                ok: false,
                message: "HTTP \(result.status), but the answer is not from GeoPulse (a proxy login page?). "
                    + "Check the URL.")
        case 300..<400:
            return Result(ok: false, message: "HTTP \(result.status): the server redirects. Use the final GeoPulse URL.")
        case 401: return Result(ok: false, message: "HTTP 401: the token is not valid.")
        case 403: return Result(ok: false, message: "HTTP 403: the token can't send points. It needs the gps:ingest scope.")
        case 404: return Result(ok: false, message: "HTTP 404: no GeoPulse API at this address. Check the URL and any path prefix.")
        default: return Result(ok: false, message: "HTTP \(result.status) from the server.")
        }
    }

    public static func run(serverURL: URL, token: String, deviceId: String, transport: UploadTransport) async -> Result {
        do {
            return classify(try await transport.send(request(serverURL: serverURL, token: token, deviceId: deviceId)))
        } catch {
            return Result(ok: false, message: error.localizedDescription)
        }
    }
}

/// While moving, fixes normally arrive every second or so. Long silence means iOS stopped delivering: restart updates,
/// at most once per cooldown.
public struct MovingWatchdog: Equatable, Sendable {
    public static let silence: TimeInterval = 120
    public static let cooldown: TimeInterval = 300

    public private(set) var lastRestartAt: Date?

    public init(lastRestartAt: Date? = nil) {
        self.lastRestartAt = lastRestartAt
    }

    /// True when updates should restart now; the restart is then counted.
    public mutating func shouldRestart(now: Date, moving: Bool, lastCallbackAt: Date?) -> Bool {
        guard moving, let last = lastCallbackAt, now.timeIntervalSince(last) > Self.silence,
            lastRestartAt.map({ now.timeIntervalSince($0) >= Self.cooldown }) ?? true
        else { return false }
        lastRestartAt = now
        return true
    }
}

/// Today's heartbeats: taken, missed and how late they started (kept in the store under "heartbeat.stats" with these
/// field names). A new day starts from zero.
public struct HeartbeatStats: Codable, Equatable, Sendable {
    public var day: Date
    public var taken = 0
    public var missed = 0
    public var totalDelay: TimeInterval = 0
    public var maxDelay: TimeInterval = 0

    public init(day: Date) {
        self.day = day
    }

    public var averageDelay: TimeInterval? {
        taken + missed > 0 ? totalDelay / Double(taken + missed) : nil
    }

    /// What one heartbeat was: how late it started, how long its burst of precise location ran, and whether it started
    /// more than one interval late (the app was not running when it was due).
    public struct Beat: Equatable, Sendable {
        public var delay: TimeInterval
        public var burst: TimeInterval
        public var late: Bool
    }

    /// `reused`: answered with a fix the app already had (no burst). A burst closed late (the app was suspended)
    /// still ran at most its timeout.
    public static func beat(
        due: Date, startedAt: Date, now: Date, reused: Bool, timeout: TimeInterval,
        interval: TimeInterval
    ) -> Beat {
        let delay = max(0, startedAt.timeIntervalSince(due))
        let burst = reused ? 0 : min(now.timeIntervalSince(startedAt), timeout)
        return Beat(delay: delay, burst: burst, late: interval > 0 && delay > interval)
    }

    /// Counts a heartbeat on `today` (a new day first starts over).
    public mutating func record(_ beat: Beat, taken: Bool, today: Date) {
        if day != today { self = HeartbeatStats(day: today) }
        if taken { self.taken += 1 } else { missed += 1 }
        totalDelay += beat.delay
        maxDelay = max(maxDelay, beat.delay)
    }

    /// The stored stats if they are today's, else a new day.
    public static func restored(_ stored: HeartbeatStats?, today: Date) -> HeartbeatStats {
        guard let stored, stored.day == today else { return HeartbeatStats(day: today) }
        return stored
    }
}

/// Time without points while recording was on (a force-quit, a crash): longer than two heartbeat intervals, and at
/// least 15 minutes, is worth a line in the log.
public enum RecordingGap {
    public static func expected(stationaryIntervalMinutes: Int) -> TimeInterval {
        max(15 * 60, Double(max(1, stationaryIntervalMinutes)) * 120)
    }

    public static func gap(since lastPoint: Date?, now: Date, stationaryIntervalMinutes: Int) -> TimeInterval? {
        guard let lastPoint else { return nil }
        let gap = now.timeIntervalSince(lastPoint)
        return gap > expected(stationaryIntervalMinutes: stationaryIntervalMinutes) ? gap : nil
    }
}

/// How the phone is connected, for deciding when a failed upload is worth another try at once.
public struct NetworkState: Equatable, Sendable {
    public var connected: Bool
    /// What carries the traffic, e.g. "wifi" or "cellular".
    public var interface: String?

    public init(connected: Bool, interface: String?) {
        self.connected = connected
        self.interface = interface
    }

    /// The network came back, or changed (cellular → Wi-Fi: with cellular uploads off, or a dead zone, only now an
    /// upload can work). The first state after a launch is no change.
    public func isWorthARetry(after previous: NetworkState?) -> Bool {
        guard connected, let previous else { return false }
        return !previous.connected || previous.interface != interface
    }
}
