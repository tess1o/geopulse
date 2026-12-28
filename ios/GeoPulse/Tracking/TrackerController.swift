import BackgroundTasks
import CoreLocation
import Network
import TrackerCore
import UIKit
import os

/// Runs the tracker: connects Core Location to `TrackingPolicy`, the queue and the uploader.
///
/// Works with or without UI: iOS relaunches the app in the background for location events, and
/// `bootstrap` (called from the app delegate) restarts recording without any scene.
@MainActor
final class TrackerController: NSObject, ObservableObject {
    static let shared = TrackerController()
    static let refreshTaskId = "org.github.tess1o.geopulse.ios.refresh"
    private static let stayRegionId = "geopulse.stay"
    /// The confirmed stay (`SavedStay` as JSON), so a relaunch resumes it instead of detecting it again.
    private static let savedStayKey = "stay.saved"
    /// Set when the motion watcher ran too long without a departure; cleared by a location wake or the app opening.
    private static let watcherSuspendedKey = "watcher.suspended"
    /// The longest the motion watcher may deliver updates in one run without a departure before it stops until the
    /// next wake: walking around at home must not turn into hours of GPS.
    private static let watcherActiveLimit: TimeInterval = 10 * 60
    private nonisolated static let retention: TimeInterval = 30 * 24 * 3600
    /// The event log is mirrored here, so Console.app and a sysdiagnose show it too.
    private static let logger = Logger(subsystem: "org.github.tess1o.geopulse", category: "tracker")
    /// Repeats of the same problem are logged at most this often; the summary line counts them.
    private static let repeatInterval: TimeInterval = 15 * 60

    let store: PointStore
    /// Notifications when tracking stops without the user turning it off.
    let alerts: TrackingAlerts
    private let uploader: Uploader
    /// Standard updates: the only source of recorded points.
    private let manager = CLLocationManager()
    /// Safety nets (significant changes, visits, the stay region): they only wake and restart tracking.
    /// A separate manager, so their coarse fixes are told apart by source, not guessed from accuracy.
    private let wakeManager = CLLocationManager()
    private var policy: TrackingPolicy
    private var backgroundSession: CLBackgroundActivitySession?
    private var timer: DispatchSourceTimer?
    private var timerDeadline: Date?
    private var uploadWakeup: Date?
    private let pathMonitor = NWPathMonitor()
    private var network: NetworkState?
    private var currentProfile: LocationProfile?
    private var bootstrapped = false
    /// Launched before the first unlock after a reboot: the Keychain, UserDefaults and the database were
    /// unreadable, so configuration and queue recovery run again once protected data is available.
    private var needsUnlockRecovery = false
    /// The stay last written to the store (see `savedStayKey`).
    private var persistedStay: SavedStay?
    /// Whether standard updates are running: when they start again after being off, the silence before is expected.
    private var updatesRunning = false

    /// The motion watcher: `CLLocationUpdate.liveUpdates` while stationary with standard updates off. iOS pauses it
    /// while the phone is still and resumes it when the phone moves, so a departure shows within seconds.
    private var watcherTask: Task<Void, Never>?
    private var watcherSession: WatcherSession?
    private var watcherSuspended = false

    private struct WatcherSession {
        let startedAt: Date
        var updates = 0
        var paused = false
        /// Delivering (not paused) since; nil while paused.
        var activeSince: Date?
        var activeTotal: TimeInterval = 0
        var pausedAt: Date?
        var pauses = 0
        var resumes = 0
        var firstPauseLogged = false
        /// A pause just ended at this time: logged with the next fix (its distance from the stay).
        var resumedFromPauseAt: Date?
    }

    // Diagnostics: what the periodic summary and the gap and recovery lines need.
    private let launchedAt = Date()
    private var launchedForLocation = false
    private var window = DiagnosticsWindow(start: Date())
    /// When the standard manager last delivered fixes, and when the engine was last restarted for silence.
    private var lastCallbackAt: Date?
    /// Restarts updates that went silent while moving.
    private var watchdog = MovingWatchdog()
    private var firstFixLogged = false
    private var firstWakeLogged = false
    private var lastMaintenanceAt: Date?
    private var loggedDropped = 0
    /// Last logged time per repeated problem (upload failures, location errors, missed heartbeats).
    private var lastLogged: [String: (message: String, at: Date, suppressed: Int)] = [:]
    private var uploadFailing = false
    private var uploadBlockedLogged = false
    private var settingsLogFrom: TrackerSettings?
    private var settingsLogTask: Task<Void, Never>?

    @Published private(set) var settings: TrackerSettings
    @Published private(set) var isRecording: Bool
    @Published private(set) var isConfigured: Bool
    @Published private(set) var phase: TrackerPhase = .idle
    @Published private(set) var authorization: CLAuthorizationStatus = .notDetermined
    @Published private(set) var preciseLocation = true
    @Published private(set) var lastFix: Fix?
    @Published private(set) var lastStored: StoredPoint?
    @Published private(set) var pendingCount = 0
    /// Points recorded for a previous server or token, waiting for the user's choice.
    @Published private(set) var parkedCount = 0
    /// Points the server refused; they are only sent again when the user asks.
    @Published private(set) var rejectedCount = 0
    @Published private(set) var uploadStatus = UploadStatus()
    @Published private(set) var nextHeartbeatAt: Date?
    @Published private(set) var heartbeats: HeartbeatStats
    @Published private(set) var lowPowerMode = ProcessInfo.processInfo.isLowPowerModeEnabled
    @Published private(set) var backgroundRefresh: UIBackgroundRefreshStatus = .available
    /// Drain while unplugged over the last 24 hours, from the app's own battery log.
    @Published private(set) var batteryDrain = BatteryDrain(samples: [])
    @Published private(set) var batteryLevel: Double?
    private var lastBatterySampleAt: Date?
    /// "Send Current Location": where the last request is.
    @Published private(set) var currentLocation: CurrentLocationState = .idle
    /// The running request's fixes, and its updates and timeout tasks.
    private var currentFixPicker: CurrentFixPicker?
    private var currentFixTasks: [Task<Void, Never>] = []

    var effectiveSettings: TrackerSettings { settings.effective(lowPowerMode: lowPowerMode) }

    private override init() {
        let directory = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("GeoPulse", isDirectory: true)
        alerts = TrackingAlerts(
            center: SystemAlertCenter(), enabled: AppConfig.trackingAlertsEnabled,
            saveEnabled: { AppConfig.trackingAlertsEnabled = $0 })
        store = PointStore(url: directory.appendingPathComponent("points.sqlite"))
        let configuration = URLSessionConfiguration.default
        configuration.timeoutIntervalForRequest = 30
        // The one above only counts silence: a connection that trickles must not hold up the queue for minutes.
        configuration.timeoutIntervalForResource = 120
        uploader = Uploader(store: store, transport: URLSessionTransport(session: URLSession(configuration: configuration)))
        let saved = AppConfig.settings
        settings = saved
        isRecording = AppConfig.recordingEnabled
        isConfigured = AppConfig.uploadConfig != nil
        policy = TrackingPolicy(settings: saved.effective(lowPowerMode: ProcessInfo.processInfo.isLowPowerModeEnabled))
        heartbeats = HeartbeatStats(day: Calendar.current.startOfDay(for: Date()))
        super.init()
    }

    // MARK: - Lifecycle

    func bootstrap(launchedForLocation: Bool) {
        guard !bootstrapped else { return }
        bootstrapped = true
        applyDebugLaunchArguments()

        manager.delegate = self
        wakeManager.delegate = self
        manager.pausesLocationUpdatesAutomatically = false
        manager.activityType = .other
        authorization = manager.authorizationStatus
        preciseLocation = manager.accuracyAuthorization == .fullAccuracy
        UIDevice.current.isBatteryMonitoringEnabled = true
        backgroundRefresh = UIApplication.shared.backgroundRefreshStatus

        AppConfig.ensureConnectionId()
        adoptConnection()
        store.flushBuffer()
        needsUnlockRecovery = !UIApplication.shared.isProtectedDataAvailable || !store.releaseAllBatches()
        heartbeats = loadHeartbeatStats()
        persistedStay = loadSavedStay()
        watcherSuspended = store.value(forKey: Self.watcherSuspendedKey) != nil
        sampleBattery()
        refreshCounts()
        self.launchedForLocation = launchedForLocation

        log(
            "Launched (\(launchedForLocation ? "by a location event" : "normally"))"
                + (needsUnlockRecovery ? ", while the phone was locked" : "") + gapSinceLastPoint()
                + ". " + stateSnapshot())
        maintenanceIfDue()
        Task {
            await uploader.configure(AppConfig.uploadConfig)
            await refreshUploadStatus()
        }
        observeSystem()
        startPathMonitor()
        scheduleBackgroundRefresh()
        if isRecording { startEngine() }
        refreshCounts()
    }

    /// The app is being closed for good, usually from the app switcher.
    func appWillTerminate() {
        log("The app is being closed" + (isRecording ? " while recording" : ""))
        alerts.appWillClose(recording: isRecording)
    }

    /// After the first unlock: read what was unreadable at launch and resume normally.
    private func recoverAfterUnlock() {
        guard needsUnlockRecovery, store.releaseAllBatches() else { return }
        needsUnlockRecovery = false
        AppConfig.ensureConnectionId()
        adoptConnection()
        let written = store.flushBuffer()
        settings = AppConfig.settings
        isConfigured = AppConfig.uploadConfig != nil
        heartbeats = loadHeartbeatStats()
        persistedStay = loadSavedStay()
        AccountModel.shared.reloadFromStore()
        log("Phone unlocked: configuration loaded" + (written > 0 ? ", wrote \(written) points kept in memory" : ""))
        if AppConfig.recordingEnabled, !isRecording {
            isRecording = true
            startEngine()
        } else {
            applyEffectiveSettings()
        }
        Task {
            await uploader.loadPersistedState()
            await uploader.configure(AppConfig.uploadConfig)
            await refreshUploadStatus()
            triggerUpload(.background)
        }
    }

    /// The saved connection, i.e. the one that was active while any not-yet-assigned points (recorded
    /// before the first unlock) were recorded: those points belong to it.
    private func adoptConnection() {
        store.connectionId = AppConfig.connectionId
        if let connection = AppConfig.connectionId { store.adoptUnassigned(connection: connection) }
    }

    /// Back in the foreground: make sure capture is really running. A start from a background wake may
    /// have been stopped by iOS after a few seconds (Apple DTS), while the UI still says "Moving".
    private func ensureCaptureRunning() {
        guard isRecording else { return }
        // A session created during a background wake may not have taken effect; in the foreground a new one does.
        backgroundSession?.invalidate()
        backgroundSession = CLBackgroundActivitySession()
        if let fix = lastFix, policy.currentProfile != .off, Date().timeIntervalSince(fix.timestamp) > 120 {
            log("No location fix for \(Int(Date().timeIntervalSince(fix.timestamp))) s: restarting location updates")
        }
        wakeManager.startMonitoringSignificantLocationChanges()
        currentProfile = nil
        apply(policy.currentProfile)
        resumeMotionWatcher(because: "the app was opened")
        perform(policy.wokenUp(now: Date()))
    }

    func sendParkedPoints() {
        guard let connection = AppConfig.connectionId else { return }
        store.adoptParked(connection: connection)
        log("Points of the previous connection will be sent to the current server")
        refreshCounts()
        triggerUpload(.manual)
    }

    func deleteParkedPoints() {
        store.deleteParked(connection: AppConfig.connectionId)
        log("Deleted points of the previous connection")
        refreshCounts()
    }

    func retryRejectedPoints() {
        guard let connection = AppConfig.connectionId else { return }
        store.retryRejected(connection: connection)
        log("The refused points will be sent again")
        refreshCounts()
        triggerUpload(.manual)
    }

    /// Simulator smoke tests (ios/scripts/simulator-smoke-test.sh) configure the app without the UI:
    /// `-debugServer <url> -debugToken <token> -debugSettings <json> -debugRecord YES -debugSession <access>`.
    /// Debug builds only.
    private func applyDebugLaunchArguments() {
        #if DEBUG
        // Read the raw arguments: UserDefaults would parse a JSON value as a property list.
        let arguments = ProcessInfo.processInfo.arguments
        func argument(_ name: String) -> String? {
            guard let index = arguments.firstIndex(of: "-" + name), index + 1 < arguments.count else { return nil }
            return arguments[index + 1]
        }
        if let server = argument("debugServer").flatMap(AppConfig.normalizedServerURL),
            let token = argument("debugToken")
        {
            if !AppConfig.saveConnection(serverURL: server, token: token) { log("Could not save the token in the Keychain") }
            isConfigured = AppConfig.uploadConfig != nil
        }
        if let json = argument("debugSettings"),
            let decoded = try? JSONDecoder().decode(TrackerSettings.self, from: Data(json.utf8))
        {
            AppConfig.settings = decoded
            settings = decoded
            policy = TrackingPolicy(settings: decoded.effective(lowPowerMode: lowPowerMode))
        }
        if let access = argument("debugSession") {
            // With -debugRefresh the session renews like a real one (dev servers use 20 s access tokens).
            let refresh = argument("debugRefresh")
            AppConfig.sessionTokens.save(
                SessionTokens(
                    accessToken: access, refreshToken: refresh ?? "debug-refresh",
                    expiresAt: Date().addingTimeInterval(refresh == nil ? 3_600 : 15)))
        }
        if argument("debugSession") != nil {
            AccountModel.shared.reloadFromStore()
        }
        if argument("debugRecord") == "YES" {
            AppConfig.recordingEnabled = true
            isRecording = true
        }
        #endif
    }

    func startRecording() {
        isRecording = true
        AppConfig.recordingEnabled = true
        // Survives relaunches: fixes queued before a relaunch still belong to this recording.
        store.setValue(String(Date().timeIntervalSince1970), forKey: "recording.since")
        log("Recording started. " + stateSnapshot())
        requestAuthorizationIfNeeded()
        startEngine(resumingStay: false)
    }

    func stopRecording() {
        flushDiagnostics(force: true)
        isRecording = false
        AppConfig.recordingEnabled = false
        store.setValue(nil, forKey: "recording.since")
        perform(policy.stop())
        wakeManager.stopMonitoringSignificantLocationChanges()
        wakeManager.stopMonitoringVisits()
        manager.allowsBackgroundLocationUpdates = false
        backgroundSession?.invalidate()
        backgroundSession = nil
        alerts.recordingStopped()
        scheduleTimer()  // the policy has no deadline now, but a pending upload retry keeps its own
        log("Recording stopped")
        triggerUpload(.stateChange)
    }

    func updateSettings(_ newSettings: TrackerSettings) {
        guard newSettings != settings else { return }
        logSettingsChange(from: settings)
        settings = newSettings
        AppConfig.settings = newSettings
        manager.showsBackgroundLocationIndicator = newSettings.showsBackgroundIndicator
        applyEffectiveSettings()
    }

    /// Returns false when the token could not be stored in the Keychain. `sameAccount`: the token replaces one of the
    /// same user on the same server, so the points waiting for that one are sent with the new one.
    @discardableResult
    func updateConnection(serverURL: URL, token: String, sameAccount: Bool = false) -> Bool {
        let previous = AppConfig.connectionId
        guard AppConfig.saveConnection(serverURL: serverURL, token: token) else {
            log("Could not save the token in the Keychain")
            return false
        }
        store.connectionId = AppConfig.connectionId
        if sameAccount, let previous, let current = AppConfig.connectionId, current != previous {
            store.moveUnsent(from: previous, to: current)
        }
        isConfigured = AppConfig.uploadConfig != nil
        alerts.uploadsWork()
        refreshCounts()
        log("Connection saved: \(Self.safeURL(serverURL))")
        Task {
            await uploader.configure(AppConfig.uploadConfig)
            await refreshUploadStatus()
            triggerUpload(.manual)
        }
        return true
    }

    /// The account this phone uploads to was deleted: stop recording and remove its token and its points.
    func forgetDeletedAccount() {
        AppConfig.clearConnection()
        store.connectionId = nil
        isConfigured = false
        if isRecording { stopRecording() }
        store.deleteAllPoints()
        lastStored = nil
        alerts.uploadsWork()
        log("The GeoPulse account was deleted: recording is off and the points on this phone were removed")
        refreshCounts()
        Task {
            await uploader.configure(nil)
            await refreshUploadStatus()
        }
    }

    func uploadNow() {
        triggerUpload(.manual)
    }

    /// Sends an empty batch: proves the URL, the token and its `gps:ingest` scope without adding data (`IngestProbe`).
    static func testConnection(serverURL: URL, token: String) async -> IngestProbe.Result {
        await IngestProbe.run(
            serverURL: serverURL, token: token, deviceId: AppConfig.deviceId,
            transport: URLSessionTransport(session: .shared))
    }

    // MARK: - Engine

    /// `resumingStay`: continue a stay saved before a relaunch (with a short position check) instead of starting as
    /// MOVING. False when the user starts recording.
    private func startEngine(resumingStay: Bool = true) {
        manager.allowsBackgroundLocationUpdates = true
        manager.showsBackgroundLocationIndicator = settings.showsBackgroundIndicator
        if backgroundSession == nil {
            backgroundSession = CLBackgroundActivitySession()
        }
        // Safety nets: what relaunches the app after iOS terminates it. Their fixes are not stored.
        wakeManager.startMonitoringSignificantLocationChanges()
        wakeManager.startMonitoringVisits()
        currentProfile = nil
        window = DiagnosticsWindow(start: Date())
        let since = store.value(forKey: "recording.since").flatMap(Double.init).map(Date.init(timeIntervalSince1970:))
        let resume = resumingStay ? loadSavedStay() : nil
        perform(policy.start(now: Date(), lastStored: store.lastPoint()?.fix, recordingSince: since, resume: resume))
    }

    private func loadSavedStay() -> SavedStay? {
        store.value(forKey: Self.savedStayKey).flatMap { try? JSONDecoder().decode(SavedStay.self, from: Data($0.utf8)) }
    }

    /// Keeps the saved stay in step with the policy: written when a stay is confirmed or ends.
    private func persistStay() {
        let stay = policy.savedStay
        guard stay != persistedStay else { return }
        persistedStay = stay
        store.setValue(
            stay.flatMap { try? JSONEncoder().encode($0) }.flatMap { String(data: $0, encoding: .utf8) },
            forKey: Self.savedStayKey)
    }

    private func applyEffectiveSettings() {
        perform(policy.update(settings: effectiveSettings, now: Date()))
        Task { await refreshUploadStatus() }
    }

    private func perform(_ actions: [TrackerAction]) {
        for action in actions {
            switch action {
            case .apply(let profile):
                apply(profile)
            case .store(let fix, let trigger):
                insertPoint(fix, trigger: trigger)
                triggerUpload(.newPoint)
            case let .monitorStay(latitude, longitude, radius):
                let radius = min(radius, wakeManager.maximumRegionMonitoringDistance)
                // After a relaunch the region iOS kept is the same one: re-registering it could drop an exit that
                // is about to be delivered.
                if let existing = wakeManager.monitoredRegions.first(where: { $0.identifier == Self.stayRegionId })
                    as? CLCircularRegion, abs(existing.radius - radius) < 1,
                    CLLocation(latitude: existing.center.latitude, longitude: existing.center.longitude)
                        .distance(from: CLLocation(latitude: latitude, longitude: longitude)) < 1
                {
                    break
                }
                stopStayRegion()
                let region = CLCircularRegion(
                    center: CLLocationCoordinate2D(latitude: latitude, longitude: longitude),
                    radius: radius,
                    identifier: Self.stayRegionId)
                region.notifyOnEntry = false
                region.notifyOnExit = true
                wakeManager.startMonitoring(for: region)
            case .stopMonitoringStay:
                stopStayRegion()
            case .phaseChanged(let newPhase):
                phase = newPhase
            case let .heartbeatFinished(due, startedAt, fix, reused):
                recordHeartbeat(due: due, startedAt: startedAt, fix: fix, reused: reused)
            case .requestUpload(let reason):
                triggerUpload(reason)
            case .note(let text):
                // A state change: close the summary window of the old state first.
                flushDiagnostics(force: true)
                log(text)
            case .log(let text):
                log(text)
            }
        }
        if !actions.isEmpty {
            nextHeartbeatAt = policy.nextHeartbeatAt
            refreshCounts()
            sampleBatteryIfDue()
            persistStay()
        }
        syncMotionWatcher()
        scheduleTimer()
        // Every callback, timer and wake comes through here: the app runs, so the reminder moves on.
        alerts.appRan(recording: isRecording)
    }

    /// Queues a point; it stays in memory when the database can't be written (before the first unlock).
    private func insertPoint(_ fix: Fix, trigger: PointTrigger) {
        if !store.insert(fix, trigger: trigger, battery: batteryPercent), UIApplication.shared.isProtectedDataAvailable {
            logRepeated(
                "db-write",
                "Could not write a point to the database; kept in memory "
                    + "(\(store.bufferedCount) waiting)", key: "db-write")
        }
        let dropped = store.droppedFromBuffer
        if dropped > loggedDropped {
            logRepeated(
                "buffer-full",
                "Memory buffer full: points are being lost because the database "
                    + "could not be written (\(dropped) since launch)", key: "buffer-full")
            loggedDropped = dropped
        }
    }

    private func apply(_ profile: LocationProfile) {
        guard profile != currentProfile else { return }
        currentProfile = profile
        switch profile {
        case .off:
            manager.stopUpdatingLocation()
            updatesRunning = false
        case .updates(let level):
            // Off until now (e.g. a stay with heartbeats off): the silence before is not a gap in the updates.
            if !updatesRunning { lastCallbackAt = nil }
            updatesRunning = true
            manager.desiredAccuracy = level.coreLocationAccuracy
            // Always none: a coarse accuracy with a distance filter can get the app suspended (Apple DTS).
            manager.distanceFilter = kCLDistanceFilterNone
            manager.startUpdatingLocation()
        }
    }

    private func stopStayRegion() {
        for region in wakeManager.monitoredRegions where region.identifier == Self.stayRegionId {
            wakeManager.stopMonitoring(for: region)
        }
    }

    // MARK: - Motion watcher

    /// Runs the watcher exactly while the policy wants it (stationary, standard updates off) and it is not suspended.
    private func syncMotionWatcher() {
        let wanted = isRecording && policy.wantsMotionWatcher && !watcherSuspended
        if wanted, watcherTask == nil {
            startMotionWatcher()
        } else if !wanted, watcherTask != nil {
            let reason =
                !isRecording
                ? "recording stopped"
                : phase == .moving
                    ? "left the stay" : watcherSuspended ? "suspended" : "standard updates are on"
            stopMotionWatcher(reason: reason)
        }
        if phase == .moving, watcherSuspended { setWatcherSuspended(false) }
    }

    /// A wake that may mean movement (or the user opening the app) lifts a suspension.
    private func resumeMotionWatcher(because reason: String) {
        guard watcherSuspended else { return }
        setWatcherSuspended(false)
        if policy.wantsMotionWatcher { log("Motion watcher allowed again: \(reason)") }
        syncMotionWatcher()
    }

    private func setWatcherSuspended(_ suspended: Bool) {
        watcherSuspended = suspended
        store.setValue(suspended ? "1" : nil, forKey: Self.watcherSuspendedKey)
    }

    private func startMotionWatcher() {
        let now = Date()
        watcherSession = WatcherSession(startedAt: now, activeSince: now)
        log("Motion watcher started")
        watcherTask = Task { [weak self] in
            do {
                for try await update in CLLocationUpdate.liveUpdates() {
                    guard let self, !Task.isCancelled else { return }
                    self.handleWatcherUpdate(update)
                }
                guard let self, !Task.isCancelled else { return }
                self.watcherEnded("its updates ended")
            } catch {
                guard let self, !Task.isCancelled else { return }
                self.watcherEnded("error: \(error.localizedDescription)")
            }
        }
    }

    /// The updates ended on their own: don't restart in a loop, wait for the next wake.
    private func watcherEnded(_ why: String) {
        watcherTask = nil
        setWatcherSuspended(true)
        stopMotionWatcher(reason: why)
    }

    private func stopMotionWatcher(reason: String) {
        watcherTask?.cancel()
        watcherTask = nil
        guard var session = watcherSession else { return }
        watcherSession = nil
        let now = Date()
        if let since = session.activeSince {
            session.activeTotal += now.timeIntervalSince(since)
            window.watcherActiveSeconds += now.timeIntervalSince(since)
        }
        log(
            "Motion watcher stopped (\(reason)) after \(Diagnostics.duration(now.timeIntervalSince(session.startedAt))): "
                + "\(session.updates) updates, active \(Diagnostics.duration(session.activeTotal)), "
                + "paused \(session.pauses)×, resumed \(session.resumes)×")
    }

    private func handleWatcherUpdate(_ update: CLLocationUpdate) {
        guard var session = watcherSession else { return }
        let now = Date()
        session.updates += 1
        window.watcherUpdates += 1
        let still: Bool
        if #available(iOS 18.0, *) {
            still = update.stationary
            let problems = [
                (update.authorizationDenied, "authorization denied"),
                (update.authorizationDeniedGlobally, "location services off"),
                (update.authorizationRestricted, "authorization restricted"),
                (update.insufficientlyInUse, "not in use"),
                (update.locationUnavailable, "location unavailable"),
                (update.serviceSessionRequired, "service session required")
            ].filter(\.0).map(\.1)
            if !problems.isEmpty {
                logRepeated("watcher-problem", "Motion watcher: " + problems.joined(separator: ", "))
            }
        } else {
            // iOS 17 only has `isStationary`, which the SDK marks deprecated from 17.0 on: read it without the warning.
            still = (update as any LegacyStationaryUpdate).isStationary
        }
        if still, !session.paused {
            session.paused = true
            session.pausedAt = now
            session.pauses += 1
            window.watcherPauses += 1
            if let since = session.activeSince {
                session.activeTotal += now.timeIntervalSince(since)
                window.watcherActiveSeconds += now.timeIntervalSince(since)
            }
            session.activeSince = nil
            if !session.firstPauseLogged {
                session.firstPauseLogged = true
                log(
                    "Motion watcher: iOS paused updates (phone still) "
                        + "\(Diagnostics.duration(now.timeIntervalSince(session.startedAt))) after the start, "
                        + "\(session.updates) update\(session.updates == 1 ? "" : "s")")
            }
        } else if !still, session.paused {
            session.paused = false
            session.resumes += 1
            window.watcherResumes += 1
            session.activeSince = now
            session.resumedFromPauseAt = session.pausedAt
        }
        var fix: Fix?
        if let location = update.location {
            let current = Fix(location)
            fix = current
            if let pausedAt = session.resumedFromPauseAt {
                session.resumedFromPauseAt = nil
                let distance = policy.stayCenter.map { "\(Int($0.distance(to: current).rounded())) m" } ?? "?"
                log(
                    "Motion watcher: updates resumed after \(Diagnostics.duration(now.timeIntervalSince(pausedAt))) paused; "
                        + "fix \(distance) from the stay (±\(Int(current.horizontalAccuracy)) m)")
            }
        }
        watcherSession = session
        if let fix { perform(policy.watcherFix(fix, now: now)) }
        // Still the same run, and still at the stay: stop a run that lasts too long.
        if let current = watcherSession, let since = current.activeSince,
            now.timeIntervalSince(since) >= Self.watcherActiveLimit
        {
            setWatcherSuspended(true)
            log(
                "Motion watcher: \(Diagnostics.duration(now.timeIntervalSince(since))) of updates without leaving the stay; "
                    + "suspended until a location wake or the app is opened")
            syncMotionWatcher()
        }
    }

    // MARK: - Timer

    private func scheduleTimer() {
        let next = [policy.nextWakeup(), uploadWakeup].compactMap { $0 }.min()
        armTimer(at: next)
    }

    /// Wall-clock timer: `DispatchTime` stops while the device sleeps, `DispatchWallTime` does not.
    private func armTimer(at date: Date?) {
        if let date, let armed = timerDeadline, abs(armed.timeIntervalSince(date)) < 0.5 { return }
        timer?.cancel()
        timer = nil
        timerDeadline = date
        guard let date else { return }
        let source = DispatchSource.makeTimerSource(queue: .main)
        source.schedule(wallDeadline: .now() + max(1, date.timeIntervalSinceNow), leeway: .seconds(1))
        source.setEventHandler { [weak self] in
            MainActor.assumeIsolated { self?.timerFired() }
        }
        source.resume()
        timer = source
    }

    private func timerFired() {
        timerDeadline = nil
        restartIfSilent(now: Date())
        perform(policy.tick(now: Date()))
        triggerUpload(.timer)
        flushDiagnosticsIfDue()
        maintenanceIfDue()
    }

    /// While moving, fixes normally arrive every second or so. Long silence means iOS stopped delivering:
    /// restart updates, at most once per 5 minutes. Runs only when the app runs anyway (no extra wakeups).
    private func restartIfSilent(now: Date) {
        guard isRecording, let last = lastCallbackAt,
            watchdog.shouldRestart(now: now, moving: phase == .moving, lastCallbackAt: last)
        else { return }
        log(
            "No location updates for \(Diagnostics.duration(now.timeIntervalSince(last))) while moving: "
                + "restarting location updates")
        currentProfile = nil
        apply(policy.currentProfile)
    }

    // MARK: - Upload

    func triggerUpload(_ reason: UploadReason) {
        Task { await runUpload(reason) }
    }

    /// Nil when nothing was due.
    @discardableResult
    private func runUpload(_ reason: UploadReason) async -> UploadRunResult? {
        let settings = effectiveSettings
        // Most calls (one per stored point) have nothing due: decide before asking iOS for background time.
        guard await uploader.isDue(reason: reason, settings: settings) else {
            // No deadline yet, or one that has passed: work out the next one, so the timer never spins on it.
            if uploadWakeup.map({ $0 <= Date() }) ?? true { await refreshUploadStatus() }
            return nil
        }
        let background = BackgroundTask(name: "geopulse-upload")
        let work = Task {
            let result = await uploader.upload(reason: reason, settings: settings)
            await logUploadResult(result, reason: reason)
            await refreshUploadStatus()
            return result
        }
        // Out of background time: stop the run (it releases its batch) before iOS suspends the app.
        background.onExpiration = { work.cancel() }
        let result = await work.value
        background.end()
        return result
    }

    // MARK: - Send Current Location

    /// One fresh, precise fix, queued as a `manual` point and uploaded at once (like OwnTracks' publish button).
    /// Works whether recording is on or off; the tracker's own state is not touched.
    func sendCurrentLocation() {
        guard currentFixPicker == nil else { return }
        guard isConfigured else {
            currentLocation = .failed("Connect to a GeoPulse server first.")
            return
        }
        switch manager.authorizationStatus {
        case .notDetermined:
            manager.requestWhenInUseAuthorization()
            currentLocation = .failed("Allow location access, then try again.")
            return
        case .denied, .restricted:
            currentLocation = .failed("Location access is off: allow it in Settings → GeoPulse → Location.")
            return
        default:
            break
        }
        guard manager.accuracyAuthorization == .fullAccuracy else {
            currentLocation = .failed("Precise Location is off: turn it on in Settings → GeoPulse → Location.")
            return
        }
        currentFixPicker = CurrentFixPicker(requestedAt: Date())
        currentLocation = .locating
        let updates = Task { [weak self] in
            do {
                for try await update in CLLocationUpdate.liveUpdates() {
                    guard let self, !Task.isCancelled else { return }
                    if let location = update.location, self.currentFixPicker?.offer(Fix(location)) == true {
                        self.finishCurrentFix()
                        return
                    }
                }
            } catch {}
            // Ended without a precise fix: the timeout sends the best one.
        }
        let timeout = Task { [weak self] in
            try? await Task.sleep(for: .seconds(CurrentFixPicker.timeout))
            guard !Task.isCancelled else { return }
            self?.finishCurrentFix()
        }
        currentFixTasks = [updates, timeout]
    }

    private func finishCurrentFix() {
        guard let picker = currentFixPicker else { return }
        currentFixPicker = nil
        for task in currentFixTasks { task.cancel() }
        currentFixTasks = []
        guard let fix = picker.best else {
            let reason =
                picker.bestCoarseAccuracy.map { "only fixes of ±\(Diagnostics.meters($0)), too coarse to send" }
                ?? "no fix"
            log("Send Current Location: \(reason) within \(Int(CurrentFixPicker.timeout)) s")
            currentLocation = .failed(
                "No precise location within \(Int(CurrentFixPicker.timeout)) s"
                    + (picker.bestCoarseAccuracy.map { " (best ±\(Diagnostics.meters($0)))" } ?? "")
                    + ". Try again outdoors or near a window.")
            return
        }
        insertPoint(fix, trigger: .manual)
        refreshCounts()
        log(
            "Send Current Location: fix ±\(Diagnostics.meters(fix.horizontalAccuracy)) after "
                + "\(Diagnostics.duration(Date().timeIntervalSince(picker.requestedAt)))")
        currentLocation = .uploading(accuracy: fix.horizontalAccuracy)
        Task {
            let result = await runUpload(.manual)
            guard currentLocation == .uploading(accuracy: fix.horizontalAccuracy) else { return }
            switch result {
            case .uploaded(let count) where count > 0:
                currentLocation = .sent(accuracy: fix.horizontalAccuracy, at: Date())
            case .failed(let message):
                currentLocation = .saved(accuracy: fix.horizontalAccuracy, note: "The upload failed: \(message)")
            case .blocked:
                currentLocation = .saved(accuracy: fix.horizontalAccuracy, note: "The server refused the token.")
            default:
                // Busy (it goes with the run in progress), or waiting for a retry.
                currentLocation = .saved(accuracy: fix.horizontalAccuracy, note: "It uploads with the next run.")
            }
        }
    }

    /// Successes go to the summary line; failures are logged at once, the same failure again at most every 15 min.
    private func logUploadResult(_ result: UploadRunResult, reason: UploadReason) async {
        switch result {
        case .uploaded(let count) where count > 0:
            window.uploadedPoints += count
            window.uploadRuns += 1
            if uploadFailing {
                uploadFailing = false
                lastLogged["upload"] = nil
                log("Uploads work again: sent \(count) point\(count == 1 ? "" : "s") (\(reason.rawValue))")
            }
            uploadBlockedLogged = false
            if uploadStatus.authBlocked { alerts.uploadsWork() }
        case .failed(let message):
            window.failedUploads += 1
            uploadFailing = true
            let status = await uploader.status
            if status.authBlocked {
                // `uploadStatus` is still the one before this run (after a launch, the saved one): tell the user once.
                if !uploadStatus.authBlocked { alerts.uploadsRefused(waiting: pendingCount) }
                guard !uploadBlockedLogged else { return }
                uploadBlockedLogged = true
                log("Uploads stopped: \(message) \(pendingCount) points wait on the phone; the token is tried again every hour.")
                return
            }
            var text = "Upload failed (\(reason.rawValue), attempt \(status.consecutiveFailures)): \(message)"
            if let next = status.nextRetryAt {
                text += "; next try in \(Diagnostics.duration(next.timeIntervalSinceNow))"
            }
            text += "; \(pendingCount) points waiting"
            logRepeated("upload", text, key: message)
        case .cancelled:
            logRepeated("upload-cancelled", "Upload paused: iOS ended the app's background time")
        default:
            break
        }
    }

    private func refreshUploadStatus() async {
        uploadStatus = await uploader.status
        uploadWakeup = await uploader.nextWakeup(settings: effectiveSettings)
        refreshCounts()
        scheduleTimer()
    }

    // MARK: - Background refresh (the current point of a stay, and a safety net for uploads)

    func handleBackgroundRefresh(_ task: BGAppRefreshTask) {
        scheduleBackgroundRefresh()
        let started = Date()
        perform(policy.wokenUp(now: started))
        let work = Task {
            // The position check (also the one of a relaunch) ends by itself; its point goes with this upload.
            while policy.isCheckingStay, !Task.isCancelled { try? await Task.sleep(for: .milliseconds(250)) }
            let result = await uploader.upload(reason: .background, settings: effectiveSettings)
            await logUploadResult(result, reason: .background)
            await refreshUploadStatus()
            log(
                "Background refresh ran for \(Diagnostics.duration(Date().timeIntervalSince(started))): "
                    + Self.describe(result) + ", \(pendingCount) points waiting")
            switch result {
            case .failed, .cancelled: task.setTaskCompleted(success: false)
            default: task.setTaskCompleted(success: true)
            }
        }
        task.expirationHandler = {
            work.cancel()
            Task { @MainActor in self.log("Background refresh expired before the upload finished") }
        }
    }

    func scheduleBackgroundRefresh() {
        let request = BGAppRefreshTaskRequest(identifier: Self.refreshTaskId)
        request.earliestBeginDate = Date().addingTimeInterval(30 * 60)
        do {
            try BGTaskScheduler.shared.submit(request)
        } catch {
            let nsError = error as NSError
            logRepeated(
                "bg-submit",
                "Could not schedule the background refresh: \(error.localizedDescription) "
                    + "(\(nsError.domain) \(nsError.code))")
        }
    }

    private static func describe(_ result: UploadRunResult) -> String {
        switch result {
        case .notConfigured: return "no server set up"
        case .skipped: return "nothing due"
        case .busy: return "an upload was already running"
        case .backingOff: return "waiting for the next retry"
        case .blocked: return "the token was refused"
        case .uploaded(let count): return "uploaded \(count) point\(count == 1 ? "" : "s")"
        case .failed(let message): return "failed: \(message)"
        case .cancelled: return "cancelled"
        }
    }

    // MARK: - System state

    private func observeSystem() {
        let center = NotificationCenter.default
        center.addObserver(forName: .NSProcessInfoPowerStateDidChange, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self else { return }
                self.lowPowerMode = ProcessInfo.processInfo.isLowPowerModeEnabled
                self.log("Low Power Mode \(self.lowPowerMode ? "on" : "off"). Recording: \(self.effectiveSettings.summary)")
                self.applyEffectiveSettings()
            }
        }
        center.addObserver(forName: UIApplication.didBecomeActiveNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self else { return }
                self.backgroundRefresh = UIApplication.shared.backgroundRefreshStatus
                self.recoverAfterUnlock()
                AccountModel.shared.reloadFromStore()
                self.ensureCaptureRunning()
                self.triggerUpload(.foreground)
            }
        }
        center.addObserver(
            forName: UIApplication.protectedDataDidBecomeAvailableNotification, object: nil,
            queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self else { return }
                self.recoverAfterUnlock()
                let written = self.store.flushBuffer()
                if written > 0 { self.log("Wrote \(written) points kept in memory") }
                self.refreshCounts()
            }
        }
        // A reading on every 1 % change and every plug/unplug gives accurate drain rates for free.
        for name in [UIDevice.batteryLevelDidChangeNotification, UIDevice.batteryStateDidChangeNotification] {
            center.addObserver(forName: name, object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.sampleBattery() }
            }
        }
        center.addObserver(
            forName: UIApplication.backgroundRefreshStatusDidChangeNotification, object: nil,
            queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self else { return }
                self.backgroundRefresh = UIApplication.shared.backgroundRefreshStatus
                self.log("Background App Refresh \(self.backgroundRefresh.label)")
            }
        }
        // Scene-based app: the app delegate's didEnterBackground is never called, these notifications are.
        center.addObserver(forName: UIApplication.didEnterBackgroundNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self else { return }
                self.flushDiagnostics(force: true)
                self.log("App in the background (\(self.phase.rawValue))")
                self.alerts.appRan(recording: self.isRecording)
                self.scheduleBackgroundRefresh()
            }
        }
        center.addObserver(forName: UIApplication.willEnterForegroundNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self else { return }
                let last =
                    self.lastCallbackAt.map { ", last location update \(Diagnostics.duration(Date().timeIntervalSince($0))) ago" } ?? ""
                self.log("App in the foreground (\(self.phase.rawValue)\(last))")
            }
        }
    }

    private func startPathMonitor() {
        pathMonitor.pathUpdateHandler = { [weak self] path in
            let interfaces: [(NWInterface.InterfaceType, String)] = [
                (.wifi, "wifi"), (.cellular, "cellular"), (.wiredEthernet, "wired")
            ]
            let state = NetworkState(
                connected: path.status == .satisfied,
                interface: interfaces.first { path.usesInterfaceType($0.0) }?.1)
            DispatchQueue.main.async {
                MainActor.assumeIsolated {
                    guard let self else { return }
                    let previous = self.network
                    self.network = state
                    if let previous, previous.connected != state.connected {
                        self.logRepeated(
                            "network-\(state.connected)", state.connected ? "Network available again" : "No network")
                    }
                    if state.isWorthARetry(after: previous) { self.triggerUpload(.network) }
                }
            }
        }
        pathMonitor.start(queue: DispatchQueue(label: "geopulse.path"))
    }

    private func requestAuthorizationIfNeeded() {
        switch manager.authorizationStatus {
        case .notDetermined:
            manager.requestWhenInUseAuthorization()
        case .authorizedWhenInUse:
            manager.requestAlwaysAuthorization()
        default:
            break
        }
    }

    // MARK: - Status helpers

    // MARK: - Battery measurement

    /// Logs the battery level with the tracker's state. Also called from the timer path at most every 30 min.
    func sampleBattery() {
        let device = UIDevice.current
        guard device.batteryLevel >= 0 else { return }
        let charging = device.batteryState == .charging || device.batteryState == .full
        let sample = BatterySample(
            timestamp: Date(), level: Double((device.batteryLevel * 100).rounded()),
            charging: charging, lowPowerMode: lowPowerMode, phase: phase)
        store.logBattery(sample)
        lastBatterySampleAt = sample.timestamp
        batteryLevel = sample.level
        batteryDrain = BatteryDrain(samples: store.batterySamples(since: Date().addingTimeInterval(-86_400)))
    }

    private func sampleBatteryIfDue() {
        if let last = lastBatterySampleAt, Date().timeIntervalSince(last) < 30 * 60 { return }
        sampleBattery()
    }

    /// One line per MetricKit daily report: where the app's energy went (CPU, background location, GPS use).
    func logMetricSummary(_ text: String) {
        log("MetricKit: \(text)")
    }

    private func refreshCounts() {
        pendingCount = store.pendingCount(connection: AppConfig.connectionId)
        parkedCount = store.parkedCount(connection: AppConfig.connectionId)
        rejectedCount = store.rejectedCount(connection: AppConfig.connectionId)
        lastStored = store.lastPoint()
    }

    private var batteryPercent: Double? {
        let level = UIDevice.current.batteryLevel
        return level >= 0 ? Double((level * 100).rounded()) : nil
    }

    /// Heartbeats go to the summary line. Logged at once: a miss (at most every 15 min), and a heartbeat that
    /// started more than one interval late, i.e. the app was not running when it was due.
    private func recordHeartbeat(due: Date, startedAt: Date, fix: Fix?, reused: Bool) {
        let now = Date()
        let beat = HeartbeatStats.beat(
            due: due, startedAt: startedAt, now: now, reused: reused,
            timeout: effectiveSettings.heartbeatTimeoutSeconds,
            interval: TimeInterval(effectiveSettings.stationaryIntervalMinutes) * 60)
        window.recordHeartbeat(accuracy: fix?.horizontalAccuracy, delay: beat.delay, burstSeconds: beat.burst, reused: reused)
        if beat.late {
            log("Heartbeat started \(Diagnostics.duration(beat.delay)) late: the app was not running when it was due")
        }
        if fix == nil {
            logRepeated(
                "heartbeat-missed",
                "Heartbeat missed: no usable fix in \(Diagnostics.duration(beat.burst)) "
                    + "of precise location")
        }
        var stats = heartbeats
        stats.record(beat, taken: fix != nil, today: Calendar.current.startOfDay(for: now))
        heartbeats = stats
        store.setValue(
            (try? JSONEncoder().encode(stats)).flatMap { String(data: $0, encoding: .utf8) },
            forKey: "heartbeat.stats")
    }

    private func loadHeartbeatStats() -> HeartbeatStats {
        let stored = store.value(forKey: "heartbeat.stats")
            .flatMap { try? JSONDecoder().decode(HeartbeatStats.self, from: Data($0.utf8)) }
        return HeartbeatStats.restored(stored, today: Calendar.current.startOfDay(for: Date()))
    }

    /// Detects time without points while recording was on, e.g. after a force-quit.
    private func gapSinceLastPoint() -> String {
        guard isRecording,
            let gap = RecordingGap.gap(
                since: store.lastPoint()?.fix.timestamp, now: Date(),
                stationaryIntervalMinutes: settings.stationaryIntervalMinutes)
        else { return "" }
        let formatter = DateComponentsFormatter()
        formatter.allowedUnits = [.day, .hour, .minute]
        formatter.unitsStyle = .abbreviated
        let length = formatter.string(from: gap) ?? "\(Int(gap)) s"
        // With heartbeats off a stay records points only when iOS wakes the app: the silence is expected, not a sign
        // of a force-quit.
        if settings.stationaryIntervalMinutes == 0, let stay = persistedStay {
            return ". No points for \(length): stationary for \(Diagnostics.duration(Date().timeIntervalSince(stay.since))) "
                + "with heartbeats off"
        }
        return ". Gap: no points for \(length) (iOS ended the app, or it was closed from the app switcher?)"
    }

    func log(_ message: String) {
        store.log(message)
        // Private: Console shows it to a connected Mac (Xcode, a logging profile), not in a shared sysdiagnose.
        Self.logger.notice("\(message, privacy: .private)")
    }

    /// Logs `message` unless the same problem (`id`) with the same `key` was logged less than 15 min ago; then it
    /// only counts the repeat, and the next line says how many were left out.
    private func logRepeated(_ id: String, _ message: String, key: String? = nil) {
        let now = Date()
        let key = key ?? message
        if var last = lastLogged[id], last.message == key, now.timeIntervalSince(last.at) < Self.repeatInterval {
            last.suppressed += 1
            lastLogged[id] = last
            return
        }
        let suppressed = lastLogged[id]?.suppressed ?? 0
        log(message + (suppressed > 0 ? " (\(suppressed) similar line\(suppressed == 1 ? "" : "s") left out before)" : ""))
        lastLogged[id] = (key, now, 0)
    }

    // MARK: - Diagnostics

    /// The state everything else depends on, for the launch line and the top of an export.
    func stateSnapshot() -> String {
        let info = Bundle.main.infoDictionary
        let version = "\(info?["CFBundleShortVersionString"] as? String ?? "?") (\(info?["CFBundleVersion"] as? String ?? "?"))"
        var parts = ["GeoPulse \(version), iOS \(UIDevice.current.systemVersion), \(Self.deviceModel)"]
        parts.append("recording \(isRecording ? "on" : "off")")
        parts.append("permission \(authorization.label), \(preciseLocation ? "precise" : "approximate")")
        parts.append("Low Power Mode \(lowPowerMode ? "on" : "off")")
        parts.append("Background App Refresh \(backgroundRefresh.label)")
        if let batteryLevel { parts.append("battery \(Int(batteryLevel)) %") }
        parts.append(
            "\(pendingCount) points waiting" + (parkedCount > 0 ? ", \(parkedCount) of a previous connection" : "")
                + (rejectedCount > 0 ? ", \(rejectedCount) refused by the server" : ""))
        parts.append(effectiveSettings.summary + (effectiveSettings != settings ? " (Low Power Mode values)" : ""))
        return parts.joined(separator: "; ")
    }

    private static let deviceModel: String = {
        var system = utsname()
        uname(&system)
        return withUnsafeBytes(of: &system.machine) { String(decoding: $0.prefix { $0 != 0 }, as: UTF8.self) }
    }()

    /// A summary line every 15 min while recording, and when the state changes. Never schedules a wakeup.
    private func flushDiagnosticsIfDue() {
        guard Date().timeIntervalSince(window.start) >= Diagnostics.windowLength else { return }
        flushDiagnostics(force: false)
    }

    private func flushDiagnostics(force: Bool) {
        let now = Date()
        // A state change right after the last summary: let this short window run into the next one.
        if force, isRecording, now.timeIntervalSince(window.start) < 30 { return }
        defer { window = DiagnosticsWindow(start: now) }
        guard isRecording, phase != .idle else {
            _ = policy.takeFixStats(now: now)
            return
        }
        let fixes = policy.takeFixStats(now: now)
        if var session = watcherSession, let since = session.activeSince {
            window.watcherActiveSeconds += now.timeIntervalSince(since)
            session.activeTotal += now.timeIntervalSince(since)
            session.activeSince = now
            watcherSession = session
        }
        log(window.summary(fixes: fixes, phase: phase == .heartbeat ? .stationary : phase, end: now))
    }

    /// Once a day (and at launch): delete what is older than 30 days. The app may run for weeks without a relaunch.
    private func maintenanceIfDue() {
        let now = Date()
        if let last = lastMaintenanceAt, now.timeIntervalSince(last) < 24 * 3600 { return }
        lastMaintenanceAt = now
        let result = store.pruneUploaded(before: now.addingTimeInterval(-Self.retention))
        let reports = pruneMetricReports(before: now.addingTimeInterval(-Self.retention))
        if result.points + result.events + result.batterySamples + reports > 0 {
            log(
                "Cleanup: deleted \(result.points) uploaded points, \(result.events) log lines, "
                    + "\(result.batterySamples) battery samples and \(reports) MetricKit reports (older than 30 days)")
        }
    }

    /// Keeps the MetricKit files of the last 30 days, at most 32.
    private func pruneMetricReports(before date: Date) -> Int {
        func created(_ file: URL) -> Date {
            (try? file.resourceValues(forKeys: [.creationDateKey]).creationDate) ?? .distantFuture
        }
        let files = Self.metricReports().map { ($0, created($0)) }.sorted { $0.1 > $1.1 }  // newest first, both kinds
        var deleted = 0
        for (index, entry) in files.enumerated() where index >= 32 || entry.1 < date {
            if (try? FileManager.default.removeItem(at: entry.0)) != nil { deleted += 1 }
        }
        return deleted
    }

    private nonisolated static func metricReports() -> [URL] {
        let metrics = FileManager.default.urls(for: .documentDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("metrics", isDirectory: true)
        return ((try? FileManager.default.contentsOfDirectory(at: metrics, includingPropertiesForKeys: [.creationDateKey])) ?? [])
            .filter { $0.pathExtension == "json" }
    }

    /// Settings screens change one value at a time: log the edits once they settle.
    private func logSettingsChange(from old: TrackerSettings) {
        if settingsLogFrom == nil { settingsLogFrom = old }
        settingsLogTask?.cancel()
        settingsLogTask = Task { [weak self] in
            try? await Task.sleep(for: .seconds(2))
            guard !Task.isCancelled, let self, let from = self.settingsLogFrom else { return }
            self.settingsLogFrom = nil
            let changes = self.settings.changes(from: from)
            if !changes.isEmpty { self.log("Settings changed: " + changes.joined(separator: ", ")) }
        }
    }

    /// The server URL without user info, query or fragment.
    static func safeURL(_ url: URL) -> String {
        guard var components = URLComponents(url: url, resolvingAgainstBaseURL: false) else { return url.host() ?? "?" }
        components.user = nil
        components.password = nil
        components.query = nil
        components.fragment = nil
        return components.string ?? url.host() ?? "?"
    }

    /// Problems that stop or degrade recording, for the Tracking screen.
    var captureIssue: String? {
        guard isRecording else { return nil }
        switch authorization {
        case .denied, .restricted: return "Location access is off: nothing is recorded."
        case .notDetermined: return "Waiting for location permission."
        default: break
        }
        if !preciseLocation { return "Approximate location: fixes are kilometers off and are not recorded." }
        return nil
    }

    func recentEvents() -> [LogEvent] {
        store.recentEvents(limit: 1_000)
    }

    /// The log, battery samples and MetricKit reports, and with `includePoints` the last 30 days of points,
    /// as files for the share sheet. Built off the main thread, only when the user exports.
    func exportFiles(includePoints: Bool) async -> [URL] {
        let header =
            "# Exported \(Date().formatted(.iso8601)) · time zone \(TimeZone.current.identifier) "
            + "(UTC\(Self.utcOffset)) · times below are UTC\n# " + stateSnapshot() + "\n"
        let store = store
        let (files, failures) = await Task.detached(priority: .userInitiated) {
            Self.writeExport(store: store, header: header, includePoints: includePoints)
        }.value
        for failure in failures { log("Export: \(failure)") }
        return files
    }

    private static var utcOffset: String {
        let seconds = TimeZone.current.secondsFromGMT()
        return String(format: "%@%02d:%02d", seconds < 0 ? "-" : "+", abs(seconds) / 3600, abs(seconds) % 3600 / 60)
    }

    private nonisolated static func writeExport(
        store: PointStore, header: String,
        includePoints: Bool
    ) -> ([URL], [String]) {
        // A directory per export: an earlier share sheet may still be reading its files. Older ones are removed.
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("geopulse-export", isDirectory: true)
        for old in (try? FileManager.default.contentsOfDirectory(at: root, includingPropertiesForKeys: [.creationDateKey])) ?? [] {
            let created = (try? old.resourceValues(forKeys: [.creationDateKey]).creationDate) ?? .distantPast
            if created < Date().addingTimeInterval(-3_600) { try? FileManager.default.removeItem(at: old) }
        }
        let directory = root.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        let iso = Date.ISO8601FormatStyle(includingFractionalSeconds: true)
        let since = Date().addingTimeInterval(-retention)
        var files: [URL] = []
        var failures: [String] = []
        func write(_ text: String, _ name: String) {
            let url = directory.appendingPathComponent(name)
            do {
                try text.write(to: url, atomically: true, encoding: .utf8)
                files.append(url)
            } catch {
                failures.append("could not write \(name): \(error.localizedDescription)")
            }
        }

        var log = header
        for event in store.recentEvents(limit: 100_000).reversed() {
            log += "\(event.timestamp.formatted(iso))\t\(event.message)\n"
        }
        write(log, "geopulse-log.txt")

        if includePoints {
            var csv = "timestamp,lat,lon,accuracy,altitude,speed,battery,trigger,uploaded\n"
            for p in store.points(from: since, to: Date().addingTimeInterval(60)) {
                csv +=
                    "\(p.fix.timestamp.formatted(iso)),\(p.fix.latitude),\(p.fix.longitude),\(p.fix.horizontalAccuracy),"
                    + "\(p.fix.altitude.map { String($0) } ?? ""),\(p.fix.speed.map { String($0) } ?? ""),"
                    + "\(p.battery.map { String($0) } ?? ""),\(p.trigger.rawValue),\(p.uploadedAt != nil)\n"
            }
            write(csv, "geopulse-points.csv")
        }

        var battery = "timestamp,level,charging,low_power,phase\n"
        for sample in store.batterySamples(since: since) {
            battery +=
                "\(sample.timestamp.formatted(iso)),\(sample.level),\(sample.charging),\(sample.lowPowerMode),"
                + "\(sample.phase.rawValue)\n"
        }
        write(battery, "geopulse-battery.csv")

        // MetricKit reports and diagnostics, as iOS delivered them (Documents/metrics).
        return (files + metricReports(), failures)
    }
}

// MARK: - CLLocationManagerDelegate

extension TrackerController: CLLocationManagerDelegate {
    nonisolated func locationManager(_ manager: CLLocationManager, didUpdateLocations locations: [CLLocation]) {
        MainActor.assumeIsolated {
            let now = Date()
            // A significant-change fix: never recorded. It makes sure tracking runs and can prove a departure
            // (the only fix the app gets while stationary with heartbeats off).
            if manager === wakeManager {
                window.significantChanges += 1
                if launchedForLocation, !firstWakeLogged, let location = locations.last {
                    firstWakeLogged = true
                    log("Significant-change fix after a background launch (±\(Diagnostics.meters(location.horizontalAccuracy)))")
                }
                if isRecording {
                    resumeMotionWatcher(because: "a significant-change fix")
                    var actions: [TrackerAction] = []
                    for location in locations { actions += policy.wakeFix(Fix(location), now: now) }
                    actions += policy.wokenUp(now: now)
                    perform(actions)
                    currentProfile = nil
                    apply(policy.currentProfile)
                }
                return
            }
            noteCallback(now: now, accuracy: locations.last?.horizontalAccuracy)
            var actions: [TrackerAction] = []
            for location in locations {
                let fix = Fix(location)
                lastFix = fix
                actions += policy.handle(fix, now: now)
            }
            actions += policy.tick(now: now)
            perform(actions)
            flushDiagnosticsIfDue()
        }
    }

    /// Logs the first fix after launch (proof that recovery worked) and any long silence before this callback.
    private func noteCallback(now: Date, accuracy: Double?) {
        if !firstFixLogged {
            firstFixLogged = true
            log(
                "First location update \(Diagnostics.duration(now.timeIntervalSince(launchedAt))) after launch"
                    + (accuracy.map { " (±\(Diagnostics.meters($0)))" } ?? ""))
        }
        if let last = lastCallbackAt, isRecording, currentProfile != .off {
            let gap = now.timeIntervalSince(last)
            let interval = TimeInterval(effectiveSettings.stationaryIntervalMinutes) * 60
            // A heartbeat started by the timer ends a stationary gap: judge it by the stationary cadence.
            let expected: TimeInterval =
                phase == .moving
                ? 60 : max(180, interval + effectiveSettings.heartbeatTimeoutSeconds)
            if gap > expected {
                log(
                    "No location updates for \(Diagnostics.duration(gap)) (from \(last.formatted(date: .omitted, time: .standard)), "
                        + "\(phase.rawValue))")
            }
        }
        lastCallbackAt = now
    }

    nonisolated func locationManager(_ manager: CLLocationManager, didExitRegion region: CLRegion) {
        MainActor.assumeIsolated {
            guard region.identifier == Self.stayRegionId else { return }
            perform(policy.stayExited(now: Date()))
        }
    }

    nonisolated func locationManager(_ manager: CLLocationManager, didVisit visit: CLVisit) {
        MainActor.assumeIsolated {
            window.visits += 1
            resumeMotionWatcher(because: "a visit report")
            guard visit.departureDate != .distantFuture else {
                perform(policy.wokenUp(now: Date()))
                return
            }
            let actions = policy.visitDeparted(
                latitude: visit.coordinate.latitude, longitude: visit.coordinate.longitude,
                accuracy: visit.horizontalAccuracy, departure: visit.departureDate,
                now: Date())
            if actions.isEmpty, phase == .stationary || phase == .heartbeat {
                log("Visit departure ignored: another place, or it ended before this stay began")
            }
            perform(actions + policy.wokenUp(now: Date()))
        }
    }

    nonisolated func locationManager(
        _ manager: CLLocationManager, monitoringDidFailFor region: CLRegion?,
        withError error: Error
    ) {
        MainActor.assumeIsolated {
            log("Region monitoring failed: \(error.localizedDescription)")
        }
    }

    nonisolated func locationManager(_ manager: CLLocationManager, didFailWithError error: Error) {
        MainActor.assumeIsolated {
            if (error as? CLError)?.code == .locationUnknown { return }
            let code = (error as NSError).code
            logRepeated(
                "location-error-\(code)",
                "Location error \(code)\(manager === wakeManager ? " (wake services)" : ""): "
                    + error.localizedDescription)
        }
    }

    nonisolated func locationManagerDidChangeAuthorization(_ manager: CLLocationManager) {
        MainActor.assumeIsolated {
            guard manager === self.manager else { return }
            let status = manager.authorizationStatus
            let precise = manager.accuracyAuthorization == .fullAccuracy
            let wasAllowed = authorization == .authorizedAlways || authorization == .authorizedWhenInUse
            let isAllowed = status == .authorizedAlways || status == .authorizedWhenInUse
            if status != authorization || precise != preciseLocation {
                log(
                    "Permission: \(status.label), \(precise ? "precise" : "approximate")"
                        + (isRecording && !isAllowed ? ". Nothing is recorded until location access is allowed again" : "")
                        + (isRecording && isAllowed && !precise ? ". Approximate fixes are too coarse to record" : ""))
            }
            authorization = status
            preciseLocation = precise
            // Access given back while recording: start again from fresh fixes rather than wait for a wake.
            if isRecording, isAllowed, !wasAllowed, bootstrapped {
                log("Location access allowed again: restarting tracking")
                startEngine()
            }
            // Second step of the two-step prompt: When In Use first, then Always.
            if isRecording, status == .authorizedWhenInUse {
                manager.requestAlwaysAuthorization()
            }
        }
    }
}

// MARK: - Helpers

/// Where a "Send Current Location" request is.
enum CurrentLocationState: Equatable {
    case idle
    case locating
    case uploading(accuracy: Double)
    case sent(accuracy: Double, at: Date)
    /// On the phone, not uploaded yet: `note` says why.
    case saved(accuracy: Double, note: String)
    case failed(String)

    var isBusy: Bool {
        switch self {
        case .locating, .uploading: return true
        default: return false
        }
    }
}

/// Keeps the app running long enough to finish an upload when it goes to the background.
@MainActor
private final class BackgroundTask {
    private var identifier: UIBackgroundTaskIdentifier = .invalid
    /// Runs when iOS ends the background time, right before the task is ended.
    var onExpiration: (() -> Void)?

    init(name: String) {
        identifier = UIApplication.shared.beginBackgroundTask(withName: name) { [weak self] in
            MainActor.assumeIsolated {
                self?.onExpiration?()
                self?.end()
            }
        }
    }

    func end() {
        guard identifier != .invalid else { return }
        UIApplication.shared.endBackgroundTask(identifier)
        identifier = .invalid
    }
}

extension Fix {
    init(_ location: CLLocation) {
        self.init(
            timestamp: location.timestamp,
            latitude: location.coordinate.latitude,
            longitude: location.coordinate.longitude,
            horizontalAccuracy: location.horizontalAccuracy,
            altitude: location.verticalAccuracy > 0 ? location.altitude : nil,
            verticalAccuracy: location.verticalAccuracy > 0 ? location.verticalAccuracy : nil,
            speed: location.speed >= 0 ? location.speed : nil,
            course: location.course >= 0 ? location.course : nil)
    }
}

/// `CLLocationUpdate.isStationary` (iOS 17; `stationary` from iOS 18) through a protocol, so using it on iOS 17 does
/// not warn about the deprecation the SDK declares from 17.0.
private protocol LegacyStationaryUpdate {
    var isStationary: Bool { get }
}

extension CLLocationUpdate: LegacyStationaryUpdate {}

extension AccuracyLevel {
    var coreLocationAccuracy: CLLocationAccuracy {
        switch self {
        case .best: return kCLLocationAccuracyBest
        case .tenMeters: return kCLLocationAccuracyNearestTenMeters
        case .hundredMeters: return kCLLocationAccuracyHundredMeters
        }
    }
}

extension UIBackgroundRefreshStatus {
    var label: String {
        switch self {
        case .available: return "on"
        case .denied: return "off"
        case .restricted: return "restricted"
        @unknown default: return "unknown"
        }
    }
}

extension CLAuthorizationStatus {
    var label: String {
        switch self {
        case .notDetermined: return "not asked yet"
        case .restricted: return "restricted"
        case .denied: return "denied"
        case .authorizedAlways: return "Always"
        case .authorizedWhenInUse: return "While Using"
        @unknown default: return "unknown"
        }
    }
}
