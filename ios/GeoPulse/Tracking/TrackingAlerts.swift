import Foundation
import UserNotifications

/// The notifications of iOS the alerts use; the unit tests pass their own.
protocol AlertCenter: Sendable {
    /// Shows a notification after `delay`, replacing a waiting one with the same id. `done` is called when iOS has it.
    func schedule(id: String, title: String, body: String, after delay: TimeInterval, done: @escaping @Sendable () -> Void)
    /// Removes notifications, shown or still waiting.
    func remove(ids: [String])
    /// Asks the user once; afterwards answers what they chose.
    func requestPermission() async -> Bool
    func isAllowed() async -> Bool
}

/// Tells the user when tracking or its uploads stopped without them noticing. Local notifications: iOS keeps and shows them even when
/// the app is gone, and no server is involved.
///
/// - Closed from the app switcher: iOS usually tells a running app (`applicationWillTerminate`), which leaves a
///   notification behind.
/// - Closed while suspended, iOS says nothing. So a reminder always waits `reminderDelay` ahead and is pushed back
///   whenever the app runs: it only shows when the app didn't run for that long.
/// - The server refused the upload token: the points wait on the phone until the user signs in again.
@MainActor
final class TrackingAlerts: ObservableObject {
    /// Long, because a phone that lies still with heartbeats off may leave the app asleep for hours.
    nonisolated static let reminderDelay: TimeInterval = 12 * 3_600
    /// The reminder is pushed back at most this often: fixes arrive every second while moving.
    nonisolated static let reminderRefresh: TimeInterval = 10 * 60
    nonisolated static let stoppedId = "tracking.stopped"
    nonisolated static let reminderId = "tracking.silent"
    nonisolated static let uploadsId = "uploads.refused"
    /// How long closing may wait for iOS to take the notification; iOS gives the app about 5 s.
    private static let closingTimeout: TimeInterval = 2

    @Published private(set) var isEnabled: Bool
    /// Whether iOS lets the app show notifications; nil until asked.
    @Published private(set) var isAllowed: Bool?

    private let center: AlertCenter
    private let saveEnabled: (Bool) -> Void
    private var reminderSetAt: Date?

    init(center: AlertCenter, enabled: Bool, saveEnabled: @escaping (Bool) -> Void) {
        self.center = center
        self.isEnabled = enabled
        self.saveEnabled = saveEnabled
    }

    /// Turning the alerts on asks for permission; without it they stay off.
    func setEnabled(_ enabled: Bool, recording: Bool, now: Date = Date()) async {
        if enabled {
            let allowed = await center.requestPermission()
            isAllowed = allowed
            guard allowed else { return }
        }
        isEnabled = enabled
        saveEnabled(enabled)
        if enabled {
            appRan(recording: recording, now: now)
        } else {
            clear()
            uploadsWork()
        }
    }

    func refreshPermission() async {
        isAllowed = await center.isAllowed()
    }

    /// Call whenever the app runs: pushes the reminder back, and takes away alerts that are no longer true.
    func appRan(recording: Bool, now: Date = Date()) {
        guard isEnabled, recording else { return }
        if let set = reminderSetAt, now >= set, now.timeIntervalSince(set) < Self.reminderRefresh { return }
        reminderSetAt = now
        center.remove(ids: [Self.stoppedId, Self.reminderId])
        center.schedule(
            id: Self.reminderId, title: "GeoPulse hasn't run for 12 hours",
            body: "Open the app to check that it's still recording.", after: Self.reminderDelay, done: {})
    }

    /// The user turned recording off: nothing to warn about.
    func recordingStopped() {
        clear()
    }

    /// The server refused the upload token. Call it once per refusal, not for every retry.
    func uploadsRefused(waiting: Int) {
        guard isEnabled else { return }
        center.schedule(
            id: Self.uploadsId, title: "GeoPulse can't upload your location",
            body: "The server refused this iPhone's token. \(waiting) point\(waiting == 1 ? " is" : "s are") kept on the phone. "
                + "Sign in again to send them.",
            after: 1, done: {})
    }

    /// Uploads work again, or have a new token.
    func uploadsWork() {
        center.remove(ids: [Self.uploadsId])
    }

    /// The app is being closed. Blocks until iOS has the notification: the process ends when this returns.
    func appWillClose(recording: Bool) {
        guard isEnabled, recording else { return }
        let taken = DispatchSemaphore(value: 0)
        center.schedule(
            id: Self.stoppedId, title: "GeoPulse stopped recording",
            body: "The app was closed. Tap to open it and continue.", after: 1, done: { taken.signal() })
        _ = taken.wait(timeout: .now() + Self.closingTimeout)
    }

    private func clear() {
        reminderSetAt = nil
        center.remove(ids: [Self.stoppedId, Self.reminderId])
    }
}

/// iOS's notification center.
struct SystemAlertCenter: AlertCenter {
    func schedule(id: String, title: String, body: String, after delay: TimeInterval, done: @escaping @Sendable () -> Void) {
        let content = UNMutableNotificationContent()
        content.title = title
        content.body = body
        content.sound = .default
        let trigger = UNTimeIntervalNotificationTrigger(timeInterval: max(1, delay), repeats: false)
        UNUserNotificationCenter.current().add(UNNotificationRequest(identifier: id, content: content, trigger: trigger)) { _ in
            done()
        }
    }

    func remove(ids: [String]) {
        let center = UNUserNotificationCenter.current()
        center.removePendingNotificationRequests(withIdentifiers: ids)
        center.removeDeliveredNotifications(withIdentifiers: ids)
    }

    func requestPermission() async -> Bool {
        (try? await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound])) ?? false
    }

    func isAllowed() async -> Bool {
        let status = await UNUserNotificationCenter.current().notificationSettings().authorizationStatus
        return status == .authorized || status == .provisional || status == .ephemeral
    }
}
