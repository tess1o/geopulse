import Foundation

// A place, city or country with all the user's stays there (the web's place, city and country pages).

/// A place the timeline names stays after: a favorite (a version of one) or a reverse-geocoded place.
public struct PlaceRef: Hashable, Sendable {
    public enum Kind: String, Sendable { case favorite, geocoding }
    public var kind: Kind
    public var id: Int64

    public init(kind: Kind, id: Int64) {
        self.kind = kind
        self.id = id
    }

    /// The place a stay is at, if the timeline knows it.
    public init?(favoriteId: Int64?, geocodingId: Int64?) {
        if let favoriteId {
            self.init(kind: .favorite, id: favoriteId)
        } else if let geocodingId {
            self.init(kind: .geocoding, id: geocodingId)
        } else {
            return nil
        }
    }

    /// From the `type` field of the API ("favorite" or "geocoding").
    public init?(type: String?, id: Int64?) {
        guard let id, let kind = type.flatMap({ Kind(rawValue: $0.lowercased()) }) else { return nil }
        self.init(kind: kind, id: id)
    }
}

/// Visit counts and durations (seconds) of a place, city or country.
public struct PlaceStatistics: Decodable, Equatable, Sendable {
    public struct Patterns: Decodable, Equatable, Sendable {
        /// "Monday".
        public var mostCommonDayOfWeek: String?
        /// "Morning", "Afternoon"…
        public var mostCommonArrivalPeriod: String?
        public var averageDaysBetweenVisits: Double?
    }

    public var totalVisits: Int
    public var visitsThisWeek: Int?
    public var visitsThisMonth: Int?
    public var visitsThisYear: Int?
    public var totalDuration: Double
    public var averageDuration: Double?
    public var minDuration: Double?
    public var maxDuration: Double?
    public var firstVisit: Date?
    public var lastVisit: Date?
    /// Only for places stayed at often enough.
    public var visitPatterns: Patterns?
    /// Cities and countries: how many places.
    public var uniquePlaces: Int?
}

/// A point, or an area with its outline (`coordinates` and the corners are `[latitude, longitude]`).
public struct PlaceGeometry: Decodable, Equatable, Sendable {
    public var type: String?
    public var latitude: Double?
    public var longitude: Double?
    public var northEast: [Double]?
    public var southWest: [Double]?
    public var coordinates: [[Double]]?

    public var isArea: Bool { type?.lowercased() == "area" }

    /// The point, or the middle of the area.
    public var center: FavoritePlace.Coordinate? {
        if let latitude, let longitude { return .init(latitude: latitude, longitude: longitude) }
        guard let northEast, let southWest, northEast.count >= 2, southWest.count >= 2 else { return nil }
        return .init(latitude: (northEast[0] + southWest[0]) / 2, longitude: (northEast[1] + southWest[1]) / 2)
    }

    /// The area's outline as a closed ring: the drawn polygon, else its bounding box. Empty for a point.
    public var ring: [FavoritePlace.Coordinate] {
        guard isArea else { return [] }
        let drawn = (coordinates ?? []).compactMap { $0.count >= 2 ? FavoritePlace.Coordinate(latitude: $0[0], longitude: $0[1]) : nil }
        if drawn.count >= 3 { return drawn.first == drawn.last ? drawn : drawn + [drawn[0]] }
        guard let northEast, let southWest, northEast.count >= 2, southWest.count >= 2 else { return [] }
        let (north, east, south, west) = (northEast[0], northEast[1], southWest[0], southWest[1])
        return [
            .init(latitude: south, longitude: west), .init(latitude: south, longitude: east),
            .init(latitude: north, longitude: east), .init(latitude: north, longitude: west),
            .init(latitude: south, longitude: west)
        ]
    }
}

/// `GET /api/v1/places/{type}/{id}`.
public struct PlaceDetails: Decodable, Equatable, Sendable {
    /// A known place whose stays are named after a favorite nearby (the favorite wins).
    public struct RelatedFavorite: Decodable, Equatable, Sendable {
        public var id: Int64
        public var name: String?
        public var distanceMeters: Double?
        /// "contains_point" (inside its area) or nearby.
        public var reason: String?
        public var totalVisits: Int?
    }

    public var type: String
    public var id: Int64
    public var locationName: String?
    public var canEdit: Bool?
    public var city: String?
    public var country: String?
    public var providerName: String?
    public var geometry: PlaceGeometry?
    public var statistics: PlaceStatistics?
    public var relatedFavorite: RelatedFavorite?
    /// A favorite's versions over time.
    public var history: FavoriteHistory?
    public var locationTimezone: LocationZone?

    public var ref: PlaceRef? { PlaceRef(type: type, id: id) }

    /// This favorite as a version of its history.
    public var version: FavoriteVersion? { history?.versions.first { $0.id == id } }
}

/// One stay at a place, city or country (`…/visits`).
public struct PlaceVisit: Decodable, Equatable, Sendable, Identifiable {
    /// The stay's id on the timeline.
    public var id: Int64
    public var timestamp: Date
    /// Seconds.
    public var stayDuration: Double
    public var latitude: Double?
    public var longitude: Double?
    public var locationName: String?
    public var city: String?
    public var locationTimezone: LocationZone?

    public var end: Date { timestamp.addingTimeInterval(stayDuration) }
}

/// One page of a list (`PageResponse`).
public struct Page<Item: Decodable & Sendable>: Decodable, Sendable {
    public var items: [Item]
    public var page: Int
    public var size: Int
    public var totalElements: Int
    public var totalPages: Int

    public var hasMore: Bool { page + 1 < totalPages }
}

/// How a list of stays is ordered.
public enum VisitOrder: String, CaseIterable, Sendable {
    case newest, oldest, longest

    var query: [URLQueryItem] {
        switch self {
        case .newest: return [.init(name: "sortBy", value: "timestamp"), .init(name: "sortDirection", value: "desc")]
        case .oldest: return [.init(name: "sortBy", value: "timestamp"), .init(name: "sortDirection", value: "asc")]
        case .longest: return [.init(name: "sortBy", value: "stayDuration"), .init(name: "sortDirection", value: "desc")]
        }
    }
}

/// A place ranked in a city or country.
public struct RankedPlace: Decodable, Equatable, Sendable, Identifiable {
    public var type: String
    public var placeId: Int64
    public var name: String?
    public var visitCount: Int?
    public var totalDuration: Double?
    public var latitude: Double?
    public var longitude: Double?

    private enum CodingKeys: String, CodingKey {
        case type
        case placeId = "id"
        case name, visitCount, totalDuration, latitude, longitude
    }

    /// The backend may list one place twice, under different stay names: the name keeps rows apart.
    public var id: String { "\(type)-\(placeId)-\(name ?? "")" }
    public var ref: PlaceRef? { PlaceRef(type: type, id: placeId) }
}

/// `GET /api/v1/location-analytics/cities/{name}`.
public struct CityDetails: Decodable, Equatable, Sendable {
    public var cityName: String
    public var country: String?
    public var geometry: PlaceGeometry?
    public var statistics: PlaceStatistics?
    public var topPlaces: [RankedPlace]?
}

/// `GET /api/v1/location-analytics/countries/{name}`.
public struct CountryDetails: Decodable, Equatable, Sendable {
    public struct City: Decodable, Equatable, Sendable, Identifiable {
        public var cityName: String
        public var visitCount: Int?
        public var totalDuration: Double?
        public var uniquePlaces: Int?
        public var latitude: Double?
        public var longitude: Double?

        public var id: String { cityName }
    }

    public var countryName: String
    public var geometry: PlaceGeometry?
    public var statistics: PlaceStatistics?
    public var cities: [City]?
    public var topPlaces: [RankedPlace]?
}

extension GeoPulseClient {
    /// One path segment: a "/" in a name ("Biel/Bienne") must not start another segment.
    static func segment(_ value: String) -> String {
        var allowed = CharacterSet.urlPathAllowed
        allowed.remove(charactersIn: "/%")
        return value.addingPercentEncoding(withAllowedCharacters: allowed) ?? value
    }

    private static func zones(_ locationTimezones: Bool) -> [URLQueryItem] {
        locationTimezones ? [URLQueryItem(name: "includeLocationTimezones", value: "true")] : []
    }

    private static func page(_ page: Int, _ size: Int, _ order: VisitOrder) -> [URLQueryItem] {
        [URLQueryItem(name: "page", value: String(page)), URLQueryItem(name: "size", value: String(size))] + order.query
    }

    public func placeDetails(_ place: PlaceRef, locationTimezones: Bool = false) async throws -> PlaceDetails {
        try await authorizedJSON("api/v1/places/\(place.kind.rawValue)/\(place.id)", query: Self.zones(locationTimezones))
    }

    public func placeVisits(
        _ place: PlaceRef, page: Int, size: Int = 50, order: VisitOrder = .newest,
        locationTimezones: Bool = false
    ) async throws -> Page<PlaceVisit> {
        try await authorizedJSON(
            "api/v1/places/\(place.kind.rawValue)/\(place.id)/visits",
            query: Self.page(page, size, order) + Self.zones(locationTimezones))
    }

    public func cityDetails(_ name: String) async throws -> CityDetails {
        try await authorizedJSON("api/v1/location-analytics/cities/\(Self.segment(name))")
    }

    public func cityVisits(
        _ name: String, page: Int, size: Int = 50, order: VisitOrder = .newest,
        locationTimezones: Bool = false
    ) async throws -> Page<PlaceVisit> {
        try await authorizedJSON(
            "api/v1/location-analytics/cities/\(Self.segment(name))/visits",
            query: Self.page(page, size, order) + Self.zones(locationTimezones))
    }

    public func countryDetails(_ name: String) async throws -> CountryDetails {
        try await authorizedJSON("api/v1/location-analytics/countries/\(Self.segment(name))")
    }

    public func countryVisits(
        _ name: String, page: Int, size: Int = 50, order: VisitOrder = .newest,
        locationTimezones: Bool = false
    ) async throws -> Page<PlaceVisit> {
        try await authorizedJSON(
            "api/v1/location-analytics/countries/\(Self.segment(name))/visits",
            query: Self.page(page, size, order) + Self.zones(locationTimezones))
    }
}

// MARK: - Photos of a place, city or country

/// An Immich photo search (`GET /api/v1/integrations/immich/photos/search`), like the web's "latest photos" sections.
public struct PhotoQuery: Hashable, Sendable {
    /// A bounding box (degrees).
    public struct Bounds: Hashable, Sendable {
        public var south: Double
        public var west: Double
        public var north: Double
        public var east: Double
    }

    public var from: Date
    public var to: Date
    public var latitude: Double?
    public var longitude: Double?
    public var radiusMeters: Double?
    public var city: String?
    public var country: String?
    /// An area: only photos inside its bounding box are kept (the server searches around its middle).
    public var area: Bounds?

    /// Photos within this distance of a point place count as taken there.
    public static let placeRadius: Double = 100

    /// A place: its stays' time span (`window`: the first stay's start to the last stay's end, nearby stays
    /// included), near the point or in the area; nil without stays.
    public static func place(_ details: PlaceDetails, window: (start: Date?, end: Date?)?) -> PhotoQuery? {
        guard let from = window?.start ?? details.statistics?.firstVisit,
            let to = window?.end ?? details.statistics?.lastVisit.map({ $0 + (details.statistics?.maxDuration ?? 0) })
        else { return nil }
        let geometry = details.geometry
        var query = PhotoQuery(
            from: from, to: to, latitude: geometry?.center?.latitude, longitude: geometry?.center?.longitude,
            city: clean(details.city), country: clean(details.country))
        if geometry?.isArea == true {
            let ring = geometry?.ring ?? []
            if let south = ring.map(\.latitude).min(), let north = ring.map(\.latitude).max(),
                let west = ring.map(\.longitude).min(), let east = ring.map(\.longitude).max()
            {
                query.area = Bounds(south: south, west: west, north: north, east: east)
            }
        } else if query.latitude != nil {
            query.radiusMeters = placeRadius
        }
        guard query.city != nil || query.country != nil || query.latitude != nil else { return nil }
        return query
    }

    /// A city or country: its stays' time span, in it (by name), around its middle.
    public static func area(city: String?, country: String?, statistics: PlaceStatistics?, geometry: PlaceGeometry?) -> PhotoQuery? {
        guard let statistics, let from = statistics.firstVisit, let last = statistics.lastVisit else { return nil }
        // The last stay's start plus the longest stay: the last stay's photos too.
        let query = PhotoQuery(
            from: from, to: last + (statistics.maxDuration ?? 0),
            latitude: geometry?.isArea == true ? nil : geometry?.latitude,
            longitude: geometry?.isArea == true ? nil : geometry?.longitude,
            city: clean(city), country: clean(country))
        return query.city != nil || query.country != nil ? query : nil
    }

    var items: [URLQueryItem] {
        let format = Date.ISO8601FormatStyle(includingFractionalSeconds: true)
        var items = [URLQueryItem(name: "from", value: from.formatted(format)), URLQueryItem(name: "to", value: to.formatted(format))]
        if let latitude, let longitude {
            items += [URLQueryItem(name: "latitude", value: String(latitude)), URLQueryItem(name: "longitude", value: String(longitude))]
        }
        if let radiusMeters { items.append(URLQueryItem(name: "radiusMeters", value: String(radiusMeters))) }
        if let city { items.append(URLQueryItem(name: "city", value: city)) }
        if let country { items.append(URLQueryItem(name: "country", value: country)) }
        return items
    }

    /// Keeps what the search can't express: an area's bounds. Newest first.
    public func keep(_ photos: [ImmichPhoto]) -> [ImmichPhoto] {
        let inside = photos.filter { photo in
            guard let area else { return true }
            guard let latitude = photo.latitude, let longitude = photo.longitude else { return false }
            return latitude >= area.south && latitude <= area.north && longitude >= area.west && longitude <= area.east
        }
        return inside.sorted { $0.takenAt > $1.takenAt }
    }

    private static func clean(_ text: String?) -> String? {
        let trimmed = text?.trimmingCharacters(in: .whitespaces) ?? ""
        return trimmed.isEmpty ? nil : trimmed
    }
}

extension GeoPulseClient {
    /// Immich photos for a query, newest first, and how many there are in all. An area's are only those inside it,
    /// so its search isn't limited (the limit applies before the area's bounds).
    public func photos(_ query: PhotoQuery, limit: Int) async throws -> (photos: [ImmichPhoto], total: Int) {
        struct Lossy: Decodable {
            var photo: ImmichPhoto?
            init(from decoder: Decoder) throws { photo = try? ImmichPhoto(from: decoder) }
        }
        struct Search: Decodable {
            var photos: [Lossy]?
            var totalCount: Int?
        }
        let limited = query.area == nil
        let search: Search = try await authorizedJSON(
            "api/v1/integrations/immich/photos/search",
            query: query.items + (limited ? [URLQueryItem(name: "limit", value: String(limit))] : []))
        let photos = query.keep((search.photos ?? []).compactMap(\.photo))
        return limited
            ? (photos, max(search.totalCount ?? photos.count, photos.count))
            : (Array(photos.prefix(limit)), photos.count)
    }

    /// When the user stayed at or near a place (`minVisit` to `maxVisit`, the last stay's end), for its photos.
    public func placePhotoWindow(_ place: PlaceRef) async throws -> (start: Date?, end: Date?) {
        struct Window: Decodable {
            var minVisit: Date?
            var maxVisit: Date?
        }
        let window: Window = try await authorizedJSON(
            "api/v1/places/\(place.kind.rawValue)/\(place.id)/photo-search-window",
            query: [URLQueryItem(name: "radiusMeters", value: String(PhotoQuery.placeRadius))])
        return (window.minVisit, window.maxVisit)
    }
}

// MARK: - Client

/// A favorite place, a point or an area. A place that changed over time has one version per period
/// (`validFrom` inclusive, `validUntil` exclusive; nil means open).
public struct FavoritePlace: Equatable, Sendable, Identifiable {
    public enum Shape: Equatable, Sendable {
        case point
        /// Outer rings, each a closed list of (latitude, longitude).
        case area([[Coordinate]])
    }

    public struct Coordinate: Equatable, Sendable {
        public var latitude: Double
        public var longitude: Double

        public init(latitude: Double, longitude: Double) {
            self.latitude = latitude
            self.longitude = longitude
        }
    }

    public var id: Int64
    public var name: String
    public var city: String?
    public var country: String?
    /// The point, or the area's label position.
    public var latitude: Double
    public var longitude: Double
    public var shape: Shape
    public var validFrom: Date?
    public var validUntil: Date?
    /// All versions of one place share a history; changes send its revision (the server refuses stale ones).
    public var historyId: String?
    public var historyRevision: Int64?

    public init(
        id: Int64, name: String, city: String? = nil, country: String? = nil, latitude: Double,
        longitude: Double, shape: Shape = .point, validFrom: Date? = nil, validUntil: Date? = nil,
        historyId: String? = nil, historyRevision: Int64? = nil
    ) {
        self.historyId = historyId
        self.historyRevision = historyRevision
        self.id = id
        self.name = name
        self.city = city
        self.country = country
        self.latitude = latitude
        self.longitude = longitude
        self.shape = shape
        self.validFrom = validFrom
        self.validUntil = validUntil
    }

    /// True when this version applies at some time in `from..<to`.
    public func applies(from: Date, to: Date) -> Bool {
        (validFrom.map { $0 < to } ?? true) && (validUntil.map { $0 > from } ?? true)
    }

    /// Other periods of the same place exist (deleting this one then belongs in the place's history).
    public func hasOtherPeriods(in all: [FavoritePlace]) -> Bool {
        guard let historyId else { return false }
        return all.contains { $0.historyId == historyId && $0.id != id }
    }

    /// The versions that apply during the range, one per place.
    public static func shown(_ favorites: [FavoritePlace], from: Date, to: Date) -> [FavoritePlace] {
        favorites.filter { $0.applies(from: from, to: to) }
    }
}

/// `GET /api/v1/favorites`: `{points: [...], areas: [...]}`.
struct FavoriteLocations: Decodable {
    struct Point: Decodable {
        var id: Int64
        var name: String?
        var latitude: Double
        var longitude: Double
        var city: String?
        var country: String?
        var validFrom: Date?
        var validUntil: Date?
        var historyId: String?
        var historyRevision: Int64?
    }

    struct Area: Decodable {
        struct Geometry: Decodable {
            var type: String?
            var coordinates: [[[Double]]]?
        }
        var id: Int64
        var name: String?
        var northEastLat: Double
        var northEastLon: Double
        var southWestLat: Double
        var southWestLon: Double
        var latitude: Double?
        var longitude: Double?
        var city: String?
        var country: String?
        var geometry: Geometry?
        var validFrom: Date?
        var validUntil: Date?
        var historyId: String?
        var historyRevision: Int64?
    }

    var points: [Point]?
    var areas: [Area]?

    var places: [FavoritePlace] {
        let points = (points ?? []).map {
            FavoritePlace(
                id: $0.id, name: $0.name ?? "Favorite", city: $0.city, country: $0.country,
                latitude: $0.latitude, longitude: $0.longitude, validFrom: $0.validFrom, validUntil: $0.validUntil,
                historyId: $0.historyId, historyRevision: $0.historyRevision)
        }
        let areas = (areas ?? []).map { area -> FavoritePlace in
            // A drawn polygon (GeoJSON, [lon, lat]) when there is one, otherwise the bounding box.
            let rings = (area.geometry?.coordinates ?? [])
                .map { ring in ring.compactMap { $0.count >= 2 ? FavoritePlace.Coordinate(latitude: $0[1], longitude: $0[0]) : nil } }
                .filter { $0.count >= 3 }
            let box = [
                FavoritePlace.Coordinate(latitude: area.southWestLat, longitude: area.southWestLon),
                FavoritePlace.Coordinate(latitude: area.southWestLat, longitude: area.northEastLon),
                FavoritePlace.Coordinate(latitude: area.northEastLat, longitude: area.northEastLon),
                FavoritePlace.Coordinate(latitude: area.northEastLat, longitude: area.southWestLon),
                FavoritePlace.Coordinate(latitude: area.southWestLat, longitude: area.southWestLon)
            ]
            return FavoritePlace(
                id: area.id, name: area.name ?? "Favorite", city: area.city, country: area.country,
                latitude: area.latitude ?? (area.southWestLat + area.northEastLat) / 2,
                longitude: area.longitude ?? (area.southWestLon + area.northEastLon) / 2,
                shape: .area(rings.isEmpty ? [box] : rings),
                validFrom: area.validFrom, validUntil: area.validUntil,
                historyId: area.historyId, historyRevision: area.historyRevision)
        }
        return points + areas
    }
}

/// A visited place found by name (`GET /api/v1/location-analytics/search?type=place`).
public struct PlaceSearchResult: Decodable, Equatable, Sendable, Identifiable {
    /// "place", "city" or "country".
    public var type: String?
    public var name: String?
    public var displayName: String?
    public var latitude: Double?
    public var longitude: Double?
    /// "favorite" or "geocoding".
    public var category: String?
    public var placeId: Int64?
    public var country: String?
    public var visitCount: Int?

    private enum CodingKeys: String, CodingKey {
        case type, name, displayName, latitude, longitude, category
        case placeId = "id"
        case country, visitCount
    }

    /// Unique among results: cities of the same name in other countries come back without ids.
    public var id: String { "\(type ?? "place")-\(category ?? "")-\(placeId.map(String.init) ?? name ?? "")-\(country ?? "")" }

    /// As a place for a correction.
    public var place: TimelineCorrections.Place {
        TimelineCorrections.Place(
            favoriteId: category == "favorite" ? placeId : nil,
            geocodingId: category == "geocoding" ? placeId : nil,
            latitude: latitude, longitude: longitude, name: displayName ?? name ?? "Place")
    }
}

/// A heatmap point (`GET /api/v1/digest-heatmaps/range`).
public struct GeocodedPlace: Decodable, Equatable, Sendable, Identifiable {
    public var id: Int64
    public var displayName: String?
    public var city: String?
    public var country: String?
    public var providerName: String?
}

extension GeoPulseClient {
    /// A new favorite point; `validFrom`/`validUntil` limit when it applies (nil: open).
    public func addFavoritePoint(
        name: String, latitude: Double, longitude: Double, validFrom: Date?,
        validUntil: Date?
    ) async throws -> TimelineMutation {
        var body: [String: Any] = ["name": name, "lat": latitude, "lon": longitude]
        Self.addPeriod(&body, validFrom, validUntil)
        return try await authorizedJSON(
            "api/v1/favorites/points", method: "POST",
            body: try JSONSerialization.data(withJSONObject: body))
    }

    /// A known (reverse-geocoded) place: its name, city and country.
    public func geocodedPlace(id: Int64) async throws -> GeocodedPlace {
        try await authorizedJSON("api/v1/geocoding/\(id)")
    }

    /// Renames a known place everywhere. A shared provider result becomes the user's own copy (a new id), and
    /// their stays move to it.
    public func renameGeocodedPlace(id: Int64, name: String, city: String?, country: String?) async throws -> GeocodedPlace {
        let body: [String: Any] = ["displayName": name, "city": city ?? NSNull(), "country": country ?? NSNull()]
        return try await authorizedJSON(
            "api/v1/geocoding/\(id)", method: "PUT",
            body: try JSONSerialization.data(withJSONObject: body))
    }

    public func deleteFavorite(id: Int64, expectedRevision: Int64?) async throws -> TimelineMutation {
        let query = expectedRevision.map { [URLQueryItem(name: "expectedRevision", value: String($0))] } ?? []
        let result = try await authorized("api/v1/favorites/\(id)", method: "DELETE", query: query, body: nil)
        return result.body.isEmpty ? TimelineMutation() : try Self.decode(result.body)
    }

    /// Places the user has been to (favorites and known places), by name.
    public func searchPlaces(_ query: String) async throws -> [PlaceSearchResult] {
        try await authorizedJSON(
            "api/v1/location-analytics/search",
            query: [URLQueryItem(name: "q", value: query), URLQueryItem(name: "type", value: "place")])
    }

    /// All favorite places, every version of each.
    public func favorites() async throws -> [FavoritePlace] {
        let locations: FavoriteLocations = try await authorizedJSON("api/v1/favorites")
        return locations.places
    }
}
