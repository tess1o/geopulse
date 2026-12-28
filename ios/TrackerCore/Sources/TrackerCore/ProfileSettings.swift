import Foundation

#if canImport(ImageIO)
import CoreGraphics
import ImageIO
import UniformTypeIdentifiers
#endif

// The profile page's own settings, like the web's UserProfilePage.vue: General (ProfileTab.vue: name, avatar,
// regional preferences, the web UI's language and home page), the password (SecurityTab.vue), Timeline & Map
// (TimelineDisplayTab.vue) and Appearance (AppearanceTab.vue). Each form starts from what the server sent, says
// whether it changed, checks itself like the web, and builds the request the web sends.

// MARK: - General

/// The General section (`PATCH /users/me`).
public struct GeneralSettings: Equatable, Sendable {
    public var fullName: String
    /// "/avatars/avatarN.png", "/api/v1/users/{id}/avatar", or "" without one.
    public var avatar: String
    public var timezone: String
    public var language: String
    public var dateFormat: String
    public var timeFormat: String
    public var timeDisplayMode: String
    public var distanceUnit: String
    public var temperatureUnit: String
    /// A path of `homePages`, `customHomePage` for "Custom", or "" for the web's default.
    public var homePage: String
    public var customPath: String

    public static let customHomePage = "custom"

    public init(profile: UserProfile) {
        let ui = profile.uiPreferences
        fullName = profile.fullName ?? ""
        avatar = profile.avatar ?? ""
        timezone = profile.timezone ?? "UTC"
        language = ui?.language ?? "en"
        dateFormat = ui?.dateFormat ?? "MDY"
        timeFormat = ui?.timeFormat ?? "24h"
        timeDisplayMode = ui?.timeDisplayMode ?? "profile"
        distanceUnit = ui?.distanceUnit ?? "KILOMETERS"
        temperatureUnit = ui?.temperatureUnit ?? "CELSIUS"
        let redirect = ui?.defaultRedirectUrl ?? ""
        if redirect.isEmpty || Self.homePages.contains(where: { $0.path == redirect }) {
            homePage = redirect
            customPath = ""
        } else {
            homePage = Self.customHomePage
            customPath = redirect
        }
    }

    public enum Field: Hashable, Sendable { case fullName, customPath }

    /// The path the web UI opens after sign-in, "" for its default.
    public var effectiveHomePage: String {
        homePage == Self.customHomePage ? customPath.trimmingCharacters(in: .whitespaces) : homePage
    }

    /// What's wrong, like the web's checks. A name is required once there is one (the server would clear it);
    /// an account that never had one may stay without.
    public func problems(comparedTo original: GeneralSettings) -> [Field: String] {
        var problems: [Field: String] = [:]
        let name = fullName.trimmingCharacters(in: .whitespacesAndNewlines)
        if name.isEmpty {
            if !original.fullName.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                problems[.fullName] = "Full name is required"
            }
        } else if name.count < 2 {
            problems[.fullName] = "Full name must be at least 2 characters"
        } else if name.count > 100 {
            problems[.fullName] = "Full name can't be longer than 100 characters"
        }
        if homePage == Self.customHomePage {
            let path = customPath.trimmingCharacters(in: .whitespaces)
            if path.isEmpty {
                problems[.customPath] = "Custom URL is required"
            } else if !path.hasPrefix("/") || path.hasPrefix("//") {
                problems[.customPath] = "URL must be an internal path starting with /"
            } else if path.contains("..") {
                problems[.customPath] = "Invalid URL format"
            } else if path.count > 1000 {
                problems[.customPath] = "URL is too long (max 1000 characters)"
            }
        }
        return problems
    }

    /// Compares what is sent: a custom path typed into "Custom" that is a listed page is the same setting.
    public func differs(from original: GeneralSettings) -> Bool {
        fullName.trimmingCharacters(in: .whitespacesAndNewlines) != original.fullName || avatar != original.avatar
            || timezone != original.timezone || language != original.language || dateFormat != original.dateFormat
            || timeFormat != original.timeFormat || timeDisplayMode != original.timeDisplayMode
            || distanceUnit != original.distanceUnit || temperatureUnit != original.temperatureUnit
            || effectiveHomePage != original.effectiveHomePage
    }

    /// The `PATCH /users/me` body. The server always writes `fullName` (null clears it), so it is always sent;
    /// the avatar only when it changed (null leaves it). `avatarPath` is the path an upload returned.
    public func request(original: GeneralSettings, avatarPath: String? = nil) throws -> Data {
        let name = fullName.trimmingCharacters(in: .whitespacesAndNewlines)
        var body: [String: Any] = [
            "fullName": name.isEmpty ? NSNull() : name,
            "timezone": timezone,
            "uiPreferences": [
                "distanceUnit": distanceUnit,
                "temperatureUnit": temperatureUnit,
                "dateFormat": dateFormat,
                "timeFormat": timeFormat,
                "timeDisplayMode": timeDisplayMode,
                "language": language,
                // An empty string resets it to the web's default.
                "defaultRedirectUrl": effectiveHomePage
            ] as [String: Any]
        ]
        if let avatarPath {
            body["avatar"] = avatarPath
        } else if avatar != original.avatar {
            body["avatar"] = avatar
        }
        return try JSONSerialization.data(withJSONObject: body, options: [.sortedKeys])
    }

    /// Whether saving changes how the app shows times, dates or numbers (the Timeline loads again).
    public func changesDisplay(from original: GeneralSettings) -> Bool {
        timezone != original.timezone || dateFormat != original.dateFormat || timeFormat != original.timeFormat
            || timeDisplayMode != original.timeDisplayMode || distanceUnit != original.distanceUnit
            || temperatureUnit != original.temperatureUnit
    }

    // MARK: Options

    public struct Option: Equatable, Sendable, Identifiable {
        public var value: String
        public var label: String
        public var id: String { value }
    }

    /// The web's languages; their names are endonyms (useLocale.js).
    public static let languages = [
        Option(value: "en", label: "English"), Option(value: "uk", label: "Українська"),
        Option(value: "de", label: "Deutsch"), Option(value: "nl", label: "Nederlands"),
        Option(value: "zh", label: "简体中文")
    ]
    public static let dateFormats = [
        Option(value: "DMY", label: "DD/MM/YYYY"), Option(value: "DMY_DOT", label: "DD.MM.YYYY"),
        Option(value: "MDY", label: "MM/DD/YYYY"), Option(value: "YMD", label: "YYYY-MM-DD")
    ]
    public static let timeFormats = [Option(value: "24h", label: "24-hour"), Option(value: "12h", label: "12-hour")]
    public static let timeDisplayModes = [
        Option(value: "profile", label: "Profile Timezone"), Option(value: "location", label: "Local Time at Each Place")
    ]
    public static let distanceUnits = [Option(value: "KILOMETERS", label: "Kilometers"), Option(value: "MILES", label: "Miles")]
    public static let temperatureUnits = [
        Option(value: "CELSIUS", label: "Celsius (°C)"), Option(value: "FAHRENHEIT", label: "Fahrenheit (°F)")
    ]

    /// The web UI's pages offered as its home page (ProfileTab.vue).
    public static let homePages: [(path: String, label: String)] = [
        ("/app/timeline", "Timeline"), ("/app/dashboard", "Dashboard"), ("/app/journey-insights", "Journey Insights"),
        ("/app/coverage", "Coverage Explorer"), ("/app/friends", "Friends"), ("/app/rewind", "Rewind"),
        ("/app/gps-data", "GPS Data"), ("/app/location-sources", "Location Sources")
    ]

    /// An example of a date in a format, for the picker ("23/12/2026").
    public static func dateExample(_ format: String, date: Date = Date(), calendar: Calendar = Calendar(identifier: .gregorian)) -> String {
        let parts = calendar.dateComponents([.year, .month, .day], from: date)
        let day = String(format: "%02d", parts.day ?? 1)
        let month = String(format: "%02d", parts.month ?? 1)
        let year = String(parts.year ?? 2026)
        switch format {
        case "DMY_DOT": return "\(day).\(month).\(year)"
        case "MDY": return "\(month)/\(day)/\(year)"
        case "YMD": return "\(year)-\(month)-\(day)"
        default: return "\(day)/\(month)/\(year)"
        }
    }
}

/// Whether the server can show times in the local timezone of each place (`/location-timezones/status`).
public struct LocationTimeStatus: Decodable, Equatable, Sendable {
    /// The administrator turned the feature on; the web hides the setting otherwise.
    public var enabled: Bool?
    /// The city data it needs is loaded.
    public var available: Bool?
}

// MARK: - Avatar

public enum Avatar {
    /// The images every GeoPulse server ships, in the web's order.
    public static let builtIn = (1...20).map { "/avatars/avatar\($0).png" }

    /// "/avatars/avatar3.png" → 3; nil for anything else.
    public static func builtInNumber(_ path: String?) -> Int? {
        guard let path, path.hasPrefix("/avatars/avatar"), path.hasSuffix(".png"),
            let number = Int(path.dropFirst("/avatars/avatar".count).dropLast(4)), (1...20).contains(number)
        else { return nil }
        return number
    }

    /// An uploaded avatar ("/api/v1/users/{id}/avatar"), which loads with the session.
    public static func isUploaded(_ path: String?) -> Bool {
        guard let path, path.hasPrefix("/api/v1/users/"), path.hasSuffix("/avatar") else { return false }
        let id = path.dropFirst("/api/v1/users/".count).dropLast("/avatar".count)
        return UUID(uuidString: String(id)) != nil
    }

    /// The web's size: the server takes up to 1 MB.
    public static let pixelSize = 96
    public static let maxBytes = 1024 * 1024

    public enum Failure: Error, Equatable, LocalizedError {
        case unreadable, tooLarge
        public var errorDescription: String? {
            switch self {
            case .unreadable: return "This image can't be read. Choose a photo in another format."
            case .tooLarge: return "Image is too large after compression. Try a different image."
            }
        }
    }

    #if canImport(ImageIO)
    /// Like the web's `preprocessAvatarFile`: the middle square of the image, upright, scaled to 96 px, as JPEG
    /// (quality lowered until it fits 1 MB). Reads anything the system decodes (HEIC from the camera too).
    public static func prepare(_ data: Data) throws -> Data {
        guard let source = CGImageSourceCreateWithData(data as CFData, nil),
            let upright = CGImageSourceCreateThumbnailAtIndex(
                source, 0,
                [
                    kCGImageSourceCreateThumbnailFromImageAlways: true,
                    kCGImageSourceCreateThumbnailWithTransform: true,
                    kCGImageSourceThumbnailMaxPixelSize: 1024
                ] as CFDictionary)
        else { throw Failure.unreadable }
        let side = min(upright.width, upright.height)
        let crop = CGRect(x: (upright.width - side) / 2, y: (upright.height - side) / 2, width: side, height: side)
        guard let square = upright.cropping(to: crop),
            let context = CGContext(
                data: nil, width: pixelSize, height: pixelSize, bitsPerComponent: 8, bytesPerRow: 0,
                space: CGColorSpace(name: CGColorSpace.sRGB)!,
                bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue)
        else { throw Failure.unreadable }
        // JPEG has no transparency: a transparent PNG gets white behind it, not black.
        context.setFillColor(CGColor(red: 1, green: 1, blue: 1, alpha: 1))
        context.fill(CGRect(x: 0, y: 0, width: pixelSize, height: pixelSize))
        context.interpolationQuality = .high
        context.draw(square, in: CGRect(x: 0, y: 0, width: pixelSize, height: pixelSize))
        guard let scaled = context.makeImage() else { throw Failure.unreadable }
        for quality in [0.85, 0.75, 0.65, 0.55] {
            let output = NSMutableData()
            guard let destination = CGImageDestinationCreateWithData(output, UTType.jpeg.identifier as CFString, 1, nil) else {
                throw Failure.unreadable
            }
            CGImageDestinationAddImage(destination, scaled, [kCGImageDestinationLossyCompressionQuality: quality] as CFDictionary)
            guard CGImageDestinationFinalize(destination) else { throw Failure.unreadable }
            if output.length <= maxBytes { return output as Data }
        }
        throw Failure.tooLarge
    }
    #endif

    /// A `multipart/form-data` body with one file, field `file` (what `PUT /users/me/avatar` reads).
    public static func multipart(
        _ data: Data, filename: String = "avatar.jpg", mimeType: String = "image/jpeg",
        boundary: String
    ) -> Data {
        var body = Data()
        body.append(Data("--\(boundary)\r\n".utf8))
        body.append(Data("Content-Disposition: form-data; name=\"file\"; filename=\"\(filename)\"\r\n".utf8))
        body.append(Data("Content-Type: \(mimeType)\r\n\r\n".utf8))
        body.append(data)
        body.append(Data("\r\n--\(boundary)--\r\n".utf8))
        return body
    }
}

// MARK: - Timezones

/// A timezone the user can pick: every zone the system knows (the server accepts any IANA name), with its
/// current offset like the web's list ("Europe/Kyiv · GMT+2").
public struct TimeZoneChoice: Equatable, Sendable, Identifiable {
    public var id: String
    /// "GMT+2", "GMT+5:30", "GMT".
    public var offset: String

    public static func all(at date: Date = Date()) -> [TimeZoneChoice] {
        var names = Set(TimeZone.knownTimeZoneIdentifiers)
        names.insert("UTC")
        return names.sorted().compactMap { name in
            TimeZone(identifier: name).map { TimeZoneChoice(id: name, offset: offsetLabel($0.secondsFromGMT(for: date))) }
        }
    }

    public static func offsetLabel(_ seconds: Int) -> String {
        guard seconds != 0 else { return "GMT" }
        let sign = seconds < 0 ? "-" : "+"
        let minutes = abs(seconds) / 60
        return minutes % 60 == 0 ? "GMT\(sign)\(minutes / 60)" : String(format: "GMT\(sign)%d:%02d", minutes / 60, minutes % 60)
    }

    /// The city part, readable: "America/Argentina/Buenos_Aires" → "Buenos Aires".
    public var city: String {
        (id.split(separator: "/").last.map(String.init) ?? id).replacingOccurrences(of: "_", with: " ")
    }

    /// Zones whose name or offset contains every word of the query ("new york", "kyiv", "gmt+2", "europe/").
    public static func matching(_ query: String, in choices: [TimeZoneChoice]) -> [TimeZoneChoice] {
        let words = query.lowercased().replacingOccurrences(of: "_", with: " ").split(whereSeparator: \.isWhitespace)
        guard !words.isEmpty else { return choices }
        return choices.filter { choice in
            let text = (choice.id.replacingOccurrences(of: "_", with: " ") + " " + choice.offset).lowercased()
            return words.allSatisfy { text.contains($0) }
        }
    }
}

// MARK: - Password

/// Changing the password, or setting a first one on an account made through single sign-on (`PUT /users/me/password`).
public struct PasswordChange: Equatable, Sendable {
    public var current = ""
    public var new = ""
    public var confirmation = ""
    public let hasPassword: Bool

    public init(hasPassword: Bool) {
        self.hasPassword = hasPassword
    }

    public enum Field: Hashable, Sendable { case current, new, confirmation }

    public var isEmpty: Bool { current.isEmpty && new.isEmpty && confirmation.isEmpty }

    /// The web's checks (SecurityTab.vue): the current password when there is one, six characters, the same twice.
    public var problems: [Field: String] {
        var problems: [Field: String] = [:]
        if hasPassword && current.isEmpty { problems[.current] = "Current password is required" }
        if new.isEmpty {
            problems[.new] = "New password is required"
        } else if new.count < 6 {
            problems[.new] = "Password must be at least 6 characters"
        }
        if confirmation.isEmpty {
            problems[.confirmation] = "Please confirm your new password"
        } else if new != confirmation {
            problems[.confirmation] = "Passwords do not match"
        }
        return problems
    }

    public func request() throws -> Data {
        try JSONSerialization.data(
            withJSONObject: ["oldPassword": hasPassword ? current as Any : NSNull(), "newPassword": new] as [String: Any],
            options: [.sortedKeys])
    }

    /// What the server's refusal means here.
    public static func message(for error: Error) -> String {
        if case let .http(_, code, _) = error as? APIError, code == "INVALID_PASSWORD" {
            return "The current password is incorrect."
        }
        return error.localizedDescription
    }
}

// MARK: - Timeline & Map

/// The Timeline & Map section: half of the timeline display preferences (`PUT /preferences/timeline-display`; the
/// endpoint merges, so the Appearance section's half stays as it is).
public struct TimelineDisplayForm: Equatable, Sendable {
    public var mapRenderMode: String
    public var customMapTileUrl: String
    public var customMapStyleUrl: String
    public var enable3dBuildingsByDefault: Bool
    /// "" for the app default (today).
    public var defaultDateRangePreset: String
    public var showUnknownActivity: Bool
    public var showCurrentLocationTelemetry: Bool
    public var mapMatchingEnabled: Bool
    public var mapMatchingExcludedMovementTypes: [String]
    public var pathSimplificationEnabled: Bool
    public var pathSimplificationTolerance: Double
    public var pathMaxPoints: Int
    public var pathAdaptiveSimplification: Bool
    /// The administrator set up road matching (Valhalla).
    public let mapMatchingAvailable: Bool

    /// The movement types road matching can leave as recorded, in the web's order.
    public static let matchableMovementTypes = ["WALK", "RUNNING", "BICYCLE", "CAR", "MOTORCYCLE", "PUBLIC_TRANSPORT"]
    public static let dateRangePresets = [
        GeneralSettings.Option(value: "today", label: "Today"), GeneralSettings.Option(value: "yesterday", label: "Yesterday"),
        GeneralSettings.Option(value: "lastWeek", label: "Last 7 Days"), GeneralSettings.Option(value: "lastMonth", label: "Last 30 Days")
    ]

    public init(_ display: UserProfile.TimelineDisplay?) {
        let preferences = display?.preferences
        mapRenderMode = preferences?.mapRenderMode?.uppercased() == "RASTER" ? "RASTER" : "VECTOR"
        customMapTileUrl = preferences?.customMapTileUrl ?? ""
        customMapStyleUrl = preferences?.customMapStyleUrl ?? ""
        enable3dBuildingsByDefault = preferences?.enable3dBuildingsByDefault ?? false
        defaultDateRangePreset = preferences?.defaultDateRangePreset ?? ""
        showUnknownActivity = preferences?.showUnknownActivity ?? true
        showCurrentLocationTelemetry = preferences?.showCurrentLocationTelemetry ?? true
        mapMatchingEnabled = preferences?.mapMatchingEnabled ?? false
        mapMatchingExcludedMovementTypes = Self.ordered(preferences?.mapMatchingExcludedMovementTypes ?? [])
        pathSimplificationEnabled = preferences?.pathSimplificationEnabled ?? true
        pathSimplificationTolerance = preferences?.pathSimplificationTolerance ?? 15
        pathMaxPoints = preferences?.pathMaxPoints ?? 0
        pathAdaptiveSimplification = preferences?.pathAdaptiveSimplification ?? true
        mapMatchingAvailable = display?.capabilities?.mapMatchingAvailable ?? false
    }

    /// The defaults, for Reset (the server's `withDefaults`).
    public func defaults() -> TimelineDisplayForm {
        var form = TimelineDisplayForm(
            UserProfile.TimelineDisplay(
                preferences: nil, capabilities: UserProfile.Capabilities(mapMatchingAvailable: mapMatchingAvailable)))
        form.mapMatchingEnabled = false
        return form
    }

    static func ordered(_ types: [String]) -> [String] {
        let chosen = Set(types.map { $0.uppercased() })
        return matchableMovementTypes.filter(chosen.contains)
    }

    public enum Field: Hashable, Sendable { case tileUrl, styleUrl }

    public var problems: [Field: String] {
        var problems: [Field: String] = [:]
        if let problem = Self.tileUrlProblem(customMapTileUrl) { problems[.tileUrl] = problem }
        if let problem = Self.styleUrlProblem(customMapStyleUrl) { problems[.styleUrl] = problem }
        return problems
    }

    /// The web's check of a raster tile template: http(s) with {z}, {x} and {y}.
    public static func tileUrlProblem(_ url: String) -> String? {
        let text = url.trimmingCharacters(in: .whitespaces)
        guard !text.isEmpty else { return nil }
        if !text.contains("{z}") || !text.contains("{x}") || !text.contains("{y}") {
            return "The URL must contain {z}, {x} and {y}"
        }
        return commonUrlProblem(text)
    }

    /// The web's check of a vector style: http(s), and it looks like a style JSON.
    public static func styleUrlProblem(_ url: String) -> String? {
        let text = url.trimmingCharacters(in: .whitespaces)
        guard !text.isEmpty else { return nil }
        if let problem = commonUrlProblem(text) { return problem }
        let lower = text.lowercased()
        if !(lower.hasSuffix(".json") || lower.contains("/style") || lower.contains("/styles/")) {
            return "The URL should point to a style JSON"
        }
        return nil
    }

    private static func commonUrlProblem(_ text: String) -> String? {
        let lower = text.lowercased()
        if !lower.hasPrefix("http://") && !lower.hasPrefix("https://") { return "The URL must start with http:// or https://" }
        if lower.contains("javascript:") || lower.contains("data:") || lower.contains("file:") { return "Invalid URL protocol" }
        if text.contains("..") { return "Invalid URL format" }
        return nil
    }

    /// This section's fields only. Road matching can't be on where the server can't do it.
    public func request() throws -> Data {
        let body: [String: Any] = [
            "customMapTileUrl": customMapTileUrl.trimmingCharacters(in: .whitespaces),
            "customMapStyleUrl": customMapStyleUrl.trimmingCharacters(in: .whitespaces),
            "mapRenderMode": mapRenderMode,
            "defaultDateRangePreset": defaultDateRangePreset,
            "pathSimplificationEnabled": pathSimplificationEnabled,
            "pathSimplificationTolerance": pathSimplificationTolerance,
            "pathMaxPoints": pathMaxPoints,
            "pathAdaptiveSimplification": pathAdaptiveSimplification,
            "showCurrentLocationTelemetry": showCurrentLocationTelemetry,
            "showUnknownActivity": showUnknownActivity,
            "enable3dBuildingsByDefault": enable3dBuildingsByDefault,
            "mapMatchingEnabled": mapMatchingAvailable && mapMatchingEnabled,
            "mapMatchingExcludedMovementTypes": Self.ordered(mapMatchingExcludedMovementTypes)
        ]
        return try JSONSerialization.data(withJSONObject: body, options: [.sortedKeys])
    }
}

// MARK: - Appearance

/// The Appearance section: map colors and line style, the other half of the timeline display preferences. An
/// empty color or palette follows the color scheme.
public struct AppearanceForm: Equatable, Sendable {
    public var colorScheme: String
    public var defaultPathColor: String
    public var activePathColor: String
    /// "" follows the scheme; "OFF" draws car trips in the selected color.
    public var speedBandPalette: String
    public var heatmapGradient: String
    public var colorPathsByDay: Bool
    public var dayPalette: String
    public var pathOutlineEnabled: Bool
    public var pathWidth: Int
    public var showMapScale: Bool

    public static let speedBandOptions = ["DEFAULT", "RED_GREEN_SAFE", "BLUE_YELLOW_SAFE", "HIGH_CONTRAST", "OFF"]
    public static let heatmapOptions = ["CLASSIC", "VIRIDIS", "CIVIDIS"]
    public static let dayPaletteOptions = ["CLASSIC", "OKABE_ITO", "TOL_MUTED", "CONTRAST"]

    public init(_ preferences: UserProfile.Preferences?) {
        colorScheme = MapAppearance.colorSchemes.contains(preferences?.colorScheme ?? "") ? preferences!.colorScheme! : "DEFAULT"
        defaultPathColor = Self.hex(preferences?.defaultPathColor)
        activePathColor = Self.hex(preferences?.activePathColor)
        speedBandPalette = Self.speedBandOptions.contains(preferences?.speedBandPalette ?? "") ? preferences!.speedBandPalette! : ""
        heatmapGradient = Self.heatmapOptions.contains(preferences?.heatmapGradient ?? "") ? preferences!.heatmapGradient! : ""
        colorPathsByDay = preferences?.pathColorMode == "DAY"
        dayPalette = Self.dayPaletteOptions.contains(preferences?.dayPalette ?? "") ? preferences!.dayPalette! : ""
        pathOutlineEnabled = preferences?.pathOutlineEnabled == true
        pathWidth = min(10, max(2, Int((preferences?.pathWidth ?? 4).rounded())))
        showMapScale = preferences?.showMapScale != false
    }

    public static let defaults = AppearanceForm(nil)

    /// "#RRGGBB" or "rrggbb" → "#rrggbb"; anything else → "".
    public static func hex(_ value: String?) -> String {
        let text = (value ?? "").trimmingCharacters(in: .whitespaces)
        let digits = text.hasPrefix("#") ? String(text.dropFirst()) : text
        guard digits.count == 6, digits.allSatisfy(\.isHexDigit) else { return "" }
        return "#" + digits.lowercased()
    }

    /// Like the web: a preset replaces the single color choices (otherwise picking it could look like nothing
    /// happened), the color vision presets turn the outline on, and High contrast widens lines to at least 6.
    public mutating func choose(scheme: String) {
        colorScheme = scheme
        defaultPathColor = ""
        activePathColor = ""
        speedBandPalette = ""
        heatmapGradient = ""
        dayPalette = ""
        if scheme != "DEFAULT" { pathOutlineEnabled = true }
        if scheme == "HIGH_CONTRAST" { pathWidth = max(pathWidth, 6) }
    }

    /// Something differs from what the scheme gives.
    public var isCustomized: Bool {
        !defaultPathColor.isEmpty || !activePathColor.isEmpty || !speedBandPalette.isEmpty || !heatmapGradient.isEmpty
            || !dayPalette.isEmpty
    }

    public var preset: MapAppearance.Preset { MapAppearance.preset(colorScheme) }

    /// As the preferences the maps read, to draw a preview of the unsaved choices.
    public var preferences: UserProfile.Preferences {
        UserProfile.Preferences(
            colorScheme: colorScheme, defaultPathColor: defaultPathColor.isEmpty ? nil : defaultPathColor,
            activePathColor: activePathColor.isEmpty ? nil : activePathColor,
            speedBandPalette: speedBandPalette.isEmpty ? nil : speedBandPalette,
            heatmapGradient: heatmapGradient.isEmpty ? nil : heatmapGradient,
            pathColorMode: colorPathsByDay ? "DAY" : "SINGLE",
            dayPalette: dayPalette.isEmpty ? nil : dayPalette,
            pathOutlineEnabled: pathOutlineEnabled, pathWidth: Double(pathWidth))
    }

    public var resolved: MapAppearance { MapAppearance(preferences: preferences) }

    /// Every field of this section; empty strings reset a value on the server, so it follows the scheme again.
    public func request() throws -> Data {
        let body: [String: Any] = [
            "colorScheme": colorScheme,
            "defaultPathColor": defaultPathColor,
            "activePathColor": activePathColor,
            "speedBandPalette": speedBandPalette,
            "heatmapGradient": heatmapGradient,
            "pathColorMode": colorPathsByDay ? "DAY" : "SINGLE",
            "dayPalette": dayPalette,
            "pathOutlineEnabled": pathOutlineEnabled,
            "pathWidth": pathWidth,
            "showMapScale": showMapScale
        ]
        return try JSONSerialization.data(withJSONObject: body, options: [.sortedKeys])
    }

    // MARK: Names

    public static func schemeName(_ scheme: String) -> String {
        switch scheme {
        case "RED_GREEN_SAFE": return "Red-Green Safe"
        case "BLUE_YELLOW_SAFE": return "Blue-Yellow Safe"
        case "HIGH_CONTRAST": return "High Contrast"
        default: return "Default"
        }
    }

    public static func schemeDescription(_ scheme: String) -> String {
        switch scheme {
        case "RED_GREEN_SAFE": return "For deuteranopia and protanopia. Uses blue and yellow instead of red and green."
        case "BLUE_YELLOW_SAFE": return "For tritanopia. Uses red and teal instead of blue and yellow."
        case "HIGH_CONTRAST": return "Strong, distinct colors that also differ in brightness. Works for all color vision types."
        default: return "The original GeoPulse colors."
        }
    }

    public static func speedBandName(_ key: String) -> String {
        switch key {
        case "RED_GREEN_SAFE": return "Violet / Sky / Yellow"
        case "BLUE_YELLOW_SAFE": return "Red / Salmon / Teal"
        case "HIGH_CONTRAST": return "Blue / Rose / Gold"
        case "OFF": return "Off (Single Color)"
        default: return "Red / Amber / Green"
        }
    }

    public static func heatmapName(_ key: String) -> String {
        switch key {
        case "VIRIDIS": return "Viridis (Purple to Yellow)"
        case "CIVIDIS": return "Cividis (Navy to Yellow)"
        default: return "Classic (Blue to Red)"
        }
    }

    public static func dayPaletteName(_ key: String) -> String {
        switch key {
        case "OKABE_ITO": return "Okabe-Ito"
        case "TOL_MUTED": return "Muted"
        case "CONTRAST": return "Light and Dark"
        default: return "Classic"
        }
    }

    /// The colors a speed band option shows: slow, medium, fast; the selected color alone for "Off".
    public func speedBandSwatches(_ key: String) -> [String] {
        if key == "OFF" { return [resolved.activePathColor] }
        guard let bands = MapAppearance.speedBandPalettes[key] else { return [] }
        return [bands.slow, bands.medium, bands.fast]
    }
}

/// Deleting the signed-in account (`POST /users/me/deletion`): confirmed with the password, or with the account's email
/// when it has none (single sign-on), like the web's DeleteAccountSection.vue.
public struct AccountDeletion: Equatable, Sendable {
    public var confirmation = ""
    public let hasPassword: Bool
    public let email: String

    public init(hasPassword: Bool, email: String) {
        self.hasPassword = hasPassword
        self.email = email
    }

    private var typedEmail: String { confirmation.trimmingCharacters(in: .whitespacesAndNewlines) }

    public var isConfirmed: Bool {
        hasPassword ? !confirmation.isEmpty : !email.isEmpty && typedEmail.lowercased() == email.lowercased()
    }

    public func request() throws -> Data {
        try JSONSerialization.data(withJSONObject: hasPassword ? ["password": confirmation] : ["email": typedEmail])
    }

    /// What the server's refusal means here.
    public static func message(for error: Error) -> String {
        if case let .http(status, code, _) = error as? APIError {
            if code == "INVALID_PASSWORD" { return "The password is incorrect." }
            if status == 404 || status == 405 {
                return "This GeoPulse server is too old to delete accounts from the app. Update it, or ask its administrator."
            }
        }
        return error.localizedDescription
    }
}

// MARK: - Requests

extension GeoPulseClient {
    private func profileJSON(_ body: [String: Any]) throws -> Data {
        try JSONSerialization.data(withJSONObject: body, options: [.sortedKeys])
    }

    /// Saves the General section; answers the updated profile.
    public func updateProfile(_ body: Data) async throws -> UserProfile {
        try await authorizedJSON("api/v1/users/me", method: "PATCH", body: body)
    }

    /// Uploads a prepared avatar (JPEG); answers its path, which the server already set as the avatar.
    public func uploadAvatar(jpeg: Data) async throws -> String {
        let boundary = "GeoPulse-\(UUID().uuidString)"
        let result = try await authorized(
            "api/v1/users/me/avatar", method: "PUT", query: [],
            body: Avatar.multipart(jpeg, boundary: boundary),
            contentType: "multipart/form-data; boundary=\(boundary)")
        struct Uploaded: Decodable { var avatar: String? }
        let uploaded: Uploaded = try Self.decode(result.body)
        guard let path = uploaded.avatar, !path.isEmpty else {
            throw APIError.invalidResponse("the upload returned no avatar path")
        }
        return path
    }

    /// The user's uploaded avatar image; only that path is fetched (it needs the session).
    public func avatarImage(path: String) async throws -> Data {
        guard Avatar.isUploaded(path) else { throw APIError.invalidResponse("not an uploaded avatar: \(path)") }
        return try await authorized(String(path.dropFirst()), method: "GET", query: [], body: nil, accept: "image/*").body
    }

    public func changePassword(_ change: PasswordChange) async throws {
        _ = try await authorized("api/v1/users/me/password", method: "PUT", query: [], body: try change.request())
    }

    /// Starts deleting the account. The server ends every session and token of the user at once.
    public func deleteAccount(_ deletion: AccountDeletion) async throws {
        _ = try await authorized("api/v1/users/me/deletion", method: "POST", query: [], body: try deletion.request())
    }

    public func locationTimeStatus() async throws -> LocationTimeStatus {
        try await authorizedJSON("api/v1/location-timezones/status")
    }

    /// Saves part of the timeline display preferences; answers all of them with the server's capabilities.
    public func updateTimelineDisplay(_ body: Data) async throws -> UserProfile.TimelineDisplay {
        try await authorizedJSON("api/v1/preferences/timeline-display", method: "PUT", body: body)
    }
}
