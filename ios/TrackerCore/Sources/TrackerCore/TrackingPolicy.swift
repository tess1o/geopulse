import Foundation

/// Reasons the tracker asks the uploader to run.
public enum UploadReason: String, Sendable {
    case newPoint
    case heartbeat
    case stateChange
    case foreground
    case network
    case manual
    case background
    case timer
}

public enum TrackerAction: Equatable, Sendable {
    case apply(LocationProfile)
    case store(Fix, PointTrigger)
    /// Arm the departure region around the stay.
    case monitorStay(latitude: Double, longitude: Double, radius: Double)
    case stopMonitoringStay
    case phaseChanged(TrackerPhase)
    /// A heartbeat finished. `fix` is nil when no fresh fix arrived before the timeout (a missed heartbeat).
    /// `reused` means a fresh fix of the stationary stream was taken instead of a precise burst.
    case heartbeatFinished(due: Date, startedAt: Date, fix: Fix?, reused: Bool = false)
    case requestUpload(UploadReason)
    /// A line for the event log: why the tracker changed state.
    case note(String)
    /// A line for the event log that is not a state change (no summary is closed for it).
    case log(String)
}

/// A confirmed stay, saved so that a relaunch (after iOS ends the app while it is stationary) resumes it with a
/// short position check instead of detecting it again from five minutes of moving updates.
public struct SavedStay: Codable, Equatable, Sendable {
    public var latitude: Double
    public var longitude: Double
    public var accuracy: Double
    /// When the stay was detected.
    public var since: Date

    public init(latitude: Double, longitude: Double, accuracy: Double, since: Date) {
        self.latitude = latitude
        self.longitude = longitude
        self.accuracy = accuracy
        self.since = since
    }
}

/// What happened to the fixes the tracker received since `since`, for the periodic log summary.
public struct FixStats: Equatable, Sendable {
    public var since: Date?
    /// Every standard fix delivered, whatever happened to it.
    public var received = 0
    public var stored = 0
    /// Moving fixes not stored because they were too close in distance and time to the last stored point.
    public var thinned = 0
    /// Worse than `TrackingPolicy.maxPlausibleAccuracy`.
    public var coarse = 0
    /// Older than `TrackingPolicy.maxLateFixAge` when delivered (cached fixes).
    public var stale = 0
    /// Negative accuracy, coordinates out of range, or a timestamp in the future.
    public var invalid = 0
    /// Not newer than the last stored point.
    public var outOfOrder = 0
    /// Too far from the fix before to be real (see `TrackingPolicy.maxPlausibleSpeed`).
    public var jumps = 0
    /// Delivered more than `maxFixAge` late but still stored or thinned.
    public var late = 0
    public var bestAccuracy: Double?
    public var worstAccuracy: Double?
    /// The longest time between two deliveries (the wall-clock time the app received them).
    public var longestGap: TimeInterval = 0
    public var lastReceivedAt: Date?

    public init(since: Date? = nil, lastReceivedAt: Date? = nil) {
        self.since = since
        self.lastReceivedAt = lastReceivedAt
    }
}

/// The tracking state machine: MOVING ⇄ STATIONARY, with heartbeats while stationary.
///
/// Pure value type: the caller feeds it fixes, region exits and ticks with the current time, and carries
/// out the returned actions. It never reads the clock, so tests drive it with fixed dates.
/// Design: docs/design/ios-native-app.md, "One engine that never stops".
public struct TrackingPolicy: Sendable {
    /// Fixes older than this when delivered don't change the state (stillness, departures, heartbeats).
    public static let maxFixAge: TimeInterval = 10
    /// While moving, a fix delivered up to this late is still stored at its own time (e.g. queued while
    /// the app could not run). Older ones are cached fixes and are ignored.
    public static let maxLateFixAge: TimeInterval = 300
    /// Fixes worse than this are never stored: they are useless for any timeline (cell-tower fixes,
    /// approximate location). Everything better goes to the server, whose own filters decide.
    public static let maxPlausibleAccuracy: Double = 200
    /// Stationary fixes worse than this can't prove a departure.
    public static let maxDepartureAccuracy: Double = 1_000
    /// A significant-change fix older than this is no evidence of a departure.
    public static let maxWakeFixAge: TimeInterval = 120
    /// A stay found from fewer fixes than this, or whose last fix is older than `maxStillEvidenceAge`, is
    /// provisional: the next good fix away from it ends it even inside the radius.
    /// A gap longer than this between two supporting fixes (a tunnel, a suspension) also makes the stay provisional.
    public static let minStillFixes = 3
    public static let maxStillEvidenceAge: TimeInterval = 60
    public static let maxStillEvidenceGap: TimeInterval = 120
    /// A fix at least this many times more accurate than a rough last stored point (≥ 50 m) is stored even
    /// within the moving distance and time: the first GPS fix after a cell or Wi-Fi one.
    public static let accuracyImprovementFactor = 3.0
    /// A timestamp this far ahead of the clock is invalid.
    private static let maxFutureSkew: TimeInterval = 5
    /// Faster than an airliner, beyond both fixes' accuracy: the newer fix is a jump and is ignored.
    public static let maxPlausibleSpeed = 400.0
    /// A fix that reports its own speed (GPS) may move at most this many times faster than that, and at least
    /// `minJumpSpeed`, within `maxReportedSpeedGap` of the fix before.
    public static let reportedSpeedFactor = 5.0
    public static let minJumpSpeed = 20.0
    public static let maxReportedSpeedGap: TimeInterval = 300
    /// Jumps that agree with each other for this long, in at least `minJumpsToReanchor` fixes, are the real
    /// position: the fix they were measured against was the wrong one.
    public static let reanchorAfter: TimeInterval = 30
    public static let minJumpsToReanchor = 3
    /// A position check of a stay (after a relaunch or another wake) runs updates at most this long. A background
    /// refresh gets about 30 s in all, and the point still has to be uploaded.
    public static let stayCheckTimeout: TimeInterval = 20
    /// With heartbeats off, a wake during a stay stores the current position, but wakes often come together (a visit
    /// and a significant change): at most one point per this time.
    public static let wakePointInterval: TimeInterval = 10 * 60
    /// The check ends at the first fix this accurate, else it takes the best one it got: the server's timeline leaves
    /// out rough points (60 m by default), and Wi-Fi fixes indoors are about 65 m.
    public static let wakePointAccuracy: Double = 50

    public private(set) var settings: TrackerSettings
    public private(set) var phase: TrackerPhase = .idle
    public private(set) var nextHeartbeatAt: Date?
    public private(set) var stayCenter: Fix?
    public private(set) var lastStored: Fix?

    public private(set) var fixStats = FixStats()
    /// The newest fix that was not a jump: the next fix is checked against it. Kept across state changes.
    private var reference: Fix?
    /// The first jump of the current run, and how many fixes the run has.
    private var jumpRunStart: Fix?
    private var jumpRunCount = 0
    /// A confirmed stay ends only at the second fix outside it in a row: one far fix is often a wrong
    /// Wi-Fi position. This is the first one.
    private var pendingDeparture: Fix?
    /// When the current stay began; a visit that ended before it belongs to an earlier stay.
    private var stayStartedAt: Date?
    /// The stay was found from too little evidence (see `minStillFixes`).
    private var stayIsProvisional = false
    /// The newest fix the stay was found from: only a newer one can confirm a provisional stay.
    private var stayEvidenceAt: Date?
    /// The newest fresh stationary fix that meets the heartbeat target: a due heartbeat can use it
    /// instead of a precise burst.
    private var stationaryCandidate: Fix?

    /// Start of the current stillness window while moving, the most accurate and the latest fix in it,
    /// and how many fixes support it.
    private var stillSince: Fix?
    private var stillBest: Fix?
    private var stillLast: Fix?
    private var stillCount = 0
    private var stillLongestGap: TimeInterval = 0
    /// Late fixes from before this were cached before recording (re)started and are not stored.
    private var recordingStartedAt: Date?

    private var burstStartedAt: Date?
    private var burstDue: Date?
    private var burstBest: Fix?

    /// The stay is being checked: updates run until a usable fix shows where the phone is.
    private var stayCheck: StayCheck?

    private struct StayCheck {
        let startedAt: Date
        /// The app was relaunched (the motion watcher waits for the check); else it was running and got a wake.
        let afterRelaunch: Bool
        /// Store the position as a `wake` point.
        let storesPoint: Bool
        var best: Fix?
    }
    /// The stay just left, what reported the departure and when: the first point stored after it is logged with its
    /// distance from the stay, which is how much of the trip was missed.
    private var departureTrace: (center: Fix, signal: String, at: Date)?
    /// When the phase last became MOVING: the wait for the first fix is measured from here, not from the last
    /// fix before a stay without updates.
    private var movingSince: Date?

    public init(settings: TrackerSettings) {
        self.settings = settings
    }

    // MARK: - Inputs

    /// Recording starts (or resumes after a relaunch). Always starts as MOVING, so the first fixes are
    /// recorded and the stay, if any, is detected again from fresh fixes.
    /// `lastStored` is the newest point already in the queue (e.g. from before a relaunch), so thinning and the
    /// out-of-order check continue from it.
    /// With `resume`, a stay saved before the relaunch: it continues as STATIONARY after a position check of at
    /// most `stayCheckTimeout` (a departure while the app was not running is found by that check).
    public mutating func start(
        now: Date, lastStored: Fix? = nil, recordingSince: Date? = nil, resume: SavedStay? = nil
    ) -> [TrackerAction] {
        resetTransientState()
        departureTrace = nil
        if let lastStored, self.lastStored.map({ lastStored.timestamp > $0.timestamp }) ?? true {
            self.lastStored = lastStored
        }
        if let lastStored, reference.map({ lastStored.timestamp > $0.timestamp }) ?? true {
            reference = lastStored
        }
        jumpRunStart = nil
        jumpRunCount = 0
        recordingStartedAt = recordingSince ?? now
        fixStats = FixStats(since: now, lastReceivedAt: fixStats.lastReceivedAt)
        if let resume {
            return resumeStay(resume, now: now)
        }
        phase = .moving
        movingSince = now
        return [.phaseChanged(.moving), .stopMonitoringStay, .apply(movingProfile)]
    }

    private mutating func resumeStay(_ saved: SavedStay, now: Date) -> [TrackerAction] {
        let center = Fix(
            timestamp: saved.since, latitude: saved.latitude, longitude: saved.longitude,
            horizontalAccuracy: saved.accuracy)
        phase = .stationary
        stayCenter = center
        stayStartedAt = saved.since
        stayCheck = StayCheck(startedAt: now, afterRelaunch: true, storesPoint: wakePointIsDue(now: now))
        nextHeartbeatAt = firstHeartbeat(now: now)
        return [
            .note(
                "Resumed the stay that began \(Diagnostics.duration(max(0, now.timeIntervalSince(saved.since)))) ago "
                    + "after a relaunch: checking the position for up to \(Int(Self.stayCheckTimeout)) s"),
            .phaseChanged(.stationary),
            .monitorStay(latitude: center.latitude, longitude: center.longitude, radius: settings.stationaryRadiusMeters),
            .apply(stationaryProfile)
        ]
    }

    /// The stay to save for a relaunch: only a confirmed one (a provisional stay is found again quickly).
    public var savedStay: SavedStay? {
        guard phase == .stationary || phase == .heartbeat, !stayIsProvisional, let center = stayCenter,
            let since = stayStartedAt
        else { return nil }
        return SavedStay(
            latitude: center.latitude, longitude: center.longitude, accuracy: center.horizontalAccuracy, since: since)
    }

    /// Whether the app should watch for motion: stationary with standard updates off, so only the safety nets and
    /// the motion watcher can notice a departure.
    public var wantsMotionWatcher: Bool {
        // A check after a wake doesn't stop the watcher: starting it again costs another run of updates.
        phase == .stationary && !(stayCheck?.afterRelaunch ?? false) && stayProfile == .off
    }

    /// Whether updates run to find the current position of a stay.
    public var isCheckingStay: Bool { stayCheck != nil }

    /// iOS woke the app (background refresh, visit, significant change) or the user opened it: with heartbeats off,
    /// take and store the current position, so a long stay doesn't look like missing data on the server.
    public mutating func wokenUp(now: Date) -> [TrackerAction] {
        guard phase == .stationary, !stayIsProvisional, stayCheck == nil, wakePointIsDue(now: now) else { return [] }
        stayCheck = StayCheck(startedAt: now, afterRelaunch: false, storesPoint: true)
        return [.apply(stationaryProfile)]
    }

    public mutating func stop() -> [TrackerAction] {
        resetTransientState()
        departureTrace = nil
        phase = .idle
        return [.phaseChanged(.idle), .stopMonitoringStay, .apply(.off)]
    }

    public mutating func update(settings newSettings: TrackerSettings, now: Date) -> [TrackerAction] {
        let old = settings
        settings = newSettings
        switch phase {
        case .idle:
            return []
        case .moving:
            return [.apply(movingProfile)]
        case .heartbeat:
            // Heartbeats switched off mid-burst: end it now (keeping its best fix), don't schedule another.
            return newSettings.stationaryIntervalMinutes == 0 ? finishHeartbeat(now: now) : []
        case .stationary:
            var actions: [TrackerAction] = []
            if old.stationaryIntervalMinutes != newSettings.stationaryIntervalMinutes {
                nextHeartbeatAt = firstHeartbeat(now: now)
            }
            if let center = stayCenter, old.stationaryRadiusMeters != newSettings.stationaryRadiusMeters {
                actions.append(
                    .monitorStay(
                        latitude: center.latitude, longitude: center.longitude,
                        radius: newSettings.stationaryRadiusMeters))
            }
            actions.append(.apply(stationaryProfile))
            return actions
        }
    }

    /// The statistics since the last call, and a fresh window from `now`.
    public mutating func takeFixStats(now: Date) -> FixStats {
        let stats = fixStats
        fixStats = FixStats(since: now, lastReceivedAt: stats.lastReceivedAt)
        return stats
    }

    public mutating func handle(_ fix: Fix, now: Date) -> [TrackerAction] {
        record(received: fix, now: now)
        guard phase != .idle else { return [] }
        guard Self.isValid(fix, now: now) else {
            fixStats.invalid += 1
            return []
        }
        guard !isJump(fix) else {
            fixStats.jumps += 1
            return []
        }
        let age = now.timeIntervalSince(fix.timestamp)
        let actions: [TrackerAction]
        if age > Self.maxFixAge {
            guard phase == .moving, age <= Self.maxLateFixAge,
                recordingStartedAt.map({ fix.timestamp >= $0 }) ?? true
            else {
                fixStats.stale += 1
                return []
            }
            fixStats.late += 1
            actions = storeMovingIfNeeded(fix)
        } else {
            actions = handleFresh(fix, now: now)
        }
        // The first fix outside a stay is not trusted yet: the next fix is still judged from the stay.
        if pendingDeparture != fix { acceptAsReference(fix) }
        return actions
    }

    private mutating func handleFresh(_ fix: Fix, now: Date) -> [TrackerAction] {
        switch phase {
        case .idle:
            return []
        case .moving:
            return handleMoving(fix, now: now)
        case .stationary:
            let wasProvisional = stayIsProvisional
            let checking = stayCheck
            switch departure(fix) {
            case .stays: break
            case .pending: return []
            case .leaves(let first):
                let source = departureSource(first, fix)
                return becomeMoving(
                    departureFix: first,
                    reason: departureReason(first, source: checking == nil ? source : "the position check (\(source))"),
                    signal: checking == nil ? "a fix" : "the position check", now: now)
                    + handleMoving(fix, now: now)
            }
            if let checking {
                if checking.best.map({ fix.horizontalAccuracy < $0.horizontalAccuracy }) ?? true { stayCheck?.best = fix }
                let enough = checking.storesPoint ? fix.horizontalAccuracy <= Self.wakePointAccuracy : supportsStillness(fix)
                return enough ? finishStayCheck(now: now) : []
            }
            if fix.horizontalAccuracy <= settings.heartbeatAccuracyTargetMeters,
                lastStored.map({ fix.timestamp > $0.timestamp }) ?? true
            {
                stationaryCandidate = fix
            }
            if wasProvisional, !stayIsProvisional {
                let distance = stayCenter.map { Int($0.distance(to: fix).rounded()) } ?? 0
                return [
                    .note("Stay confirmed: a fix \(distance) m from the center (±\(Int(fix.horizontalAccuracy)) m)"),
                    .apply(stationaryProfile)
                ]
            }
            return []
        case .heartbeat:
            guard let started = burstStartedAt else { return [] }
            let deadline = started.addingTimeInterval(settings.heartbeatTimeoutSeconds)
            // The burst's time is up (e.g. the app was suspended): close it first, then treat this fix
            // as an ordinary one, so it is never counted for the old heartbeat.
            if now >= deadline {
                return finishHeartbeat(now: now) + handleFresh(fix, now: now)
            }
            guard fix.timestamp >= started, fix.timestamp <= deadline else { return [] }
            // A departure proven by the burst's fixes ends it at once, even by fixes too coarse to store.
            switch departure(fix) {
            case .stays: break
            case .pending: return []
            case .leaves(let first):
                let usable = [first, burstBest].compactMap { $0 }
                    .filter { $0.horizontalAccuracy <= Self.maxPlausibleAccuracy }
                    .min { $0.horizontalAccuracy < $1.horizontalAccuracy }
                let finished = TrackerAction.heartbeatFinished(due: burstDue ?? now, startedAt: started, fix: usable)
                return [finished]
                    + becomeMoving(
                        departureFix: first, reason: departureReason(first, source: departureSource(first, fix, burst: true)),
                        signal: "the heartbeat", now: now)
                    + handleMoving(fix, now: now)
            }
            if burstBest == nil || fix.horizontalAccuracy < burstBest!.horizontalAccuracy {
                burstBest = fix
            }
            if fix.horizontalAccuracy <= settings.heartbeatAccuracyTargetMeters {
                return finishHeartbeat(now: now)
            }
            return []
        }
    }

    /// Called from the timer and after every location callback: runs whatever deadline has passed.
    public mutating func tick(now: Date) -> [TrackerAction] {
        switch phase {
        case .idle:
            return []
        case .moving:
            if let since = stillSince, now.timeIntervalSince(since.timestamp) >= stationaryTime {
                return becomeStationary(now: now)
            }
            return []
        case .stationary:
            if let check = stayCheck, now.timeIntervalSince(check.startedAt) >= Self.stayCheckTimeout {
                return finishStayCheck(now: now) + tick(now: now)
            }
            if let due = nextHeartbeatAt, now >= due {
                if let candidate = stationaryCandidate, now.timeIntervalSince(candidate.timestamp) <= Self.maxFixAge,
                    candidate.horizontalAccuracy <= settings.heartbeatAccuracyTargetMeters,
                    lastStored.map({ candidate.timestamp > $0.timestamp }) ?? true
                {
                    return reuseForHeartbeat(candidate, now: now)
                }
                return beginHeartbeat(now: now)
            }
            return []
        case .heartbeat:
            if let started = burstStartedAt, now.timeIntervalSince(started) >= settings.heartbeatTimeoutSeconds {
                return finishHeartbeat(now: now)
            }
            return []
        }
    }

    /// The departure region fired.
    public mutating func stayExited(now: Date) -> [TrackerAction] {
        guard phase == .stationary || phase == .heartbeat else { return [] }
        return becomeMoving(departureFix: nil, reason: "Now moving: left the stay region", signal: "the region exit", now: now)
    }

    /// A significant-change fix: never stored, but proof of a departure when it is clearly outside the stay.
    /// With heartbeats off it is the only fix the app gets while stationary.
    public mutating func wakeFix(_ fix: Fix, now: Date) -> [TrackerAction] {
        guard phase == .stationary || phase == .heartbeat, Self.isValid(fix, now: now),
            now.timeIntervalSince(fix.timestamp) <= Self.maxWakeFixAge, hasLeftStay(fix)
        else { return [] }
        return becomeMoving(
            departureFix: nil, reason: departureReason(fix, source: "a significant-change fix"),
            signal: "the significant-change fix", now: now)
    }

    /// A fix from the motion watcher (Core Location's own stationary detection, running while standard updates are
    /// off): a departure needs two fresh fixes outside the stay in a row, like standard fixes; the first is stored.
    public mutating func watcherFix(_ fix: Fix, now: Date) -> [TrackerAction] {
        guard phase == .stationary, Self.isValid(fix, now: now), now.timeIntervalSince(fix.timestamp) <= Self.maxFixAge
        else { return [] }
        switch departure(fix) {
        case .stays:
            // The phone moved a little and iOS delivered its position anyway: a wake point for free.
            guard fix.horizontalAccuracy <= Self.wakePointAccuracy else { return [] }
            if stayCheck != nil {
                stayCheck?.best = fix
                return finishStayCheck(now: now)
            }
            return wakePointIsDue(now: now) ? storeWakePoint(fix) : []
        case .pending:
            return []
        case .leaves(let first):
            return becomeMoving(
                departureFix: first, reason: departureReason(first, source: "the motion watcher"),
                signal: "the motion watcher", now: now)
                + handleMoving(fix, now: now)
        }
    }

    /// iOS reported the end of a visit. Only a visit at this stay that ended after it began counts: visits
    /// arrive late, and an old one must not end the current stay.
    public mutating func visitDeparted(
        latitude: Double, longitude: Double, accuracy: Double, departure: Date,
        now: Date
    ) -> [TrackerAction] {
        guard phase == .stationary || phase == .heartbeat, let center = stayCenter,
            let started = stayStartedAt, departure >= started
        else { return [] }
        let visit = Fix(
            timestamp: departure, latitude: latitude, longitude: longitude,
            horizontalAccuracy: max(0, accuracy))
        let distance = center.distance(to: visit)
        guard distance <= settings.stationaryRadiusMeters + max(0, accuracy) + 100 else { return [] }
        return becomeMoving(
            departureFix: nil, reason: "Now moving: iOS reported leaving this place", signal: "the visit report", now: now)
    }

    /// What Core Location should be doing in the current phase.
    public var currentProfile: LocationProfile {
        switch phase {
        case .idle: return .off
        case .moving: return movingProfile
        case .stationary: return stationaryProfile
        case .heartbeat: return .updates(.best)
        }
    }

    /// When `tick` next has something to do.
    public func nextWakeup() -> Date? {
        switch phase {
        case .idle:
            return nil
        case .moving:
            return stillSince.map { $0.timestamp.addingTimeInterval(stationaryTime) }
        case .stationary:
            let checkDeadline = stayCheck.map { $0.startedAt.addingTimeInterval(Self.stayCheckTimeout) }
            return [nextHeartbeatAt, checkDeadline].compactMap { $0 }.min()
        case .heartbeat:
            return burstStartedAt.map { $0.addingTimeInterval(settings.heartbeatTimeoutSeconds) }
        }
    }

    // MARK: - Moving

    private mutating func handleMoving(_ fix: Fix, now: Date) -> [TrackerAction] {
        var actions = storeMovingIfNeeded(fix)

        // Indoors, Wi-Fi fixes of ~65 m are normal: let them count for small radii as well.
        if supportsStillness(fix) {
            if let since = stillSince, since.distance(to: fix) <= max(settings.stationaryRadiusMeters, fix.horizontalAccuracy) {
                if stillBest == nil || fix.horizontalAccuracy < stillBest!.horizontalAccuracy {
                    stillBest = fix
                }
                // The same fix delivered again is no new evidence.
                if let last = stillLast, fix.timestamp > last.timestamp {
                    stillLongestGap = max(stillLongestGap, fix.timestamp.timeIntervalSince(last.timestamp))
                    stillLast = fix
                    stillCount += 1
                }
                if fix.timestamp.timeIntervalSince(since.timestamp) >= stationaryTime {
                    actions += becomeStationary(now: now)
                }
            } else {
                startStillness(at: fix)
            }
        }
        return actions
    }

    private mutating func storeMovingIfNeeded(_ fix: Fix) -> [TrackerAction] {
        guard fix.horizontalAccuracy <= Self.maxPlausibleAccuracy else {
            fixStats.coarse += 1
            return []
        }
        if let last = lastStored, fix.timestamp <= last.timestamp {
            fixStats.outOfOrder += 1
            return []
        }
        guard shouldStoreMoving(fix) || isMuchBetter(fix) else {
            fixStats.thinned += 1
            return []
        }
        lastStored = fix
        fixStats.stored += 1
        return [.store(fix, .moving)] + traceDeparture(fix)
    }

    /// The first point stored after a departure: how far from the stay it was, i.e. how much of the trip was missed.
    private mutating func traceDeparture(_ fix: Fix) -> [TrackerAction] {
        guard let trace = departureTrace else { return [] }
        departureTrace = nil
        let delay = fix.timestamp.timeIntervalSince(trace.at)
        let when =
            delay >= 0
            ? "\(Diagnostics.duration(delay)) after \(trace.signal)" : "\(Diagnostics.duration(-delay)) before \(trace.signal)"
        return [
            .log(
                "First point after leaving the stay: \(Int(trace.center.distance(to: fix).rounded())) m from its center "
                    + "(±\(Int(fix.horizontalAccuracy)) m), \(when)")
        ]
    }

    private func isMuchBetter(_ fix: Fix) -> Bool {
        guard let last = lastStored, last.horizontalAccuracy >= 50 else { return false }
        return fix.horizontalAccuracy * Self.accuracyImprovementFactor <= last.horizontalAccuracy
    }

    private func supportsStillness(_ fix: Fix) -> Bool {
        fix.horizontalAccuracy <= max(settings.stationaryRadiusMeters, 100)
    }

    private mutating func startStillness(at fix: Fix) {
        stillSince = fix
        stillBest = fix
        stillLast = fix
        stillCount = 1
        stillLongestGap = 0
    }

    private func shouldStoreMoving(_ fix: Fix) -> Bool {
        guard let last = lastStored else { return true }
        if last.distance(to: fix) >= settings.movingDistanceMeters { return true }
        let maxInterval = settings.movingMaxIntervalSeconds
        return maxInterval > 0 && fix.timestamp.timeIntervalSince(last.timestamp) >= maxInterval
    }

    // MARK: - Transitions

    private mutating func becomeStationary(now: Date) -> [TrackerAction] {
        let center = stillBest ?? stillSince
        let count = stillCount
        let evidenceAge = stillLast.map { now.timeIntervalSince($0.timestamp) } ?? .infinity
        let longestGap = stillLongestGap
        let evidenceAt = stillLast?.timestamp
        let provisional =
            count < Self.minStillFixes || evidenceAge > Self.maxStillEvidenceAge
            || longestGap > Self.maxStillEvidenceGap
        resetTransientState()
        departureTrace = nil
        movingSince = nil
        phase = .stationary
        stayCenter = center
        stayStartedAt = now
        stayIsProvisional = provisional
        stayEvidenceAt = evidenceAt
        nextHeartbeatAt = firstHeartbeat(now: now)

        var note =
            "Now stationary: \(Self.minutes(stationaryTime)) within \(Int(settings.stationaryRadiusMeters)) m "
            + "(\(count) fix\(count == 1 ? "" : "es")"
        if let center { note += ", center ±\(Int(center.horizontalAccuracy)) m" }
        note += ")"
        if provisional {
            let why =
                evidenceAge > Self.maxStillEvidenceAge
                ? "no fix for the last \(Int(evidenceAge)) s"
                : longestGap > Self.maxStillEvidenceGap
                    ? "a \(Int(longestGap)) s gap between fixes"
                    : "few fixes"
            note += "; \(why), so the next good fix away from here ends it"
        }
        var actions: [TrackerAction] = [.note(note), .phaseChanged(.stationary)]
        if let center {
            actions.append(
                .monitorStay(
                    latitude: center.latitude, longitude: center.longitude,
                    radius: settings.stationaryRadiusMeters))
        }
        actions.append(.apply(stationaryProfile))
        actions.append(.requestUpload(.stateChange))
        return actions
    }

    private mutating func becomeMoving(departureFix: Fix?, reason: String, signal: String, now: Date) -> [TrackerAction] {
        let stay = stayCenter
        resetTransientState()
        departureTrace = stay.map { ($0, signal, now) }
        movingSince = now
        phase = .moving
        var actions: [TrackerAction] = [.note(reason), .phaseChanged(.moving), .stopMonitoringStay, .apply(movingProfile)]
        if let fix = departureFix {
            if fix.horizontalAccuracy <= Self.maxPlausibleAccuracy,
                lastStored.map({ fix.timestamp > $0.timestamp }) ?? true
            {
                lastStored = fix
                fixStats.stored += 1
                actions.append(.store(fix, .departure))
                actions += traceDeparture(fix)
                actions.append(.requestUpload(.stateChange))
            } else if fix.horizontalAccuracy > Self.maxPlausibleAccuracy {
                fixStats.coarse += 1
            }
            if supportsStillness(fix) { startStillness(at: fix) }
        }
        return actions
    }

    // MARK: - Position checks of a stay

    /// Whether a wake should store the current position: heartbeats are off (they store their own points) and the last
    /// point is old enough.
    private func wakePointIsDue(now: Date) -> Bool {
        settings.stationaryIntervalMinutes == 0
            && lastStored.map { now.timeIntervalSince($0.timestamp) >= Self.wakePointInterval } ?? true
    }

    /// The check has a good fix or ran out of time: the phone is still at the stay (a departure ends it elsewhere).
    private mutating func finishStayCheck(now: Date) -> [TrackerAction] {
        guard let check = stayCheck else { return [] }
        stayCheck = nil
        guard let best = check.best, best.horizontalAccuracy <= Self.maxPlausibleAccuracy else {
            return [
                .log("Position check: no usable fix in \(Int(Self.stayCheckTimeout)) s; keeping the stay"),
                .apply(stationaryProfile)
            ]
        }
        let distance = stayCenter.map { Int($0.distance(to: best).rounded()) } ?? 0
        let log = TrackerAction.log(
            "Position check: still at the stay, \(distance) m from its center (±\(Int(best.horizontalAccuracy)) m) after "
                + Diagnostics.duration(now.timeIntervalSince(check.startedAt)))
        return [log] + (check.storesPoint ? storeWakePoint(best) : []) + [.apply(stationaryProfile)]
    }

    private mutating func storeWakePoint(_ fix: Fix) -> [TrackerAction] {
        guard lastStored.map({ fix.timestamp > $0.timestamp }) ?? true else { return [] }
        lastStored = fix
        fixStats.stored += 1
        return [.store(fix, .wake), .requestUpload(.background)]
    }

    /// A due heartbeat taken from the stationary stream: no precise burst needed.
    private mutating func reuseForHeartbeat(_ fix: Fix, now: Date) -> [TrackerAction] {
        let due = nextHeartbeatAt ?? now
        stationaryCandidate = nil
        nextHeartbeatAt = nextHeartbeat(after: due, now: now)
        lastStored = fix
        fixStats.stored += 1
        var actions: [TrackerAction] = [
            .heartbeatFinished(due: due, startedAt: now, fix: fix, reused: true),
            .store(fix, .heartbeat)
        ]
        if settings.uploadOnHeartbeat { actions.append(.requestUpload(.heartbeat)) }
        return actions
    }

    private mutating func beginHeartbeat(now: Date) -> [TrackerAction] {
        // A burst is a position check of its own.
        stayCheck = nil
        phase = .heartbeat
        burstDue = nextHeartbeatAt ?? now
        burstStartedAt = now
        burstBest = nil
        return [.phaseChanged(.heartbeat), .apply(.updates(.best))]
    }

    private mutating func finishHeartbeat(now: Date) -> [TrackerAction] {
        let due = burstDue ?? now
        let started = burstStartedAt ?? now
        let best = burstBest.flatMap { $0.horizontalAccuracy <= Self.maxPlausibleAccuracy ? $0 : nil }
        burstDue = nil
        burstStartedAt = nil
        burstBest = nil

        var actions: [TrackerAction] = [.heartbeatFinished(due: due, startedAt: started, fix: best)]
        if let best, leavesStay(best) {
            return actions
                + becomeMoving(
                    departureFix: best, reason: departureReason(best, source: "the heartbeat fix"), signal: "the heartbeat",
                    now: now)
        }

        nextHeartbeatAt = nextHeartbeat(after: due, now: now)
        stationaryCandidate = nil

        phase = .stationary
        actions.append(.phaseChanged(.stationary))
        if let best {
            lastStored = best
            fixStats.stored += 1
            actions.append(.store(best, .heartbeat))
            if settings.uploadOnHeartbeat {
                actions.append(.requestUpload(.heartbeat))
            }
        }
        actions.append(.apply(stationaryProfile))
        return actions
    }

    // MARK: - Helpers

    private var stationaryTime: TimeInterval { settings.stationaryTimeMinutes * 60 }
    private var heartbeatInterval: TimeInterval { TimeInterval(settings.stationaryIntervalMinutes) * 60 }

    private var movingProfile: LocationProfile { .updates(settings.movingAccuracy) }

    /// A provisional stay keeps updates on even with heartbeats off: the next fix decides whether it is real.
    private var stayProfile: LocationProfile {
        settings.stationaryIntervalMinutes > 0 || stayIsProvisional ? .updates(.hundredMeters) : .off
    }

    /// A position check runs updates too; one that stores a point asks for a fix good enough for the timeline.
    private var stationaryProfile: LocationProfile {
        guard let stayCheck else { return stayProfile }
        return .updates(stayCheck.storesPoint ? .tenMeters : .hundredMeters)
    }

    /// Keep the schedule anchored to the due time; when far behind (e.g. after a suspension), restart from now.
    private func nextHeartbeat(after due: Date, now: Date) -> Date? {
        guard heartbeatInterval > 0 else { return nil }
        let next = due.addingTimeInterval(heartbeatInterval)
        return next > now ? next : now.addingTimeInterval(heartbeatInterval)
    }

    private func firstHeartbeat(now: Date) -> Date? {
        guard settings.stationaryIntervalMinutes > 0 else { return nil }
        let fromLast = (lastStored?.timestamp ?? now).addingTimeInterval(heartbeatInterval)
        return max(fromLast, now)
    }

    private enum Departure {
        case stays
        /// The first fix outside a confirmed stay: the next one decides.
        case pending
        /// The stay ends, dated by this fix.
        case leaves(Fix)
    }

    /// What a fresh fix means for the stay. A confirmed stay ends at the second fix in a row outside it, dated by
    /// the first; a fix at the stay in between starts again. A provisional stay ends at its first fix away.
    private mutating func departure(_ fix: Fix) -> Departure {
        if stayIsProvisional {
            return leavesStay(fix) ? .leaves(fix) : .stays
        }
        guard hasLeftStay(fix) else {
            pendingDeparture = nil
            return .stays
        }
        guard let first = pendingDeparture, fix.timestamp > first.timestamp else {
            pendingDeparture = fix
            return .pending
        }
        return .leaves(first)
    }

    private func departureSource(_ first: Fix, _ fix: Fix, burst: Bool = false) -> String {
        let what = burst ? "heartbeat fix" : "fix"
        return first == fix ? "a \(what)" : "two \(what)es in a row, the first"
    }

    /// True when the fix can't be real: reaching it from `reference` would need more than `maxPlausibleSpeed`, or,
    /// for a fix that reports its speed, far more than that speed. Each allowance is widened by both accuracies.
    /// Jumps that agree with each other for `reanchorAfter` take over: then the reference was the wrong fix.
    private mutating func isJump(_ fix: Fix) -> Bool {
        guard let reference, fix.timestamp > reference.timestamp,
            Self.exceedsPlausibleSpeed(from: reference, to: fix)
        else { return false }
        if let first = jumpRunStart, !Self.exceedsPlausibleSpeed(from: first, to: fix) {
            jumpRunCount += 1
            return jumpRunCount < Self.minJumpsToReanchor
                || fix.timestamp.timeIntervalSince(first.timestamp) < Self.reanchorAfter
        }
        jumpRunStart = fix
        jumpRunCount = 1
        return true
    }

    /// A fix that was used becomes what the next one is judged from, and ends any run of jumps.
    private mutating func acceptAsReference(_ fix: Fix) {
        jumpRunStart = nil
        jumpRunCount = 0
        // A coarse fix may still prove a departure, but it is too rough to judge the next fix by.
        guard fix.horizontalAccuracy <= Self.maxPlausibleAccuracy,
            reference.map({ fix.timestamp > $0.timestamp }) ?? true
        else { return }
        reference = fix
    }

    private static func exceedsPlausibleSpeed(from previous: Fix, to fix: Fix) -> Bool {
        let gap = fix.timestamp.timeIntervalSince(previous.timestamp)
        guard gap > 0 else { return false }
        let distance = previous.distance(to: fix) - previous.horizontalAccuracy - fix.horizontalAccuracy
        guard distance > 0 else { return false }
        var limit = maxPlausibleSpeed
        if let speed = fix.speed, gap <= maxReportedSpeedGap {
            limit = min(limit, max(minJumpSpeed, speed * reportedSpeedFactor))
        }
        return distance / gap > limit
    }

    /// Whether a fresh fix ends the stay. A provisional stay ends at the first good fix clearly away from
    /// its center, and the first good fix near it confirms it.
    private mutating func leavesStay(_ fix: Fix) -> Bool {
        if stayIsProvisional, let center = stayCenter, supportsStillness(fix),
            stayEvidenceAt.map({ fix.timestamp > $0 }) ?? true
        {
            if center.distance(to: fix) > max(settings.movingDistanceMeters, 2 * fix.horizontalAccuracy) { return true }
            stayIsProvisional = false
            return false
        }
        return hasLeftStay(fix)
    }

    private func departureReason(_ fix: Fix, source: String) -> String {
        let distance = stayCenter.map { Int($0.distance(to: fix).rounded()) }
        return "Now moving: \(source) \(distance.map { "\($0) m" } ?? "away") from the stay "
            + "(±\(Int(fix.horizontalAccuracy)) m, radius \(Int(settings.stationaryRadiusMeters)) m"
            + (stayIsProvisional ? ", provisional stay)" : ")")
    }

    private mutating func record(received fix: Fix, now: Date) {
        fixStats.received += 1
        if let last = fixStats.lastReceivedAt {
            // Right after a departure the wait counts from the departure, not from the last fix before the stay.
            let from = movingSince.map { max(last, $0) } ?? last
            fixStats.longestGap = max(fixStats.longestGap, now.timeIntervalSince(from))
        }
        fixStats.lastReceivedAt = now
        if fix.horizontalAccuracy >= 0, fix.horizontalAccuracy.isFinite {
            fixStats.bestAccuracy = min(fixStats.bestAccuracy ?? .infinity, fix.horizontalAccuracy)
            fixStats.worstAccuracy = max(fixStats.worstAccuracy ?? 0, fix.horizontalAccuracy)
        }
    }

    private static func isValid(_ fix: Fix, now: Date) -> Bool {
        fix.horizontalAccuracy >= 0 && fix.horizontalAccuracy.isFinite
            && fix.latitude.isFinite && fix.longitude.isFinite
            && abs(fix.latitude) <= 90 && abs(fix.longitude) <= 180
            && fix.timestamp.timeIntervalSince(now) <= maxFutureSkew
    }

    private static func minutes(_ seconds: TimeInterval) -> String {
        let minutes = seconds / 60
        return minutes == minutes.rounded() ? "\(Int(minutes)) min" : "\(Int(seconds)) s"
    }

    /// True when the fix is outside the stay even allowing for its own inaccuracy.
    private func hasLeftStay(_ fix: Fix) -> Bool {
        guard let center = stayCenter, fix.horizontalAccuracy <= Self.maxDepartureAccuracy else { return false }
        return center.distance(to: fix) - fix.horizontalAccuracy > settings.stationaryRadiusMeters
    }

    private mutating func resetTransientState() {
        stillSince = nil
        stillBest = nil
        stillLast = nil
        stillCount = 0
        stillLongestGap = 0
        stayStartedAt = nil
        stayIsProvisional = false
        stayEvidenceAt = nil
        stationaryCandidate = nil
        pendingDeparture = nil
        burstStartedAt = nil
        burstDue = nil
        burstBest = nil
        stayCenter = nil
        nextHeartbeatAt = nil
        stayCheck = nil
    }
}
