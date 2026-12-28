import Foundation

/// Days in the user's calendar (the profile timezone), and the instants the server filters them by. Every screen
/// takes its day boundaries here, so a day is the same on all of them: calendar days, never 24 hours (a clock
/// change makes a day 23 or 25 hours long).
public enum DayRange {
    /// From the start of `from`'s day to the last millisecond of `to`'s day (the server's ranges are inclusive).
    public static func instants(from: Date, to: Date, in calendar: Calendar) -> (start: Date, end: Date) {
        let start = calendar.startOfDay(for: from)
        let nextDay = TravelTrip.nextDay(after: calendar.startOfDay(for: to), in: calendar) ?? to
        return (start, nextDay.addingTimeInterval(-0.001))
    }

    /// `days` calendar days after `date` (before, when negative), at the same clock time where it exists.
    public static func adding(days: Int, to date: Date, in calendar: Calendar) -> Date {
        calendar.date(byAdding: .day, value: days, to: date) ?? date.addingTimeInterval(Double(days) * 86_400)
    }

    /// An instant on the last day of `start..<end`. The end is not part of an item: one ending exactly at midnight
    /// belongs to the day before. One ending any later, even by a fraction of a second, reaches into its own day.
    public static func lastInstant(start: Date, end: Date, in calendar: Calendar) -> Date {
        guard end > start, calendar.startOfDay(for: end) == end else { return end }
        return end.addingTimeInterval(-0.001)
    }

    /// The item starts and ends on one day (see `lastInstant`).
    public static func isOneDay(start: Date, end: Date, in calendar: Calendar) -> Bool {
        calendar.isDate(start, inSameDayAs: lastInstant(start: start, end: end, in: calendar))
    }

    /// With milliseconds: the end of a day is its last millisecond, which whole seconds would cut short.
    /// Rounded to the millisecond first: the formatter truncates, and 0.999 is stored as 0.99899….
    static func instant(_ date: Date) -> String {
        let milliseconds = Int64((date.timeIntervalSince1970 * 1000).rounded())
        let fraction = (milliseconds % 1000 + 1000) % 1000
        let seconds = Double((milliseconds - fraction) / 1000)
        let whole = Date(timeIntervalSince1970: seconds).formatted(Date.ISO8601FormatStyle())
        return String(whole.dropLast()) + String(format: ".%03dZ", fraction)
    }

    /// The web's quick ranges: the last 30 or 90 days, the last year, or all time (from 1 January 2000), ending today.
    public enum Preset: String, CaseIterable, Identifiable, Sendable {
        case last30Days, last90Days, lastYear, allTime

        public var id: String { rawValue }

        public var label: String {
            switch self {
            case .last30Days: return "Last 30 Days"
            case .last90Days: return "Last 90 Days"
            case .lastYear: return "Last Year"
            case .allTime: return "All Time"
            }
        }

        public func days(now: Date, in calendar: Calendar) -> (start: Date, end: Date) {
            let today = calendar.startOfDay(for: now)
            switch self {
            case .last30Days: return (calendar.date(byAdding: .day, value: -30, to: today) ?? today, today)
            case .last90Days: return (calendar.date(byAdding: .day, value: -90, to: today) ?? today, today)
            case .lastYear: return (calendar.date(byAdding: .day, value: -365, to: today) ?? today, today)
            case .allTime:
                let start = calendar.date(from: DateComponents(year: 2000, month: 1, day: 1)) ?? today
                return (start, today)
            }
        }
    }
}

/// Durations as the screens show them. Two styles on purpose: the timeline's are minutes to days and never show
/// seconds; the tracker's (Tracking, Log) are seconds to hours.
public enum DurationText {
    /// "45m", "2h 10m", "3d 4h". Under a minute rounds up, except nothing at all, which is "0m".
    public static func timeline(_ seconds: TimeInterval) -> String {
        guard seconds.isFinite, seconds > 0 else { return "0m" }
        let formatter = DateComponentsFormatter()
        formatter.allowedUnits = [.day, .hour, .minute]
        formatter.maximumUnitCount = 2
        formatter.unitsStyle = .abbreviated
        formatter.zeroFormattingBehavior = .dropAll
        formatter.calendar = Calendar(identifier: .gregorian)
        formatter.calendar?.locale = Locale(identifier: "en_US_POSIX")
        return formatter.string(from: max(60, seconds)) ?? "0m"
    }

    /// "42 s", "4 min 12 s", "2 h 5 min" (see `Diagnostics.duration`).
    public static func precise(_ seconds: TimeInterval) -> String {
        Diagnostics.duration(seconds)
    }
}
