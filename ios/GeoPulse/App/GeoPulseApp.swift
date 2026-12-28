import BackgroundTasks
@preconcurrency import MetricKit
import SwiftUI
import TrackerCore

@main
struct GeoPulseApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate

    var body: some Scene {
        WindowGroup {
            if AppRuntime.isRunningUnitTests {
                // The unit tests run inside the app: no screens, no network, no tracking.
                Color.clear
            } else {
                ContentView()
                    .environmentObject(TrackerController.shared)
                    .environmentObject(AccountModel.shared)
                    .environmentObject(AppRouter.shared)
                    .onOpenURL { ConnectPresenter.open($0) }
            }
        }
    }
}

enum AppRuntime {
    /// Set by Xcode for the process that hosts the GeoPulseTests bundle.
    static let isRunningUnitTests = ProcessInfo.processInfo.environment["XCTestConfigurationFilePath"] != nil
}

final class AppDelegate: NSObject, UIApplicationDelegate, MXMetricManagerSubscriber {
    func application(
        _ application: UIApplication,
        didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]?
    ) -> Bool {
        guard !AppRuntime.isRunningUnitTests else { return true }
        // Must be registered before launch finishes. Launch handler on the main queue (nil would pick a
        // background queue, and the main-actor assertion below would crash).
        BGTaskScheduler.shared.register(forTaskWithIdentifier: TrackerController.refreshTaskId, using: .main) { task in
            guard let refresh = task as? BGAppRefreshTask else { return task.setTaskCompleted(success: false) }
            MainActor.assumeIsolated { TrackerController.shared.handleBackgroundRefresh(refresh) }
        }
        MXMetricManager.shared.add(self)
        // Also runs when iOS relaunches the app in the background for a location event, with no UI.
        MainActor.assumeIsolated {
            TrackerController.shared.bootstrap(launchedForLocation: launchOptions?[.location] != nil)
        }
        return true
    }

    /// Closed from the app switcher while the app was running (iOS says nothing when it was suspended).
    func applicationWillTerminate(_ application: UIApplication) {
        guard !AppRuntime.isRunningUnitTests else { return }
        MainActor.assumeIsolated { TrackerController.shared.appWillTerminate() }
    }

    /// Daily energy and location-use metrics: saved for comparing battery use with OwnTracks.
    nonisolated func didReceive(_ payloads: [MXMetricPayload]) {
        let directory = FileManager.default.urls(for: .documentDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("metrics", isDirectory: true)
        try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        var summaries: [String] = []
        for payload in payloads {
            let name = "metrics-\(Int(payload.timeStampEnd.timeIntervalSince1970)).json"
            try? payload.jsonRepresentation().write(to: directory.appendingPathComponent(name))
            summaries.append(Self.summary(of: payload))
        }
        DispatchQueue.main.async {
            MainActor.assumeIsolated {
                summaries.forEach(TrackerController.shared.logMetricSummary)
            }
        }
    }

    /// Crashes, hangs and resource exceptions: saved next to the metrics, one log line per payload.
    nonisolated func didReceive(_ payloads: [MXDiagnosticPayload]) {
        let directory = FileManager.default.urls(for: .documentDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("metrics", isDirectory: true)
        try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        var summaries: [String] = []
        for payload in payloads {
            let name = "diagnostics-\(Int(payload.timeStampEnd.timeIntervalSince1970)).json"
            try? payload.jsonRepresentation().write(to: directory.appendingPathComponent(name))
            summaries.append(Self.summary(of: payload))
        }
        DispatchQueue.main.async {
            MainActor.assumeIsolated {
                summaries.forEach(TrackerController.shared.logMetricSummary)
            }
        }
    }

    /// "Diagnostics 21 Dec: 1 crash (SIGKILL, Namespace RUNNINGBOARD …), 0 hangs, 0 CPU exceptions, 0 disk-write exceptions".
    private nonisolated static func summary(of payload: MXDiagnosticPayload) -> String {
        let crashes = payload.crashDiagnostics ?? []
        var text =
            "diagnostics \(payload.timeStampBegin.formatted(date: .abbreviated, time: .omitted)): "
            + "\(crashes.count) crash\(crashes.count == 1 ? "" : "es")"
        if let crash = crashes.first {
            let details = [
                crash.signal.map { "signal \($0)" }, crash.exceptionType.map { "exception \($0)" },
                crash.terminationReason
            ].compactMap { $0 }
            if !details.isEmpty { text += " (" + details.joined(separator: ", ") + ")" }
        }
        text +=
            ", \(payload.hangDiagnostics?.count ?? 0) hangs, \(payload.cpuExceptionDiagnostics?.count ?? 0) CPU exceptions, "
            + "\(payload.diskWriteExceptionDiagnostics?.count ?? 0) disk-write exceptions"
        return text
    }

    /// "21 Dec: CPU 3m 10s, background 23h 40m (location 23h 40m), GPS best 1h 2m, 10 m 2h, 100 m 20h,
    /// background exits: 7 memory pressure".
    private nonisolated static func summary(of payload: MXMetricPayload) -> String {
        func text(_ measurement: Measurement<UnitDuration>?) -> String {
            guard let seconds = measurement?.converted(to: .seconds).value else { return "–" }
            let formatter = DateComponentsFormatter()
            formatter.allowedUnits = seconds >= 3_600 ? [.hour, .minute] : [.minute, .second]
            formatter.unitsStyle = .abbreviated
            return formatter.string(from: seconds) ?? "\(Int(seconds)) s"
        }
        let location = payload.locationActivityMetrics
        let time = payload.applicationTimeMetrics
        return "\(payload.timeStampBegin.formatted(date: .abbreviated, time: .omitted)): "
            + "CPU \(text(payload.cpuMetrics?.cumulativeCPUTime)), "
            + "background \(text(time?.cumulativeBackgroundTime)) (location \(text(time?.cumulativeBackgroundLocationTime))), "
            + "GPS best \(text(location?.cumulativeBestAccuracyTime)), "
            + "10 m \(text(location?.cumulativeNearestTenMetersAccuracyTime)), "
            + "100 m \(text(location?.cumulativeHundredMetersAccuracyTime))"
            + backgroundExits(payload.applicationExitMetrics?.backgroundExitData)
    }

    /// Why iOS ended the app in the background that day, e.g. ", background exits: 7 memory pressure, 1 normal":
    /// each one is a relaunch that resumes the stay.
    private nonisolated static func backgroundExits(_ data: MXBackgroundExitData?) -> String {
        guard let data else { return "" }
        let counts = [
            (data.cumulativeMemoryPressureExitCount, "memory pressure"),
            (data.cumulativeNormalAppExitCount, "normal"),
            (data.cumulativeAppWatchdogExitCount, "watchdog"),
            (data.cumulativeCPUResourceLimitExitCount, "CPU limit"),
            (data.cumulativeMemoryResourceLimitExitCount, "memory limit"),
            (data.cumulativeSuspendedWithLockedFileExitCount, "locked file"),
            (data.cumulativeBackgroundTaskAssertionTimeoutExitCount, "background task timeout"),
            (data.cumulativeAbnormalExitCount, "abnormal"),
            (data.cumulativeBadAccessExitCount, "bad access"),
            (data.cumulativeIllegalInstructionExitCount, "illegal instruction")
        ].filter { $0.0 > 0 }.map { "\($0.0) \($0.1)" }
        return counts.isEmpty ? ", no background exits" : ", background exits: " + counts.joined(separator: ", ")
    }
}
