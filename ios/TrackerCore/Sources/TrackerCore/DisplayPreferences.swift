import Foundation

/// How the user wants numbers, times and dates shown: their GeoPulse profile's `uiPreferences` (units, 12/24
/// hour clock, date order, time display mode), applied like the web (frontend/src/utils/measurementFormatters.js,
/// composables/useTimezone.js) rather than following the phone's region.
/// What the screens format with: the profile's display preferences and the country of the profile timezone (the
/// location time display labels places outside it). Replaced as one value, so the two never mix accounts.
public struct DisplayContext: Equatable, Sendable {
    public var preferences: DisplayPreferences
    public var homeCountry: String?

    public init(preferences: DisplayPreferences = DisplayPreferences(), homeCountry: String? = nil) {
        self.preferences = preferences
        self.homeCountry = homeCountry
    }
}

public struct DisplayPreferences: Equatable, Sendable {
    public var miles: Bool
    public var fahrenheit: Bool
    public var twelveHour: Bool
    /// "MDY", "DMY", "DMY_DOT" or "YMD" (the web's default is MDY).
    public var dateFormat: String
    /// Times in the local timezone of each place (with a zone label abroad) instead of the profile timezone.
    public var locationTime: Bool
    /// Maps show a distance scale (`timelineDisplay.preferences.showMapScale`, on by default).
    public var mapScale: Bool

    public init(
        miles: Bool = false, fahrenheit: Bool = false, twelveHour: Bool = false, dateFormat: String = "MDY",
        locationTime: Bool = false, mapScale: Bool = true
    ) {
        self.miles = miles
        self.fahrenheit = fahrenheit
        self.twelveHour = twelveHour
        self.dateFormat = dateFormat
        self.locationTime = locationTime
        self.mapScale = mapScale
    }

    public init(profile: UserProfile?) {
        let ui = profile?.uiPreferences
        let format = ui?.dateFormat?.uppercased() ?? ""
        self.init(
            miles: ui?.distanceUnit?.uppercased() == "MILES",
            fahrenheit: ui?.temperatureUnit?.uppercased() == "FAHRENHEIT",
            twelveHour: ui?.timeFormat?.lowercased() == "12h",
            dateFormat: ["MDY", "DMY", "DMY_DOT", "YMD"].contains(format) ? format : "MDY",
            locationTime: ui?.timeDisplayMode?.lowercased() == "location",
            mapScale: profile?.preferences?.showMapScale != false)
    }

    /// Weeks start on Sunday with month-first dates, on Monday otherwise (like the web's date picker).
    public var firstWeekday: Int { dateFormat == "MDY" ? 1 : 2 }

    /// Month before day in dates ("Mar 16" rather than "16 Mar").
    public var monthFirst: Bool { dateFormat == "MDY" || dateFormat == "YMD" }

    // MARK: Units

    public static let feetPerMeter = 3.28084
    public static let mphPerKmh = 0.621371

    /// A speed in the user's unit (km/h or mph) from km/h, and back.
    public func speedValue(kmh: Double) -> Double { miles ? kmh * Self.mphPerKmh : kmh }
    public func kmh(fromSpeed value: Double) -> Double { miles ? value / Self.mphPerKmh : value }
    /// A short length in the user's unit (m or ft) from metres, and back.
    public func lengthValue(meters: Double) -> Double { miles ? meters * Self.feetPerMeter : meters }
    public func meters(fromLength value: Double) -> Double { miles ? value / Self.feetPerMeter : value }
    public var speedUnit: String { miles ? "mph" : "km/h" }
    public var lengthUnit: String { miles ? "ft" : "m" }

    /// "850 m", "2.31 km"; "900 ft", "2.31 mi" (feet below a mile), like the web.
    public func distance(_ meters: Double, rounded: Bool = false) -> String {
        let value = max(0, meters.isFinite ? meters : 0)
        if miles {
            let feet = value * Self.feetPerMeter
            if feet < 5280 { return "\(Self.number(feet, maxFraction: 0)) ft" }
            return "\(Self.number(feet / 5280, maxFraction: rounded ? 0 : 2)) mi"
        }
        if value < 1000 { return "\(Self.number(value, maxFraction: 0)) m" }
        return "\(Self.number(value / 1000, maxFraction: rounded ? 0 : 2)) km"
    }

    /// A short length that stays in metres or feet (accuracy, altitude): "8 m", "26 ft".
    public func shortDistance(_ meters: Double) -> String {
        miles ? "\(Self.number(meters * Self.feetPerMeter, maxFraction: 0)) ft" : "\(Self.number(meters, maxFraction: 0)) m"
    }

    /// "42 km/h" or "26 mph".
    public func speed(kmh: Double) -> String {
        miles ? "\(Self.number(kmh * Self.mphPerKmh, maxFraction: 0)) mph" : "\(Self.number(kmh, maxFraction: 0)) km/h"
    }

    public func speed(metersPerSecond: Double) -> String { speed(kmh: metersPerSecond * 3.6) }

    /// "9°C" or "48°F".
    public func temperature(celsius: Double) -> String {
        fahrenheit ? "\(Int((celsius * 9 / 5 + 32).rounded()))°F" : "\(Int(celsius.rounded()))°C"
    }

    /// Rain or snow like the web's `formatPrecipitation`: "12 mm", "3.4 mm", "<0.1 mm"; "0.5 in", "0.04 in",
    /// "<0.01 in". Nil for none.
    public func precipitation(mm: Double) -> String? {
        guard mm.isFinite, mm > 0 else { return nil }
        if miles {
            let inches = mm / 25.4
            if inches < 0.01 { return "<0.01 in" }
            return String(format: inches >= 0.1 ? "%.1f in" : "%.2f in", inches)
        }
        if mm < 0.1 { return "<0.1 mm" }
        return String(format: mm >= 10 ? "%.0f mm" : "%.1f mm", mm)
    }

    /// Grouped like the locale ("1,150"), with at most `maxFraction` decimals and no trailing zeros.
    static func number(_ value: Double, maxFraction: Int) -> String {
        value.formatted(.number.precision(.fractionLength(0...maxFraction)))
    }

    // MARK: Times and dates

    /// "14:05" or "2:05 PM" in a timezone.
    public func time(_ date: Date, in zone: TimeZone, seconds: Bool = false) -> String {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.timeZone = zone
        formatter.dateFormat = twelveHour ? (seconds ? "h:mm:ss a" : "h:mm a") : (seconds ? "HH:mm:ss" : "HH:mm")
        return formatter.string(from: date)
    }

    /// "Mon 16 Mar" or "Mon, Mar 16" (date order from the date format), with the year when asked.
    public func day(_ date: Date, in zone: TimeZone, year: Bool = false, weekday: Bool = true) -> String {
        let formatter = DateFormatter()
        formatter.locale = Locale.current
        formatter.timeZone = zone
        let template = (weekday ? "EEE" : "") + (monthFirst ? "MMMd" : "dMMM") + (year ? "y" : "")
        formatter.dateFormat = DateFormatter.dateFormat(
            fromTemplate: template, options: 0,
            locale: Locale(identifier: monthFirst ? "en_US" : "en_GB"))
        return formatter.string(from: date)
    }
}

/// The local timezone of a place on the timeline (`includeLocationTimezones=true`).
public struct LocationZone: Decodable, Hashable, Sendable {
    public var timezone: String?
    public var countryCode: String?

    public init(timezone: String?, countryCode: String? = nil) {
        self.timezone = timezone
        self.countryCode = countryCode
    }

    public var zone: TimeZone? { timezone.flatMap(TimeZone.init(identifier:)) }

    /// The zone an item's time shows in, and whether it carries a zone label: the profile's, unless location time is
    /// on and the place has its own; a place abroad (or `forceLabel`) is labelled.
    public func display(
        at date: Date, profile: TimeZone, homeCountry: String?, locationTime: Bool,
        forceLabel: Bool = false
    ) -> (zone: TimeZone, labelled: Bool) {
        guard locationTime, let local = zone else { return (profile, false) }
        let foreign = forceLabel || isForeign(at: date, profile: profile, homeCountry: homeCountry)
        guard foreign || local.identifier != profile.identifier else { return (profile, false) }
        return (local, foreign)
    }

    /// In location time: the place is abroad, so its times carry a zone label. Abroad means another UTC offset
    /// than the profile timezone at that instant, or another country than the profile timezone's.
    public func isForeign(at date: Date, profile: TimeZone, homeCountry: String?) -> Bool {
        guard let zone else { return false }
        if zone.secondsFromGMT(for: date) != profile.secondsFromGMT(for: date) { return true }
        guard let homeCountry, let countryCode, !homeCountry.isEmpty, !countryCode.isEmpty else { return false }
        return countryCode.uppercased() != homeCountry.uppercased()
    }
}
