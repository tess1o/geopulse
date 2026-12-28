import Foundation

/// Correcting the timeline, like the web's edit drawer (frontend/src/components/timeline/TimelineEditDrawer.vue,
/// utils/timelineEditPlace.js): one operation on one item, previewed by the server, then saved as a correction
/// group that rebuilds the timeline and can be undone.
public enum TimelineCorrections {
    /// The operations the app offers.
    public enum Op: String, Sendable {
        case setLabel = "SET_LABEL"
        case setPlace = "SET_PLACE"
        case setTripType = "SET_TRIP_TYPE"
        case resize = "RESIZE"
        case placeStay = "PLACE_STAY"
        case merge = "MERGE"
        case clear = "CLEAR"
    }

    /// The movement types a trip can be set to (the web's list).
    public static let movementTypes = [
        "WALK", "BICYCLE", "RUNNING", "CAR", "MOTORCYCLE", "PUBLIC_TRANSPORT", "TRAIN",
        "FLIGHT", "BOAT", "UNKNOWN"
    ]

    /// A place for a stay: a favorite or known place by reference (the server keeps its current name), or a new
    /// point with a name.
    public struct Place: Equatable, Sendable {
        public var favoriteId: Int64?
        public var geocodingId: Int64?
        public var latitude: Double?
        public var longitude: Double?
        public var name: String

        public init(
            favoriteId: Int64? = nil, geocodingId: Int64? = nil, latitude: Double? = nil,
            longitude: Double? = nil, name: String
        ) {
            self.favoriteId = favoriteId
            self.geocodingId = geocodingId
            self.latitude = latitude
            self.longitude = longitude
            self.name = name
        }

        /// The stay's current place.
        public init?(stay: TimelineEntry) {
            guard case let .stay(_, _, latitude, longitude) = stay.kind else { return nil }
            self.init(
                favoriteId: stay.favoriteId, geocodingId: stay.favoriteId == nil ? stay.geocodingId : nil,
                latitude: latitude, longitude: longitude, name: stay.locationName ?? stay.stayName ?? "")
        }

        var payload: [String: Any] {
            if let favoriteId { return ["favoriteId": favoriteId] }
            if let geocodingId { return ["geocodingId": geocodingId] }
            return ["locationName": name, "latitude": latitude as Any, "longitude": longitude as Any]
        }

        public func same(as other: Place?) -> Bool {
            guard let other else { return false }
            if let favoriteId { return favoriteId == other.favoriteId }
            if let geocodingId { return geocodingId == other.geocodingId }
            return other.favoriteId == nil && other.geocodingId == nil && latitude == other.latitude
                && longitude == other.longitude && name == other.name
        }
    }

    /// What a removed item becomes: joined neighbours, the one before or after taking its time, or a gap.
    public enum Resolution: String, CaseIterable, Sendable {
        case merge = "MERGE"
        case extendPrevious = "EXTEND_PREVIOUS"
        case extendNext = "EXTEND_NEXT"
        case gap = "GAP"
        case dismiss = "DISMISS"
    }

    /// The items around one, in time order (each item once, though an overnight item shows on two days).
    public struct Neighbours: Equatable, Sendable {
        public var previous: TimelineEntry?
        public var next: TimelineEntry?
        /// What a merge would join: the nearest item of the same kind, at most one item away.
        public var mergePrevious: TimelineEntry?
        public var mergeNext: TimelineEntry?
    }

    /// One item per `itemId`, in time order.
    public static func items(_ entries: [TimelineEntry]) -> [TimelineEntry] {
        var seen = Set<String>()
        return entries.filter { seen.insert($0.itemId).inserted }.sorted { $0.start < $1.start }
    }

    public static func neighbours(of entry: TimelineEntry, in entries: [TimelineEntry]) -> Neighbours {
        let all = items(entries)
        guard let index = all.firstIndex(where: { $0.itemId == entry.itemId }) else { return Neighbours() }
        func at(_ offset: Int) -> TimelineEntry? { all.indices.contains(index + offset) ? all[index + offset] : nil }
        func sameKind(_ step: Int) -> TimelineEntry? {
            let immediate = at(step)
            let candidate = immediate.map { sameType($0, entry) } == true ? immediate : at(2 * step)
            guard let candidate, sameType(candidate, entry), canMerge(entry, candidate) else { return nil }
            return candidate
        }
        return Neighbours(previous: at(-1), next: at(1), mergePrevious: sameKind(-1), mergeNext: sameKind(1))
    }

    static func sameType(_ a: TimelineEntry, _ b: TimelineEntry) -> Bool { a.apiKind == b.apiKind }

    /// Like the web's canMergeTimelineEvents: trips of one movement without drawn routes; stays at the same
    /// favorite or known place, or within 200 m of each other when neither has one.
    public static func canMerge(_ a: TimelineEntry?, _ b: TimelineEntry?) -> Bool {
        guard let a, let b, sameType(a, b) else { return false }
        switch (a.kind, b.kind) {
        case let (.trip(movementA, _, _, _, _, _), .trip(movementB, _, _, _, _, _)):
            return !a.manualRoute && !b.manualRoute && movementA == movementB
        case let (.stay(_, _, latA, lonA), .stay(_, _, latB, lonB)):
            if a.favoriteId != nil || b.favoriteId != nil { return a.favoriteId != nil && a.favoriteId == b.favoriteId }
            if a.geocodingId != nil || b.geocodingId != nil { return a.geocodingId != nil && a.geocodingId == b.geocodingId }
            return SpeedBand.haversine(
                PathPoint(latitude: latA, longitude: lonA, timestamp: .distantPast),
                PathPoint(latitude: latB, longitude: lonB, timestamp: .distantPast)) <= 200
        default:
            return true
        }
    }

    /// A correction of `entry` (the web's request()): it is anchored on the whole item, and may change the time
    /// from the item before it (or the merge target) to the one after it.
    public static func request(
        _ op: Op, entry: TimelineEntry, neighbours: Neighbours, label: String? = nil,
        place: Place? = nil, movement: String? = nil, start: Date? = nil, end: Date? = nil,
        splitAt: Date? = nil, mergeNext: Bool = false, resolution: Resolution? = nil
    ) -> [String: Any] {
        var anchorStart = entry.start
        let anchorEnd = entry.end
        var payload: [String: Any] = [:]
        switch op {
        case .setLabel: payload["visitName"] = (label ?? "").trimmingCharacters(in: .whitespaces)
        case .setPlace: payload.merge(place?.payload ?? [:]) { $1 }
        case .setTripType: payload["movementType"] = movement
        case .resize:
            payload["start"] = instant(start ?? entry.start)
            payload["end"] = instant(end ?? entry.end)
        case .placeStay:
            // Splitting a visit fills its second part with the chosen place.
            anchorStart = splitAt ?? entry.start
            payload.merge(place?.payload ?? [:]) { $1 }
            payload["explanation"] = "MANUAL_SPLIT"
            payload["carveExplanation"] = "MANUAL_SPLIT"
        case .merge: payload["direction"] = mergeNext ? "NEXT" : "PREVIOUS"
        case .clear: payload["resolution"] = resolution?.rawValue
        }
        if case let .trip(_, _, startLat, startLon, endLat, endLon) = entry.kind,
            op == .setTripType || (op == .clear && entry.duration == 0)
        {
            payload["sourceType"] = "TRIP"
            payload["sourceStartLatitude"] = startLat
            payload["sourceStartLongitude"] = startLon
            payload["sourceEndLatitude"] = endLat
            payload["sourceEndLongitude"] = endLon
        }
        let mergePrevious = op == .merge && !mergeNext ? neighbours.mergePrevious : nil
        let mergeNextItem = op == .merge && mergeNext ? neighbours.mergeNext : nil
        let starts = [op == .placeStay ? entry.start : anchorStart, neighbours.previous?.start, mergePrevious?.start]
            .compactMap { $0 }
        let ends = [anchorEnd, neighbours.next?.end, mergeNextItem?.end].compactMap { $0 }
        var request: [String: Any] = [
            "op": op.rawValue, "anchorStart": instant(anchorStart), "anchorEnd": instant(anchorEnd),
            "payload": payload
        ]
        // An empty range (a zero-length trip with nothing around it) is left to the server's default.
        if let from = starts.min(), let to = ends.max(), from < to {
            request["affectedFrom"] = instant(from)
            request["affectedTo"] = instant(to)
        }
        return request
    }

    /// A trip's route drawn by hand (the web's route editor): its start, the points in between and its end, in
    /// order. The server draws the trip along them instead of its GPS points.
    public static func routeRequest(_ entry: TimelineEntry, waypoints: [(latitude: Double, longitude: Double)]) -> [String: Any] {
        [
            "op": "SET_ROUTE", "anchorStart": instant(entry.start), "anchorEnd": instant(entry.end),
            "affectedFrom": instant(entry.start), "affectedTo": instant(entry.end),
            "payload": ["waypoints": waypoints.map { ["latitude": $0.latitude, "longitude": $0.longitude] }]
        ]
    }

    /// A new name for one stay only, keeping its favorite (the web's "only this visit" rename).
    public static func renameStayRequest(_ entry: TimelineEntry, favoriteId: Int64, name: String) -> [String: Any]? {
        guard case let .stay(_, _, latitude, longitude) = entry.kind else { return nil }
        return [
            "op": Op.setPlace.rawValue, "anchorStart": instant(entry.start), "anchorEnd": instant(entry.end),
            "affectedFrom": instant(entry.start), "affectedTo": instant(entry.end),
            "payload": [
                "favoriteId": favoriteId, "latitude": latitude, "longitude": longitude,
                "locationName": name.trimmingCharacters(in: .whitespaces), "locationNameCustom": true
            ] as [String: Any]
        ]

    }

    static func instant(_ date: Date) -> String {
        date.formatted(Date.ISO8601FormatStyle(includingFractionalSeconds: true))
    }
}

/// The server's preview of a correction: the events of the affected time after it.
public struct CorrectionPreview: Decodable, Equatable, Sendable {
    public struct Event: Decodable, Equatable, Sendable {
        /// STAY, TRIP or DATA_GAP.
        public var type: String
        public var start: Date
        public var end: Date
        public var label: String?
        public var locationName: String?
    }

    public struct Warning: Decodable, Equatable, Sendable {
        public var code: String?
        public var severity: String?
        public var message: String?
    }

    public var events: [Event]
    public var warnings: [Warning]?
    public var token: String?
}

/// A saved correction group and the rebuild it started.
public struct CorrectionSaved: Decodable, Equatable, Sendable {
    public var groupId: String?
    public var timelineJobId: String?
    public var timelineJobQueued: Bool?
}

/// One saved correction, for the history.
public struct TimelineCorrection: Decodable, Equatable, Sendable, Identifiable {
    public var id: Int64
    public var groupId: String
    public var op: String
    public var anchorStart: Date?
    public var anchorEnd: Date?
    public var affectedFrom: Date?
    public var affectedTo: Date?
    /// ACTIVE or UNDONE (and others the app shows as is).
    public var status: String?
    public var applied: Bool?
    public var createdAt: Date?
}

/// Filling a gap with what happened, like the web's missing-activity editor
/// (frontend/src/components/timeline/MissingActivityEditor.vue): a batch of stays and trips, previewed and saved
/// as one correction.
public enum GapFill {
    public struct Activity: Equatable, Sendable {
        public enum Kind: String, Sendable {
            case stay = "STAY"
            case trip = "TRIP"
        }

        public var kind: Kind
        public var start: Date
        public var end: Date
        /// Stay: where.
        public var place: TimelineCorrections.Place?
        public var visitName: String
        /// Trip: how, and from where to where.
        public var movement: String
        public var from: TimelineCorrections.Place?
        public var to: TimelineCorrections.Place?

        public init(
            kind: Kind, start: Date, end: Date, place: TimelineCorrections.Place? = nil, visitName: String = "",
            movement: String = "UNKNOWN", from: TimelineCorrections.Place? = nil, to: TimelineCorrections.Place? = nil
        ) {
            self.kind = kind
            self.start = start
            self.end = end
            self.place = place
            self.visitName = visitName
            self.movement = movement
            self.from = from
            self.to = to
        }

        /// What is missing before it can be saved, or nil.
        public var problem: String? {
            if end <= start { return "The end must be after the start." }
            switch kind {
            case .stay: return place == nil ? "Choose where you were." : nil
            case .trip: return from == nil || to == nil ? "Choose where the trip started and ended." : nil
            }
        }

        var json: [String: Any] {
            var json: [String: Any] = [
                "segmentType": kind.rawValue,
                "startTime": TimelineCorrections.instant(start), "endTime": TimelineCorrections.instant(end)
            ]
            switch kind {
            case .stay:
                if let place { json.merge(place.reference) { $1 } }
                let label = visitName.trimmingCharacters(in: .whitespaces)
                if !label.isEmpty { json["visitName"] = label }
            case .trip:
                json["movementType"] = movement
                json["startPlace"] = from?.reference
                json["endPlace"] = to?.reference
                json["waypoints"] = [Any]()
            }
            return json
        }
    }

    /// The batch. `context` (the chosen gap, or the item being rebuilt) bounds the preview; without one, like the
    /// web, the server bounds it by the activities. Activities may reach outside it: each fill replaces its own time.
    public static func request(_ activities: [Activity], context: DateInterval?) -> [String: Any] {
        var request: [String: Any] = ["activities": activities.map(\.json)]
        if let context {
            request["contextStart"] = TimelineCorrections.instant(context.start)
            request["contextEnd"] = TimelineCorrections.instant(context.end)
        }
        return request
    }

    /// A data gap the missing-activity editor can fill.
    public struct Gap: Identifiable, Equatable, Hashable, Sendable {
        /// The gap's `itemId`.
        public var id: String
        public var start: Date
        public var end: Date

        public init(id: String, start: Date, end: Date) {
            self.id = id
            self.start = start
            self.end = end
        }

        public var interval: DateInterval { DateInterval(start: start, end: end) }
    }

    /// The gaps of the shown days that can be filled, like the web's `missingActivityGaps`: completed ones only
    /// (the server won't fill an ongoing gap as a whole), cut to the shown days, once each, in time order.
    public static func gaps(in entries: [TimelineEntry], from: Date, to: Date) -> [Gap] {
        var seen = Set<String>()
        return entries.compactMap { entry -> Gap? in
            guard entry.canFill, seen.insert(entry.itemId).inserted else { return nil }
            let start = max(entry.start, from)
            let end = min(entry.end, to)
            return start < end ? Gap(id: entry.itemId, start: start, end: end) : nil
        }
        .sorted { $0.start < $1.start }
    }

    /// The gap the editor starts in: the only one, like the web; with several the user chooses.
    public static func initialGap(_ gaps: [Gap]) -> Gap? { gaps.count == 1 ? gaps[0] : nil }

    /// The time a new activity starts with when no gap is chosen (the web leaves the fields empty; a date picker
    /// needs a value): an hour at midday of the first shown day, or, on days that reach now, the hour before now
    /// (to the last five minutes), since an activity must end in the past.
    public static func defaultWindow(from: Date, to: Date, now: Date, calendar: Calendar) -> DateInterval {
        if now > from && now <= to {
            let floored = Date(timeIntervalSince1970: (now.timeIntervalSince1970 / 300).rounded(.down) * 300)
            let end = floored > from ? floored : now
            return DateInterval(start: max(from, end.addingTimeInterval(-3600)), end: end)
        }
        let noon = calendar.date(bySettingHour: 12, minute: 0, second: 0, of: from) ?? from
        return DateInterval(start: noon, duration: 3600)
    }
}

extension TimelineCorrections.Place {
    /// The place as the activity API takes it: a favorite or known place by id, otherwise the point and name.
    var reference: [String: Any] {
        var json: [String: Any] = ["locationName": name]
        if let favoriteId { json["favoriteId"] = favoriteId }
        if let geocodingId { json["geocodingId"] = geocodingId }
        if let latitude { json["latitude"] = latitude }
        if let longitude { json["longitude"] = longitude }
        return json
    }
}
