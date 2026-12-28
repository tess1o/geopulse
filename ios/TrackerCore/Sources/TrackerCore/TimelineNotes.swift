import Foundation

/// A note from `GET /api/v1/notes/search`: GeoPulse's own, or one from the user's Memos server.
public struct TimelineNote: Decodable, Equatable, Sendable, Identifiable {
    /// GeoPulse's id; nil for a Memos note (it has `externalId`).
    public var noteId: Int64?
    /// "GEOPULSE" or "MEMOS".
    public var source: String?
    public var externalId: String?
    public var externalUrl: String?
    public var title: String?
    public var contentMarkdown: String?
    public var snippet: String?
    public var eventTime: Date?
    public var latitude: Double?
    public var longitude: Double?
    /// "TIMESTAMP", "STAY" or "TRIP": a STAY or TRIP note belongs to that item (`anchorId`).
    public var anchorType: String?
    public var anchorId: Int64?
    public var editable: Bool?
    public var truncated: Bool?
    public var createdAt: Date?

    private enum CodingKeys: String, CodingKey {
        case noteId = "id"
        case source, externalId, externalUrl, title, contentMarkdown, snippet, eventTime, latitude,
            longitude, anchorType, anchorId, editable, truncated, createdAt
    }

    public init(
        noteId: Int64? = nil, source: String? = "GEOPULSE", title: String? = nil, contentMarkdown: String? = nil,
        eventTime: Date? = nil, latitude: Double? = nil, longitude: Double? = nil, anchorType: String? = nil,
        anchorId: Int64? = nil, editable: Bool? = true
    ) {
        self.noteId = noteId
        self.source = source
        self.title = title
        self.contentMarkdown = contentMarkdown
        self.eventTime = eventTime
        self.latitude = latitude
        self.longitude = longitude
        self.anchorType = anchorType
        self.anchorId = anchorId
        self.editable = editable
    }

    /// Unique across GeoPulse and Memos notes.
    public var id: String {
        "\(source ?? "note")-\(noteId.map(String.init) ?? externalId ?? eventTime.map { "\($0.timeIntervalSince1970)" } ?? "")"
    }

    public var isMemos: Bool { source?.uppercased() == "MEMOS" }
    /// Only GeoPulse's own notes can be changed here.
    public var canEdit: Bool { editable == true && !isMemos && noteId != nil }
    /// When it was written about: its event time, else when it was created.
    public var time: Date? { eventTime ?? createdAt }
    public var hasLocation: Bool { latitude != nil && longitude != nil }

    /// The notes of a timeline item, like the web's cards: a note attached to a stay or trip goes with that
    /// item only; any other note goes with the item whose time it falls in (`from..<to`; an item without
    /// duration takes notes at exactly its start). Oldest first.
    public static func notes(_ notes: [TimelineNote], for entry: TimelineEntry, from: Date, to: Date) -> [TimelineNote] {
        let kind: String? = entry.isStay ? "STAY" : entry.isTrip ? "TRIP" : nil
        return notes.filter { note in
            if let anchor = note.anchorType?.uppercased(), anchor == "STAY" || anchor == "TRIP", let anchorId = note.anchorId {
                return anchor == kind && anchorId == entry.serverId
            }
            guard let time = note.time else { return false }
            return from == to ? time == from : time >= from && time < to
        }
        .sorted { ($0.time ?? .distantPast) < ($1.time ?? .distantPast) }
    }
}

/// A new note (`POST /api/v1/notes`), attached to a stay or trip, or at a time (a data gap).
public struct NoteDraft: Encodable, Equatable, Sendable {
    /// "GEOPULSE" or "MEMOS".
    public var destination: String
    public var title: String?
    public var contentMarkdown: String
    public var eventTime: Date?
    public var anchorType: String
    public var anchorId: Int64?
    public var latitude: Double?
    public var longitude: Double?
    /// Memos only: "PRIVATE", "PROTECTED" or "PUBLIC".
    public var visibility: String?

    public init(
        destination: String = "GEOPULSE", title: String?, contentMarkdown: String, eventTime: Date?,
        anchorType: String, anchorId: Int64?, latitude: Double?, longitude: Double?, visibility: String? = nil
    ) {
        self.destination = destination
        self.title = title
        self.contentMarkdown = contentMarkdown
        self.eventTime = eventTime
        self.anchorType = anchorType
        self.anchorId = anchorId
        self.latitude = latitude
        self.longitude = longitude
        self.visibility = visibility
    }

    /// The note for a timeline item: attached to a stay or trip, at the start of a gap (like the web). Its time
    /// is the start of the part shown on the row's day, so an overnight item's note shows on that day too.
    public static func attached(to entry: TimelineEntry, title: String?, content: String) -> NoteDraft {
        var latitude: Double?
        var longitude: Double?
        switch entry.kind {
        case let .stay(_, _, lat, lon): (latitude, longitude) = (lat, lon)
        case let .trip(_, _, lat, lon, _, _): (latitude, longitude) = (lat, lon)
        case .gap: break
        }
        let anchor = entry.isStay ? "STAY" : entry.isTrip ? "TRIP" : "TIMESTAMP"
        return NoteDraft(
            title: title, contentMarkdown: content, eventTime: entry.visibleStart, anchorType: anchor,
            anchorId: anchor == "TIMESTAMP" ? nil : entry.serverId, latitude: latitude, longitude: longitude)
    }
}

/// A change to a note's text (`PATCH /api/v1/notes/{id}`). Time and place are left out: the server keeps
/// them when they are missing, and sending the place back would turn a place GeoPulse derived (from the stay
/// or trip) into a fixed pin.
public struct NoteUpdate: Encodable, Equatable, Sendable {
    public var title: String?
    public var contentMarkdown: String

    public init(title: String?, content: String) {
        self.title = title
        contentMarkdown = content
    }
}

/// The user's Memos settings that matter for new notes.
public struct MemosSettings: Decodable, Equatable, Sendable {
    public var enabled: Bool?
    public var defaultSaveDestination: String?
    public var defaultVisibility: String?

    public var isOn: Bool { enabled == true }
}

// MARK: - Client

extension GeoPulseClient {
    /// The notes of a range: GeoPulse's and, when set up, the user's Memos notes.
    public func notes(from: Date, to: Date) async throws -> [TimelineNote] {
        struct Search: Decodable { var notes: [TimelineNote]? }
        let search: Search = try await authorizedJSON(
            "api/v1/notes/search", query: Self.range(from, to) + [URLQueryItem(name: "includeExternal", value: "true")])
        return search.notes ?? []
    }

    public func createNote(_ draft: NoteDraft) async throws -> TimelineNote {
        try await authorizedJSON("api/v1/notes", method: "POST", body: try Self.encode(draft))
    }

    public func updateNote(id: Int64, _ update: NoteUpdate) async throws -> TimelineNote {
        try await authorizedJSON("api/v1/notes/\(id)", method: "PATCH", body: try Self.encode(update))
    }

    public func deleteNote(id: Int64) async throws {
        _ = try await authorized("api/v1/notes/\(id)", method: "DELETE", query: [], body: nil)
    }

    /// The user's Memos settings, nil when Memos isn't set up (the server answers 204).
    public func memosSettings() async throws -> MemosSettings? {
        let result = try await authorized("api/v1/integrations/memos", method: "GET", query: [], body: nil)
        guard result.status != 204, !result.body.isEmpty else { return nil }
        return try Self.decode(result.body)
    }
}
