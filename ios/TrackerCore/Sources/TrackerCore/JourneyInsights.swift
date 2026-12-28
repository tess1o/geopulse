import Foundation

// Journey Insights (`/api/v1/journey-insights`), like the web's JourneyInsights.vue: distance by movement type,
// countries and cities, activity patterns, weather extremes and achievements.

/// A text from the server with a translation key and its English version; the app shows the English one.
public struct ServerMessage: Decodable, Equatable, Sendable {
    public var key: String?
    public var fallback: String?

    public var text: String { fallback ?? key ?? "" }
}

public struct JourneyInsights: Decodable, Equatable, Sendable {
    public struct City: Decodable, Equatable, Sendable {
        public var name: String
        public var visits: Int
    }
    public struct Country: Decodable, Equatable, Sendable { public var name: String }
    public struct Geographic: Decodable, Equatable, Sendable {
        public var countries: [Country]?
        public var cities: [City]?
    }

    public struct TimePatterns: Decodable, Equatable, Sendable {
        /// "2026-03".
        public var mostActiveYearMonth: String?
        public var monthlyComparison: ServerMessage?
        /// ISO day of the week: 1 is Monday, 7 Sunday.
        public var busiestDayOfWeek: Int?
        public var dayInsight: ServerMessage?
        /// 0…23, UTC (the server buckets by the hour of the instant).
        public var mostActiveHour: Int?
        public var timeInsight: ServerMessage?
    }

    public struct Badge: Decodable, Equatable, Sendable, Identifiable {
        public var id: String
        public var title: String?
        public var description: String?
        public var icon: String?
        public var earned: Bool
        /// An instant, or a day ("2025-09-18"), or older text ("September 18, 2025").
        public var earnedDate: String?
        public var progress: Int?
        public var current: Int?
        public var target: Int?

        /// 0…100.
        public var percent: Int { min(100, max(0, progress ?? 0)) }
        public var progressText: String { "\(current ?? 0)/\(target ?? 0)" }
    }

    public struct Achievements: Decodable, Equatable, Sendable { public var badges: [Badge]? }

    /// Kilometres by movement type.
    public struct Distance: Decodable, Equatable, Sendable {
        public var byCar = 0, byMotorcycle = 0, byPublicTransport = 0, byWalk = 0, byBicycle = 0, byRunning = 0
        public var byTrain = 0, byFlight = 0, byBoat = 0, byUnknown = 0

        public init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            func value(_ key: CodingKeys) -> Int { (try? c.decodeIfPresent(Int.self, forKey: key)) ?? 0 }
            byCar = value(.byCar)
            byMotorcycle = value(.byMotorcycle)
            byPublicTransport = value(.byPublicTransport)
            byWalk = value(.byWalk)
            byBicycle = value(.byBicycle)
            byRunning = value(.byRunning)
            byTrain = value(.byTrain)
            byFlight = value(.byFlight)
            byBoat = value(.byBoat)
            byUnknown = value(.byUnknown)
        }

        private enum CodingKeys: String, CodingKey {
            case byCar, byMotorcycle, byPublicTransport, byWalk, byBicycle, byRunning, byTrain, byFlight, byBoat, byUnknown
        }

        /// (movement type, km), in the web's order.
        public var byType: [(type: String, km: Int)] {
            [
                ("CAR", byCar), ("MOTORCYCLE", byMotorcycle), ("PUBLIC_TRANSPORT", byPublicTransport), ("WALK", byWalk),
                ("BICYCLE", byBicycle), ("RUNNING", byRunning), ("TRAIN", byTrain), ("FLIGHT", byFlight), ("BOAT", byBoat),
                ("UNKNOWN", byUnknown)
            ]
        }

        public var total: Int { byType.reduce(0) { $0 + $1.km } }

        /// The types with distance and their share in percent (at least 1, like the web's legend; the shares can add up to
        /// a little more than 100, so a bar sizes its parts by `km`).
        public var shares: [(type: String, km: Int, percent: Int)] {
            let total = self.total
            guard total > 0 else { return [] }
            return byType.filter { $0.km > 0 }.map { ($0.type, $0.km, max(1, Int((Double($0.km) / Double(total) * 100).rounded()))) }
        }
    }

    public struct WeatherSample: Decodable, Equatable, Sendable {
        public var observedAt: Date?
        public var latitude: Double?
        public var longitude: Double?
        public var weatherCode: Int?
        public var condition: String?
        /// °C, mm, km/h.
        public var temperature: Double?
        public var precipitation: Double?
        public var windSpeed: Double?
    }

    public struct Weather: Decodable, Equatable, Sendable {
        public struct WettestDay: Decodable, Equatable, Sendable {
            public var date: String?
            public var precipitation: Double?
        }
        public struct Condition: Decodable, Equatable, Sendable {
            public var weatherCode: Int?
            public var label: String?
            public var samplesCount: Int?
        }
        public var samplesCount: Int?
        public var coldestTemperature: WeatherSample?
        public var hottestTemperature: WeatherSample?
        public var averageTemperature: Double?
        public var wettestDay: WettestDay?
        public var rainySamplesCount: Int?
        public var snowySamplesCount: Int?
        public var windiestSample: WeatherSample?
        public var dominantCondition: Condition?
    }

    public var geographic: Geographic?
    public var timePatterns: TimePatterns?
    public var achievements: Achievements?
    public var distanceTraveled: Distance?
    public var weather: Weather?

    /// Anything to show (the web's `hasData`).
    public var hasData: Bool {
        (distanceTraveled?.total ?? 0) > 0 || !(geographic?.countries ?? []).isEmpty || !(geographic?.cities ?? []).isEmpty
            || !(achievements?.badges ?? []).isEmpty
    }

    /// Achievement groups like the web's, by badge id; badges no group takes go under "Other".
    public static let badgeGroups: [(key: String, title: String, icon: String, prefixes: [String])] = [
        ("distance", "Distance", "🛣️", ["total_distance", "target_trip_distance", "long_hauler", "speed_deamon"]),
        ("exploration", "Exploration", "🗺️", ["country_visited", "cites_visited", "local_explorer", "local_legend"]),
        ("modes", "Ways to Travel", "🚆", ["flight_trips", "train_trips", "daily_driver"]),
        ("consistency", "Consistency", "🔥", ["daily_habit", "track_data_week", "first_month", "first_steps", "busy_bee"]),
        ("time", "Time of Day", "🕐", ["time_of_day"]),
        ("weather", "Weather", "🌦️", ["weather_"])
    ]

    public func badgesByGroup() -> [(key: String, title: String, icon: String, badges: [Badge])] {
        let badges = achievements?.badges ?? []
        var taken = Set<String>()
        var groups: [(key: String, title: String, icon: String, badges: [Badge])] = []
        for group in Self.badgeGroups {
            let matching = badges.filter { badge in group.prefixes.contains { badge.id.hasPrefix($0) } && !taken.contains(badge.id) }
            for badge in matching { taken.insert(badge.id) }
            if !matching.isEmpty { groups.append((group.key, group.title, group.icon, matching)) }
        }
        let others = badges.filter { !taken.contains($0.id) }
        if !others.isEmpty { groups.append(("other", "Other", "✨", others)) }
        return groups
    }
}

extension GeoPulseClient {
    public func journeyInsights() async throws -> JourneyInsights {
        try await authorizedJSON("api/v1/journey-insights")
    }
}
