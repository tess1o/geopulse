import Foundation

// A favorite's history: the versions of one place over time (like the web's favoriteHistory.js and
// favoritePeriodEdit.js). A version applies from `validFrom` (inclusive) until `validUntil` (exclusive); nil is
// unbounded. Periods of one history never overlap; there may be gaps. A version that ends where another starts
// was replaced by it.

/// One version of a favorite (`FavoriteVersionDto`).
public struct FavoriteVersion: Decodable, Equatable, Sendable, Identifiable {
    public struct AreaGeometry: Decodable, Equatable, Sendable {
        public var type: String?
        /// GeoJSON rings of `[longitude, latitude]`.
        public var coordinates: [[[Double]]]?
    }

    public var id: Int64
    /// "POINT" or "AREA".
    public var type: String?
    public var name: String
    public var city: String?
    public var country: String?
    public var validFrom: Date?
    public var validUntil: Date?
    /// ACTIVE, PAST or SCHEDULED, as the server saw it.
    public var status: String?
    public var latitude: Double?
    public var longitude: Double?
    public var geometry: AreaGeometry?
    public var predecessorId: Int64?
    public var successorId: Int64?
    /// The bounds as the server sent them (Java instants may have microseconds): an unchanged bound goes back
    /// exactly, so a date shared with a neighbour stays shared.
    public var validFromText: String?
    public var validUntilText: String?

    private enum CodingKeys: String, CodingKey {
        case id, type, name, city, country, validFrom, validUntil, status, latitude, longitude, geometry, predecessorId,
            successorId
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        func instant(_ key: CodingKeys) throws -> (Date?, String?) {
            guard let text = try container.decodeIfPresent(String.self, forKey: key) else { return (nil, nil) }
            guard let date = GeoPulseClient.parseInstant(text) else {
                throw DecodingError.dataCorruptedError(forKey: key, in: container, debugDescription: "Not an instant: \(text)")
            }
            return (date, text)
        }
        id = try container.decode(Int64.self, forKey: .id)
        type = try container.decodeIfPresent(String.self, forKey: .type)
        name = try container.decodeIfPresent(String.self, forKey: .name) ?? "Favorite"
        city = try container.decodeIfPresent(String.self, forKey: .city)
        country = try container.decodeIfPresent(String.self, forKey: .country)
        (validFrom, validFromText) = try instant(.validFrom)
        (validUntil, validUntilText) = try instant(.validUntil)
        status = try container.decodeIfPresent(String.self, forKey: .status)
        latitude = try container.decodeIfPresent(Double.self, forKey: .latitude)
        longitude = try container.decodeIfPresent(Double.self, forKey: .longitude)
        geometry = try container.decodeIfPresent(AreaGeometry.self, forKey: .geometry)
        predecessorId = try container.decodeIfPresent(Int64.self, forKey: .predecessorId)
        successorId = try container.decodeIfPresent(Int64.self, forKey: .successorId)
    }

    public init(
        id: Int64, name: String, validFrom: Date? = nil, validUntil: Date? = nil, type: String? = "POINT",
        latitude: Double? = 0, longitude: Double? = 0
    ) {
        self.id = id
        self.name = name
        self.validFrom = validFrom
        self.validUntil = validUntil
        self.type = type
        self.latitude = latitude
        self.longitude = longitude
    }

    /// As a favorite to edit, with the history it belongs to.
    public func favorite(historyId: String, revision: Int64) -> FavoritePlace {
        let rings = (geometry?.coordinates ?? [])
            .map { ring in ring.compactMap { $0.count >= 2 ? FavoritePlace.Coordinate(latitude: $0[1], longitude: $0[0]) : nil } }
            .filter { $0.count >= 3 }
        let isArea = type?.uppercased() == "AREA"
        return FavoritePlace(
            id: id, name: name, city: city, country: country,
            latitude: latitude ?? rings.first?.first?.latitude ?? 0,
            longitude: longitude ?? rings.first?.first?.longitude ?? 0,
            shape: isArea && !rings.isEmpty ? .area(rings) : .point,
            validFrom: validFrom, validUntil: validUntil, historyId: historyId, historyRevision: revision)
    }
}

/// `GET /api/v1/favorites/histories/{id}`.
public struct FavoriteHistory: Decodable, Equatable, Sendable {
    public struct Gap: Decodable, Equatable, Sendable {
        public var from: Date
        public var until: Date
    }

    public var id: String
    /// Send it as `expectedRevision`; the server refuses changes based on an older one.
    public var revision: Int64
    public var versions: [FavoriteVersion]
    public var gaps: [Gap]?

    public init(id: String, revision: Int64, versions: [FavoriteVersion]) {
        self.id = id
        self.revision = revision
        self.versions = versions
    }

    /// Oldest period first; an unbounded start first of all.
    public var ordered: [FavoriteVersion] {
        versions.sorted { a, b in
            switch (a.validFrom, b.validFrom) {
            case (nil, nil): return a.id < b.id
            case (nil, _): return true
            case (_, nil): return false
            case let (x?, y?): return FavoriteHistoryRules.same(x, y) ? a.id < b.id : x < y
            }
        }
    }

    /// Versions and the gaps between them, in time order.
    public enum Row: Equatable, Sendable {
        case version(FavoriteVersion)
        case gap(from: Date, until: Date)
    }

    public var rows: [Row] {
        let versions = ordered
        var rows: [Row] = []
        for (index, version) in versions.enumerated() {
            rows.append(.version(version))
            if index + 1 < versions.count, let end = version.validUntil, let next = versions[index + 1].validFrom,
                end < next, !FavoriteHistoryRules.same(end, next)
            {
                rows.append(.gap(from: end, until: next))
            }
        }
        return rows
    }

    /// The version that ends where this one starts.
    public func predecessor(of version: FavoriteVersion) -> FavoriteVersion? {
        guard let from = version.validFrom else { return nil }
        return versions.first { $0.id != version.id && $0.validUntil.map { FavoriteHistoryRules.same($0, from) } == true }
    }

    /// The version that starts where this one ends.
    public func successor(of version: FavoriteVersion) -> FavoriteVersion? {
        guard let until = version.validUntil else { return nil }
        return versions.first { $0.id != version.id && $0.validFrom.map { FavoriteHistoryRules.same($0, until) } == true }
    }

    /// An ended version nothing replaced can apply again ("resume").
    public func canApplyAgain(_ version: FavoriteVersion) -> Bool {
        version.validUntil != nil && successor(of: version) == nil
    }
}

public enum FavoriteHistoryRules {
    /// Instants from the server and from date pickers: equal to the millisecond.
    public static func same(_ a: Date, _ b: Date) -> Bool { abs(a.timeIntervalSince(b)) < 0.0005 }

    static func same(_ a: Date?, _ b: Date?) -> Bool {
        switch (a, b) {
        case (nil, nil): return true
        case let (x?, y?): return same(x, y)
        default: return false
        }
    }

    public enum Status: Equatable, Sendable { case active, scheduled, past }

    public static func status(of version: FavoriteVersion, at now: Date = Date()) -> Status {
        if let until = version.validUntil, now >= until { return .past }
        if let from = version.validFrom, now < from { return .scheduled }
        return .active
    }

    /// Why a planned period can't be saved, for the side it concerns.
    public enum PeriodProblem: Equatable, Sendable {
        /// The end is not after the start.
        case order
        /// An open bound where a neighbour shares the date: the periods would overlap.
        case sharedClear(neighbor: String)
        /// Moving the neighbour's date would leave it no time at all.
        case emptyNeighbor(neighbor: String)
        /// Another period (past a gap) would apply at the same time.
        case overlap(neighbor: String)
    }

    /// A new period of one version, and what it does to the versions next to it.
    public struct PeriodPlan: Equatable, Sendable {
        public struct Change: Equatable, Sendable {
            public var before: FavoriteVersion
            public var after: FavoriteVersion
        }

        public var previous: FavoriteVersion?
        public var next: FavoriteVersion?
        public var startProblem: PeriodProblem?
        public var endProblem: PeriodProblem?
        /// Every version whose period changes, the edited one first.
        public var changes: [Change]

        public var isValid: Bool { startProblem == nil && endProblem == nil && !changes.isEmpty }
    }

    /// The edited version gets `from`/`until` (nil: unbounded). Where it shared a date with a neighbour, the
    /// neighbour follows when the period grows into it, and when it shrinks only if `movePrevious`/`moveNext`
    /// (otherwise a gap opens). Only the final arrangement is checked.
    public static func planPeriod(
        of version: FavoriteVersion, in history: FavoriteHistory, from: Date?, until: Date?,
        movePrevious: Bool = true, moveNext: Bool = true
    ) -> PeriodPlan {
        let previous = history.predecessor(of: version)
        let next = history.successor(of: version)
        var selected = version
        selected.validFrom = from
        selected.validUntil = until
        var rows = [selected]
        var startProblem: PeriodProblem?
        var endProblem: PeriodProblem?
        if !nonEmpty(selected) { endProblem = .order }

        // The start, shared with the previous version's end.
        if let previous, !same(from, version.validFrom) {
            if let from {
                let grows = version.validFrom.map { from < $0 } ?? false
                if grows || movePrevious {
                    var changed = previous
                    changed.validUntil = from
                    if !nonEmpty(changed) { startProblem = .emptyNeighbor(neighbor: previous.name) }
                    rows.append(changed)
                }
            } else {
                startProblem = .sharedClear(neighbor: previous.name)
            }
        }
        // The end, shared with the next version's start.
        if let next, !same(until, version.validUntil) {
            if let until {
                let grows = version.validUntil.map { until > $0 } ?? false
                if grows || moveNext {
                    var changed = next
                    changed.validFrom = until
                    if !nonEmpty(changed) { endProblem = endProblem ?? .emptyNeighbor(neighbor: next.name) }
                    rows.append(changed)
                }
            } else {
                endProblem = endProblem ?? .sharedClear(neighbor: next.name)
            }
        }
        // Only neighbours share dates; past a gap the period may still run into another one.
        if startProblem == nil || endProblem == nil {
            let final = history.versions.map { version in rows.first { $0.id == version.id } ?? version }
            if let other = final.first(where: { $0.id != selected.id && overlaps($0, selected) }) {
                let before = other.validFrom.map { from in selected.validFrom.map { $0 > from } ?? true } ?? true
                if before, startProblem == nil {
                    startProblem = .overlap(neighbor: other.name)
                } else if endProblem == nil {
                    endProblem = .overlap(neighbor: other.name)
                }
            }
        }
        let changes = rows.compactMap { after -> PeriodPlan.Change? in
            guard let before = history.versions.first(where: { $0.id == after.id }),
                !same(before.validFrom, after.validFrom) || !same(before.validUntil, after.validUntil)
            else { return nil }
            return PeriodPlan.Change(before: before, after: after)
        }
        return PeriodPlan(
            previous: previous, next: next, startProblem: startProblem, endProblem: endProblem,
            changes: changes)
    }

    /// Both apply at some instant (ends are exclusive).
    private static func overlaps(_ a: FavoriteVersion, _ b: FavoriteVersion) -> Bool {
        func before(_ end: Date?, _ start: Date?) -> Bool {
            guard let end, let start else { return false }
            return end < start || same(end, start)
        }
        return !before(a.validUntil, b.validFrom) && !before(b.validUntil, a.validFrom)
    }

    private static func nonEmpty(_ version: FavoriteVersion) -> Bool {
        guard let from = version.validFrom, let until = version.validUntil else { return true }
        return from < until && !same(from, until)
    }

    /// How much of the timeline a change rebuilds.
    public enum Rebuild: Equatable, Sendable {
        case nothing
        /// An unbounded start moved: everything.
        case all
        case from(Date)
    }

    /// The earliest instant a set of period changes touches.
    public static func rebuild(for changes: [PeriodPlan.Change]) -> Rebuild {
        var dates: [Date?] = []
        for change in changes {
            if !same(change.before.validFrom, change.after.validFrom) { dates += [change.before.validFrom, change.after.validFrom] }
            if !same(change.before.validUntil, change.after.validUntil) {
                dates += [change.before.validUntil, change.after.validUntil].compactMap { $0 }
            }
        }
        if dates.isEmpty { return .nothing }
        if dates.contains(where: { $0 == nil }) { return .all }
        return dates.compactMap { $0 }.min().map { .from($0) } ?? .all
    }
}

extension GeoPulseClient {
    public func favoriteHistory(id: String) async throws -> FavoriteHistory {
        try await authorizedJSON("api/v1/favorites/histories/\(Self.segment(id))")
    }

    /// Final periods for several versions of one history, applied together (one rebuild).
    public func setFavoritePeriods(
        _ changes: [FavoriteHistoryRules.PeriodPlan.Change], historyId: String,
        expectedRevision: Int64
    ) async throws -> TimelineMutation {
        try await bulkApplyFavorites(
            ["operations": Self.periodOperations(changes)], historyId: historyId,
            expectedRevision: expectedRevision)
    }

    /// Final `PERIOD` operations; a bound that didn't move goes back as the server sent it.
    static func periodOperations(_ changes: [FavoriteHistoryRules.PeriodPlan.Change]) -> [[String: Any]] {
        func bound(_ new: Date?, old: Date?, oldText: String?) -> Any {
            guard let new else { return NSNull() }
            if let old, let oldText, FavoriteHistoryRules.same(new, old) { return oldText }
            return preciseInstant(new)
        }
        return changes.map { change in
            [
                "type": "PERIOD", "favoriteId": change.after.id,
                "validFrom": bound(change.after.validFrom, old: change.before.validFrom, oldText: change.before.validFromText),
                "validUntil": bound(change.after.validUntil, old: change.before.validUntil, oldText: change.before.validUntilText)
            ]
        }
    }

    /// Removes every version of a place at once.
    public func deleteFavoriteHistory(_ history: FavoriteHistory) async throws -> TimelineMutation {
        try await bulkApplyFavorites(
            ["deleteIds": history.versions.map(\.id)], historyId: history.id,
            expectedRevision: history.revision)
    }

    /// Removes a version; the one it took over from applies over its period instead.
    public func undoFavoriteChange(id: Int64, expectedRevision: Int64) async throws -> TimelineMutation {
        try await authorizedJSON(
            "api/v1/favorites/\(id)/undo-change", method: "POST",
            body: try JSONSerialization.data(withJSONObject: ["expectedRevision": expectedRevision]))
    }

    /// An ended version applies again from `at` until the next version (or for good).
    public func resumeFavorite(_ version: FavoriteVersion, at: Date, expectedRevision: Int64) async throws -> TimelineMutation {
        // Right at its end: the end exactly as the server has it.
        let text =
            version.validUntil.flatMap { FavoriteHistoryRules.same($0, at) ? version.validUntilText : nil }
            ?? Self.preciseInstant(at)
        return try await authorizedJSON(
            "api/v1/favorites/\(version.id)/resume", method: "POST",
            body: try JSONSerialization.data(withJSONObject: [
                "at": text,
                "expectedRevision": expectedRevision
            ]))
    }

    private func bulkApplyFavorites(
        _ fields: [String: Any], historyId: String,
        expectedRevision: Int64
    ) async throws -> TimelineMutation {
        var body: [String: Any] = [
            "points": [], "areas": [], "updates": [], "operations": [], "deleteIds": [],
            "historyRevisions": [historyId: expectedRevision]
        ]
        body.merge(fields) { $1 }
        return try await authorizedJSON(
            "api/v1/favorites/bulk-apply", method: "POST",
            body: try JSONSerialization.data(withJSONObject: body))
    }

    /// Milliseconds kept: an unchanged shared date must reach the server exactly as it came.
    static func preciseInstant(_ date: Date) -> String {
        date.formatted(Date.ISO8601FormatStyle(includingFractionalSeconds: true))
    }
}
