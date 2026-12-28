import XCTest

@testable import TrackerCore

final class TrackingPolicyTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)
    private let home = (lat: 49.8419, lon: 24.0315)

    /// A fix `north` meters north of home, `seconds` after t0.
    private func fix(_ seconds: TimeInterval, north: Double = 0, accuracy: Double = 10, speed: Double? = nil) -> Fix {
        Fix(
            timestamp: t0.addingTimeInterval(seconds), latitude: home.lat + north / 111_195,
            longitude: home.lon, horizontalAccuracy: accuracy, speed: speed)
    }

    private func at(_ seconds: TimeInterval) -> Date { t0.addingTimeInterval(seconds) }

    private func stored(_ actions: [TrackerAction]) -> [(Fix, PointTrigger)] {
        actions.compactMap { if case let .store(fix, trigger) = $0 { return (fix, trigger) } else { return nil } }
    }

    /// Balanced with the 30 m heartbeat target it had before: for the tests of the burst itself.
    private static let preciseHeartbeats: TrackerSettings = {
        var settings = TrackerSettings.balanced
        settings.heartbeatAccuracyTargetMeters = 30
        return settings
    }()

    /// Moving at home for the stationary time, so the policy goes stationary.
    private func makeStationary(_ settings: TrackerSettings = .balanced) -> TrackingPolicy {
        var policy = TrackingPolicy(settings: settings)
        _ = policy.start(now: at(0))
        let window = settings.stationaryTimeMinutes * 60
        var t: TimeInterval = 0
        while t <= window {
            _ = policy.handle(fix(t), now: at(t))
            t += 30
        }
        XCTAssertEqual(policy.phase, .stationary)
        return policy
    }

    func testStartsMovingAndStoresFirstFix() {
        var policy = TrackingPolicy(settings: .balanced)
        let start = policy.start(now: at(0))
        XCTAssertEqual(start, [.phaseChanged(.moving), .stopMonitoringStay, .apply(.updates(.tenMeters))])

        let actions = policy.handle(fix(0), now: at(0))
        XCTAssertEqual(stored(actions).map(\.1), [.moving])
    }

    func testMovingPointsAreThinnedByDistanceAndTime() {
        var policy = TrackingPolicy(settings: .balanced)  // 25 m, 30 s
        _ = policy.start(now: at(0))
        _ = policy.handle(fix(0), now: at(0))

        XCTAssertTrue(stored(policy.handle(fix(5, north: 10), now: at(5))).isEmpty, "10 m and 5 s: not stored")
        XCTAssertEqual(stored(policy.handle(fix(10, north: 40), now: at(10))).count, 1, "40 m: stored")
        XCTAssertTrue(stored(policy.handle(fix(20, north: 45), now: at(20))).isEmpty)
        XCTAssertEqual(stored(policy.handle(fix(41, north: 50), now: at(41))).count, 1, "31 s: stored")
    }

    func testOldAndInvalidFixesAreIgnored() {
        var policy = TrackingPolicy(settings: .balanced)
        _ = policy.start(now: at(0))
        XCTAssertTrue(policy.handle(fix(0), now: at(600)).isEmpty, "a fix 10 min old is a cached fix")
        XCTAssertTrue(policy.handle(fix(600, accuracy: -1), now: at(600)).isEmpty)
        XCTAssertTrue(policy.handle(fix(700), now: at(600)).isEmpty, "a fix from the future")
        XCTAssertTrue(
            policy.handle(
                Fix(timestamp: at(600), latitude: 95, longitude: 0, horizontalAccuracy: 5),
                now: at(600)
            ).isEmpty, "latitude out of range")
        XCTAssertTrue(
            policy.handle(
                Fix(timestamp: at(600), latitude: .nan, longitude: 0, horizontalAccuracy: 5),
                now: at(600)
            ).isEmpty)
        let stats = policy.takeFixStats(now: at(600))
        XCTAssertEqual(stats.received, 5)
        XCTAssertEqual(stats.stale, 1)
        XCTAssertEqual(stats.invalid, 4)
    }

    func testRecentQueuedFixIsStoredWithItsOwnTimeButNeverOutOfOrder() {
        var policy = TrackingPolicy(settings: .balanced)
        _ = policy.start(now: at(0))
        // Delivered late, e.g. queued while the app could not run: still a real position at its own time.
        XCTAssertEqual(stored(policy.handle(fix(100), now: at(160))).map(\.0.timestamp), [at(100)])
        XCTAssertTrue(stored(policy.handle(fix(90, north: 500), now: at(161))).isEmpty, "older than the last stored point")
        XCTAssertTrue(stored(policy.handle(fix(100, north: 500), now: at(162))).isEmpty, "same time as the last stored point")
        XCTAssertEqual(policy.nextWakeup(), nil, "late fixes don't start a stillness window")
    }

    func testStayingWithinRadiusBecomesStationaryWithKeepAlive() {
        var policy = TrackingPolicy(settings: .balanced)
        _ = policy.start(now: at(0))
        var all: [TrackerAction] = []
        for t in stride(from: 0.0, through: 300, by: 30) {
            all += policy.handle(fix(t, north: t.truncatingRemainder(dividingBy: 60) == 0 ? 0 : 20), now: at(t))
        }
        XCTAssertEqual(policy.phase, .stationary)
        XCTAssertTrue(all.contains(.phaseChanged(.stationary)))
        XCTAssertTrue(all.contains(.apply(.updates(.hundredMeters))), "keep-alive at 100 m, not GPS off")
        XCTAssertTrue(all.contains(.requestUpload(.stateChange)))
        XCTAssertTrue(all.contains { if case .monitorStay(_, _, 150) = $0 { return true } else { return false } })
    }

    func testStationaryDetectionAlsoRunsFromTheTimerWhenFixesStop() {
        var policy = TrackingPolicy(settings: .balanced)
        _ = policy.start(now: at(0))
        _ = policy.handle(fix(0), now: at(0))
        XCTAssertEqual(policy.nextWakeup(), at(300))
        XCTAssertTrue(policy.tick(now: at(299)).isEmpty)
        XCTAssertTrue(policy.tick(now: at(300)).contains(.phaseChanged(.stationary)))
    }

    func testHeartbeatStoresFirstFixThatMeetsTheTarget() {
        var policy = makeStationary(Self.preciseHeartbeats)
        let due = try! XCTUnwrap(policy.nextHeartbeatAt)
        let dueOffset = due.timeIntervalSince(t0)

        XCTAssertTrue(policy.tick(now: due.addingTimeInterval(-1)).isEmpty)
        XCTAssertEqual(policy.tick(now: due), [.phaseChanged(.heartbeat), .apply(.updates(.best))])

        XCTAssertTrue(
            policy.handle(fix(dueOffset + 3, accuracy: 65), now: at(dueOffset + 3)).isEmpty,
            "65 m misses the 30 m target: keep trying")
        let actions = policy.handle(fix(dueOffset + 8, north: 5, accuracy: 12), now: at(dueOffset + 8))
        XCTAssertEqual(stored(actions).map(\.1), [.heartbeat])
        XCTAssertEqual(stored(actions).first?.0.horizontalAccuracy, 12)
        XCTAssertTrue(actions.contains(.apply(.updates(.hundredMeters))))
        XCTAssertTrue(actions.contains(.requestUpload(.heartbeat)))
        XCTAssertEqual(policy.phase, .stationary)
        XCTAssertEqual(policy.nextHeartbeatAt, due.addingTimeInterval(300), "schedule stays anchored to the due time")
    }

    func testHeartbeatTimeoutKeepsBestFixEvenAboveTarget() {
        var policy = makeStationary(Self.preciseHeartbeats)
        let due = policy.nextHeartbeatAt!
        let d = due.timeIntervalSince(t0)
        _ = policy.tick(now: due)
        _ = policy.handle(fix(d + 2, accuracy: 80), now: at(d + 2))
        _ = policy.handle(fix(d + 5, accuracy: 45), now: at(d + 5))

        let actions = policy.tick(now: at(d + 20))
        XCTAssertEqual(stored(actions).first?.0.horizontalAccuracy, 45)
        XCTAssertTrue(
            actions.contains {
                if case .heartbeatFinished(_, _, let f?, _) = $0 { return f.horizontalAccuracy == 45 } else { return false }
            })
    }

    func testMissedHeartbeatStoresNothingAndNeverReusesACachedFix() {
        var policy = makeStationary()
        let due = policy.nextHeartbeatAt!
        let d = due.timeIntervalSince(t0)
        _ = policy.tick(now: due)
        // Delivered during the burst but computed before it started: a cached fix.
        XCTAssertTrue(policy.handle(fix(d - 2, accuracy: 5), now: at(d + 1)).isEmpty)

        let actions = policy.tick(now: at(d + 20))
        XCTAssertTrue(stored(actions).isEmpty)
        XCTAssertTrue(actions.contains(.heartbeatFinished(due: due, startedAt: due, fix: nil)))
        XCTAssertEqual(policy.phase, .stationary)
    }

    func testLateHeartbeatReschedulesFromNow() {
        var policy = makeStationary()
        let due = policy.nextHeartbeatAt!
        let late = due.addingTimeInterval(1_000)  // more than one interval late, e.g. after a suspension
        _ = policy.tick(now: late)
        let actions = policy.tick(now: late.addingTimeInterval(20))
        XCTAssertTrue(actions.contains(.heartbeatFinished(due: due, startedAt: late, fix: nil)))
        XCTAssertEqual(policy.nextHeartbeatAt, late.addingTimeInterval(20 + 300))
    }

    func testSwitchingHeartbeatsOffMidBurstEndsTheBurst() {
        var policy = makeStationary()
        let due = policy.nextHeartbeatAt!
        _ = policy.tick(now: due)
        XCTAssertEqual(policy.phase, .heartbeat)

        var settings = TrackerSettings.balanced
        settings.stationaryIntervalMinutes = 0
        let actions = policy.update(settings: settings, now: due.addingTimeInterval(2))
        XCTAssertEqual(policy.phase, .stationary)
        XCTAssertTrue(actions.contains(.apply(.off)))
        XCTAssertNil(policy.nextHeartbeatAt, "no new burst scheduled with heartbeats off")
        XCTAssertTrue(policy.tick(now: due.addingTimeInterval(3)).isEmpty)
    }

    func testFixArrivingAfterTheBurstDeadlineClosesTheOldBurstFirst() {
        var policy = makeStationary()
        let due = policy.nextHeartbeatAt!
        let d = due.timeIntervalSince(t0)
        _ = policy.tick(now: due)
        // The app was suspended; the next callback comes 10 min later with a fresh, accurate fix.
        let late = d + 600
        let actions = policy.handle(fix(late, accuracy: 5), now: at(late))
        XCTAssertTrue(
            actions.contains(.heartbeatFinished(due: due, startedAt: due, fix: nil)),
            "the old burst is reported missed, not satisfied by a fix from 10 min later")
        XCTAssertTrue(stored(actions).isEmpty)
        XCTAssertEqual(policy.phase, .stationary)
    }

    func testCoarseFixesAreNotStoredWhileMoving() {
        var policy = TrackingPolicy(settings: .balanced)
        _ = policy.start(now: at(0))
        XCTAssertTrue(
            stored(policy.handle(fix(0, accuracy: 500), now: at(0))).isEmpty,
            "e.g. the cell-tower fix a significant-change relaunch delivers")
        XCTAssertEqual(policy.takeFixStats(now: at(0)).coarse, 1)
    }

    func testModeratelyAccurateMovingFixesAreLeftToTheServer() {
        var policy = TrackingPolicy(settings: .balanced)
        _ = policy.start(now: at(0))
        XCTAssertEqual(
            stored(policy.handle(fix(0, accuracy: 150), now: at(0))).count, 1,
            "the server's own accuracy filter decides about 150 m")
    }

    func testFarFixesWhileStationaryAreADeparture() {
        var policy = makeStationary()
        _ = policy.handle(fix(400, north: 400, accuracy: 65), now: at(400))
        let actions = policy.handle(fix(402, north: 410, accuracy: 65), now: at(402))
        XCTAssertEqual(policy.phase, .moving)
        XCTAssertEqual(stored(actions).map(\.1), [.departure])
        XCTAssertTrue(actions.contains(.stopMonitoringStay))
        XCTAssertTrue(actions.contains(.apply(.updates(.tenMeters))))
    }

    func testNearFixWithPoorAccuracyIsNotADeparture() {
        var policy = makeStationary()
        XCTAssertTrue(
            policy.handle(fix(400, north: 200, accuracy: 100), now: at(400)).isEmpty,
            "200 m away but ±100 m: could still be inside the 150 m stay")
        XCTAssertEqual(policy.phase, .stationary)
    }

    func testRegionExitStartsMoving() {
        var policy = makeStationary()
        let actions = policy.stayExited(now: at(500))
        XCTAssertEqual(policy.phase, .moving)
        XCTAssertTrue(actions.contains(.apply(.updates(.tenMeters))))
    }

    func testStationaryOffStopsUpdates() {
        var settings = TrackerSettings.balanced
        settings.stationaryIntervalMinutes = 0
        var policy = TrackingPolicy(settings: settings)
        _ = policy.start(now: at(0))
        var all: [TrackerAction] = []
        for t in stride(from: 0.0, through: 300, by: 30) { all += policy.handle(fix(t), now: at(t)) }
        XCTAssertEqual(policy.phase, .stationary)
        XCTAssertTrue(all.contains(.apply(.off)))
        XCTAssertNil(policy.nextWakeup())
    }

    func testChangingTheIntervalWhileStationaryReschedules() {
        var policy = makeStationary()
        var settings = TrackerSettings.balanced
        settings.stationaryIntervalMinutes = 1
        let now = at(320)
        _ = policy.update(settings: settings, now: now)
        XCTAssertNotNil(policy.nextHeartbeatAt)
        XCTAssertLessThanOrEqual(policy.nextHeartbeatAt!, now.addingTimeInterval(60))
    }

    func testLowPowerSwitchesRecordingButKeepsUploadChoices() {
        var settings = TrackerSettings.precise
        settings.lowPowerBehavior = .batterySaver
        settings.uploadMode = .immediately
        let effective = settings.effective(lowPowerMode: true)
        XCTAssertEqual(effective.stationaryIntervalMinutes, TrackerSettings.batterySaver.stationaryIntervalMinutes)
        XCTAssertEqual(effective.uploadMode, .immediately)
        XCTAssertEqual(settings.effective(lowPowerMode: false), settings)
    }

    // MARK: - Provisional stays (stillness from too little evidence)

    func testSingleFixThenSilenceGivesAStayThatTheNextGoodFixCanEnd() {
        var policy = TrackingPolicy(settings: .balanced)
        _ = policy.start(now: at(0))
        _ = policy.handle(fix(0), now: at(0))
        // A tunnel: no fixes until the stillness timer fires.
        XCTAssertTrue(policy.tick(now: at(300)).contains(.phaseChanged(.stationary)))
        // Out of the tunnel 120 m away: inside 150 m + accuracy, but the stay was only ever one fix.
        let actions = policy.handle(fix(400, north: 120), now: at(400))
        XCTAssertEqual(policy.phase, .moving)
        XCTAssertEqual(stored(actions).map(\.1), [.departure])
    }

    func testProvisionalStayIsConfirmedByAFixAtThePlace() {
        var policy = TrackingPolicy(settings: .balanced)
        _ = policy.start(now: at(0))
        _ = policy.handle(fix(0), now: at(0))
        _ = policy.tick(now: at(300))
        let confirmed = policy.handle(fix(400, north: 10), now: at(400))
        XCTAssertTrue(stored(confirmed).isEmpty)
        XCTAssertTrue(confirmed.contains(.apply(.updates(.hundredMeters))))
        XCTAssertTrue(confirmed.contains { if case .note(let text) = $0 { return text.hasPrefix("Stay confirmed") } else { return false } })
        XCTAssertEqual(policy.phase, .stationary)
        // Confirmed: from now on the normal radius applies.
        _ = policy.handle(fix(410, north: 120), now: at(410))
        XCTAssertEqual(policy.phase, .stationary)
    }

    func testStayFromFewFixesIsProvisional() {
        var policy = TrackingPolicy(settings: .balanced)
        _ = policy.start(now: at(0))
        _ = policy.handle(fix(0), now: at(0))
        _ = policy.handle(fix(300), now: at(300))  // only two fixes in five minutes
        XCTAssertEqual(policy.phase, .stationary)
        _ = policy.handle(fix(400, north: 120), now: at(400))
        XCTAssertEqual(policy.phase, .moving)
    }

    func testWellEvidencedStayKeepsTheNormalRadius() {
        var policy = makeStationary()
        XCTAssertTrue(stored(policy.handle(fix(400, north: 120), now: at(400))).isEmpty)
        XCTAssertEqual(policy.phase, .stationary)
    }

    // MARK: - Departures

    func testCoarseDepartureSwitchesToMovingWithoutStoringThePoint() {
        var policy = makeStationary()
        let actions =
            policy.handle(fix(400, north: 2_000, accuracy: 600), now: at(400))
            + policy.handle(fix(402, north: 2_000, accuracy: 600), now: at(402))
        XCTAssertEqual(policy.phase, .moving)
        XCTAssertTrue(stored(actions).isEmpty, "±600 m is not worth a point")
        XCTAssertEqual(policy.nextWakeup(), nil, "a coarse fix doesn't start a stillness window")
        XCTAssertEqual(
            stored(policy.handle(fix(405, north: 2_000), now: at(405))).map(\.1), [.moving],
            "the first good fix after it is stored")
    }

    func testSignificantChangeFixFarFromTheStayStartsMovingWithoutStoringIt() {
        var settings = TrackerSettings.balanced
        settings.stationaryIntervalMinutes = 0  // standard updates are off while stationary
        var policy = makeStationary(settings)
        let actions = policy.wakeFix(fix(900, north: 3_000, accuracy: 500), now: at(905))
        XCTAssertEqual(policy.phase, .moving)
        XCTAssertTrue(actions.contains(.apply(.updates(.tenMeters))))
        XCTAssertTrue(stored(actions).isEmpty)
    }

    func testSignificantChangeFixInsideTheStayChangesNothing() {
        var policy = makeStationary()
        XCTAssertTrue(policy.wakeFix(fix(900, north: 200, accuracy: 500), now: at(905)).isEmpty)
        XCTAssertEqual(policy.phase, .stationary)
    }

    func testVisitDepartureCountsOnlyForThisStay() {
        var policy = makeStationary()  // stationary since t = 300
        let home = fix(0)
        XCTAssertTrue(
            policy.visitDeparted(
                latitude: home.latitude + 0.05, longitude: home.longitude, accuracy: 50,
                departure: at(900), now: at(900)
            ).isEmpty, "another place")
        XCTAssertTrue(
            policy.visitDeparted(
                latitude: home.latitude, longitude: home.longitude, accuracy: 50,
                departure: at(100), now: at(900)
            ).isEmpty, "left before this stay began")
        XCTAssertEqual(policy.phase, .stationary)
        let actions = policy.visitDeparted(
            latitude: home.latitude, longitude: home.longitude, accuracy: 50,
            departure: at(880), now: at(900))
        XCTAssertEqual(policy.phase, .moving)
        XCTAssertTrue(actions.contains(.apply(.updates(.tenMeters))))
    }

    // MARK: - Heartbeats

    func testHeartbeatReusesAFreshStationaryFixInsteadOfABurst() {
        var policy = makeStationary()
        let due = policy.nextHeartbeatAt!
        let d = due.timeIntervalSince(t0)
        _ = policy.handle(fix(d - 1, north: 5, accuracy: 12), now: at(d - 1))
        let actions = policy.tick(now: due)
        XCTAssertFalse(actions.contains(.apply(.updates(.best))), "no GPS burst")
        XCTAssertEqual(stored(actions).map(\.1), [.heartbeat])
        XCTAssertEqual(stored(actions).first?.0.timestamp, at(d - 1))
        XCTAssertTrue(actions.contains { if case .heartbeatFinished(_, _, _, true) = $0 { return true } else { return false } })
        XCTAssertEqual(policy.phase, .stationary)
        XCTAssertEqual(policy.nextHeartbeatAt, due.addingTimeInterval(300))
    }

    func testBalancedHeartbeatTakesAWiFiFixWithoutABurst() {
        var policy = makeStationary()
        let due = policy.nextHeartbeatAt!
        let d = due.timeIntervalSince(t0)
        _ = policy.handle(fix(d - 1, accuracy: 65), now: at(d - 1))  // indoors
        let actions = policy.tick(now: due)
        XCTAssertFalse(actions.contains(.apply(.updates(.best))), "no GPS burst")
        XCTAssertEqual(stored(actions).map(\.1), [.heartbeat])
    }

    func testHeartbeatDoesNotReuseACoarseOrOldFix() {
        var policy = makeStationary(Self.preciseHeartbeats)
        let due = policy.nextHeartbeatAt!
        let d = due.timeIntervalSince(t0)
        _ = policy.handle(fix(d - 30, accuracy: 12), now: at(d - 30))
        _ = policy.handle(fix(d - 1, accuracy: 65), now: at(d - 1))
        XCTAssertEqual(policy.tick(now: due), [.phaseChanged(.heartbeat), .apply(.updates(.best))])
    }

    func testHeartbeatWithOnlyAnImplausibleFixIsMissed() {
        var policy = makeStationary()
        let due = policy.nextHeartbeatAt!
        let d = due.timeIntervalSince(t0)
        _ = policy.tick(now: due)
        _ = policy.handle(fix(d + 2, accuracy: 400), now: at(d + 2))
        let actions = policy.tick(now: at(d + 20))
        XCTAssertTrue(stored(actions).isEmpty)
        XCTAssertTrue(actions.contains(.heartbeatFinished(due: due, startedAt: due, fix: nil)))
    }

    // MARK: - Diagnostics

    func testTransitionsSayWhy() {
        var policy = TrackingPolicy(settings: .balanced)
        _ = policy.start(now: at(0))
        var all: [TrackerAction] = []
        for t in stride(from: 0.0, through: 300, by: 30) { all += policy.handle(fix(t), now: at(t)) }
        let still = notes(all)
        XCTAssertEqual(still.count, 1)
        XCTAssertTrue(still[0].contains("Now stationary"), still[0])
        XCTAssertTrue(still[0].contains("150 m"), still[0])

        XCTAssertTrue(notes(policy.handle(fix(400, north: 400, accuracy: 65), now: at(400))).isEmpty)
        let departure = notes(policy.handle(fix(402, north: 410, accuracy: 65), now: at(402)))
        XCTAssertEqual(departure.count, 1)
        XCTAssertTrue(departure[0].contains("Now moving"), departure[0])
        XCTAssertTrue(departure[0].contains("400 m"), departure[0])
    }

    func testFixStatsCountWhatHappenedToEachFix() {
        var policy = TrackingPolicy(settings: .balanced)
        _ = policy.start(now: at(0))
        _ = policy.handle(fix(0, accuracy: 8), now: at(0))  // stored
        _ = policy.handle(fix(5, north: 5, accuracy: 20), now: at(5))  // thinned
        _ = policy.handle(fix(65, north: 100, accuracy: 300), now: at(65))  // coarse
        let stats = policy.takeFixStats(now: at(70))
        XCTAssertEqual(stats.received, 3)
        XCTAssertEqual(stats.stored, 1)
        XCTAssertEqual(stats.thinned, 1)
        XCTAssertEqual(stats.coarse, 1)
        XCTAssertEqual(stats.bestAccuracy, 8)
        XCTAssertEqual(stats.worstAccuracy, 300)
        XCTAssertEqual(stats.longestGap, 60)
        XCTAssertEqual(stats.since, at(0))
        let next = policy.takeFixStats(now: at(80))
        XCTAssertEqual(next.received, 0)
        XCTAssertEqual(next.since, at(70))
        XCTAssertEqual(next.lastReceivedAt, at(65), "carried over, so the next gap is measured from the last fix")
    }

    private func notes(_ actions: [TrackerAction]) -> [String] {
        actions.compactMap { if case .note(let text) = $0 { return text } else { return nil } }
    }

    // MARK: - Review round (Codex, 2026-12-23)

    func testAMuchBetterFixRightAfterACoarseOneIsStored() {
        var policy = TrackingPolicy(settings: .balanced)  // 25 m, 30 s
        _ = policy.start(now: at(0))
        XCTAssertEqual(stored(policy.handle(fix(0, accuracy: 150), now: at(0))).count, 1)
        XCTAssertEqual(
            stored(policy.handle(fix(5, north: 3, accuracy: 8), now: at(5))).map(\.0.horizontalAccuracy), [8],
            "the first GPS fix after a rough one is worth a point even within 25 m and 30 s")
        XCTAssertTrue(stored(policy.handle(fix(8, north: 5, accuracy: 6), now: at(8))).isEmpty, "only once")
    }

    func testFixesFromBeforeRecordingStartedAreNotStored() {
        var policy = TrackingPolicy(settings: .balanced)
        _ = policy.start(now: at(1_000))
        XCTAssertTrue(stored(policy.handle(fix(900), now: at(1_001))).isEmpty, "cached from before the start")
        XCTAssertEqual(stored(policy.handle(fix(1_001), now: at(1_001))).count, 1)
    }

    func testStartContinuesFromTheLastStoredPoint() {
        var policy = TrackingPolicy(settings: .balanced)
        _ = policy.start(now: at(1_000), lastStored: fix(990))
        XCTAssertTrue(
            stored(policy.handle(fix(1_000, north: 5), now: at(1_000))).isEmpty,
            "5 m and 10 s after the point stored before the relaunch")
    }

    func testProvisionalStayKeepsUpdatesOnWithHeartbeatsOffUntilConfirmed() {
        var settings = TrackerSettings.balanced
        settings.stationaryIntervalMinutes = 0
        var policy = TrackingPolicy(settings: settings)
        _ = policy.start(now: at(0))
        _ = policy.handle(fix(0), now: at(0))
        let still = policy.tick(now: at(300))
        XCTAssertTrue(still.contains(.apply(.updates(.hundredMeters))), "provisional: keep a fix source")
        XCTAssertFalse(still.contains(.apply(.off)))
        let confirmed = policy.handle(fix(400, north: 5), now: at(400))
        XCTAssertTrue(confirmed.contains(.apply(.off)), "confirmed: now updates can stop")
        XCTAssertEqual(policy.phase, .stationary)
    }

    func testRepeatedFixesDoNotCountAsStillnessEvidence() {
        var policy = TrackingPolicy(settings: .balanced)
        _ = policy.start(now: at(0))
        _ = policy.handle(fix(0), now: at(0))
        _ = policy.handle(fix(0), now: at(1))
        _ = policy.handle(fix(0), now: at(2))
        _ = policy.handle(fix(300), now: at(300))
        XCTAssertEqual(policy.phase, .stationary)
        _ = policy.handle(fix(400, north: 120), now: at(400))
        XCTAssertEqual(policy.phase, .moving, "two distinct fixes only: provisional")
    }

    func testAGapInTheStillnessEvidenceMakesTheStayProvisional() {
        var policy = TrackingPolicy(settings: .balanced)
        _ = policy.start(now: at(0))
        for t in [0.0, 10, 20] { _ = policy.handle(fix(t), now: at(t)) }
        for t in [280.0, 290, 300] { _ = policy.handle(fix(t), now: at(t)) }  // a tunnel in between
        XCTAssertEqual(policy.phase, .stationary)
        _ = policy.handle(fix(400, north: 120), now: at(400))
        XCTAssertEqual(policy.phase, .moving)
    }

    func testCoarseFixOutsideTheStayDuringABurstIsADeparture() {
        var policy = makeStationary(Self.preciseHeartbeats)
        let due = policy.nextHeartbeatAt!
        let d = due.timeIntervalSince(t0)
        _ = policy.tick(now: due)
        _ = policy.handle(fix(d + 1, north: 20, accuracy: 40), now: at(d + 1))  // misses the 30 m target
        let actions =
            policy.handle(fix(d + 2, north: 450, accuracy: 220), now: at(d + 2))
            + policy.handle(fix(d + 3, north: 460, accuracy: 220), now: at(d + 3))
        XCTAssertEqual(policy.phase, .moving, "450 m − 220 m is outside the 150 m stay")
        XCTAssertTrue(stored(actions).isEmpty, "±220 m is not stored")
    }

    func testReuseRechecksTheTargetWhenTheHeartbeatIsDue() {
        var policy = makeStationary()
        let due = policy.nextHeartbeatAt!
        let d = due.timeIntervalSince(t0)
        _ = policy.handle(fix(d - 1, accuracy: 25), now: at(d - 1))
        var tighter = TrackerSettings.balanced
        tighter.heartbeatAccuracyTargetMeters = 15
        _ = policy.update(settings: tighter, now: at(d - 1))
        XCTAssertTrue(policy.tick(now: due).contains(.apply(.updates(.best))), "25 m no longer meets 15 m")
    }

    func testARelaunchKeepsTheOriginalRecordingStart() {
        var policy = TrackingPolicy(settings: .balanced)
        // Recording was switched on at t = 0; iOS relaunches the app at t = 1000.
        _ = policy.start(now: at(1_000), recordingSince: at(0))
        XCTAssertEqual(
            stored(policy.handle(fix(955), now: at(1_000))).count, 1,
            "a fix queued 45 s before the relaunch belongs to the same recording")
    }

    func testARedeliveredFixDoesNotConfirmAProvisionalStay() {
        var settings = TrackerSettings.balanced
        settings.stationaryIntervalMinutes = 0
        var policy = TrackingPolicy(settings: settings)
        _ = policy.start(now: at(0))
        _ = policy.handle(fix(0), now: at(0))
        _ = policy.handle(fix(299), now: at(299))
        _ = policy.tick(now: at(300))
        XCTAssertEqual(policy.phase, .stationary)
        let again = policy.handle(fix(299), now: at(301))
        XCTAssertFalse(again.contains(.apply(.off)), "the same fix again is no new evidence")
    }

    func testCoarseDepartureDuringABurstKeepsItsUsableFix() {
        var policy = makeStationary(Self.preciseHeartbeats)
        let due = policy.nextHeartbeatAt!
        let d = due.timeIntervalSince(t0)
        _ = policy.tick(now: due)
        _ = policy.handle(fix(d + 1, north: 20, accuracy: 40), now: at(d + 1))
        let actions =
            policy.handle(fix(d + 2, north: 450, accuracy: 220), now: at(d + 2))
            + policy.handle(fix(d + 3, north: 460, accuracy: 220), now: at(d + 3))
        XCTAssertTrue(
            actions.contains {
                if case .heartbeatFinished(_, _, let f?, _) = $0 { return f.horizontalAccuracy == 40 } else { return false }
            })
    }

    // MARK: - GPS jumps

    func testOneFarFixDoesNotEndAStay() {
        var policy = makeStationary()
        XCTAssertTrue(
            stored(policy.handle(fix(400, north: 2_000, accuracy: 20), now: at(400))).isEmpty,
            "e.g. a Wi-Fi position from the wrong place")
        XCTAssertEqual(policy.phase, .stationary)
        _ = policy.handle(fix(402, north: 10, accuracy: 20), now: at(402))
        XCTAssertTrue(
            stored(policy.handle(fix(404, north: 2_000, accuracy: 20), now: at(404))).isEmpty,
            "a fix at the stay in between: the next far one starts again")
        XCTAssertEqual(policy.phase, .stationary)
    }

    func testTwoFarFixesInARowEndTheStayFromTheFirst() {
        var policy = makeStationary()
        _ = policy.handle(fix(400, north: 400, accuracy: 65), now: at(400))
        let actions = policy.handle(fix(403, north: 420, accuracy: 65), now: at(403))
        XCTAssertEqual(policy.phase, .moving)
        XCTAssertEqual(stored(actions).map(\.1), [.departure])
        XCTAssertEqual(stored(actions).first?.0.timestamp, at(400), "dated by the first fix outside")
    }

    func testOneFarFixDuringABurstDoesNotEndTheStay() {
        var policy = makeStationary()
        let due = policy.nextHeartbeatAt!
        let d = due.timeIntervalSince(t0)
        _ = policy.tick(now: due)
        XCTAssertTrue(policy.handle(fix(d + 1, north: 2_000, accuracy: 20), now: at(d + 1)).isEmpty)
        XCTAssertEqual(policy.phase, .heartbeat)
        let actions = policy.handle(fix(d + 2, north: 5, accuracy: 12), now: at(d + 2))
        XCTAssertEqual(stored(actions).map(\.1), [.heartbeat], "the far fix is not the heartbeat point")
        XCTAssertEqual(stored(actions).first?.0.horizontalAccuracy, 12)
        XCTAssertEqual(policy.phase, .stationary)
    }

    func testImpossibleJumpWhileMovingIsNotStored() {
        var policy = TrackingPolicy(settings: .balanced)
        _ = policy.start(now: at(0))
        _ = policy.handle(fix(0), now: at(0))
        XCTAssertTrue(stored(policy.handle(fix(2, north: 5_000), now: at(2))).isEmpty, "5 km in 2 s")
        XCTAssertEqual(stored(policy.handle(fix(4, north: 30), now: at(4))).count, 1, "back on the real path")
        XCTAssertEqual(policy.takeFixStats(now: at(4)).jumps, 1)
    }

    func testJumpFasterThanTheReportedSpeedIsNotStored() {
        var policy = TrackingPolicy(settings: .balanced)
        _ = policy.start(now: at(0))
        _ = policy.handle(fix(0, speed: 1.4), now: at(0))
        XCTAssertTrue(
            stored(policy.handle(fix(10, north: 600, speed: 1.4), now: at(10))).isEmpty,
            "58 m/s from a phone that says it walks at 1.4 m/s")
        XCTAssertEqual(policy.takeFixStats(now: at(10)).jumps, 1)
    }

    func testFastTravelIsKept() {
        var policy = TrackingPolicy(settings: .balanced)
        _ = policy.start(now: at(0))
        _ = policy.handle(fix(0, speed: 30), now: at(0))
        XCTAssertEqual(stored(policy.handle(fix(10, north: 300, speed: 30), now: at(10))).count, 1, "a car at 30 m/s")
        XCTAssertEqual(
            stored(policy.handle(fix(20, north: 900), now: at(20))).count, 1,
            "60 m/s without a reported speed: only an airliner's speed is impossible")
        _ = policy.handle(fix(30, north: 3_400, speed: 250), now: at(30))
        XCTAssertEqual(policy.takeFixStats(now: at(30)).jumps, 0)
    }

    func testFixesThatAgreeTakeOverFromAWrongReference() {
        var policy = TrackingPolicy(settings: .balanced)
        _ = policy.start(now: at(0))
        _ = policy.handle(fix(0), now: at(0))
        // After a long silence: plausible by time, but in fact a wrong position.
        XCTAssertEqual(stored(policy.handle(fix(100, north: 5_000), now: at(100))).count, 1)
        for t in [101.0, 111, 121] {
            XCTAssertTrue(stored(policy.handle(fix(t, north: t - 101, speed: 1), now: at(t))).isEmpty, "t = \(t)")
        }
        XCTAssertEqual(
            stored(policy.handle(fix(131, north: 30, speed: 1), now: at(131))).count, 1,
            "fixes that agree with each other for 30 s are the real position")
    }

    func testScatteredJumpsNeverTakeOver() {
        var policy = TrackingPolicy(settings: .balanced)
        _ = policy.start(now: at(0))
        for t in stride(from: 0.0, through: 60, by: 1) { _ = policy.handle(fix(t, north: t, speed: 1), now: at(t)) }
        var storedFar = 0
        for (i, t) in stride(from: 61.0, through: 100, by: 1).enumerated() {
            storedFar +=
                stored(policy.handle(fix(t, north: i.isMultiple(of: 2) ? 3_000 : -3_000, speed: 1), now: at(t)))
                .filter { abs($0.0.latitude - home.lat) * 111_195 > 1_000 }.count
        }
        XCTAssertEqual(storedFar, 0)
    }

    // MARK: - Relaunch while stationary, motion watcher, departure distance (2026-12-27)

    private static let heartbeatsOff: TrackerSettings = {
        var settings = TrackerSettings.balanced
        settings.stationaryIntervalMinutes = 0
        return settings
    }()

    private func logs(_ actions: [TrackerAction]) -> [String] {
        actions.compactMap { if case .log(let text) = $0 { return text } else { return nil } }
    }

    /// A stationary policy as the app saved it, and a fresh policy relaunched from it at `seconds`.
    private func relaunched(at seconds: TimeInterval, _ settings: TrackerSettings = heartbeatsOff)
        -> (TrackingPolicy, [TrackerAction])
    {
        let before = makeStationary(settings)
        guard let saved = before.savedStay else {
            XCTFail("a confirmed stay is saved")
            return (before, [])
        }
        var policy = TrackingPolicy(settings: settings)
        let actions = policy.start(now: at(seconds), lastStored: fix(300), resume: saved)
        return (policy, actions)
    }

    func testOnlyAConfirmedStayIsSaved() {
        var policy = TrackingPolicy(settings: Self.heartbeatsOff)
        _ = policy.start(now: at(0))
        XCTAssertNil(policy.savedStay, "moving")
        _ = policy.handle(fix(0), now: at(0))
        _ = policy.tick(now: at(300))
        XCTAssertEqual(policy.phase, .stationary)
        XCTAssertNil(policy.savedStay, "a stay from one fix is provisional: a relaunch finds it again")

        let stationary = makeStationary(Self.heartbeatsOff)
        let saved = stationary.savedStay
        XCTAssertNotNil(saved)
        XCTAssertEqual(saved?.since, at(300))
        XCTAssertEqual(saved?.latitude ?? 0, home.lat, accuracy: 1e-9)
    }

    func testRelaunchResumesTheStayWithAShortCheckInsteadOfMoving() {
        let (policy, actions) = relaunched(at: 3_000)
        XCTAssertEqual(policy.phase, .stationary)
        XCTAssertTrue(actions.contains(.phaseChanged(.stationary)))
        XCTAssertTrue(actions.contains(.apply(.updates(.tenMeters))), "one quick position check")
        XCTAssertTrue(policy.isCheckingStay)
        XCTAssertTrue(
            actions.contains { if case .monitorStay = $0 { return true } else { return false } },
            "the departure region is armed again")
        XCTAssertEqual(policy.nextWakeup(), at(3_000 + TrackingPolicy.stayCheckTimeout))
        XCTAssertTrue(notes(actions).first?.contains("Resumed the stay") ?? false, "\(notes(actions))")
    }

    func testAFixAtTheStayEndsTheCheckAndStopsUpdates() {
        var (policy, _) = relaunched(at: 3_000)
        let actions = policy.handle(fix(3_004, north: 20, accuracy: 30), now: at(3_004))
        XCTAssertEqual(policy.phase, .stationary)
        XCTAssertTrue(actions.contains(.apply(.off)))
        XCTAssertEqual(stored(actions).map(\.1), [.wake], "the position of a stay is a point")
        XCTAssertTrue(actions.contains(.requestUpload(.background)), "sent at once, whatever the upload setting")
        XCTAssertTrue(logs(actions).first?.contains("still at the stay") ?? false, "\(logs(actions))")
        XCTAssertEqual(policy.currentProfile, .off)
        XCTAssertNil(policy.nextWakeup())
    }

    func testACoarseFixDoesNotEndTheCheck() {
        var (policy, _) = relaunched(at: 3_000)
        XCTAssertTrue(policy.handle(fix(3_002, accuracy: 900), now: at(3_002)).isEmpty)
        XCTAssertEqual(policy.currentProfile, .updates(.tenMeters))
    }

    func testTheCheckFindsADepartureThatHappenedWhileTheAppWasNotRunning() {
        var (policy, _) = relaunched(at: 3_000)
        XCTAssertTrue(policy.handle(fix(3_002, north: 600, accuracy: 20), now: at(3_002)).isEmpty, "one far fix")
        let actions = policy.handle(fix(3_004, north: 620, accuracy: 20), now: at(3_004))
        XCTAssertEqual(policy.phase, .moving)
        XCTAssertEqual(stored(actions).map(\.1).first, .departure)
        XCTAssertTrue(notes(actions).first?.contains("position check") ?? false, "\(notes(actions))")
    }

    func testTheCheckGivesUpAfterItsTimeoutAndKeepsTheStay() {
        var (policy, _) = relaunched(at: 3_000)
        XCTAssertTrue(policy.tick(now: at(3_010)).isEmpty)
        let actions = policy.tick(now: at(3_000 + TrackingPolicy.stayCheckTimeout))
        XCTAssertEqual(policy.phase, .stationary)
        XCTAssertTrue(actions.contains(.apply(.off)))
        XCTAssertTrue(logs(actions).first?.contains("no usable fix") ?? false, "\(logs(actions))")
    }

    func testRelaunchWithHeartbeatsOnKeepsTheirSchedule() {
        let (policy, actions) = relaunched(at: 3_000, .balanced)
        XCTAssertEqual(policy.phase, .stationary)
        XCTAssertTrue(actions.contains(.apply(.updates(.hundredMeters))))
        XCTAssertNotNil(policy.nextHeartbeatAt)
    }

    func testAStartWithoutASavedStayStillStartsMoving() {
        var policy = TrackingPolicy(settings: Self.heartbeatsOff)
        XCTAssertEqual(
            policy.start(now: at(0), resume: nil),
            [.phaseChanged(.moving), .stopMonitoringStay, .apply(.updates(.tenMeters))])
    }

    func testTheMotionWatcherRunsOnlyWhileStationaryWithUpdatesOff() {
        var policy = TrackingPolicy(settings: Self.heartbeatsOff)
        _ = policy.start(now: at(0))
        XCTAssertFalse(policy.wantsMotionWatcher, "moving: standard updates run")
        XCTAssertTrue(makeStationary(Self.heartbeatsOff).wantsMotionWatcher)
        XCTAssertFalse(makeStationary(.balanced).wantsMotionWatcher, "heartbeats keep updates on")
        let (checking, _) = relaunched(at: 3_000)
        XCTAssertFalse(checking.wantsMotionWatcher, "the position check runs first")
    }

    func testMotionWatcherFixesInsideTheStayStoreOnePointPerInterval() {
        var policy = makeStationary(Self.heartbeatsOff)
        XCTAssertTrue(policy.watcherFix(fix(600, north: 40, accuracy: 15), now: at(600)).isEmpty, "too soon")
        XCTAssertTrue(policy.watcherFix(fix(950, north: 40, accuracy: 65), now: at(950)).isEmpty, "too rough")
        XCTAssertEqual(stored(policy.watcherFix(fix(951, north: 40, accuracy: 15), now: at(951))).map(\.1), [.wake])
        XCTAssertTrue(policy.watcherFix(fix(952, north: 45, accuracy: 15), now: at(952)).isEmpty)
        XCTAssertEqual(policy.phase, .stationary)
    }

    func testAWakeDuringAStayStoresTheCurrentPosition() {
        var policy = makeStationary(Self.heartbeatsOff)
        XCTAssertEqual(policy.wokenUp(now: at(3_600)), [.apply(.updates(.tenMeters))])
        XCTAssertTrue(policy.wantsMotionWatcher, "the running watcher is not restarted")
        XCTAssertTrue(policy.handle(fix(3_602, accuracy: 65), now: at(3_602)).isEmpty, "waits for a better fix")
        let actions = policy.handle(fix(3_605, north: 10, accuracy: 20), now: at(3_605))
        XCTAssertEqual(stored(actions).map(\.1), [.wake])
        XCTAssertEqual(stored(actions).first?.0.timestamp, at(3_605))
        XCTAssertTrue(actions.contains(.requestUpload(.background)))
        XCTAssertEqual(actions.last, .apply(.off))
        XCTAssertFalse(policy.isCheckingStay)
        XCTAssertTrue(policy.wokenUp(now: at(3_700)).isEmpty, "wakes that come together give one point")
        XCTAssertFalse(policy.wokenUp(now: at(4_300)).isEmpty)
    }

    func testAWakeStoresTheBestRoughFixWhenNoBetterOneComes() {
        var policy = makeStationary(Self.heartbeatsOff)
        _ = policy.wokenUp(now: at(3_600))
        _ = policy.handle(fix(3_602, accuracy: 65), now: at(3_602))
        _ = policy.handle(fix(3_604, accuracy: 90), now: at(3_604))
        let actions = policy.tick(now: at(3_600 + TrackingPolicy.stayCheckTimeout))
        XCTAssertEqual(stored(actions).map(\.0.horizontalAccuracy), [65])
        XCTAssertEqual(actions.last, .apply(.off))
    }

    func testAWakeFindsADeparture() {
        var policy = makeStationary(Self.heartbeatsOff)
        _ = policy.wokenUp(now: at(3_600))
        _ = policy.handle(fix(3_602, north: 600), now: at(3_602))
        let actions = policy.handle(fix(3_604, north: 620), now: at(3_604))
        XCTAssertEqual(policy.phase, .moving)
        XCTAssertEqual(stored(actions).first?.1, .departure)
    }

    func testAWakeTakesNoPointWhenTheTrackerRecordsAnyway() {
        var moving = TrackingPolicy(settings: Self.heartbeatsOff)
        _ = moving.start(now: at(0))
        XCTAssertTrue(moving.wokenUp(now: at(3_600)).isEmpty)
        var heartbeats = makeStationary(.balanced)
        XCTAssertTrue(heartbeats.wokenUp(now: at(3_600)).isEmpty)
        var idle = TrackingPolicy(settings: Self.heartbeatsOff)
        XCTAssertTrue(idle.wokenUp(now: at(3_600)).isEmpty)
    }

    func testARelaunchRightAfterAPointChecksThePositionWithoutStoringIt() {
        var (policy, _) = relaunched(at: 400)
        XCTAssertEqual(policy.currentProfile, .updates(.hundredMeters))
        let actions = policy.handle(fix(404, north: 20, accuracy: 65), now: at(404))
        XCTAssertTrue(stored(actions).isEmpty)
        XCTAssertEqual(actions.last, .apply(.off))
    }

    func testMotionWatcherFixesAwayFromTheStayStartMovingFromTheFirst() {
        var policy = makeStationary(Self.heartbeatsOff)
        XCTAssertTrue(policy.watcherFix(fix(900, north: 200, accuracy: 10), now: at(900)).isEmpty, "one far fix")
        let actions = policy.watcherFix(fix(902, north: 215, accuracy: 10), now: at(902))
        XCTAssertEqual(policy.phase, .moving)
        let points = stored(actions)
        XCTAssertEqual(points.first?.1, .departure)
        XCTAssertEqual(points.first?.0.timestamp, at(900))
        XCTAssertTrue(notes(actions).first?.contains("motion watcher") ?? false, "\(notes(actions))")
    }

    func testAStaleMotionWatcherFixIsIgnored() {
        var policy = makeStationary(Self.heartbeatsOff)
        _ = policy.watcherFix(fix(600, north: 500), now: at(900))
        XCTAssertTrue(policy.watcherFix(fix(601, north: 510), now: at(900)).isEmpty)
        XCTAssertEqual(policy.phase, .stationary)
    }

    func testTheFirstPointAfterADepartureSaysHowFarFromTheStayItWas() {
        var policy = makeStationary(Self.heartbeatsOff)
        _ = policy.stayExited(now: at(1_000))
        let actions = policy.handle(fix(1_010, north: 180, accuracy: 5, speed: 10), now: at(1_010))
        XCTAssertEqual(stored(actions).count, 1)
        let lines = logs(actions)
        XCTAssertEqual(lines.count, 1, "\(lines)")
        XCTAssertTrue(lines[0].contains("180 m"), lines[0])
        XCTAssertTrue(lines[0].contains("10 s after the region exit"), lines[0])
        XCTAssertTrue(
            logs(policy.handle(fix(1_020, north: 300, accuracy: 5, speed: 10), now: at(1_020))).isEmpty,
            "only the first point")
    }

    func testAStoredDepartureFixIsTheFirstPointAfterLeaving() {
        var policy = makeStationary(Self.heartbeatsOff)
        _ = policy.watcherFix(fix(900, north: 200, accuracy: 10), now: at(900))
        let actions = policy.watcherFix(fix(902, north: 215, accuracy: 10), now: at(902))
        let lines = logs(actions)
        XCTAssertEqual(lines.count, 1, "\(lines)")
        XCTAssertTrue(lines[0].contains("200 m"), lines[0])
    }

    func testTheWaitBeforeTheFirstFixAfterLeavingIsNotTheStationarySilence() {
        var policy = makeStationary(Self.heartbeatsOff)
        _ = policy.takeFixStats(now: at(400))
        _ = policy.stayExited(now: at(5_000))
        _ = policy.handle(fix(5_003, north: 300, accuracy: 5), now: at(5_003))
        XCTAssertEqual(policy.takeFixStats(now: at(5_010)).longestGap, 3, accuracy: 0.001)
    }
}
