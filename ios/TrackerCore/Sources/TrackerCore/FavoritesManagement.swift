import Foundation

// The Favorites page, like the web's FavoritesManagementPage.vue and its store (stores/favorites.js): one row per
// place (a history of versions over time) with the web's filters, areas drawn as rectangles or polygons, every change
// as a `FavoriteChange` that is saved at once or queued, and the queue ("bulk mode") that saves everything in one
// `POST /favorites/bulk-apply` with one timeline rebuild.

extension FavoritePlace {
    public var isArea: Bool {
        if case .area = shape { return true }
        return false
    }

    /// The area as a shape to send back (its first ring, without the closing corner).
    public var areaShape: AreaShape? {
        guard case let .area(rings) = shape, let ring = rings.first else { return nil }
        return AreaShape(ring: ring)
    }
}

// MARK: - Areas

/// A favorite area: the corners of a polygon (a rectangle is four). Always sent as GeoJSON, which the server takes
/// for rectangles too.
public struct AreaShape: Equatable, Sendable {
    /// In order, without repeating the first one at the end.
    public var corners: [FavoritePlace.Coordinate]

    public init(corners: [FavoritePlace.Coordinate]) {
        self.corners = corners
    }

    /// A closed or open ring.
    public init(ring: [FavoritePlace.Coordinate]) {
        var corners = ring
        if corners.count > 1, let first = corners.first, let last = corners.last, first == last { corners.removeLast() }
        self.corners = corners
    }

    /// North up, like the app's on-screen frame.
    public static func rectangle(north: Double, east: Double, south: Double, west: Double) -> AreaShape {
        AreaShape(corners: [
            .init(latitude: north, longitude: west), .init(latitude: north, longitude: east),
            .init(latitude: south, longitude: east), .init(latitude: south, longitude: west)
        ])
    }

    /// Closed: the first corner again at the end.
    public var ring: [FavoritePlace.Coordinate] { corners.first.map { corners + [$0] } ?? [] }

    public var bounds: (north: Double, east: Double, south: Double, west: Double) {
        let latitudes = corners.map(\.latitude)
        let longitudes = corners.map(\.longitude)
        return (latitudes.max() ?? 0, longitudes.max() ?? 0, latitudes.min() ?? 0, longitudes.min() ?? 0)
    }

    public var center: FavoritePlace.Coordinate {
        let box = bounds
        return .init(latitude: (box.north + box.south) / 2, longitude: (box.east + box.west) / 2)
    }

    /// `{"geometry": {"type": "Polygon", "coordinates": [[[lon, lat], …]]}}`.
    public var geometry: [String: Any] {
        ["type": "Polygon", "coordinates": [ring.map { [$0.longitude, $0.latitude] }]]
    }

    /// The same shape whatever corner it starts at or which way it goes (the web's `areaGeometryKey`).
    public var key: String {
        let vertices = corners.map { "\($0.longitude),\($0.latitude)" }
        guard !vertices.isEmpty else { return "" }
        var keys: [String] = []
        for index in vertices.indices {
            let rotated = Array(vertices[index...] + vertices[..<index])
            keys.append(rotated.joined(separator: ";"))
            keys.append(rotated.reversed().joined(separator: ";"))
        }
        return keys.min() ?? ""
    }

    /// What the server would refuse (the web's `polygonError`, the server's `AreaGeometry.toPolygon`).
    public var problem: String? {
        let ring = self.ring.map { [$0.longitude, $0.latitude] }
        if ring.count < 4 || ring.count > 501 { return "Use between 3 and 500 corners." }
        if ring.contains(where: { abs($0[0]) > 180 || abs($0[1]) > 90 || !$0[0].isFinite || !$0[1].isFinite }) {
            return "A corner is outside the map."
        }
        func cross(_ a: [Double], _ b: [Double], _ c: [Double]) -> Double {
            (b[0] - a[0]) * (c[1] - a[1]) - (b[1] - a[1]) * (c[0] - a[0])
        }
        func onSegment(_ a: [Double], _ b: [Double], _ c: [Double]) -> Bool {
            cross(a, b, c) == 0 && c[0] >= min(a[0], b[0]) && c[0] <= max(a[0], b[0])
                && c[1] >= min(a[1], b[1]) && c[1] <= max(a[1], b[1])
        }
        let crossing = "Edges must not cross or overlap; the shape must have positive area."
        var area = 0.0
        for i in 0..<(ring.count - 1) {
            let a = ring[i]
            let b = ring[i + 1]
            if abs(a[0] - b[0]) > 180 { return "Shapes crossing the antimeridian are not supported." }
            if a == b { return crossing }
            area += a[0] * b[1] - b[0] * a[1]
            var j = i + 2
            while j < ring.count - 1 {
                defer { j += 1 }
                if i == 0 && j == ring.count - 2 { continue }
                let c = ring[j]
                let d = ring[j + 1]
                if (cross(a, b, c) * cross(a, b, d) < 0 && cross(c, d, a) * cross(c, d, b) < 0)
                    || onSegment(a, b, c) || onSegment(a, b, d) || onSegment(c, d, a) || onSegment(c, d, b)
                {
                    return crossing
                }
            }
        }
        return area == 0 ? crossing : nil
    }
}

// MARK: - The list

public enum FavoriteStatusFilter: String, CaseIterable, Sendable, Identifiable {
    case active, scheduled, past, all
    public var id: String { rawValue }
    public var title: String {
        switch self {
        case .active: return "Active Now"
        case .scheduled: return "Scheduled"
        case .past: return "Past"
        case .all: return "All Periods"
        }
    }
    func matches(_ status: FavoriteHistoryRules.Status) -> Bool {
        switch self {
        case .active: return status == .active
        case .scheduled: return status == .scheduled
        case .past: return status == .past
        case .all: return true
        }
    }
}

public enum FavoriteKindFilter: String, CaseIterable, Sendable, Identifiable {
    case all, points, areas
    public var id: String { rawValue }
    public var title: String {
        switch self {
        case .all: return "Points and Areas"
        case .points: return "Points"
        case .areas: return "Areas"
        }
    }
}

/// One place: all its versions, the ones the status filter shows, and the one that stands for it.
public struct FavoriteGroup: Identifiable, Equatable, Sendable {
    public var id: String
    /// Oldest first.
    public var versions: [FavoritePlace]
    /// The versions under the status filter (the map draws these).
    public var shown: [FavoritePlace]
    public var representative: FavoritePlace
}

public enum FavoritesList {
    public static func status(_ favorite: FavoritePlace, at now: Date) -> FavoriteHistoryRules.Status {
        if let until = favorite.validUntil, now >= until { return .past }
        if let from = favorite.validFrom, now < from { return .scheduled }
        return .active
    }

    /// Oldest period first; an unbounded start first of all.
    public static func ordered(_ versions: [FavoritePlace]) -> [FavoritePlace] {
        versions.sorted { a, b in
            switch (a.validFrom, b.validFrom) {
            case (nil, nil): return a.id < b.id
            case (nil, _): return true
            case (_, nil): return false
            case let (x?, y?): return FavoriteHistoryRules.same(x, y) ? a.id < b.id : x < y
            }
        }
    }

    /// The version that applies now, else the next scheduled one, else the latest past one (`representativeOf`).
    public static func representative(_ versions: [FavoritePlace], now: Date) -> FavoritePlace? {
        let ordered = ordered(versions)
        return ordered.first { status($0, at: now) == .active } ?? ordered.first { status($0, at: now) == .scheduled }
            ?? ordered.last
    }

    /// The places the filters show, by name. A place is found by any of its names, cities or countries, and is
    /// listed under a status when one of its versions has it.
    public static func groups(
        _ favorites: [FavoritePlace], status filter: FavoriteStatusFilter = .active,
        kind: FavoriteKindFilter = .all, search: String = "", now: Date = Date()
    ) -> [FavoriteGroup] {
        let needle = search.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        var order: [String] = []
        var members: [String: [FavoritePlace]] = [:]
        for favorite in favorites {
            let key = favorite.historyId ?? "version-\(favorite.id)"
            if members[key] == nil { order.append(key) }
            members[key, default: []].append(favorite)
        }
        let groups = order.compactMap { key -> FavoriteGroup? in
            let versions = ordered(members[key] ?? [])
            let shown = versions.filter { filter.matches(status($0, at: now)) }
            guard !shown.isEmpty else { return nil }
            switch kind {
            case .all: break
            case .points: guard versions.contains(where: { !$0.isArea }) else { return nil }
            case .areas: guard versions.contains(where: \.isArea) else { return nil }
            }
            if !needle.isEmpty,
                !versions.contains(where: { version in
                    [version.name, version.city ?? "", version.country ?? ""].contains { $0.lowercased().contains(needle) }
                })
            {
                return nil
            }
            guard let representative = representative(shown, now: now) else { return nil }
            return FavoriteGroup(id: key, versions: versions, shown: shown, representative: representative)
        }
        return groups.sorted { $0.representative.name.localizedCaseInsensitiveCompare($1.representative.name) == .orderedAscending }
    }
}

// MARK: - Changes

/// A favorite's details after an edit. A moved point or a redrawn area also changes where visits match it.
public struct FavoriteDetails: Equatable, Sendable {
    public var name: String
    public var city: String?
    public var country: String?
    /// A point's new position; nil keeps it.
    public var position: FavoritePlace.Coordinate?
    /// An area's new shape; nil keeps it.
    public var shape: AreaShape?

    public init(name: String, city: String?, country: String?, position: FavoritePlace.Coordinate? = nil, shape: AreaShape? = nil) {
        self.name = name
        self.city = city
        self.country = country
        self.position = position
        self.shape = shape
    }

    /// The edit's body (`EditFavoriteDto`); the position or shape only when they change where visits match.
    func body(changing original: FavoritePlace) -> [String: Any] {
        var body: [String: Any] = ["name": name, "city": city ?? NSNull(), "country": country ?? NSNull()]
        if let position, !original.isArea, position.latitude != original.latitude || position.longitude != original.longitude {
            body["latitude"] = position.latitude
            body["longitude"] = position.longitude
        }
        if let shape, original.isArea, shape.key != original.areaShape?.key {
            body["geometry"] = shape.geometry
        }
        return body
    }

    /// The details change where visits match it (a "structural" change, which rebuilds the timeline).
    func moves(_ original: FavoritePlace) -> Bool {
        if let position, !original.isArea, position.latitude != original.latitude || position.longitude != original.longitude {
            return true
        }
        if let shape, original.isArea, shape.key != original.areaShape?.key { return true }
        return false
    }

    /// The favorite with these details.
    public func applied(to favorite: FavoritePlace) -> FavoritePlace {
        var changed = favorite
        changed.name = name
        changed.city = city
        changed.country = country
        if let position, !favorite.isArea {
            changed.latitude = position.latitude
            changed.longitude = position.longitude
        }
        if let shape, favorite.isArea {
            changed.shape = .area([shape.ring])
            changed.latitude = shape.center.latitude
            changed.longitude = shape.center.longitude
        }
        return changed
    }
}

/// Where new details of a favorite apply.
public enum FavoriteEditScope: Hashable, Sendable {
    /// A correction: every stay at the place.
    case everywhere
    /// The place changed then: earlier stays keep the old details.
    case from(Date)
    /// Only the stay the edit started from; it keeps the favorite (a timeline correction, see
    /// `TimelineCorrections.renameStayRequest`).
    case onlyStay
}

/// Any change to favorites: saved at once (`GeoPulseClient.apply`) or queued (`FavoriteQueue`).
public enum FavoriteChange: Equatable, Sendable {
    case addPoint(name: String, position: FavoritePlace.Coordinate, validFrom: Date?, validUntil: Date?)
    case addArea(name: String, shape: AreaShape, validFrom: Date?, validUntil: Date?)
    /// A correction: every stay at the place takes the details.
    case edit(FavoritePlace, FavoriteDetails)
    /// The place changed then: a new version with the details applies from `from`.
    case split(FavoritePlace, from: Date, FavoriteDetails)
    /// Final periods of several versions of one history.
    case periods([FavoriteHistoryRules.PeriodPlan.Change], historyId: String, revision: Int64)
    /// An ended version applies again from `at`.
    case resume(FavoriteVersion, at: Date, historyId: String, revision: Int64)
    /// A version goes; the one before it covers its period.
    case undo(FavoriteVersion, historyId: String, revision: Int64)
    case delete(FavoritePlace)
    /// Every version of a place.
    case deleteHistory(FavoriteHistory)

    /// New details of a favorite, by where they apply; nil for one stay only (that is a timeline correction). Every
    /// editor makes its change here, so an edit is the same request from the Timeline, a place page, Favorites and a
    /// favorite's periods, saved at once or queued.
    public static func details(_ details: FavoriteDetails, of favorite: FavoritePlace, scope: FavoriteEditScope) -> FavoriteChange? {
        switch scope {
        case .everywhere: return .edit(favorite, details)
        case let .from(date): return .split(favorite, from: date, details)
        case .onlyStay: return nil
        }
    }

    public var historyId: String? {
        switch self {
        case .addPoint, .addArea: return nil
        case let .edit(favorite, _), let .split(favorite, _, _), let .delete(favorite): return favorite.historyId
        case let .periods(_, id, _), let .resume(_, _, id, _), let .undo(_, id, _): return id
        case let .deleteHistory(history): return history.id
        }
    }

    var revision: Int64? {
        switch self {
        case .addPoint, .addArea: return nil
        case let .edit(favorite, _), let .split(favorite, _, _), let .delete(favorite): return favorite.historyRevision
        case let .periods(_, _, revision), let .resume(_, _, _, revision), let .undo(_, _, revision): return revision
        case let .deleteHistory(history): return history.revision
        }
    }

    /// The saved versions it changes.
    var targetIds: [Int64] {
        switch self {
        case .addPoint, .addArea: return []
        case let .edit(favorite, _), let .split(favorite, _, _), let .delete(favorite): return [favorite.id]
        case let .periods(changes, _, _): return changes.map(\.after.id)
        case let .resume(version, _, _, _), let .undo(version, _, _): return [version.id]
        case let .deleteHistory(history): return history.versions.map(\.id)
        }
    }
}

extension GeoPulseClient {
    /// Saves one change now.
    public func apply(_ change: FavoriteChange) async throws -> TimelineMutation {
        func json(_ body: [String: Any]) throws -> Data { try JSONSerialization.data(withJSONObject: body, options: [.sortedKeys]) }
        func period(_ body: inout [String: Any], _ from: Date?, _ until: Date?) {
            if let from { body["validFrom"] = Self.instant(from) }
            if let until { body["validUntil"] = Self.instant(until) }
        }
        switch change {
        case let .addPoint(name, position, from, until):
            return try await addFavoritePoint(
                name: name, latitude: position.latitude, longitude: position.longitude,
                validFrom: from, validUntil: until)
        case let .addArea(name, shape, from, until):
            var body: [String: Any] = ["name": name, "geometry": shape.geometry]
            period(&body, from, until)
            return try await authorizedJSON("api/v1/favorites/areas", method: "POST", body: try json(body))
        case let .edit(favorite, details):
            var body = details.body(changing: favorite)
            if let revision = favorite.historyRevision { body["expectedRevision"] = revision }
            return try await authorizedJSON("api/v1/favorites/\(favorite.id)", method: "PUT", body: try json(body))
        case let .split(favorite, from, details):
            var body = details.body(changing: favorite)
            body["effectiveFrom"] = Self.preciseInstant(from)
            if let revision = favorite.historyRevision { body["expectedRevision"] = revision }
            return try await authorizedJSON("api/v1/favorites/\(favorite.id)/split", method: "POST", body: try json(body))
        case let .periods(changes, historyId, revision):
            return try await setFavoritePeriods(changes, historyId: historyId, expectedRevision: revision)
        case let .resume(version, at, _, revision):
            return try await resumeFavorite(version, at: at, expectedRevision: revision)
        case let .undo(version, _, revision):
            return try await undoFavoriteChange(id: version.id, expectedRevision: revision)
        case let .delete(favorite):
            return try await deleteFavorite(id: favorite.id, expectedRevision: favorite.historyRevision)
        case let .deleteHistory(history):
            return try await deleteFavoriteHistory(history)
        }
    }
}

// MARK: - The queue

/// Changes waiting to be saved together (the web's bulk mode): adds, edits, history changes and deletes, in one
/// `bulk-apply` (the server applies them in that order, all or nothing, and rebuilds the timeline once). One change
/// that moves dates or where visits match may wait per place, so the server never gets two of them for one history.
/// The revision of each place is the one seen when its first change was queued; a refusal asks for a review, which
/// takes the current favorites and shows which queued changes no longer fit.
public struct FavoriteQueue: Equatable, Sendable {
    public struct Item: Identifiable, Equatable, Sendable {
        public let id: String
        public var change: FavoriteChange
        /// Changes dates or where visits match; one per place.
        public var structural: Bool
        /// The periods a dates change started from, to notice when one of them changed elsewhere.
        var periodBase: [Int64: Bounds]

        public var historyId: String? { change.historyId }
    }

    struct Bounds: Equatable, Sendable {
        var from: Date?
        var until: Date?
    }

    /// Why a change can't join the queue.
    public enum Refusal: Error, Equatable, LocalizedError {
        case structuralPending, pendingRemoval, dropUpdate, invalidTarget
        public var errorDescription: String? {
            switch self {
            case .structuralPending:
                return "This place already has a waiting date or location change. Save it or remove it before adding another."
            case .pendingRemoval: return "This period is already waiting to be removed."
            case .dropUpdate: return "Remove the waiting edit of this period before removing the period."
            case .invalidTarget: return "This period no longer exists."
            }
        }
    }

    public private(set) var items: [Item] = []
    var baseRevisions: [String: Int64] = [:]
    /// A save was refused: load the favorites again and review before saving.
    public private(set) var needsReview = false
    /// The refusal of a save, for the changes it concerns.
    public private(set) var failures: [String: APIError] = [:]

    public init() {}

    public var isEmpty: Bool { items.isEmpty }
    public var count: Int { items.count }

    /// How many of each, for the confirmation (new points, new areas, edits, removals).
    public var counts: (points: Int, areas: Int, edits: Int, removals: Int) {
        var counts = (points: 0, areas: 0, edits: 0, removals: 0)
        for item in items {
            switch item.change {
            case .addPoint: counts.points += 1
            case .addArea: counts.areas += 1
            case .edit, .split, .periods, .resume, .undo: counts.edits += 1
            case .delete: counts.removals += 1
            case let .deleteHistory(history): counts.removals += history.versions.count
            }
        }
        return counts
    }

    /// The waiting change of a place that moves dates or where visits match.
    public func structuralItem(historyId: String?) -> Item? {
        guard let historyId else { return nil }
        return items.first { $0.historyId == historyId && $0.structural }
    }

    /// A waiting edit of the version.
    public func edit(of id: Int64) -> Item? { items.first { $0.id == "update-\(id)" } }

    /// The version is waiting to go.
    public func removalPending(_ id: Int64) -> Bool {
        items.contains { item in
            switch item.change {
            case let .delete(favorite): return favorite.id == id
            case let .undo(version, _, _): return version.id == id
            case let .deleteHistory(history): return history.versions.contains { $0.id == id }
            default: return false
            }
        }
    }

    /// Adds a change, or replaces the waiting edit of the same version. `favorites` are the saved ones.
    public mutating func add(_ change: FavoriteChange, favorites: [FavoritePlace]) throws {
        let byId = Dictionary(favorites.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        func requireSlot(except id: String? = nil) throws {
            if let pending = structuralItem(historyId: change.historyId), pending.id != id { throw Refusal.structuralPending }
        }
        var id = "change-\(UUID().uuidString)"
        var structural = true
        var periodBase: [Int64: Bounds] = [:]
        switch change {
        case .addPoint, .addArea:
            id = "new-\(UUID().uuidString)"
            structural = false
        case let .edit(favorite, details):
            if removalPending(favorite.id) { throw Refusal.pendingRemoval }
            let original = byId[favorite.id] ?? favorite
            id = "update-\(favorite.id)"
            structural = details.moves(original)
            if structural { try requireSlot(except: id) }
        case .split, .periods, .resume, .undo:
            guard change.targetIds.allSatisfy({ byId[$0] != nil }) else { throw Refusal.invalidTarget }
            try requireSlot()
            if case let .undo(version, _, _) = change, edit(of: version.id) != nil { throw Refusal.dropUpdate }
            if case let .periods(changes, _, _) = change {
                for row in changes {
                    let saved = byId[row.after.id]
                    periodBase[row.after.id] = Bounds(from: saved?.validFrom, until: saved?.validUntil)
                }
            }
        case let .delete(favorite):
            try requireSlot()
            if edit(of: favorite.id) != nil { throw Refusal.dropUpdate }
            id = "delete-\(favorite.id)"
        case let .deleteHistory(history):
            try requireSlot()
            if history.versions.contains(where: { edit(of: $0.id) != nil }) { throw Refusal.dropUpdate }
            id = "deleteAll-\(history.id)"
        }
        if let historyId = change.historyId, baseRevisions[historyId] == nil {
            baseRevisions[historyId] = change.revision ?? favorites.first { $0.historyId == historyId }?.historyRevision
        }
        let item = Item(id: id, change: change, structural: structural, periodBase: periodBase)
        if let index = items.firstIndex(where: { $0.id == id }) { items[index] = item } else { items.append(item) }
        failures[id] = nil
    }

    public mutating func remove(_ id: String) {
        items.removeAll { $0.id == id }
        failures[id] = nil
        let histories = Set(items.compactMap(\.historyId))
        baseRevisions = baseRevisions.filter { histories.contains($0.key) }
        if items.isEmpty {
            needsReview = false
            failures = [:]
        }
    }

    public mutating func removeAll() {
        self = FavoriteQueue()
    }

    /// Why a waiting change can't be saved any more, against the current favorites.
    public func problem(_ item: Item, favorites: [FavoritePlace]) -> String? {
        let byId = Dictionary(favorites.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        guard item.change.targetIds.allSatisfy({ byId[$0] != nil }) else {
            return "This period no longer exists. Remove this waiting change; it can't be applied."
        }
        if case let .periods(changes, _, _) = item.change {
            // A date the user left as it was, changed elsewhere since: the plan no longer fits.
            for row in changes {
                guard let base = item.periodBase[row.after.id], let fresh = byId[row.after.id] else { continue }
                let untouchedFrom = FavoriteHistoryRules.same(row.after.validFrom, base.from)
                let untouchedUntil = FavoriteHistoryRules.same(row.after.validUntil, base.until)
                if (untouchedFrom && !FavoriteHistoryRules.same(fresh.validFrom, base.from))
                    || (untouchedUntil && !FavoriteHistoryRules.same(fresh.validUntil, base.until))
                {
                    return "A date you didn't edit changed elsewhere. Remove this date change and make it again with the current periods."
                }
            }
        }
        return nil
    }

    public func canSave(favorites: [FavoritePlace]) -> Bool {
        !items.isEmpty && !needsReview && items.allSatisfy { problem($0, favorites: favorites) == nil }
    }

    /// The `bulk-apply` body and, for each history operation in it, the queued change it came from.
    func payload(favorites: [FavoritePlace]) -> (body: [String: Any], operationItems: [String]) {
        let byId = Dictionary(favorites.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        func period(_ body: inout [String: Any], _ from: Date?, _ until: Date?) {
            if let from { body["validFrom"] = GeoPulseClient.instant(from) }
            if let until { body["validUntil"] = GeoPulseClient.instant(until) }
        }
        var points: [[String: Any]] = []
        var areas: [[String: Any]] = []
        var updates: [[String: Any]] = []
        var operations: [[String: Any]] = []
        var operationItems: [String] = []
        var deleteIds: [Int64] = []
        var histories = Set<String>()
        for item in items {
            if let historyId = item.historyId { histories.insert(historyId) }
            switch item.change {
            case let .addPoint(name, position, from, until):
                var body: [String: Any] = ["name": name, "lat": position.latitude, "lon": position.longitude]
                period(&body, from, until)
                points.append(body)
            case let .addArea(name, shape, from, until):
                var body: [String: Any] = ["name": name, "geometry": shape.geometry]
                period(&body, from, until)
                areas.append(body)
            case let .edit(favorite, details):
                updates.append(["favoriteId": favorite.id, "changes": details.body(changing: byId[favorite.id] ?? favorite)])
            case let .split(favorite, from, details):
                var body = details.body(changing: byId[favorite.id] ?? favorite)
                body["type"] = "SPLIT"
                body["favoriteId"] = favorite.id
                body["at"] = GeoPulseClient.preciseInstant(from)
                operations.append(body)
                operationItems.append(item.id)
            case let .periods(changes, _, _):
                let rows = GeoPulseClient.periodOperations(changes)
                operations += rows
                operationItems += Array(repeating: item.id, count: rows.count)
            case let .resume(version, at, _, _):
                let text =
                    version.validUntil.flatMap { FavoriteHistoryRules.same($0, at) ? version.validUntilText : nil }
                    ?? GeoPulseClient.preciseInstant(at)
                operations.append(["type": "RESUME", "favoriteId": version.id, "at": text])
                operationItems.append(item.id)
            case let .undo(version, _, _):
                operations.append(["type": "UNDO_CHANGE", "favoriteId": version.id])
                operationItems.append(item.id)
            case let .delete(favorite):
                deleteIds.append(favorite.id)
            case let .deleteHistory(history):
                deleteIds += history.versions.map(\.id)
            }
        }
        var revisions: [String: Int64] = [:]
        for historyId in histories {
            if let revision = baseRevisions[historyId] ?? favorites.first(where: { $0.historyId == historyId })?.historyRevision {
                revisions[historyId] = revision
            }
        }
        let body: [String: Any] = [
            "points": points, "areas": areas, "updates": updates, "operations": operations,
            "deleteIds": deleteIds, "historyRevisions": revisions
        ]
        return (body, operationItems)
    }

    public func request(favorites: [FavoritePlace]) throws -> Data {
        try JSONSerialization.data(withJSONObject: payload(favorites: favorites).body, options: [.sortedKeys])
    }

    /// The server refused the batch: mark the change it names (by `operationIndex`, else its `historyId`), and ask for
    /// a review. Answers the refusal as an error.
    @discardableResult
    public mutating func refused(_ result: HTTPResult, favorites: [FavoritePlace]) -> APIError {
        let error = GeoPulseClient.httpError(result)
        let json = try? JSONSerialization.jsonObject(with: result.body) as? [String: Any]
        let parameters = json?["parameters"] as? [String: Any]
        var targets: [String] = []
        if let index = (parameters?["operationIndex"] as? NSNumber)?.intValue {
            let operationItems = payload(favorites: favorites).operationItems
            if operationItems.indices.contains(index) { targets = [operationItems[index]] }
        } else if let historyId = parameters?["historyId"] as? String {
            targets = items.filter { $0.historyId == historyId }.map(\.id)
        }
        failures = Dictionary(targets.map { ($0, error) }, uniquingKeysWith: { first, _ in first })
        needsReview = true
        return error
    }

    /// After loading the favorites again: the current revisions, no refusal; problems show per change.
    public mutating func review(favorites: [FavoritePlace]) {
        baseRevisions = [:]
        for historyId in Set(items.compactMap(\.historyId)) {
            if let revision = favorites.first(where: { $0.historyId == historyId })?.historyRevision {
                baseRevisions[historyId] = revision
            }
        }
        needsReview = false
        failures = [:]
    }

    /// The saved favorites as they will be: waiting removals hidden, waiting edits applied.
    public func applied(to favorites: [FavoritePlace]) -> [FavoritePlace] {
        favorites.filter { !removalPending($0.id) || isUndo($0.id) }.map { favorite in
            guard let item = edit(of: favorite.id), case let .edit(_, details) = item.change else { return favorite }
            return details.applied(to: favorite)
        }
    }

    private func isUndo(_ id: Int64) -> Bool {
        items.contains { if case let .undo(version, _, _) = $0.change { return version.id == id } else { return false } }
    }

    // MARK: Showing a change

    /// A version before or after a change.
    public struct Snapshot: Equatable, Sendable {
        public var name: String
        public var city: String?
        public var country: String?
        public var validFrom: Date?
        public var validUntil: Date?
    }

    public struct Row: Equatable, Sendable {
        public var before: Snapshot?
        public var after: Snapshot?
    }

    /// What the change does, version by version (the web's `FavoriteChangePreview`).
    public func rows(_ item: Item, favorites: [FavoritePlace]) -> [Row] {
        let byId = Dictionary(favorites.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        func snapshot(_ favorite: FavoritePlace) -> Snapshot {
            Snapshot(
                name: favorite.name, city: favorite.city, country: favorite.country, validFrom: favorite.validFrom,
                validUntil: favorite.validUntil)
        }
        func snapshot(_ version: FavoriteVersion) -> Snapshot {
            Snapshot(
                name: version.name, city: version.city, country: version.country, validFrom: version.validFrom,
                validUntil: version.validUntil)
        }
        func versions(of historyId: String) -> [FavoritePlace] { favorites.filter { $0.historyId == historyId } }
        switch item.change {
        case let .addPoint(name, _, from, until), let .addArea(name, _, from, until):
            return [Row(before: nil, after: Snapshot(name: name, validFrom: from, validUntil: until))]
        case let .edit(favorite, details):
            let before = byId[favorite.id] ?? favorite
            return [Row(before: snapshot(before), after: snapshot(details.applied(to: before)))]
        case let .split(favorite, from, details):
            let before = byId[favorite.id] ?? favorite
            var ended = snapshot(before)
            ended.validUntil = from
            var new = snapshot(details.applied(to: before))
            new.validFrom = from
            new.validUntil = before.validUntil
            return [Row(before: snapshot(before), after: ended), Row(before: nil, after: new)]
        case let .periods(changes, _, _):
            return changes.map { Row(before: snapshot($0.before), after: snapshot($0.after)) }
        case let .resume(version, at, historyId, _):
            var after = snapshot(version)
            after.validFrom = at
            after.validUntil = FavoritesList.ordered(versions(of: historyId)).first { ($0.validFrom ?? .distantPast) > at }?.validFrom
            return [Row(before: nil, after: after)]
        case let .undo(version, historyId, _):
            var rows = [Row(before: snapshot(version), after: nil)]
            if let from = version.validFrom,
                let previous = versions(of: historyId).first(where: { $0.validUntil.map { FavoriteHistoryRules.same($0, from) } == true })
            {
                var extended = snapshot(previous)
                extended.validUntil = version.validUntil
                rows.append(Row(before: snapshot(previous), after: extended))
            }
            return rows
        case let .delete(favorite):
            return [Row(before: snapshot(byId[favorite.id] ?? favorite), after: nil)]
        case let .deleteHistory(history):
            return history.ordered.map { Row(before: snapshot($0), after: nil) }
        }
    }

    /// "New Point", "Edit", "Change From a Date"…
    public static func title(_ change: FavoriteChange) -> String {
        switch change {
        case .addPoint: return "New Favorite"
        case .addArea: return "New Favorite Area"
        case .edit: return "Edit"
        case .split: return "Change From a Date"
        case .periods: return "Change Dates"
        case .resume: return "Apply Again"
        case .undo: return "Use the Previous Period"
        case .delete: return "Delete"
        case .deleteHistory: return "Delete All Periods"
        }
    }

    /// The place the change is about.
    public static func name(_ change: FavoriteChange) -> String {
        switch change {
        case let .addPoint(name, _, _, _), let .addArea(name, _, _, _): return name
        case let .edit(favorite, _), let .split(favorite, _, _), let .delete(favorite): return favorite.name
        case let .periods(changes, _, _): return changes.first?.before.name ?? "Favorite"
        case let .resume(version, _, _, _), let .undo(version, _, _): return version.name
        case let .deleteHistory(history): return history.ordered.last?.name ?? "Favorite"
        }
    }
}

extension GeoPulseClient {
    /// Saves the queue in one request. A refusal is marked in the queue and thrown.
    public func save(_ queue: inout FavoriteQueue, favorites: [FavoritePlace]) async throws -> TimelineMutation {
        let result = try await authorizedResult(
            "api/v1/favorites/bulk-apply", method: "POST", query: [],
            body: try queue.request(favorites: favorites))
        guard (200..<300).contains(result.status) else { throw queue.refused(result, favorites: favorites) }
        queue.removeAll()
        return result.body.isEmpty ? TimelineMutation() : try Self.decode(result.body)
    }
}

// MARK: - Finding a place to add

/// A place found by name (`GET /trip-planning/searches`): from the user's addresses or the server's search provider.
public struct PlaceSuggestion: Decodable, Equatable, Sendable, Identifiable {
    /// "favorite-point", "favorite-area", "geocoding" or "external-search".
    public var sourceType: String?
    public var title: String?
    public var subtitle: String?
    public var latitude: Double?
    public var longitude: Double?
    public var providerName: String?

    public var id: String { "\(sourceType ?? "")|\(title ?? "")|\(latitude ?? 0)|\(longitude ?? 0)" }
    public var isFavorite: Bool { sourceType == "favorite-point" || sourceType == "favorite-area" }
    public var position: FavoritePlace.Coordinate? {
        guard let latitude, let longitude, latitude.isFinite, longitude.isFinite else { return nil }
        return .init(latitude: latitude, longitude: longitude)
    }
}

/// The search's answer: results, and whether the external provider answered.
public struct PlaceSuggestions: Decodable, Equatable, Sendable {
    public var results: [PlaceSuggestion]
    /// "OK", or why the provider gave nothing.
    public var externalStatus: String?
    public var externalMessage: String?

    /// Places to add: not the saved favorites (the web's `excludeSavedFavorites`), and only with a position.
    public var addable: [PlaceSuggestion] { results.filter { !$0.isFavorite && $0.position != nil } }
}

// MARK: - Several at once

/// Re-geocoding favorites' city and country with a provider (`POST /favorites/reconcile/bulk`).
public enum FavoriteReconcile {
    public enum Scope: Equatable, Sendable {
        case selected([Int64])
        /// Every favorite the filters show (type and search, like the web).
        case all(kind: FavoriteKindFilter, search: String)
    }

    public static func request(provider: String, scope: Scope) -> [String: Any] {
        var body: [String: Any] = ["providerName": provider]
        switch scope {
        case let .selected(ids):
            body["reconcileAll"] = false
            body["favoriteIds"] = ids
        case let .all(kind, search):
            body["reconcileAll"] = true
            body["favoriteIds"] = [Int64]()
            switch kind {
            case .all: break
            case .points: body["filterByType"] = "POINT"
            case .areas: body["filterByType"] = "AREA"
            }
            let text = search.trimmingCharacters(in: .whitespacesAndNewlines)
            if !text.isEmpty { body["filterBySearchText"] = text }
        }
        return body
    }
}

extension GeocodingBulkEdit {
    /// The same change for favorites (`PATCH /favorites/bulk-update`).
    public func favoriteBody(ids: [Int64]) -> [String: Any] {
        var body = self.body(ids: ids)
        body["geocodingIds"] = nil
        body["favoriteIds"] = ids
        return body
    }

    /// The city and country it gives a favorite.
    public func details(for favorite: FavoritePlace) -> FavoriteDetails {
        let city = self.city.trimmingCharacters(in: .whitespacesAndNewlines)
        let country = self.country.trimmingCharacters(in: .whitespacesAndNewlines)
        return FavoriteDetails(
            name: favorite.name, city: changeCity ? city : favorite.city,
            country: changeCountry ? country : favorite.country)
    }
}

extension GeoPulseClient {
    public func searchPlacesToAdd(_ query: String, near: FavoritePlace.Coordinate?, limit: Int = 12) async throws -> PlaceSuggestions {
        var items = [URLQueryItem(name: "q", value: query), URLQueryItem(name: "limit", value: String(limit))]
        if let near {
            var longitude = near.longitude.truncatingRemainder(dividingBy: 360)
            if longitude > 180 { longitude -= 360 } else if longitude < -180 { longitude += 360 }
            items += [
                URLQueryItem(name: "latitude", value: String(near.latitude)), URLQueryItem(name: "longitude", value: String(longitude))
            ]
        }
        return try await authorizedJSON("api/v1/trip-planning/searches", query: items)
    }

    public func bulkEditFavorites(ids: [Int64], _ edit: GeocodingBulkEdit) async throws -> GeocodingBulkResult {
        try await authorizedJSON(
            "api/v1/favorites/bulk-update", method: "PATCH",
            body: try JSONSerialization.data(withJSONObject: edit.favoriteBody(ids: ids), options: [.sortedKeys]))
    }

    /// Starts re-geocoding favorites; follow it with `favoriteReconcileJob`. A job already running answers 409.
    public func reGeocodeFavorites(provider: String, scope: FavoriteReconcile.Scope) async throws -> String {
        struct Started: Decodable { var jobId: String }
        let started: Started = try await authorizedJSON(
            "api/v1/favorites/reconcile/bulk", method: "POST",
            body: try JSONSerialization.data(
                withJSONObject: FavoriteReconcile.request(provider: provider, scope: scope),
                options: [.sortedKeys]))
        return started.jobId
    }

    public func favoriteReconcileJob(id: String) async throws -> GeocodingJob {
        try await authorizedJSON("api/v1/favorites/reconcile/jobs/\(id)")
    }
}
