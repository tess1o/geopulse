#if DEBUG
import CoreLocation
import Foundation
import TrackerCore

/// The Timeline's launch arguments for screenshots and simulator checks (`-debugDay 2026-03-16 -debugDays 3
/// -debugSelect 2 -debugLayers favorites,raw …`), read in one place; `TimelineScreen` applies them.
struct TimelineDebugLaunch {
    enum Route {
        case page(TimelineRoute)
        /// A favorite's periods, by version id; `deleting` opens "delete all".
        case history(id: Int64, deleting: Bool)
    }

    private let arguments: [String]

    init(arguments: [String] = ProcessInfo.processInfo.arguments) {
        self.arguments = arguments
    }

    func string(_ name: String) -> String? {
        guard let index = arguments.firstIndex(of: "-" + name), index + 1 < arguments.count else { return nil }
        return arguments[index + 1]
    }

    func int(_ name: String) -> Int? { string(name).flatMap(Int.init) }
    func int64(_ name: String) -> Int64? { string(name).flatMap(Int64.init) }
    func double(_ name: String) -> Double? { string(name).flatMap(Double.init) }
    func flag(_ name: String) -> Bool { string(name) == "YES" }

    /// "51.5,-0.12".
    func coordinate(_ name: String) -> CLLocationCoordinate2D? {
        guard let parts = string(name)?.split(separator: ",").compactMap({ Double($0) }), parts.count == 2 else { return nil }
        return CLLocationCoordinate2D(latitude: parts[0], longitude: parts[1])
    }

    /// `-debugDay` and `-debugDays`: the days to show.
    func range(in calendar: Calendar) -> (from: Date, to: Date)? {
        guard let day = string("debugDay"), let date = try? Date(day + "T12:00:00Z", strategy: .iso8601) else { return nil }
        return (date, DayRange.adding(days: (int("debugDays") ?? 1) - 1, to: date, in: calendar))
    }

    /// `-debugLayers nopath,nostays,favorites,raw,photos,notes,days,gps,both,heat,heattrips,weather,3d`.
    var layers: MapLayers? {
        guard let names = string("debugLayers") else { return nil }
        let on = Set(names.split(separator: ","))
        var layers = MapLayers(
            path: !on.contains("nopath"), stays: !on.contains("nostays"),
            favorites: on.contains("favorites"), rawPoints: on.contains("raw"),
            photos: on.contains("photos"), notes: on.contains("notes"),
            dayColors: on.contains("days") ? true : nil)
        if on.contains("gps") { layers.route = "raw" }
        if on.contains("both") { layers.route = "both" }
        if on.contains("heat") { layers.heatmap = "stays" }
        if on.contains("heattrips") { layers.heatmap = "trips" }
        if on.contains("weather") { layers.weather = true }
        if on.contains("3d") { layers.buildings3D = true }
        return layers
    }

    /// `-debugHide stays,trips,gaps,WALK`: `filter` with those hidden.
    func hiding(in filter: TimelineFilter) -> TimelineFilter {
        guard let hidden = string("debugHide") else { return filter }
        var filter = filter
        for name in hidden.split(separator: ",") {
            switch name {
            case "stays": filter.showStays = false
            case "trips": filter.showTrips = false
            case "gaps": filter.showGaps = false
            default: filter.hiddenMovements.insert(name.uppercased())
            }
        }
        return filter
    }

    /// `-debugRoute place:favorite:311`, `city:London`, `country:United Kingdom`, `stays:London`, `history:311[:delete]`.
    var route: Route? {
        guard let text = string("debugRoute") else { return nil }
        let parts = text.split(separator: ":", maxSplits: 2).map(String.init)
        let rest = parts.dropFirst().joined(separator: ":")
        switch parts.first {
        case "place" where parts.count == 3:
            guard let kind = PlaceRef.Kind(rawValue: parts[1]), let id = Int64(parts[2]) else { return nil }
            return .page(.place(PlaceRef(kind: kind, id: id)))
        case "city" where parts.count >= 2: return .page(.city(rest))
        case "country" where parts.count >= 2: return .page(.country(rest))
        case "stays" where parts.count >= 2: return .page(.stays(.city(rest)))
        case "history" where parts.count >= 2:
            return Int64(parts[1]).map { .history(id: $0, deleting: parts.count == 3) }
        default: return nil
        }
    }
}
#endif
