import Foundation

// Location Analytics (`/api/v1/location-analytics`): every place the user has stayed at on a map, their cities and
// countries, and a search over all three, like the web's LocationAnalyticsPage.vue.

/// A place on the analytics map (`/location-analytics/map/places`).
public struct MapPlace: Decodable, Equatable, Sendable, Identifiable {
    /// "favorite" or "geocoding".
    public var type: String
    public var placeId: Int64
    public var locationName: String?
    public var visitCount: Int
    public var lastVisit: Date?
    public var latitude: Double
    public var longitude: Double
    public var city: String?
    public var country: String?

    private enum CodingKeys: String, CodingKey {
        case type
        case placeId = "id"
        case locationName, visitCount, lastVisit, latitude, longitude, city, country
    }

    public init(
        type: String, placeId: Int64, locationName: String?, visitCount: Int, lastVisit: Date?, latitude: Double,
        longitude: Double, city: String? = nil, country: String? = nil
    ) {
        self.type = type
        self.placeId = placeId
        self.locationName = locationName
        self.visitCount = visitCount
        self.lastVisit = lastVisit
        self.latitude = latitude
        self.longitude = longitude
        self.city = city
        self.country = country
    }

    public var id: String { "\(type):\(placeId)" }
    public var ref: PlaceRef? { PlaceRef(type: type, id: placeId) }

    /// A map's visible area in degrees. `west > east` when it spans the antimeridian.
    public struct Bounds: Equatable, Sendable {
        public var south: Double
        public var west: Double
        public var north: Double
        public var east: Double

        public init(south: Double, west: Double, north: Double, east: Double) {
            self.south = south
            self.west = west
            self.north = north
            self.east = east
        }

        public func contains(latitude: Double, longitude: Double) -> Bool {
            guard latitude >= south, latitude <= north else { return false }
            // A view wider than the world shows every longitude.
            if east - west >= 360 { return true }
            let lon = Self.normalized(longitude)
            let w = Self.normalized(west)
            let e = Self.normalized(east)
            return w <= e ? (lon >= w && lon <= e) : (lon >= w || lon <= e)
        }

        private static func normalized(_ value: Double) -> Double {
            var result = (value + 180).truncatingRemainder(dividingBy: 360)
            if result < 0 { result += 360 }
            return result - 180
        }
    }

    /// The places in `bounds`, latest visit first, at most `limit` (the web's "recent places in view").
    public static func inView(_ places: [MapPlace], bounds: Bounds?, limit: Int) -> [MapPlace] {
        let visible =
            bounds.map { bounds in places.filter { bounds.contains(latitude: $0.latitude, longitude: $0.longitude) } }
            ?? places
        return Array(visible.sorted { ($0.lastVisit ?? .distantPast) > ($1.lastVisit ?? .distantPast) }.prefix(limit))
    }
}

/// A city the user stayed in (`/location-analytics/cities`).
public struct CitySummary: Decodable, Equatable, Sendable, Identifiable {
    public var cityName: String
    public var country: String?
    public var visitCount: Int
    /// Seconds.
    public var totalDuration: Double
    public var uniquePlaces: Int

    public var id: String { "\(cityName)|\(country ?? "")" }
}

/// A country the user stayed in (`/location-analytics/countries`).
public struct CountrySummary: Decodable, Equatable, Sendable, Identifiable {
    public var countryName: String
    public var visitCount: Int
    /// Seconds.
    public var totalDuration: Double
    public var cityCount: Int
    public var uniquePlaces: Int

    public var id: String { countryName }
}

extension PlaceSearchResult {
    /// What a result opens: a place, a city or a country page.
    public enum Target: Hashable, Sendable {
        case place(PlaceRef)
        case city(String)
        case country(String)
    }

    public var target: Target? {
        switch type?.lowercased() {
        case "city": return name.map(Target.city)
        case "country": return name.map(Target.country)
        default:
            return PlaceRef(type: category, id: placeId).map(Target.place)
        }
    }
}

extension GeoPulseClient {
    /// Every place the user stayed at with its visits (the web asks for up to 5,000 and filters on the map).
    public func mapPlaces(limit: Int = 5_000) async throws -> [MapPlace] {
        try await authorizedJSON(
            "api/v1/location-analytics/map/places",
            query: [URLQueryItem(name: "minVisits", value: "1"), URLQueryItem(name: "limit", value: String(limit))])
    }

    public func cities() async throws -> [CitySummary] {
        try await authorizedJSON("api/v1/location-analytics/cities")
    }

    public func countries() async throws -> [CountrySummary] {
        try await authorizedJSON("api/v1/location-analytics/countries")
    }

    /// Places, cities and countries whose name matches (at least 2 characters).
    public func searchLocations(_ query: String) async throws -> [PlaceSearchResult] {
        try await authorizedJSON("api/v1/location-analytics/search", query: [URLQueryItem(name: "q", value: query)])
    }
}
