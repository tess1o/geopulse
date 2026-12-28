import Foundation

public struct UserProfile: Decodable, Equatable, Sendable {
    public var userId: String?
    public var email: String?
    public var fullName: String?
    public var timezone: String?
    /// "/avatars/avatar3.png" (built in) or "/api/v1/users/{id}/avatar" (uploaded); nil without one.
    public var avatar: String?
    /// False for an account made through single sign-on that never set a password.
    public var hasPassword: Bool?
    /// The demo account: the server refuses changes.
    public var demoMode: Bool?
    public var timelineDisplay: TimelineDisplay?
    public var uiPreferences: UIPreferences?
    /// The user may see the admin pages (the search offers them, like the web).
    public var canViewAdmin: Bool?
    /// "ADMIN" or "USER".
    public var role: String?
    /// The demo admin: the admin pages can be seen but not changed.
    public var adminReadOnly: Bool?

    /// Shows the Administration pages (a real admin, or the demo's read-only one).
    public var showsAdmin: Bool { canViewAdmin == true || role?.uppercased() == "ADMIN" }
    /// Admin changes are refused (the demo admin).
    public var adminIsReadOnly: Bool { adminReadOnly == true || role?.uppercased() != "ADMIN" }

    /// Units, clock, date order and time display mode (`uiPreferences`).
    public struct UIPreferences: Decodable, Equatable, Sendable {
        public var distanceUnit: String?
        public var temperatureUnit: String?
        public var dateFormat: String?
        public var timeFormat: String?
        public var timeDisplayMode: String?
        /// The web UI's language ("en", "uk", "de", "nl", "zh").
        public var language: String?
        /// Where the web UI opens after sign-in: an internal path, or nil for its default.
        public var defaultRedirectUrl: String?

        public init(
            distanceUnit: String? = nil, temperatureUnit: String? = nil, dateFormat: String? = nil,
            timeFormat: String? = nil, timeDisplayMode: String? = nil
        ) {
            self.distanceUnit = distanceUnit
            self.temperatureUnit = temperatureUnit
            self.dateFormat = dateFormat
            self.timeFormat = timeFormat
            self.timeDisplayMode = timeDisplayMode
        }
    }

    public struct TimelineDisplay: Decodable, Equatable, Sendable {
        public var preferences: Preferences?
        public var capabilities: Capabilities?
    }

    public struct Capabilities: Decodable, Equatable, Sendable {
        public var mapMatchingAvailable: Bool?
        public var panoramaxAvailable: Bool?
        /// Panoramax API base ("https://api.panoramax.xyz/api").
        public var panoramaxEndpoint: String?
    }

    /// Where to look at street-level photos of a point (Panoramax's viewer), when the server offers it.
    public func panoramaxViewer(latitude: Double, longitude: Double) -> URL? {
        guard timelineDisplay?.capabilities?.panoramaxAvailable == true,
            let endpoint = timelineDisplay?.capabilities?.panoramaxEndpoint, var base = URL(string: endpoint)
        else { return nil }
        if base.lastPathComponent == "api" { base.deleteLastPathComponent() }
        guard var components = URLComponents(url: base, resolvingAgainstBaseURL: false) else { return nil }
        components.path = components.path.replacingOccurrences(of: "//", with: "/")
        // The viewer is on the site, not the API host ("api.panoramax.xyz" → "panoramax.xyz").
        if let host = components.host, host.hasPrefix("api.") { components.host = String(host.dropFirst(4)) }
        components.fragment = "focus=map&map=18/\(latitude)/\(longitude)"
        return components.url
    }

    /// The user wants trips snapped to roads and the server can do it.
    public var mapMatchingOn: Bool {
        timelineDisplay?.preferences?.mapMatchingEnabled == true && timelineDisplay?.capabilities?.mapMatchingAvailable == true
    }

    public struct Preferences: Decodable, Equatable, Sendable {
        public var customMapStyleUrl: String?
        public var customMapTileUrl: String?
        /// "VECTOR" (default) or "RASTER".
        public var mapRenderMode: String?
        // Map appearance (see MapAppearance): a color scheme, and overrides that are empty to follow it.
        public var colorScheme: String?
        public var defaultPathColor: String?
        public var activePathColor: String?
        public var speedBandPalette: String?
        public var heatmapGradient: String?
        /// "SINGLE" (default) or "DAY".
        public var pathColorMode: String?
        public var dayPalette: String?
        public var pathOutlineEnabled: Bool?
        public var pathWidth: Double?
        public var mapMatchingEnabled: Bool?
        public var mapMatchingExcludedMovementTypes: [String]?
        public var enable3dBuildingsByDefault: Bool?
        public var pathSimplificationEnabled: Bool?
        /// Metres (Douglas-Peucker).
        public var pathSimplificationTolerance: Double?
        /// 0 for no limit.
        public var pathMaxPoints: Int?
        public var pathAdaptiveSimplification: Bool?
        /// "today", "yesterday", "lastWeek", "lastMonth", or nil for today.
        public var defaultDateRangePreset: String?
        public var showUnknownActivity: Bool?
        public var showCurrentLocationTelemetry: Bool?
        public var showMapScale: Bool?

        public init(
            customMapStyleUrl: String? = nil, customMapTileUrl: String? = nil, mapRenderMode: String? = nil,
            colorScheme: String? = nil, defaultPathColor: String? = nil, activePathColor: String? = nil,
            speedBandPalette: String? = nil, heatmapGradient: String? = nil, pathColorMode: String? = nil,
            dayPalette: String? = nil, pathOutlineEnabled: Bool? = nil, pathWidth: Double? = nil
        ) {
            self.customMapStyleUrl = customMapStyleUrl
            self.customMapTileUrl = customMapTileUrl
            self.mapRenderMode = mapRenderMode
            self.colorScheme = colorScheme
            self.defaultPathColor = defaultPathColor
            self.activePathColor = activePathColor
            self.speedBandPalette = speedBandPalette
            self.heatmapGradient = heatmapGradient
            self.pathColorMode = pathColorMode
            self.dayPalette = dayPalette
            self.pathOutlineEnabled = pathOutlineEnabled
            self.pathWidth = pathWidth
        }
    }

    public var preferences: Preferences? { timelineDisplay?.preferences }

    public var prefersRasterMap: Bool { timelineDisplay?.preferences?.mapRenderMode?.uppercased() == "RASTER" }

    public var customMapStyleURL: URL? { Self.url(timelineDisplay?.preferences?.customMapStyleUrl) }
    public var customMapTileURL: String? {
        guard let tile = timelineDisplay?.preferences?.customMapTileUrl, !tile.isEmpty else { return nil }
        return tile
    }

    private static func url(_ text: String?) -> URL? {
        guard let text, !text.isEmpty else { return nil }
        return URL(string: text)
    }
}

extension GeoPulseClient {
    public func me() async throws -> UserProfile {
        try await authorizedJSON("api/v1/users/me")
    }

    /// The country of the profile timezone (the location time display labels places outside it).
    public func homeCountry() async throws -> String? {
        struct Status: Decodable { var profileCountryCode: String? }
        let status: Status = try await authorizedJSON("api/v1/location-timezones/status")
        return status.profileCountryCode
    }
}
