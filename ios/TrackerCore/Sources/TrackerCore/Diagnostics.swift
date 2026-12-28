import Foundation

public enum Diagnostics {
    /// How often the tracker writes a summary line while recording, at the next location callback or timer.
    public static let windowLength: TimeInterval = 15 * 60

    /// "13 m"; "?" for a value that is not a number (never trap on what Core Location delivers).
    public static func meters(_ value: Double) -> String {
        guard value.isFinite, abs(value) < 1e9 else { return "?" }
        return "\(Int(value.rounded())) m"
    }

    /// "42 s", "4 min 12 s", "15 min", "2 h 5 min".
    public static func duration(_ seconds: TimeInterval) -> String {
        guard seconds.isFinite, abs(seconds) < 1e9 else { return "?" }
        let total = max(0, Int(seconds.rounded()))
        if total < 60 { return "\(total) s" }
        if total < 3_600 {
            let minutes = total / 60
            let rest = total % 60
            return rest == 0 ? "\(minutes) min" : "\(minutes) min \(rest) s"
        }
        let hours = total / 3_600
        let minutes = (total % 3_600) / 60
        return minutes == 0 ? "\(hours) h" : "\(hours) h \(minutes) min"
    }
}

/// What happened during one summary window besides the fixes (those are in `FixStats`): heartbeats,
/// uploads and wake events. One log line per window instead of one per event.
public struct DiagnosticsWindow: Equatable, Sendable {
    public var start: Date
    public var heartbeatsTaken = 0
    /// Taken from the stationary stream, without a precise burst.
    public var heartbeatsReused = 0
    public var heartbeatsMissed = 0
    public var heartbeatBestAccuracy: Double?
    public var heartbeatWorstAccuracy: Double?
    public var heartbeatMaxDelay: TimeInterval = 0
    /// Time spent at precise accuracy for heartbeat bursts.
    public var burstSeconds: TimeInterval = 0
    public var uploadedPoints = 0
    public var uploadRuns = 0
    public var failedUploads = 0
    public var significantChanges = 0
    public var visits = 0
    /// The motion watcher (`CLLocationUpdate.liveUpdates` while stationary): updates delivered, time it was
    /// delivering rather than paused by iOS (what costs battery), and how often iOS paused and resumed it.
    public var watcherUpdates = 0
    public var watcherActiveSeconds: TimeInterval = 0
    public var watcherPauses = 0
    public var watcherResumes = 0

    public init(start: Date) {
        self.start = start
    }

    public mutating func recordHeartbeat(
        accuracy: Double?, delay: TimeInterval, burstSeconds: TimeInterval,
        reused: Bool
    ) {
        if let accuracy {
            heartbeatsTaken += 1
            if reused { heartbeatsReused += 1 }
            heartbeatBestAccuracy = min(heartbeatBestAccuracy ?? .infinity, accuracy)
            heartbeatWorstAccuracy = max(heartbeatWorstAccuracy ?? 0, accuracy)
        } else {
            heartbeatsMissed += 1
        }
        heartbeatMaxDelay = max(heartbeatMaxDelay, delay)
        self.burstSeconds += max(0, burstSeconds)
    }

    public func summary(fixes: FixStats, phase: TrackerPhase, end: Date) -> String {
        var sentences: [String] = []
        var head = "Last \(Diagnostics.duration(end.timeIntervalSince(start))), \(phase.rawValue): "
        if fixes.received == 0 {
            head += "no location updates"
            if let last = fixes.lastReceivedAt {
                head += " (the last one was \(Diagnostics.duration(end.timeIntervalSince(last))) ago)"
            }
        } else {
            head += "\(fixes.received) fix\(fixes.received == 1 ? "" : "es")"
            if let best = fixes.bestAccuracy, let worst = fixes.worstAccuracy {
                head += " " + Self.range(best, worst)
            }
            let outcomes = [
                (fixes.stored, "stored"), (fixes.thinned, "thinned"),
                (fixes.coarse, "worse than \(Int(TrackingPolicy.maxPlausibleAccuracy)) m"),
                (fixes.late, "late"), (fixes.stale, "stale"), (fixes.outOfOrder, "out of order"),
                (fixes.jumps, "jumps ignored"),
                (fixes.invalid, "invalid")
            ]
            .filter { $0.0 > 0 }.map { "\($0.0) \($0.1)" }
            if !outcomes.isEmpty { head += " (" + outcomes.joined(separator: ", ") + ")" }
            head += "; longest wait \(Diagnostics.duration(fixes.longestGap))"
        }
        sentences.append(head)

        if heartbeatsTaken + heartbeatsMissed > 0 {
            var text = "Heartbeats: \(heartbeatsTaken) taken"
            if heartbeatsReused > 0 { text += " (\(heartbeatsReused) without a GPS burst)" }
            text += ", \(heartbeatsMissed) missed"
            if let best = heartbeatBestAccuracy, let worst = heartbeatWorstAccuracy { text += ", " + Self.range(best, worst) }
            if heartbeatMaxDelay >= 1 { text += ", up to \(Diagnostics.duration(heartbeatMaxDelay)) late" }
            if burstSeconds >= 1 { text += ", GPS bursts \(Diagnostics.duration(burstSeconds))" }
            sentences.append(text)
        }
        if uploadedPoints > 0 {
            sentences.append(
                "Uploaded \(uploadedPoints) point\(uploadedPoints == 1 ? "" : "s") "
                    + "in \(uploadRuns) run\(uploadRuns == 1 ? "" : "s")")
        }
        if failedUploads > 0 {
            sentences.append("\(failedUploads) failed upload\(failedUploads == 1 ? "" : "s")")
        }
        var wakes: [String] = []
        if significantChanges > 0 {
            wakes.append("\(significantChanges) significant-change fix\(significantChanges == 1 ? "" : "es")")
        }
        if visits > 0 { wakes.append("\(visits) visit report\(visits == 1 ? "" : "s")") }
        if !wakes.isEmpty { sentences.append(wakes.joined(separator: ", ")) }
        if watcherUpdates + watcherPauses + watcherResumes > 0 || watcherActiveSeconds >= 1 {
            func times(_ count: Int) -> String { count == 1 ? "once" : "\(count) times" }
            sentences.append(
                "Motion watcher: \(watcherUpdates) update\(watcherUpdates == 1 ? "" : "s"), "
                    + "active \(Diagnostics.duration(watcherActiveSeconds)), paused \(times(watcherPauses)), "
                    + "resumed \(times(watcherResumes))")
        }
        return sentences.map { $0 + "." }.joined(separator: " ")
    }

    private static func range(_ best: Double, _ worst: Double) -> String {
        func number(_ value: Double) -> String {
            value.isFinite && abs(value) < 1e9 ? String(Int(value.rounded())) : "?"
        }
        let low = number(best)
        let high = number(worst)
        return low == high ? "±\(low) m" : "±\(low)–\(high) m"
    }
}
