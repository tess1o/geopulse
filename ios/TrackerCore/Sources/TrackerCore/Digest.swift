import Foundation

// Rewind (`/api/v1/digests/monthly|yearly`, `/api/v1/digest-heatmaps/monthly|yearly`), like the web's TimeDigestPage.vue:
// a month or a year at a glance.

/// A Rewind's period: a calendar month or year in the user's timezone.
public enum DigestPeriod: Hashable, Sendable {
    case month(year: Int, month: Int)
    case year(Int)

    public var year: Int {
        switch self {
        case let .month(year, _): return year
        case let .year(year): return year
        }
    }

    /// The month containing `date`, or its year.
    public static func containing(_ date: Date, yearly: Bool, calendar: Calendar) -> DigestPeriod {
        let parts = calendar.dateComponents([.year, .month], from: date)
        return yearly ? .year(parts.year ?? 2000) : .month(year: parts.year ?? 2000, month: parts.month ?? 1)
    }

    /// The month or year before (-1) or after (+1).
    public func shifted(_ step: Int) -> DigestPeriod {
        switch self {
        case let .month(year, month):
            let index = year * 12 + (month - 1) + step
            return .month(year: index / 12, month: index % 12 + 1)
        case let .year(year): return .year(year + step)
        }
    }

    /// Its first instant and the first instant after it, in `calendar`.
    public func range(in calendar: Calendar) -> (start: Date, end: Date) {
        switch self {
        case let .month(year, month):
            let start = calendar.date(from: DateComponents(year: year, month: month, day: 1)) ?? Date()
            let end = calendar.date(from: DateComponents(year: month == 12 ? year + 1 : year, month: month % 12 + 1, day: 1)) ?? start
            return (start, end)
        case let .year(year):
            let start = calendar.date(from: DateComponents(year: year, month: 1, day: 1)) ?? Date()
            return (start, calendar.date(from: DateComponents(year: year + 1, month: 1, day: 1)) ?? start)
        }
    }

    /// "March 2026" or "2026".
    public var title: String {
        switch self {
        case let .month(year, month):
            var calendar = Calendar(identifier: .gregorian)
            calendar.locale = Locale(identifier: "en_US_POSIX")
            return "\(calendar.standaloneMonthSymbols[max(0, min(11, month - 1))]) \(year)"
        case let .year(year): return String(year)
        }
    }

    /// It has started by `now` (later periods have nothing yet).
    public func hasStarted(now: Date = Date(), calendar: Calendar) -> Bool { range(in: calendar).start <= now }

    var query: [URLQueryItem] {
        switch self {
        case let .month(year, month):
            return [URLQueryItem(name: "year", value: String(year)), URLQueryItem(name: "month", value: String(month))]
        case let .year(year): return [URLQueryItem(name: "year", value: String(year))]
        }
    }

    var path: String {
        switch self {
        case .month: return "monthly"
        case .year: return "yearly"
        }
    }
}

/// A Rewind (`TimeDigest`). Distances are in metres except the chart (kilometres).
public struct TimeDigest: Decodable, Equatable, Sendable {
    public struct Metrics: Decodable, Equatable, Sendable {
        public var totalDistance: Double
        public var activeDays: Int
        public var citiesVisited: Int
        public var tripCount: Int
        public var stayCount: Int
        /// Seconds.
        public var timeMoving: Double
        public var dailyAverageDistance: Double

        public init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            totalDistance = (try? c.decodeIfPresent(Double.self, forKey: .totalDistance)) ?? 0
            activeDays = (try? c.decodeIfPresent(Int.self, forKey: .activeDays)) ?? 0
            citiesVisited = (try? c.decodeIfPresent(Int.self, forKey: .citiesVisited)) ?? 0
            tripCount = (try? c.decodeIfPresent(Int.self, forKey: .tripCount)) ?? 0
            stayCount = (try? c.decodeIfPresent(Int.self, forKey: .stayCount)) ?? 0
            timeMoving = (try? c.decodeIfPresent(Double.self, forKey: .timeMoving)) ?? 0
            dailyAverageDistance = (try? c.decodeIfPresent(Double.self, forKey: .dailyAverageDistance)) ?? 0
        }

        private enum CodingKeys: String, CodingKey {
            case totalDistance, activeDays, citiesVisited, tripCount, stayCount, timeMoving, dailyAverageDistance
        }
    }

    /// The previous period's numbers and the change.
    public struct Comparison: Decodable, Equatable, Sendable {
        public var totalDistance: Double?
        public var percentChange: Double?
        /// "increase", "decrease" or "same".
        public var direction: String?
        public var activeDays: Int?
        public var activeDaysChange: Int?
    }

    public struct Highlights: Decodable, Equatable, Sendable {
        public struct Trip: Decodable, Equatable, Sendable {
            public var distance: Double?
            public var destination: String?
            public var date: Date?
        }
        public struct Place: Decodable, Equatable, Sendable {
            public var name: String?
            public var visits: Int?
        }
        public struct Day: Decodable, Equatable, Sendable {
            public var date: Date?
            public var trips: Int?
            public var distance: Double?
        }
        public var longestTrip: Trip?
        public var mostVisited: Place?
        public var busiestDay: Day?
        public var peakHours: [String]?
    }

    public struct Milestone: Decodable, Equatable, Sendable, Identifiable {
        public var id: String
        public var title: ServerMessage?
        public var description: ServerMessage?
        public var icon: String?
        /// bronze, silver, gold, diamond.
        public var tier: String?
        public var category: String?
    }

    public struct ActivityChart: Decodable, Equatable, Sendable {
        public var chartsByTripType: [String: UserStatistics.Chart]?
    }

    public var metrics: Metrics?
    public var comparison: Comparison?
    public var highlights: Highlights?
    public var topPlaces: [UserStatistics.TopPlace]?
    public var activityChart: ActivityChart?
    public var milestones: [Milestone]?

    /// Nothing recorded in the period.
    public var isEmpty: Bool {
        (metrics?.totalDistance ?? 0) <= 0 && (metrics?.stayCount ?? 0) == 0 && (topPlaces ?? []).isEmpty
    }
}

extension GeoPulseClient {
    public func digest(_ period: DigestPeriod) async throws -> TimeDigest {
        try await authorizedJSON("api/v1/digests/\(period.path)", query: period.query)
    }

    /// Where the user stayed, moved, or both (`layer`: stays, trips, combined) during the period.
    public func digestHeatmap(_ period: DigestPeriod, layer: String = "combined") async throws -> [HeatmapPoint] {
        try await authorizedJSON("api/v1/digest-heatmaps/\(period.path)", query: period.query + [URLQueryItem(name: "layer", value: layer)])
    }
}
