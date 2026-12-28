import Foundation

/// An existing public link and the server path prefix its viewer API uses.
public struct PublicSharedLink: Hashable, Sendable {
    public let id: UUID
    public let server: URL
    public let type: SharedLinkType
    public let variant: SharedLinkVariant

    public init?(_ url: URL) {
        guard var components = URLComponents(url: url, resolvingAgainstBaseURL: false),
            let scheme = components.scheme?.lowercased(), ["https", "http"].contains(scheme),
            components.host?.isEmpty == false, components.user == nil, components.password == nil
        else { return nil }
        let path = components.percentEncodedPath.split(separator: "/")
        guard path.count >= 2, let id = UUID(uuidString: String(path[path.count - 1])) else { return nil }
        switch path[path.count - 2] {
        case "shared": type = .liveLocation
        case "shared-timeline": type = .timeline
        default: return nil
        }
        let modes = (components.queryItems ?? []).filter { $0.name == "embed" }
        if let mode = modes.first {
            guard modes.count == 1, let value = mode.value, let variant = SharedLinkVariant(rawValue: value),
                type == .timeline || variant != .timeline
            else { return nil }
            self.variant = variant
        } else {
            variant = .full
        }
        let prefix = path.dropLast(2)
        guard
            prefix.allSatisfy({ segment in
                guard let decoded = segment.removingPercentEncoding else { return false }
                return decoded != "." && decoded != ".." && !decoded.contains("/") && !decoded.contains("\\")
            })
        else { return nil }
        components.percentEncodedPath = prefix.isEmpty ? "" : "/" + prefix.joined(separator: "/")
        components.query = nil
        components.fragment = nil
        guard let server = components.url else { return nil }
        self.id = id
        self.server = server
    }
}

public struct PublicSharedLinkInfo: Decodable, Sendable {
    public let id: UUID
    public let name: String
    public let sharedBy: String
    public let type: SharedLinkType
    public let hasPassword: Bool
    public let expiresAt: Date?
    public let startDate: Date?
    public let endDate: Date?
    public let showHistory: Bool
    public let showCurrentLocation: Bool?
    public let showNotes: Bool?
    public let showPhotos: Bool?
    public let mapRenderMode: String?
    public let customMapTileUrl: String?
    public let customMapStyleUrl: String?
    public let mapAppearance: UserProfile.Preferences?

    enum CodingKeys: String, CodingKey {
        case id, name
        case sharedBy = "shared_by"
        case type = "share_type"
        case hasPassword = "has_password"
        case expiresAt = "expires_at"
        case startDate = "start_date"
        case endDate = "end_date"
        case showHistory = "show_history"
        case showCurrentLocation = "show_current_location"
        case showNotes = "show_notes"
        case showPhotos = "show_photos"
        case mapRenderMode = "map_render_mode"
        case customMapTileUrl = "custom_map_tile_url"
        case customMapStyleUrl = "custom_map_style_url"
        case mapAppearance = "map_appearance"
    }
}

public struct PublicSharedLinkContent: Sendable {
    public let timeline: Timeline?
    public let path: [[PathPoint]]
    public let current: PathPoint?
}

/// Public share requests have their own transport, with cookies, redirects and account credentials disabled.
public struct PublicSharedLinkClient: Sendable {
    public struct Access: Sendable {
        fileprivate let link: PublicSharedLink
        fileprivate let token: String
        public let expiresAt: Date
    }

    enum Problem: LocalizedError {
        case securePasswordRequired

        var errorDescription: String? { "Password-protected shared links require HTTPS." }
    }

    public let link: PublicSharedLink
    private let transport: any UploadTransport

    private static let privateTransport: URLSessionTransport = {
        let config = URLSessionConfiguration.ephemeral
        config.httpCookieStorage = nil
        config.urlCredentialStorage = nil
        config.urlCache = nil
        return URLSessionTransport(session: URLSession(configuration: config))
    }()

    public init(link: PublicSharedLink, transport: (any UploadTransport)? = nil) {
        self.link = link
        self.transport = transport ?? Self.privateTransport
    }

    public func info() async throws -> PublicSharedLinkInfo {
        let info: PublicSharedLinkInfo = try await fetch()
        guard info.id == link.id, info.type == link.type else {
            throw APIError.invalidResponse("The server returned a different shared link.")
        }
        return info
    }

    public func unlock(password: String? = nil) async throws -> Access {
        struct Response: Decodable {
            let accessToken: String
            let expiresIn: TimeInterval

            enum CodingKeys: String, CodingKey {
                case accessToken = "access_token"
                case expiresIn = "expires_in"
            }
        }
        if password != nil && link.server.scheme?.lowercased() != "https" { throw Problem.securePasswordRequired }
        let body = try JSONEncoder().encode(password.map { ["password": $0] } ?? [:])
        let response: Response = try await fetch("/access-tokens", body: body)
        guard !response.accessToken.isEmpty, response.expiresIn > 0 else {
            throw APIError.invalidResponse("Missing shared link access.")
        }
        return Access(link: link, token: response.accessToken, expiresAt: .now.addingTimeInterval(response.expiresIn))
    }

    public func content(for info: PublicSharedLinkInfo, access: Access) async throws -> PublicSharedLinkContent {
        if link.type == .liveLocation {
            struct Location: Decodable {
                let current: PathPoint?
                let history: [PathPoint]?
            }
            let location: Location = try await fetch("/location", access: access)
            return PublicSharedLinkContent(
                timeline: nil, path: info.showHistory ? [location.history ?? []] : [],
                current: location.current)
        }
        async let timeline: Timeline = fetch("/timeline", access: access)
        async let path = path(access: access)
        async let current = currentLocation(allowed: info.showCurrentLocation == true, access: access)
        return try await PublicSharedLinkContent(timeline: timeline, path: path, current: current)
    }

    public func notes(access: Access) async throws -> [TimelineNote] {
        struct Response: Decodable { let notes: [TimelineNote] }
        let response: Response = try await fetch("/notes", access: access)
        return response.notes
    }

    public func photos(access: Access) async throws -> [ImmichPhoto] {
        struct Response: Decodable { let photos: [ImmichPhoto] }
        let response: Response = try await fetch("/photos", access: access)
        return response.photos
    }

    public func photoData(id: String, preview: Bool, access: Access) async throws -> Data {
        let allowed = CharacterSet.alphanumerics.union(CharacterSet(charactersIn: "-_"))
        guard !id.isEmpty, id.unicodeScalars.allSatisfy(allowed.contains) else {
            throw APIError.invalidResponse("Invalid shared photo ID.")
        }
        let variant = preview ? "preview" : "thumbnail"
        return try await request("/photos/\(GeoPulseClient.segment(id))/\(variant)", access: access, accept: "image/*")
    }

    private func path(access: Access) async throws -> [[PathPoint]] {
        struct Response: Decodable {
            let points: [PathPoint]
            let segments: [[PathPoint]]?
        }
        guard link.variant != .timeline else { return [] }
        let response: Response = try await fetch("/path", access: access)
        return response.segments ?? [response.points]
    }

    private func currentLocation(allowed: Bool, access: Access) async throws -> PathPoint? {
        guard allowed, link.variant != .timeline else { return nil }
        do {
            let point: PathPoint = try await fetch("/current-location", access: access)
            return point
        } catch APIError.http(404, "SHARED_LOCATION_NOT_FOUND", _) {
            return nil
        }
    }

    private func fetch<Value: Decodable>(_ path: String = "", body: Data? = nil, access: Access? = nil) async throws -> Value {
        let data = try await request(path, body: body, access: access)
        return try GeoPulseClient.decode(data)
    }

    private func request(_ path: String, body: Data? = nil, access: Access? = nil, accept: String = "application/json") async throws -> Data
    {
        if let access, access.link != link { throw APIError.invalidResponse("Access belongs to a different shared link.") }
        let url = GeoPulseClient.url("api/v1/public/share-links/\(link.id.uuidString.lowercased())\(path)", on: link.server)
        var request = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 30)
        request.httpShouldHandleCookies = false
        request.setValue(accept, forHTTPHeaderField: "Accept")
        if let body {
            request.httpMethod = "POST"
            request.httpBody = body
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        if let access { request.setValue("Bearer \(access.token)", forHTTPHeaderField: "Authorization") }
        let result = try await transport.send(request)
        guard (200..<300).contains(result.status) else { throw GeoPulseClient.httpError(result) }
        return result.body
    }
}
