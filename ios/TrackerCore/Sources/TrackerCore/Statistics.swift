import Foundation

/// A period's statistics, as the web Dashboard shows them (`GET /statistics`, `/statistics/weekly`,
/// `/statistics/monthly`). Distances in meters except the chart (kilometers) and the most active day (kilometers);
/// the average speed is in km/h.
public struct UserStatistics: Decodable, Equatable, Sendable {
    public var totalDistanceMeters: Double?
    /// Seconds.
    public var timeMoving: Double?
    public var dailyAverageDistanceMeters: Double?
    public var uniqueLocationsCount: Int?
    /// km/h.
    public var averageSpeed: Double?
    public var mostActiveDay: ActiveDay?
    public var places: [TopPlace]?
    public var routes: Routes?
    public var distanceChartsByTripType: [String: Chart]?

    public struct ActiveDay: Decodable, Equatable, Sendable {
        public var date: String?
        public var day: String?
        /// Kilometers.
        public var distanceTraveled: Double?
        /// Seconds.
        public var travelTime: Double?
        public var locationsVisited: Int?
    }

    public struct TopPlace: Decodable, Equatable, Sendable {
        public var name: String
        public var visits: Int?
        /// Seconds.
        public var duration: Double?
        /// [latitude, longitude].
        public var coordinates: [Double]?

        public var latitude: Double? { coordinates?.count == 2 ? coordinates?[0] : nil }
        public var longitude: Double? { coordinates?.count == 2 ? coordinates?[1] : nil }
    }

    public struct Routes: Decodable, Equatable, Sendable {
        public var uniqueRoutesCount: Int?
        public var longestTripDurationSeconds: Double?
        public var avgTripDurationSeconds: Double?
        public var longestTripDistanceMeters: Double?
        public var mostCommonRoute: CommonRoute?

        public struct CommonRoute: Decodable, Equatable, Sendable {
            public var name: String?
            public var count: Int?
        }
    }

    /// One movement type's distance per day or week: `sortKeys` are "yyyy-MM-dd" (the week's first day).
    public struct Chart: Decodable, Equatable, Sendable {
        public var labels: [String]?
        public var data: [Double]?
        public var sortKeys: [String]?
    }

    /// Nothing happened in the period: no distance, no places.
    public var isEmpty: Bool {
        (totalDistanceMeters ?? 0) <= 0 && (places ?? []).isEmpty && (uniqueLocationsCount ?? 0) == 0
    }

    /// A bar of the distance chart: one movement type on one day (or week, or month).
    public struct Bar: Equatable, Sendable {
        /// The bucket's key from the server ("2026-01-12"): the bar's category, unique per day.
        public var key: String
        public var day: Date
        public var movement: String
        public var kilometers: Double
    }

    /// The distance chart of a period: its buckets (the categories, every one the server sent, also those without
    /// distance), their bars, and what a bucket is.
    public struct DistanceChart: Equatable, Sendable {
        public enum Granularity: Equatable, Sendable { case day, week, month }

        public struct Bucket: Equatable, Sendable {
            public var key: String
            public var day: Date
        }

        public var buckets: [Bucket]
        public var bars: [Bar]
        public var granularity: Granularity
        /// The movement types with distance, in stack order.
        public var movements: [String]
    }

    public func distanceChart(calendar: Calendar, byMonth: Bool = false) -> DistanceChart {
        Self.distanceChart(distanceChartsByTripType ?? [:], calendar: calendar, byMonth: byMonth)
    }

    /// `byMonth`: a year's chart, a bucket per month. Otherwise the buckets are weeks when the server's keys are a
    /// week apart (it groups by week from 10 days on), else days; told from all its keys, not only those with distance.
    public static func distanceChart(_ charts: [String: Chart], calendar: Calendar, byMonth: Bool = false) -> DistanceChart {
        let parser = dayParser(calendar)
        let bars = distanceBarList(charts, parser: parser)
        let keys = Set(charts.values.flatMap { $0.sortKeys ?? [] })
        let buckets = keys.compactMap { key in parser.date(from: key).map { DistanceChart.Bucket(key: key, day: $0) } }
            .sorted { $0.day < $1.day }
        let weekly = zip(buckets, buckets.dropFirst()).contains { pair in
            (calendar.dateComponents([.day], from: pair.0.day, to: pair.1.day).day ?? 0) >= 7
        }
        let present = Set(bars.map(\.movement))
        let movements = movementOrder.filter(present.contains) + present.subtracting(movementOrder).sorted()
        return DistanceChart(
            buckets: buckets, bars: bars, granularity: byMonth ? .month : weekly ? .week : .day,
            movements: movements)
    }

    /// The distance chart's bars, like the web's merged axis (`chartAxisHelpers.js`): every movement type on the
    /// days any of them has, in day order, types in a fixed order so the stacks don't reshuffle. Zero bars are
    /// left out. `weekly`: the days are weeks (the server groups by week from 10 days on).
    public func distanceBars(calendar: Calendar) -> (bars: [Bar], weekly: Bool) {
        Self.distanceBars(distanceChartsByTripType ?? [:], calendar: calendar)
    }

    /// The bars of charts by movement type (the Dashboard's, or a Rewind's); `weekly` as `distanceChart` tells it.
    public static func distanceBars(_ charts: [String: Chart], calendar: Calendar) -> (bars: [Bar], weekly: Bool) {
        let chart = distanceChart(charts, calendar: calendar)
        return (chart.bars, chart.granularity == .week)
    }

    private static func dayParser(_ calendar: Calendar) -> DateFormatter {
        let parser = DateFormatter()
        parser.calendar = calendar
        parser.timeZone = calendar.timeZone
        parser.locale = Locale(identifier: "en_US_POSIX")
        parser.dateFormat = "yyyy-MM-dd"
        return parser
    }

    private static func distanceBarList(_ charts: [String: Chart], parser: DateFormatter) -> [Bar] {
        var bars: [Bar] = []
        for (movement, chart) in charts {
            let data = chart.data ?? []
            for (index, key) in (chart.sortKeys ?? []).enumerated() where index < data.count && data[index] > 0 {
                guard let day = parser.date(from: key) else { continue }
                bars.append(Bar(key: key, day: day, movement: movement, kilometers: data[index]))
            }
        }
        let order = movementOrder
        bars.sort {
            $0.day != $1.day
                ? $0.day < $1.day
                : (order.firstIndex(of: $0.movement) ?? order.count, $0.movement) < (
                    order.firstIndex(of: $1.movement) ?? order.count, $1.movement
                )
        }
        return bars
    }

    /// Stack order of the chart, like the web's dataset order.
    public static let movementOrder = [
        "CAR", "WALK", "BICYCLE", "RUNNING", "PUBLIC_TRANSPORT", "TRAIN", "FLIGHT",
        "MOTORCYCLE", "BOAT", "UNKNOWN"
    ]
}

// MARK: - Client

extension GeoPulseClient {
    /// Statistics of a range, like the web Dashboard's selected period (the server picks days or weeks for the chart).
    public func statistics(from: Date, to: Date) async throws -> UserStatistics {
        try await authorizedJSON("api/v1/statistics", query: Self.range(from, to))
    }

    /// The last 7 days (`weekly`) or 30 days (`monthly`) up to now, in the user's timezone.
    public func statistics(lastDays: Int) async throws -> UserStatistics {
        try await authorizedJSON(lastDays <= 7 ? "api/v1/statistics/weekly" : "api/v1/statistics/monthly")
    }
}
