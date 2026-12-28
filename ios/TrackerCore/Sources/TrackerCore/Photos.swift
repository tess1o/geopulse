import Foundation

/// A photo from the user's Immich library, as GeoPulse returns it. The image URLs are server-relative
/// GeoPulse paths that need the session (the server fetches from Immich).
public struct ImmichPhoto: Decodable, Equatable, Sendable, Identifiable {
    public var id: String
    public var originalFileName: String?
    public var takenAt: Date
    public var latitude: Double?
    public var longitude: Double?
    public var width: Int?
    public var height: Int?
    public var isFavorite: Bool?
    /// Immich's star rating (0…5).
    public var rating: Int?
    public var thumbnailUrl: String?
    public var previewUrl: String?
    public var downloadUrl: String?

    public init(
        id: String, takenAt: Date, latitude: Double? = nil, longitude: Double? = nil, width: Int? = nil, height: Int? = nil,
        isFavorite: Bool? = nil, rating: Int? = nil,
        thumbnailUrl: String? = nil, previewUrl: String? = nil, downloadUrl: String? = nil
    ) {
        self.id = id
        self.takenAt = takenAt
        self.latitude = latitude
        self.longitude = longitude
        self.width = width
        self.height = height
        self.isFavorite = isFavorite
        self.rating = rating
        self.thumbnailUrl = thumbnailUrl
        self.previewUrl = previewUrl
        self.downloadUrl = downloadUrl
    }

    public var hasLocation: Bool { latitude != nil && longitude != nil }

    /// The photos taken from `start` through `end` (both included, like the web's cards), oldest first.
    public static func taken(_ photos: [ImmichPhoto], from start: Date, to end: Date) -> [ImmichPhoto] {
        guard start <= end else { return [] }
        return photos.filter { $0.takenAt >= start && $0.takenAt <= end }.sorted { $0.takenAt < $1.takenAt }
    }
}

extension GeoPulseClient {
    /// True when the user has Immich set up and turned on (the server answers 204 when it isn't set up).
    public func immichEnabled() async throws -> Bool {
        let result = try await authorized("api/v1/integrations/immich", method: "GET", query: [], body: nil)
        guard result.status != 204, !result.body.isEmpty else { return false }
        struct Config: Decodable { var enabled: Bool? }
        let config: Config = try Self.decode(result.body)
        return config.enabled == true
    }

    /// The Immich photos taken in the range.
    public func photos(from: Date, to: Date) async throws -> [ImmichPhoto] {
        /// A photo the app can't place in time (no `takenAt`) is left out instead of failing the search.
        struct Lossy: Decodable {
            var photo: ImmichPhoto?
            init(from decoder: Decoder) throws { photo = try? ImmichPhoto(from: decoder) }
        }
        struct Search: Decodable { var photos: [Lossy]? }
        let search: Search = try await authorizedJSON("api/v1/integrations/immich/photos/search", query: Self.range(from, to))
        return (search.photos ?? []).compactMap(\.photo)
    }

    /// The image behind a photo's `thumbnailUrl`, `previewUrl` or `downloadUrl`. Only GeoPulse's Immich
    /// photo paths are fetched: the session must never go to another address.
    public func photoData(path: String) async throws -> Data {
        let relative = path.hasPrefix("/") ? String(path.dropFirst()) : path
        guard relative.hasPrefix("api/v1/integrations/immich/photos/"), !relative.contains(".."),
            !relative.contains("?"), !relative.contains("#")
        else {
            throw APIError.invalidResponse("not a photo path: \(path)")
        }
        return try await authorized(relative, method: "GET", query: [], body: nil, accept: "image/*").body
    }
}
