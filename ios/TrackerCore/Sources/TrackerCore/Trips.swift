import Foundation

// Trips (`/api/v1/trips`): named periods the user travelled or plans to, like the web's TripsManagementPage.vue and
// TripWorkspacePage.vue. Called `TravelTrip` here because a timeline "trip" is a movement between two stays.

public enum TripStatus: String, Codable, Sendable, CaseIterable {
    case unplanned = "UNPLANNED"
    case upcoming = "UPCOMING"
    case active = "ACTIVE"
    case completed = "COMPLETED"
    case cancelled = "CANCELLED"

    public var title: String {
        switch self {
        case .unplanned: return "Unplanned"
        case .upcoming: return "Upcoming"
        case .active: return "Now"
        case .completed: return "Completed"
        case .cancelled: return "Cancelled"
        }
    }
}

/// A trip (`TripDto`).
public struct TravelTrip: Decodable, Equatable, Sendable, Identifiable, Hashable {
    public var id: Int64
    public var ownerFullName: String?
    /// The timeline label the trip shares its name, dates and color with.
    public var timelineLabelId: Int64?
    public var name: String
    /// Nil for an unplanned trip (no dates yet).
    public var startTime: Date?
    public var endTime: Date?
    public var status: TripStatus?
    /// "#rrggbb".
    public var color: String?
    public var notes: String?
    /// False for a trip a friend shared with you.
    public var isOwner: Bool?
    /// "OWNER", "VIEW" or "EDIT".
    public var accessRole: String?

    public init(
        id: Int64, name: String, startTime: Date?, endTime: Date?, status: TripStatus? = nil, color: String? = nil,
        notes: String? = nil, isOwner: Bool? = true, timelineLabelId: Int64? = nil, ownerFullName: String? = nil
    ) {
        self.id = id
        self.name = name
        self.startTime = startTime
        self.endTime = endTime
        self.status = status
        self.color = color
        self.notes = notes
        self.isOwner = isOwner
        self.timelineLabelId = timelineLabelId
        self.ownerFullName = ownerFullName
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decode(Int64.self, forKey: .id)
        ownerFullName = try container.decodeIfPresent(String.self, forKey: .ownerFullName)
        timelineLabelId = try container.decodeIfPresent(Int64.self, forKey: .timelineLabelId)
        name = try container.decodeIfPresent(String.self, forKey: .name) ?? "Trip"
        startTime = try container.decodeIfPresent(Date.self, forKey: .startTime)
        endTime = try container.decodeIfPresent(Date.self, forKey: .endTime)
        // A status this app doesn't know yet counts as none (the dates decide), not as a failed list.
        status = (try? container.decodeIfPresent(String.self, forKey: .status)).flatMap { TripStatus(rawValue: $0.uppercased()) }
        color = try container.decodeIfPresent(String.self, forKey: .color)
        notes = try container.decodeIfPresent(String.self, forKey: .notes)
        isOwner = try container.decodeIfPresent(Bool.self, forKey: .isOwner)
        accessRole = try container.decodeIfPresent(String.self, forKey: .accessRole)
    }

    private enum CodingKeys: String, CodingKey {
        case id, ownerFullName, timelineLabelId, name, startTime, endTime, status, color, notes, isOwner, accessRole
    }

    public var owned: Bool { isOwner != false }

    /// The dates, when it has both.
    public var range: (start: Date, end: Date)? {
        guard let startTime, let endTime, endTime > startTime else { return nil }
        return (startTime, endTime)
    }

    /// The status the server would give it now: cancelled and unplanned as stored, otherwise from the dates.
    public func currentStatus(now: Date = Date()) -> TripStatus {
        if status == .cancelled { return .cancelled }
        guard let range else { return .unplanned }
        if now < range.start { return .upcoming }
        if now > range.end { return .completed }
        return .active
    }

    /// The trip's days in `calendar`: midnight of each day from its first to its last.
    public func days(in calendar: Calendar) -> [Date] {
        guard let range else { return [] }
        let first = calendar.startOfDay(for: range.start)
        // The end is the last instant of the last day (23:59:59.999), or a midnight that ends it.
        let last = calendar.startOfDay(for: range.end.addingTimeInterval(-0.001))
        var days: [Date] = []
        var day = first
        while day <= last, days.count < 3_660 {
            days.append(day)
            guard let next = Self.nextDay(after: day, in: calendar) else { break }
            day = next
        }
        return days
    }

    /// The midnight that starts the next day. Not just "plus a day": where a day starts at 01:00 (a clock change at
    /// midnight), that would land at 01:00 of the next day too.
    public static func nextDay(after day: Date, in calendar: Calendar) -> Date? {
        calendar.date(byAdding: .day, value: 1, to: day).map { calendar.startOfDay(for: $0) }
    }
}

/// A trip's totals (`/trips/{id}/summary`).
public struct TripSummary: Decodable, Equatable, Sendable {
    public var timelineStays: Int
    public var timelineTrips: Int
    public var totalDistanceMeters: Double
    public var totalTripDurationSeconds: Double
    public var actualPlacesCount: Int

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        timelineStays = try container.decodeIfPresent(Int.self, forKey: .timelineStays) ?? 0
        timelineTrips = try container.decodeIfPresent(Int.self, forKey: .timelineTrips) ?? 0
        totalDistanceMeters = try container.decodeIfPresent(Double.self, forKey: .totalDistanceMeters) ?? 0
        totalTripDurationSeconds = try container.decodeIfPresent(Double.self, forKey: .totalTripDurationSeconds) ?? 0
        actualPlacesCount = try container.decodeIfPresent(Int.self, forKey: .actualPlacesCount) ?? 0
    }

    private enum CodingKeys: String, CodingKey {
        case timelineStays, timelineTrips, totalDistanceMeters, totalTripDurationSeconds, actualPlacesCount
    }
}

/// What a new or changed trip is: name, dates (both or neither), color, notes.
public struct TripDraft: Equatable, Sendable {
    public var name: String
    public var startTime: Date?
    public var endTime: Date?
    public var color: String
    public var notes: String
    /// Only `cancelled` is ever sent; every other status follows the dates.
    public var cancelled: Bool

    public init(
        name: String = "", startTime: Date? = nil, endTime: Date? = nil, color: String = "#3b82f6",
        notes: String = "", cancelled: Bool = false
    ) {
        self.name = name
        self.startTime = startTime
        self.endTime = endTime
        self.color = color
        self.notes = notes
        self.cancelled = cancelled
    }

    public init(_ trip: TravelTrip) {
        self.init(
            name: trip.name, startTime: trip.startTime, endTime: trip.endTime, color: trip.color ?? "#3b82f6",
            notes: trip.notes ?? "", cancelled: trip.status == .cancelled)
    }

    /// Whole days in `calendar`, like the web's date range picker: from the first day's midnight to the last
    /// instant of the last day.
    public static func range(firstDay: Date, lastDay: Date, in calendar: Calendar) -> (start: Date, end: Date) {
        let first = calendar.startOfDay(for: min(firstDay, lastDay))
        let last = calendar.startOfDay(for: max(firstDay, lastDay))
        let next = TravelTrip.nextDay(after: last, in: calendar) ?? last.addingTimeInterval(86_400)
        return (first, next.addingTimeInterval(-0.001))
    }

    /// Why it can't be saved yet, or nil.
    public var problem: String? {
        let name = self.name.trimmingCharacters(in: .whitespacesAndNewlines)
        if name.isEmpty { return "Give the trip a name." }
        if name.count > 150 { return "The name can be at most 150 characters." }
        if (startTime == nil) != (endTime == nil) { return "Choose both dates, or neither." }
        if let startTime, let endTime, endTime <= startTime { return "The trip must end after it starts." }
        if notes.count > 4_000 { return "Notes can be at most 4,000 characters." }
        if color.range(of: "^#[0-9A-Fa-f]{6}$", options: .regularExpression) == nil { return "Choose a color." }
        return nil
    }

    /// The JSON body. `withStatus`: an update (creating takes no status).
    func body(withStatus: Bool) throws -> Data {
        var body: [String: Any] = ["name": name.trimmingCharacters(in: .whitespacesAndNewlines), "color": color.lowercased()]
        let trimmedNotes = notes.trimmingCharacters(in: .whitespacesAndNewlines)
        body["notes"] = trimmedNotes.isEmpty ? NSNull() : trimmedNotes
        // With milliseconds: a trip ends at the last instant of its last day (23:59:59.999).
        // Rounded to the millisecond first: the formatter truncates, and .999 is stored as .99899….
        let format = Date.ISO8601FormatStyle(includingFractionalSeconds: true)
        func text(_ date: Date) -> String {
            Date(timeIntervalSince1970: (date.timeIntervalSince1970 * 1_000).rounded() / 1_000).formatted(format)
        }
        body["startTime"] = startTime.map(text) ?? NSNull()
        body["endTime"] = endTime.map(text) ?? NSNull()
        if withStatus, cancelled { body["status"] = TripStatus.cancelled.rawValue }
        return try JSONSerialization.data(withJSONObject: body, options: [.sortedKeys])
    }
}

/// A row of a trip's days: a day, or several days in a row with nothing recorded (one row instead of many).
public enum TripDayRun: Equatable, Sendable {
    case day(Int)
    /// The first and last index of the empty days.
    case empty(Int, Int)

    /// `isEmpty[i]`: day `i` has nothing recorded. A single empty day stays a day of its own.
    public static func runs(_ isEmpty: [Bool]) -> [TripDayRun] {
        var runs: [TripDayRun] = []
        var index = 0
        while index < isEmpty.count {
            guard isEmpty[index] else {
                runs.append(.day(index))
                index += 1
                continue
            }
            var last = index
            while last + 1 < isEmpty.count, isEmpty[last + 1] { last += 1 }
            runs.append(last > index ? .empty(index, last) : .day(index))
            index = last + 1
        }
        return runs
    }
}

/// A place the user stayed at during a trip, with its stays added up.
public struct TripPlace: Equatable, Sendable, Identifiable {
    public var id: String
    public var name: String
    public var city: String?
    public var country: String?
    public var ref: PlaceRef?
    public var latitude: Double
    public var longitude: Double
    public var visits: Int
    /// Seconds, of the stays' parts inside the trip.
    public var seconds: Double
    public var firstArrival: Date

    /// The places of `stays`, longest total time first: one per favorite or geocoded place, else per name and spot.
    /// Stays reaching outside `range` count only their part inside it.
    public static func places(of stays: [Timeline.Stay], within range: (start: Date, end: Date)?) -> [TripPlace] {
        var places: [String: TripPlace] = [:]
        for stay in stays {
            let start = max(stay.timestamp, range?.start ?? stay.timestamp)
            let end = min(stay.timestamp.addingTimeInterval(stay.stayDuration), range?.end ?? .distantFuture)
            let seconds = max(0, end.timeIntervalSince(start))
            let ref = PlaceRef(favoriteId: stay.favoriteId, geocodingId: stay.geocodingId)
            let name = stay.locationName ?? stay.visitName ?? "Unknown place"
            let key =
                ref.map { "\($0.kind.rawValue):\($0.id)" }
                ?? "name:\(name)|\((stay.latitude * 1_000).rounded())|\((stay.longitude * 1_000).rounded())"
            if var place = places[key] {
                place.visits += 1
                place.seconds += seconds
                if stay.timestamp < place.firstArrival { place.firstArrival = stay.timestamp }
                places[key] = place
            } else {
                places[key] = TripPlace(
                    id: key, name: name, city: stay.city, country: stay.country, ref: ref,
                    latitude: stay.latitude, longitude: stay.longitude, visits: 1, seconds: seconds,
                    firstArrival: stay.timestamp)
            }
        }
        return places.values.sorted { lhs, rhs in
            lhs.seconds != rhs.seconds ? lhs.seconds > rhs.seconds : lhs.firstArrival < rhs.firstArrival
        }
    }
}

extension PhotoQuery {
    /// Every photo taken during a trip, wherever (the web's trip photos).
    public static func trip(_ trip: TravelTrip) -> PhotoQuery? {
        guard let range = trip.range else { return nil }
        return period(from: range.start, to: range.end)
    }

    /// Every photo taken in a period, wherever (a Rewind's photos).
    public static func period(from: Date, to: Date) -> PhotoQuery {
        PhotoQuery(from: from, to: to)
    }
}

extension PlaceVisit {
    /// A timeline stay as a row of a stays list.
    public init?(stay: Timeline.Stay) {
        guard let id = stay.id else { return nil }
        self.init(
            id: id, timestamp: stay.timestamp, stayDuration: stay.stayDuration, latitude: stay.latitude,
            longitude: stay.longitude, locationName: stay.locationName ?? stay.visitName, city: stay.city,
            locationTimezone: stay.locationTimezone)
    }

    /// One page of `visits` in `order`, like the server's `…/visits` pages.
    public static func page(_ visits: [PlaceVisit], page: Int, size: Int, order: VisitOrder) -> Page<PlaceVisit> {
        let sorted: [PlaceVisit]
        switch order {
        case .newest: sorted = visits.sorted { $0.timestamp > $1.timestamp }
        case .oldest: sorted = visits.sorted { $0.timestamp < $1.timestamp }
        case .longest:
            sorted = visits.sorted { $0.stayDuration != $1.stayDuration ? $0.stayDuration > $1.stayDuration : $0.timestamp < $1.timestamp }
        }
        let size = max(1, size)
        let start = min(sorted.count, max(0, page) * size)
        let items = Array(sorted[start..<min(sorted.count, start + size)])
        return Page(
            items: items, page: page, size: size, totalElements: sorted.count,
            totalPages: (sorted.count + size - 1) / size)
    }
}

extension GeoPulseClient {
    /// The user's trips and the trips friends shared with them.
    public func trips() async throws -> [TravelTrip] {
        try await authorizedJSON("api/v1/trips")
    }

    public func trip(id: Int64) async throws -> TravelTrip {
        try await authorizedJSON("api/v1/trips/\(id)")
    }

    public func createTrip(_ draft: TripDraft) async throws -> TravelTrip {
        try await authorizedJSON("api/v1/trips", method: "POST", body: try draft.body(withStatus: false))
    }

    /// A trip with the name, dates and color of a timeline label, linked to it.
    public func createTrip(fromLabel labelId: Int64) async throws -> TravelTrip {
        try await authorizedJSON("api/v1/trips/from-timeline-label/\(labelId)", method: "POST")
    }

    public func updateTrip(id: Int64, _ draft: TripDraft) async throws -> TravelTrip {
        try await authorizedJSON("api/v1/trips/\(id)", method: "PUT", body: try draft.body(withStatus: true))
    }

    /// `deletingLabel`: also delete the timeline label it is linked to.
    public func deleteTrip(id: Int64, deletingLabel: Bool) async throws {
        _ = try await authorized(
            "api/v1/trips/\(id)", method: "DELETE",
            query: [URLQueryItem(name: "mode", value: deletingLabel ? "delete_both" : "unlink_only")],
            body: nil)
    }

    public func tripSummary(id: Int64) async throws -> TripSummary {
        try await authorizedJSON("api/v1/trips/\(id)/summary")
    }

    /// The owner's stays, trips and data gaps during the trip (a collaborator sees the owner's).
    public func tripTimeline(id: Int64, locationTimezones: Bool = false) async throws -> Timeline {
        try await authorizedJSON(
            "api/v1/trips/\(id)/timeline",
            query: locationTimezones ? [URLQueryItem(name: "includeLocationTimezones", value: "true")] : [])
    }

    /// The owner's recorded path during the trip (simplified), one list per segment. The server sends only `points`
    /// here (no segments), so they come back as one line. For the user's own trips `path(from:to:)` is better: it is
    /// split where recording stopped.
    public func tripPath(id: Int64) async throws -> [[PathPoint]] {
        struct Path: Decodable {
            var points: [PathPoint]?
            var segments: [[PathPoint]]?
        }
        let path: Path = try await authorizedJSON("api/v1/trips/\(id)/path")
        if let segments = path.segments, !segments.isEmpty { return segments }
        let points = path.points ?? []
        return points.count >= 2 ? [points] : []
    }
}
