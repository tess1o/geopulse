import Foundation

/// Weather of one timeline item, summarized like the web (`summarizeWeatherSamples`).
public struct WeatherSummary: Equatable, Sendable {
    public var averageTemperature: Double?
    /// The most frequent WMO code of the matched samples.
    public var weatherCode: Int?
    public var precipitationTotal: Double
    public var maxWindSpeed: Double?
}

/// Totals of a day, computed like the web (`computeTimelineSummary`): items crossing midnight count
/// with the share of their time that falls into the day.
public struct DaySummary: Equatable, Sendable {
    public var distanceMeters: Double = 0
    public var movingSeconds: Double = 0
    public var stays = 0
    public var places = 0

    public init() {}

    /// Totals of some rows (the ones a filter shows), like the web's summary of the visible items: trips by
    /// the part on their row's day, each stay and place once even when it shows on several days.
    public init(entries: [TimelineEntry]) {
        var stays = Set<String>()
        var places = Set<String>()
        for entry in entries {
            switch entry.kind {
            case let .trip(_, distance, _, _, _, _):
                let fraction = entry.duration > 0 ? entry.visibleDuration / entry.duration : 1
                distanceMeters += max(0, distance) * fraction
                movingSeconds += max(0, entry.duration) * fraction
            case .stay:
                stays.insert(entry.itemId)
                if let key = entry.favoriteId.map({ "favorite:\($0)" }) ?? entry.geocodingId.map({ "geocoding:\($0)" }) {
                    places.insert(key)
                }
            case .gap:
                break
            }
        }
        movingSeconds = movingSeconds.rounded()
        self.stays = stays.count
        self.places = places.count
    }
}

/// One row of a day: a stay, trip or data gap, with the part of it that falls into the day.
public struct TimelineEntry: Identifiable, Equatable, Sendable {
    public enum Kind: Equatable, Sendable {
        case stay(name: String, place: String?, latitude: Double, longitude: Double)
        case trip(
            movement: String, distanceMeters: Double,
            startLatitude: Double, startLongitude: Double, endLatitude: Double, endLongitude: Double)
        case gap(ongoing: Bool)
    }

    public var id: String
    /// The same for every day the item shows on (`id` gets a per-day prefix in a range).
    public var itemId: String
    /// The id on the server, for its explanation and GPX endpoints.
    public var serverId: Int64?
    public var explanation: Explanation?
    /// Stay: where to find all visits of the place in the web UI (favorite or geocoding id).
    public var favoriteId: Int64?
    public var geocodingId: Int64?
    public var city: String?
    public var country: String?
    /// Trip: the stays before and after it, when they are on the same day.
    public var originName: String?
    public var destinationName: String?
    /// The whole item.
    public var start: Date
    public var end: Date
    /// The part inside the day.
    public var visibleStart: Date
    public var visibleEnd: Date
    public var kind: Kind
    /// 1-based number among the day's stays; the map marker shows the same number.
    public var stayNumber: Int?
    public var weather: WeatherSummary?
    /// Trip: the user set the movement type.
    public var movementEdited = false
    /// Trip: the route the user drew by hand (waypoints), empty when there is none.
    public var manualRouteLine: [(latitude: Double, longitude: Double)] = []
    public var manualRoute: Bool { manualRouteLine.count >= 2 }
    /// The local timezones where the item starts and ends (location time display).
    public var startZone: LocationZone?
    public var endZone: LocationZone?
    /// Corrections the user made to the item.
    public var editCount = 0
    /// Stay: the user's label for the visit, and the place's own name.
    public var visitName: String?
    public var locationName: String?
    /// Ongoing gap: where the user most likely still is (the server's guess, for up to 12 hours).
    public var likelyPlaceName: String?

    public static func == (lhs: TimelineEntry, rhs: TimelineEntry) -> Bool {
        lhs.id == rhs.id && lhs.itemId == rhs.itemId && lhs.serverId == rhs.serverId && lhs.kind == rhs.kind
            && lhs.start == rhs.start && lhs.end == rhs.end && lhs.visibleStart == rhs.visibleStart
            && lhs.visibleEnd == rhs.visibleEnd && lhs.stayNumber == rhs.stayNumber && lhs.weather == rhs.weather
            && lhs.originName == rhs.originName && lhs.destinationName == rhs.destinationName
            && lhs.movementEdited == rhs.movementEdited && lhs.explanation == rhs.explanation
            && lhs.favoriteId == rhs.favoriteId && lhs.geocodingId == rhs.geocodingId
            && lhs.city == rhs.city && lhs.country == rhs.country
            && lhs.startZone == rhs.startZone && lhs.endZone == rhs.endZone && lhs.editCount == rhs.editCount
            && lhs.visitName == rhs.visitName && lhs.locationName == rhs.locationName
            && lhs.likelyPlaceName == rhs.likelyPlaceName
            && lhs.manualRouteLine.map(\.latitude) == rhs.manualRouteLine.map(\.latitude)
            && lhs.manualRouteLine.map(\.longitude) == rhs.manualRouteLine.map(\.longitude)
    }

    public var duration: TimeInterval { end.timeIntervalSince(start) }

    public var apiKind: TimelineKind {
        switch kind {
        case .stay: return .stay
        case .trip: return .trip
        case .gap: return .dataGap
        }
    }
    /// A completed data gap: one still going can't be filled as a whole, so its row offers no "Fill In…" (the web's
    /// gap card hides "Add missing data" too).
    public var canFill: Bool {
        guard case let .gap(ongoing) = kind else { return false }
        return !ongoing && duration > 0
    }
    public var visibleDuration: TimeInterval { visibleEnd.timeIntervalSince(visibleStart) }
    /// "Continued from" the previous day (overnight stay or trip).
    public var startsBeforeDay: Bool { start < visibleStart }
    /// Goes on after the day ends.
    public var endsAfterDay: Bool { end > visibleEnd }
}

public struct TimelineDay: Equatable, Sendable {
    public static let weatherTolerance: TimeInterval = 3_600
    public static let stayWeatherRadiusMeters: Double = 25_000

    public var start: Date
    public var end: Date
    public var entries: [TimelineEntry]
    public var summary: DaySummary

    /// `dayStart..<dayEnd` in the user's timezone. Items are kept when they overlap the day.
    /// `idPrefix` makes ids unique when an item shows on several days; `firstStayNumber` continues the
    /// stay numbering of earlier days.
    public init(
        timeline: Timeline, dayStart: Date, dayEnd: Date, weather: [WeatherSample] = [],
        idPrefix: String = "", firstStayNumber: Int = 1
    ) {
        start = dayStart
        end = dayEnd

        struct Raw {
            var id: String
            var start: Date
            var end: Date
            var kind: TimelineEntry.Kind
            var placeKey: String?
            var serverId: Int64?
            var explanation: Explanation?
            var favoriteId: Int64?
            var geocodingId: Int64?
            var city: String?
            var country: String?
            var movementEdited = false
            var manualRoute: [(latitude: Double, longitude: Double)] = []
            var startZone: LocationZone?
            var endZone: LocationZone?
            var editCount = 0
            var visitName: String?
            var locationName: String?
            var likelyPlaceName: String?
        }
        var raw: [Raw] = []
        for stay in timeline.stays {
            let placeKey =
                stay.favoriteId.map { "favorite:\($0)" } ?? stay.geocodingId.map { "geocoding:\($0)" }
                ?? stay.locationName?.trimmingCharacters(in: .whitespaces).lowercased() ?? "\(stay.latitude),\(stay.longitude)"
            raw.append(
                Raw(
                    id: "stay-\(stay.id.map(String.init) ?? "\(stay.timestamp.timeIntervalSince1970)")",
                    start: stay.timestamp, end: stay.timestamp.addingTimeInterval(stay.stayDuration),
                    kind: .stay(
                        name: stay.visitName ?? stay.locationName ?? "Unknown place",
                        place: [stay.city, stay.country].compactMap { $0 }.joined(separator: ", ").nilIfEmpty,
                        latitude: stay.latitude, longitude: stay.longitude),
                    placeKey: placeKey, serverId: stay.id, explanation: stay.explanation,
                    favoriteId: stay.favoriteId, geocodingId: stay.geocodingId, city: stay.city, country: stay.country,
                    startZone: stay.locationTimezone, endZone: stay.locationTimezone,
                    editCount: stay.activeEditCount ?? 0, visitName: stay.visitName, locationName: stay.locationName))
        }
        for trip in timeline.trips {
            raw.append(
                Raw(
                    id: "trip-\(trip.id.map(String.init) ?? "\(trip.timestamp.timeIntervalSince1970)")",
                    start: trip.timestamp, end: trip.timestamp.addingTimeInterval(trip.tripDuration),
                    kind: .trip(
                        movement: trip.movementType ?? "UNKNOWN", distanceMeters: trip.distanceMeters,
                        startLatitude: trip.latitude, startLongitude: trip.longitude,
                        endLatitude: trip.endLatitude, endLongitude: trip.endLongitude),
                    placeKey: nil, serverId: trip.id, explanation: trip.explanation,
                    movementEdited: trip.movementTypeSource?.uppercased() == "MANUAL",
                    manualRoute: (trip.manualRoute ?? []).compactMap { point in
                        point.latitude.flatMap { latitude in point.longitude.map { (latitude, $0) } }
                    },
                    startZone: trip.startLocationTimezone, endZone: trip.endLocationTimezone,
                    editCount: trip.activeEditCount ?? 0))
        }
        for gap in timeline.dataGaps {
            raw.append(
                Raw(
                    id: "gap-\(gap.id.map(String.init) ?? "\(gap.startTime.timeIntervalSince1970)")",
                    start: gap.startTime, end: gap.endTime, kind: .gap(ongoing: gap.ongoing ?? false),
                    placeKey: nil, serverId: gap.id, explanation: gap.explanation,
                    startZone: gap.startLocationTimezone, endZone: gap.endLocationTimezone,
                    editCount: gap.activeEditCount ?? 0, likelyPlaceName: gap.likelyPlaceName))
        }
        raw.sort { ($0.start, $0.end) < ($1.start, $1.end) }

        var entries: [TimelineEntry] = []
        var summary = DaySummary()
        var places = Set<String>()
        var stayCount = firstStayNumber - 1
        for item in raw {
            let overlapStart = max(item.start, dayStart)
            let overlapEnd = min(item.end, dayEnd)
            let instant = item.end <= item.start
            guard overlapEnd > overlapStart || (instant && item.start >= dayStart && item.start < dayEnd) else { continue }

            let total = item.end.timeIntervalSince(item.start)
            let fraction = total > 0 ? overlapEnd.timeIntervalSince(overlapStart) / total : 1
            var stayNumber: Int?
            switch item.kind {
            case let .trip(_, distance, _, _, _, _):
                summary.distanceMeters += max(0, distance) * fraction
                summary.movingSeconds += max(0, total) * fraction
            case .stay:
                stayCount += 1
                stayNumber = stayCount
                summary.stays += 1
                if let key = item.placeKey { places.insert(key) }
            case .gap:
                break
            }
            var entry = TimelineEntry(
                id: idPrefix + item.id, itemId: item.id, serverId: item.serverId,
                explanation: item.explanation,
                favoriteId: item.favoriteId, geocodingId: item.geocodingId,
                city: item.city, country: item.country,
                start: item.start, end: item.end,
                visibleStart: overlapStart, visibleEnd: max(overlapStart, overlapEnd),
                kind: item.kind, stayNumber: stayNumber)
            entry.weather = Self.weather(for: entry, samples: weather)
            entry.movementEdited = item.movementEdited
            entry.manualRouteLine = item.manualRoute
            entry.startZone = item.startZone
            entry.endZone = item.endZone
            entry.editCount = item.editCount
            entry.visitName = item.visitName
            entry.locationName = item.locationName
            entry.likelyPlaceName = item.likelyPlaceName
            entries.append(entry)
        }
        // A trip goes from the stay right before it to the stay right after it. With a gap or another
        // trip in between, the stay further away is not where this trip went.
        for index in entries.indices where entries[index].isTrip {
            if index > 0 { entries[index].originName = entries[index - 1].stayName }
            if index + 1 < entries.count { entries[index].destinationName = entries[index + 1].stayName }
        }
        summary.movingSeconds = summary.movingSeconds.rounded()
        summary.places = places.count
        self.entries = entries
        self.summary = summary
    }

    /// Splits a range into days (`dayStarts` ascending, the last day ending at `rangeEnd`). An item that
    /// covers several days shows on each of them, with its part of that day. Stays are numbered through
    /// the whole range, one number per stay: an overnight stay keeps its number on every day it covers,
    /// so list badges and map markers match.
    public static func days(
        timeline: Timeline, dayStarts: [Date], rangeEnd: Date,
        weather: [WeatherSample] = []
    ) -> [TimelineDay] {
        var days: [TimelineDay] = []
        for (index, start) in dayStarts.enumerated() {
            let end = index + 1 < dayStarts.count ? dayStarts[index + 1] : rangeEnd
            days.append(
                TimelineDay(
                    timeline: timeline, dayStart: start, dayEnd: end, weather: weather,
                    idPrefix: dayStarts.count > 1 ? "\(Int(start.timeIntervalSince1970))|" : ""))
        }
        var numbers: [String: Int] = [:]
        for dayIndex in days.indices {
            for entryIndex in days[dayIndex].entries.indices where days[dayIndex].entries[entryIndex].isStay {
                let itemId = days[dayIndex].entries[entryIndex].itemId
                let number = numbers[itemId] ?? (numbers.count + 1)
                numbers[itemId] = number
                days[dayIndex].entries[entryIndex].stayNumber = number
            }
        }
        return days
    }

    /// The area to ask weather for: all stays and trip ends of the timeline, or nil when empty.
    public static func weatherBounds(of timeline: Timeline)
        -> (minLatitude: Double, minLongitude: Double, maxLatitude: Double, maxLongitude: Double)?
    {
        let points =
            timeline.stays.map { ($0.latitude, $0.longitude) }
            + timeline.trips.flatMap { [($0.latitude, $0.longitude), ($0.endLatitude, $0.endLongitude)] }
        guard let first = points.first else { return nil }
        return points.reduce((first.0, first.1, first.0, first.1)) { box, point in
            (min(box.0, point.0), min(box.1, point.1), max(box.2, point.0), max(box.3, point.1))
        }
    }

    // MARK: - Weather (same rules as frontend/src/utils/weatherDisplay.js)

    static func weather(for entry: TimelineEntry, samples: [WeatherSample]) -> WeatherSummary? {
        let nearby = samples.filter { sample in
            if case let .stay(_, _, latitude, longitude) = entry.kind {
                return Fix(timestamp: sample.observedAt, latitude: latitude, longitude: longitude, horizontalAccuracy: 0)
                    .distance(
                        to: Fix(
                            timestamp: sample.observedAt, latitude: sample.latitude,
                            longitude: sample.longitude, horizontalAccuracy: 0)) <= stayWeatherRadiusMeters
            }
            if case .trip = entry.kind { return true }
            return false
        }
        let inside = nearby.filter { $0.observedAt >= entry.start && $0.observedAt <= entry.end }
        var matched = inside
        if matched.isEmpty {
            // Hourly samples: else take the nearest observation within an hour of the item.
            func distance(_ sample: WeatherSample) -> TimeInterval {
                sample.observedAt < entry.start
                    ? entry.start.timeIntervalSince(sample.observedAt)
                    : max(0, sample.observedAt.timeIntervalSince(entry.end))
            }
            let close = nearby.filter { distance($0) <= weatherTolerance }
            if let nearest = close.min(by: { (distance($0), $0.observedAt) < (distance($1), $1.observedAt) }) {
                matched = close.filter { $0.observedAt == nearest.observedAt }
            }
        }
        guard !matched.isEmpty else { return nil }

        let temperatures = matched.compactMap(\.temperature)
        let codes = matched.compactMap(\.weatherCode)
        let counts = Dictionary(codes.map { ($0, 1) }, uniquingKeysWith: +)
        let dominant = counts.max { ($0.value, $0.key) < ($1.value, $1.key) }?.key
        return WeatherSummary(
            averageTemperature: temperatures.isEmpty ? nil : temperatures.reduce(0, +) / Double(temperatures.count),
            weatherCode: dominant,
            precipitationTotal: matched.compactMap(\.precipitation).reduce(0, +),
            maxWindSpeed: matched.compactMap(\.windSpeed).max())
    }
}

extension TimelineEntry {
    public var isStay: Bool { if case .stay = kind { return true } else { return false } }
    public var isTrip: Bool { if case .trip = kind { return true } else { return false } }
    public var stayName: String? { if case let .stay(name, _, _, _) = kind { return name } else { return nil } }
}

private extension String {
    var nilIfEmpty: String? { isEmpty ? nil : self }
}
