import Foundation

/// A named period of the timeline ("Paris trip"), from `GET /api/v1/timeline-labels`. An active label has no
/// end yet.
public struct TimelineLabel: Decodable, Equatable, Sendable, Identifiable {
    public var id: Int64
    public var name: String
    public var startTime: Date
    public var endTime: Date?
    public var color: String?
    public var showAsPreset: Bool?
    public var isActive: Bool?

    public init(
        id: Int64, name: String, startTime: Date, endTime: Date? = nil, color: String? = nil,
        showAsPreset: Bool? = nil
    ) {
        self.id = id
        self.name = name
        self.startTime = startTime
        self.endTime = endTime
        self.color = color
        self.showAsPreset = showAsPreset
    }

    /// "#rrggbb", the web's sky blue when the label has none.
    public var hexColor: String {
        guard let color, !color.isEmpty else { return "#0ea5e9" }
        return color.hasPrefix("#") ? color : "#" + color
    }

    /// The label touches `from..<to` (an active label runs until now).
    public func overlaps(from: Date, to: Date, now: Date = Date()) -> Bool {
        startTime < to && (endTime ?? now) >= from
    }

    /// The days to show for the label, like the web: from its start to its end, but not past now. Nil when it
    /// hasn't started. `maxDays` keeps the first days of a longer label.
    public func range(now: Date = Date(), calendar: Calendar, maxDays: Int) -> (from: Date, to: Date, clipped: Bool)? {
        guard startTime <= now else { return nil }
        let from = calendar.startOfDay(for: startTime)
        // The day of the end instant, like the web (a label ending exactly at midnight includes that day).
        let last = calendar.startOfDay(for: max(min(endTime ?? now, now), startTime))
        let days = (calendar.dateComponents([.day], from: from, to: last).day ?? 0) + 1
        guard days > maxDays else { return (from, last, false) }
        return (from, calendar.date(byAdding: .day, value: maxDays - 1, to: from) ?? last, true)
    }

    /// The labels offered as quick choices in the day picker, newest first: started, and not hidden by the user.
    public static func presets(_ labels: [TimelineLabel], now: Date = Date()) -> [TimelineLabel] {
        labels.filter { $0.showAsPreset != false && $0.startTime <= now }.sorted { $0.startTime > $1.startTime }
    }
}

/// What the timeline shows: kinds of items, trips by movement, and a text search, like the web's filters
/// (frontend/src/stores/timelineFilters.js) plus movement types.
public struct TimelineFilter: Equatable, Sendable {
    public var showStays = true
    public var showTrips = true
    public var showGaps = true
    /// Movement types to hide ("CAR", "WALK"…).
    public var hiddenMovements: Set<String> = []
    public var query = ""

    public init() {}

    public var activeCount: Int {
        [
            !showStays, !showTrips, !showGaps, !hiddenMovements.isEmpty,
            !query.trimmingCharacters(in: .whitespaces).isEmpty
        ].filter { $0 }.count
    }

    public var isActive: Bool { activeCount > 0 }

    /// The name filter has text (not just spaces).
    public var isSearching: Bool { !query.trimmingCharacters(in: .whitespaces).isEmpty }

    public func matches(_ entry: TimelineEntry) -> Bool {
        switch entry.kind {
        case .stay: if !showStays { return false }
        case let .trip(movement, _, _, _, _, _):
            if !showTrips || hiddenMovements.contains(movement.uppercased()) { return false }
        case .gap: if !showGaps { return false }
        }
        let text = query.trimmingCharacters(in: .whitespaces)
        guard !text.isEmpty else { return true }
        var fields = [entry.city, entry.country, entry.originName, entry.destinationName]
        if case let .stay(name, place, _, _) = entry.kind { fields += [name, place] }
        if case let .trip(movement, _, _, _, _, _) = entry.kind { fields.append(movement) }
        return fields.compactMap { $0 }.contains { $0.localizedCaseInsensitiveContains(text) }
    }
}

// MARK: - Client

extension GeoPulseClient {
    /// All timeline labels (named periods) of the user.
    public func timelineLabels() async throws -> [TimelineLabel] {
        try await authorizedJSON("api/v1/timeline-labels")
    }
}
