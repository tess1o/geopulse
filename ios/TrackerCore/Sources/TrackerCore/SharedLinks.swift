import Foundation

public enum SharedLinkType: String, CaseIterable, Decodable, Sendable {
    case liveLocation = "LIVE_LOCATION"
    case timeline = "TIMELINE"
}

public enum SharedLinkVariant: String, CaseIterable, Sendable {
    case full, map, timeline
}

public struct SharedLink: Decodable, Identifiable, Sendable {
    public let id: String
    public let name: String
    public let type: SharedLinkType
    public let expiresAt: Date?
    public let hasPassword: Bool
    public let showHistory: Bool
    public let historyHours: Int
    public let viewCount: Int?
    public let startDate: Date?
    public let endDate: Date?
    public let showCurrentLocation: Bool?
    public let showPhotos: Bool?
    public let showNotes: Bool?
    public let timelineStatus: String?
    public let immichAlbumId: String?
    public let mapRenderMode: String?
    public let customMapTileUrl: String?
    public let customMapStyleUrl: String?
    private let isActive: Bool

    enum CodingKeys: String, CodingKey {
        case id, name
        case type = "share_type"
        case expiresAt = "expires_at"
        case hasPassword = "has_password"
        case showHistory = "show_history"
        case historyHours = "history_hours"
        case viewCount = "view_count"
        case startDate = "start_date"
        case endDate = "end_date"
        case showCurrentLocation = "show_current_location"
        case showPhotos = "show_photos"
        case showNotes = "show_notes"
        case timelineStatus = "timeline_status"
        case immichAlbumId = "immich_album_id"
        case mapRenderMode = "map_render_mode"
        case customMapTileUrl = "custom_map_tile_url"
        case customMapStyleUrl = "custom_map_style_url"
        case isActive = "is_active"
    }

    public func isActive(at now: Date) -> Bool {
        isActive && (expiresAt ?? .distantFuture) > now
    }
}

public struct SharedLinks: Decodable, Sendable {
    public var links: [SharedLink]
    public let maxLinks: Int
    private let baseURL: String?

    enum CodingKeys: String, CodingKey {
        case links
        case maxLinks = "max_links"
        case baseURL = "base_url"
    }

    public func activeCount(for type: SharedLinkType, at now: Date) -> Int {
        links.filter { $0.type == type && $0.isActive(at: now) }.count
    }

    public func publicURL(id: String, type: SharedLinkType, variant: SharedLinkVariant, server: URL) -> URL? {
        guard type == .timeline || variant != .timeline else { return nil }
        let base = baseURL.flatMap { URL(string: $0.trimmingCharacters(in: .whitespacesAndNewlines)) }
        let path = type == .timeline ? "shared-timeline" : "shared"
        var components = [base, server].compactMap { url in
            url.flatMap { URLComponents(url: $0, resolvingAgainstBaseURL: false) }
        }.first {
            ["http", "https"].contains($0.scheme?.lowercased() ?? "") && $0.host?.isEmpty == false
                && $0.user == nil && $0.password == nil
        }
        guard let root = components?.url else { return nil }
        let url = GeoPulseClient.url("\(path)/\(GeoPulseClient.segment(id))", on: root)
        components = URLComponents(url: url, resolvingAgainstBaseURL: false)
        components?.fragment = nil
        components?.queryItems = variant == .full ? nil : [URLQueryItem(name: "embed", value: variant.rawValue)]
        return components?.url
    }
}

public struct SharedLinkDraft: Sendable {
    public let type: SharedLinkType
    private let originalExpiration: Date?
    private let editing: Bool
    public var name: String
    public var expires: Bool
    public var expiresAt: Date
    public var hasPassword: Bool
    public var password = ""
    public var showHistory: Bool
    public var historyHours: String
    public var startDate: Date
    public var endDate: Date
    public var showCurrentLocation: Bool
    public var showPhotos: Bool
    public var showNotes: Bool
    public var immichAlbumId: String?
    public var mapRenderMode: String
    public var customMapTileUrl: String
    public var customMapStyleUrl: String

    public init(type: SharedLinkType, editing link: SharedLink? = nil, now: Date = .now, calendar: Calendar = .current) {
        self.type = link?.type ?? type
        editing = link != nil
        originalExpiration = link?.expiresAt
        name = link?.name ?? ""
        expires = link == nil || link?.expiresAt != nil
        expiresAt = link?.expiresAt ?? now.addingTimeInterval(7 * 86_400)
        hasPassword = link?.hasPassword ?? false
        showHistory = link?.showHistory ?? false
        historyHours = String(link?.historyHours ?? 24)
        if historyHours == "0" && !showHistory { historyHours = "24" }
        let today = calendar.dateInterval(of: .day, for: now)
        startDate = link?.startDate ?? today?.start ?? now
        endDate = link?.endDate ?? today?.end.addingTimeInterval(-1) ?? now.addingTimeInterval(1)
        showCurrentLocation = link?.showCurrentLocation ?? false
        showPhotos = link?.showPhotos ?? false
        showNotes = link?.showNotes ?? false
        immichAlbumId = link?.immichAlbumId
        mapRenderMode = link?.mapRenderMode ?? "VECTOR"
        customMapTileUrl = link?.customMapTileUrl ?? ""
        customMapStyleUrl = link?.customMapStyleUrl ?? ""
    }

    // The update endpoint leaves the stored expiration when it receives null.
    public var canDisableExpiration: Bool { originalExpiration == nil }

    private var changedExpiration: Date? {
        guard expires || !canDisableExpiration, expiresAt != originalExpiration else { return nil }
        return expiresAt
    }

    private var trimmedName: String { name.trimmingCharacters(in: .whitespacesAndNewlines) }

    public func problem(at now: Date = .now) -> String? {
        if trimmedName.isEmpty || trimmedName.utf16.count > 255 { return "Enter a name of up to 255 characters." }
        if let changedExpiration, changedExpiration <= now { return "Choose an expiration in the future." }
        if hasPassword {
            let minimum = editing ? 2 : 6
            if !(minimum...100).contains(password.utf16.count) || !password.utf16.contains(where: { $0 > 0x20 })
                || password.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            {
                return "Enter a password of \(minimum) to 100 characters."
            }
        }
        if type == .timeline && endDate <= startDate { return "The end must be after the start." }
        if type == .liveLocation && showHistory && (Int32(historyHours) ?? 0) < 1 {
            return "Enter a positive number of history hours."
        }
        return nil
    }

    func request() throws -> Data {
        if let problem = problem() { throw APIError.invalidResponse(problem) }
        let format = Date.ISO8601FormatStyle(includingFractionalSeconds: true)
        let history = type == .liveLocation && showHistory
        var body: [String: Any] = [
            "share_type": type.rawValue,
            "name": trimmedName,
            "password": hasPassword ? password as Any : NSNull(),
            "show_history": history,
            "history_hours": history ? (Int32(historyHours) ?? 0) : 0,
            "map_render_mode": mapRenderMode
        ]
        if let changedExpiration { body["expires_at"] = changedExpiration.formatted(format) }
        if type == .timeline {
            body["start_date"] = startDate.formatted(format)
            body["end_date"] = endDate.formatted(format)
            body["show_current_location"] = showCurrentLocation
            body["show_photos"] = showPhotos
            body["show_notes"] = showNotes
            body["immich_album_id"] = showPhotos ? immichAlbumId : nil
        }
        for (key, value) in [("custom_map_tile_url", customMapTileUrl), ("custom_map_style_url", customMapStyleUrl)] {
            let text = value.trimmingCharacters(in: .whitespacesAndNewlines)
            if !text.isEmpty { body[key] = text }
        }
        return try JSONSerialization.data(withJSONObject: body)
    }
}

public struct ImmichAlbum: Decodable, Identifiable, Sendable {
    public let id: String
    public let albumName: String
}

extension GeoPulseClient {
    public func sharedLinks() async throws -> SharedLinks {
        try await authorizedJSON("api/v1/share-links")
    }

    public func createSharedLink(_ draft: SharedLinkDraft) async throws -> String {
        struct Created: Decodable { let id: String }
        let created: Created = try await authorizedJSON("api/v1/share-links", method: "POST", body: try draft.request())
        return created.id
    }

    public func updateSharedLink(id: String, _ draft: SharedLinkDraft) async throws -> SharedLink {
        try await authorizedJSON("api/v1/share-links/\(Self.segment(id))", method: "PUT", body: try draft.request())
    }

    public func deleteSharedLink(id: String) async throws {
        _ = try await authorized("api/v1/share-links/\(Self.segment(id))", method: "DELETE", query: [], body: nil)
    }

    public func immichAlbums() async throws -> [ImmichAlbum] {
        try await authorizedJSON("api/v1/integrations/immich/albums")
    }
}
