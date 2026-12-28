import Foundation

/// When the Timeline reloads by itself. The app runs for days in the background (it records the location), so the
/// page must not keep what it loaded at launch: it reloads quietly when it is seen again, after an upload, and every
/// few minutes while open, as long as the shown days reach today. Past days only change through edits, which reload
/// on their own.
public enum TimelineRefresh {
    public enum Trigger: String, Sendable {
        /// The app came back to the foreground with the Timeline on screen.
        case foreground
        /// The Timeline tab was shown again.
        case tabShown
        /// This iPhone uploaded points while the Timeline was on screen.
        case upload
        /// The periodic check while the Timeline is on screen.
        case tick
    }

    public enum Decision: Equatable, Sendable {
        case none
        /// Load the same days again, keeping what is open and the camera.
        case refresh
        /// The page follows today, and today is a new day: show it.
        case newDay
    }

    /// No quiet reload sooner than this after the last load, whatever asks.
    public static let minInterval: TimeInterval = 60
    /// While the page stays open: the server's real-time timeline job runs every 5 minutes.
    public static let tickInterval: TimeInterval = 5 * 60

    /// - Parameters:
    ///   - lastLoadedAt: when the shown days last loaded; nil before the first load (that one is the page's own).
    ///   - rangeStart, rangeEnd: the shown days, from the first midnight to the one after the last day.
    ///   - todayStart: today's midnight in the profile timezone.
    ///   - followsToday: the page shows "today" until the user picks other days.
    public static func decide(
        trigger: Trigger, lastLoadedAt: Date?, now: Date, rangeStart: Date, rangeEnd: Date, todayStart: Date,
        followsToday: Bool
    ) -> Decision {
        guard let lastLoadedAt else { return .none }
        if followsToday, rangeStart != todayStart { return .newDay }
        guard rangeStart <= now, now < rangeEnd else { return .none }
        let wait = trigger == .tick ? tickInterval : minInterval
        return now.timeIntervalSince(lastLoadedAt) >= wait ? .refresh : .none
    }
}
