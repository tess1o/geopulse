import SwiftUI
import TrackerCore
import os

enum Formatting {
    private static let display = OSAllocatedUnfairLock(initialState: DisplayContext())

    /// The signed-in account's units, clock, date order and home country, replaced as one value when its profile
    /// loads (see `AccountModel.loadProfile`).
    static var context: DisplayContext {
        get { display.withLock { $0 } }
        set { display.withLock { $0 = newValue } }
    }

    /// The user's units, clock and date order from their GeoPulse profile.
    static var preferences: DisplayPreferences { context.preferences }
    /// The country of the profile timezone (location time labels places outside it).
    static var homeCountry: String? { context.homeCountry }

    static func day(_ date: Date, in calendar: Calendar) -> String {
        preferences.day(date, in: calendar.timeZone)
    }

    /// A locale for date and time pickers that follows the user's date order and 12/24-hour clock.
    static var locale: Locale {
        // The system date pickers read the identifier: a region for the date order, an hours keyword for the clock.
        let region = preferences.monthFirst ? "en_US" : "en_GB"
        return Locale(identifier: region + (preferences.twelveHour ? "@hours=h12" : "@hours=h23"))
    }

    /// The days of a visit: "Mon 21 Dec", or "16–17 Dec" when it spans midnight.
    static func visitDays(_ entry: TimelineEntry, in calendar: Calendar) -> String {
        // A visit ending exactly at midnight belongs to the day before.
        let last = DayRange.lastInstant(start: entry.start, end: entry.end, in: calendar)
        if calendar.isDate(entry.start, inSameDayAs: last) { return day(entry.start, in: calendar) }
        return range(from: entry.start, to: last, in: calendar)
    }

    /// The times of a visit: "09:37 – 11:47", or "19:36 → 09:52" across midnight.
    static func visitTimes(_ entry: TimelineEntry, in calendar: Calendar) -> String {
        let sameDay = DayRange.isOneDay(start: entry.start, end: entry.end, in: calendar)
        return "\(time(entry.start, in: calendar, zone: entry.startZone)) \(sameDay ? "–" : "→") "
            + "\(time(entry.end, in: calendar, zone: entry.endZone))"
    }

    /// A gap to fill: "Sun 15 Mar · 14:39 – 00:00", or "10–15 Mar · 15:15 → 08:20" over several days.
    static func gap(_ gap: GapFill.Gap, in calendar: Calendar) -> String {
        let last = DayRange.lastInstant(start: gap.start, end: gap.end, in: calendar)
        let sameDay = calendar.isDate(gap.start, inSameDayAs: last)
        let days = sameDay ? day(gap.start, in: calendar) : range(from: gap.start, to: last, in: calendar)
        return "\(days) · \(time(gap.start, in: calendar)) \(sameDay ? "–" : "→") \(time(gap.end, in: calendar))"
    }

    /// "16–22 Mar" or "Mar 16–22" (the user's date order), or one day's name when both are the same day.
    /// Calendar in the user's GeoPulse timezone, so "a day" matches the web UI.
    @MainActor static var calendar: Calendar {
        var calendar = Calendar(identifier: .gregorian)
        calendar.locale = .current
        // The first day of the week follows the user's date format, like the web's date picker.
        calendar.firstWeekday = preferences.firstWeekday
        calendar.timeZone = AccountModel.shared.profile?.timezone.flatMap(TimeZone.init(identifier:)) ?? .current
        return calendar
    }

    static func range(from: Date, to: Date, in calendar: Calendar) -> String {
        if calendar.isDate(from, inSameDayAs: to) { return day(from, in: calendar) }
        let zone = calendar.timeZone
        let sameMonth = calendar.isDate(from, equalTo: to, toGranularity: .month)
        let sameYear = calendar.isDate(from, equalTo: to, toGranularity: .year)
        let first = preferences.day(from, in: zone, year: !sameYear, weekday: false)
        let last = preferences.day(to, in: zone, year: !sameYear, weekday: false)
        guard sameMonth else { return "\(first) – \(last)" }
        let dayNumber = calendar.component(.day, from: to)
        // "16–22 Mar" / "Mar 16–22": the shared month once.
        return preferences.monthFirst ? "\(first)–\(dayNumber)" : "\(calendar.component(.day, from: from))–\(last)"
    }

    static func dayAndTime(_ date: Date, in calendar: Calendar) -> String {
        "\(day(date, in: calendar)) at \(time(date, in: calendar))"
    }

    /// The clock time in the profile timezone, 12 or 24 hour as the user set.
    static func time(_ date: Date, in calendar: Calendar) -> String {
        preferences.time(date, in: calendar.timeZone)
    }

    /// An item's time. In location time it is the place's local time, labelled with its zone when the place
    /// is abroad (like the web's formatTimeAt).
    static func time(_ date: Date, in calendar: Calendar, zone: LocationZone?, forceLabel: Bool = false) -> String {
        let context = context
        guard let zone else { return context.preferences.time(date, in: calendar.timeZone) }
        let shown = zone.display(
            at: date, profile: calendar.timeZone, homeCountry: context.homeCountry,
            locationTime: context.preferences.locationTime, forceLabel: forceLabel)
        let text = context.preferences.time(date, in: shown.zone)
        guard shown.labelled else { return text }
        return "\(text) \(shown.zone.abbreviation(for: date) ?? shown.zone.identifier)"
    }

    /// "45m", "2h 10m", "3d 4h" (`DurationText.timeline`).
    static func duration(_ seconds: TimeInterval) -> String { DurationText.timeline(seconds) }

    /// In the user's distance unit (their GeoPulse setting, not the phone's region).
    static func distance(_ meters: Double) -> String { preferences.distance(meters) }

    /// "9°C" or "48°F", as the user set.
    static func temperature(_ celsius: Double) -> String { preferences.temperature(celsius: celsius) }

    static func speed(metersPerSecond: Double) -> String { preferences.speed(metersPerSecond: metersPerSecond) }

    static func speed(kmh: Double) -> String { preferences.speed(kmh: kmh) }

    /// WMO weather code groups, named like the web's English labels.
    static func weatherName(_ code: Int?) -> String {
        switch code ?? -1 {
        case 0: return "Clear"
        case 1, 2: return "Partly cloudy"
        case 3: return "Cloudy"
        case 45, 48: return "Fog"
        case 51, 53, 55, 56, 57: return "Drizzle"
        case 61, 63, 65, 66, 67: return "Rain"
        case 71, 73, 75, 77: return "Snow"
        case 80, 81, 82: return "Rain showers"
        case 85, 86: return "Snow showers"
        case 95, 96, 99: return "Storm"
        default: return "Weather"
        }
    }

    static func movementIcon(_ movement: String) -> String {
        switch movement {
        case "WALK": return "figure.walk"
        case "RUNNING": return "figure.run"
        case "BICYCLE": return "bicycle"
        case "CAR": return "car.fill"
        case "MOTORCYCLE": return "motorcycle"
        case "PUBLIC_TRANSPORT": return "bus.fill"
        case "TRAIN": return "tram.fill"
        case "FLIGHT": return "airplane"
        case "BOAT": return "ferry.fill"
        default: return "arrow.triangle.swap"
        }
    }

    static func movementLabel(_ movement: String) -> String {
        switch movement {
        case "WALK": return "Walk"
        case "RUNNING": return "Run"
        case "BICYCLE": return "Bike"
        case "CAR": return "Car"
        case "MOTORCYCLE": return "Motorcycle"
        case "PUBLIC_TRANSPORT": return "Public transport"
        case "TRAIN": return "Train"
        case "FLIGHT": return "Flight"
        case "BOAT": return "Boat"
        default: return "Trip"
        }
    }

    /// WMO weather codes, grouped like the web (frontend/src/utils/weatherDisplay.js).
    static func weatherIcon(_ code: Int?) -> String {
        switch code ?? -1 {
        case 0: return "sun.max.fill"
        case 1, 2: return "cloud.sun.fill"
        case 3: return "cloud.fill"
        case 45, 48: return "cloud.fog.fill"
        case 51, 53, 55, 56, 57: return "cloud.drizzle.fill"
        case 61, 63, 65, 66, 67: return "cloud.rain.fill"
        case 71, 73, 75, 77, 85, 86: return "cloud.snow.fill"
        case 80, 81, 82: return "cloud.heavyrain.fill"
        case 95, 96, 99: return "cloud.bolt.rain.fill"
        default: return "cloud.fill"
        }
    }
}

extension Formatting {
    /// The days of a stay: "Wed 18 Mar", or "16–17 Mar" across midnight; with the year when it isn't this year.
    static func stayDays(from start: Date, to end: Date, in calendar: Calendar) -> String {
        let last = DayRange.lastInstant(start: start, end: end, in: calendar)
        let thisYear = calendar.isDate(start, equalTo: Date(), toGranularity: .year)
        if calendar.isDate(start, inSameDayAs: last) { return preferences.day(start, in: calendar.timeZone, year: !thisYear) }
        let days = range(from: start, to: last, in: calendar)
        let sameYear = calendar.isDate(start, equalTo: last, toGranularity: .year)
        return thisYear || !sameYear ? days : "\(days) \(calendar.component(.year, from: start))"
    }

    /// A favorite period's bound: the day, with the time unless it is midnight (like the web).
    static func bound(_ date: Date, in calendar: Calendar) -> String {
        let parts = calendar.dateComponents([.hour, .minute, .second], from: date)
        let day = preferences.day(date, in: calendar.timeZone, year: true, weekday: false)
        guard parts.hour != 0 || parts.minute != 0 || parts.second != 0 else { return day }
        return "\(day), \(preferences.time(date, in: calendar.timeZone))"
    }

    /// "3 visits · 2h 10m".
    static func visitsAndTime(_ visits: Int?, _ seconds: Double?) -> String {
        [visits.map { $0 == 1 ? "1 visit" : "\($0) visits" }, seconds.map(duration)].compactMap { $0 }.joined(separator: " · ")
    }
}

extension Formatting {
    /// "7 m", "33 ft": short lengths without switching to km.
    static func shortDistance(_ meters: Double) -> String { preferences.shortDistance(meters) }
}
