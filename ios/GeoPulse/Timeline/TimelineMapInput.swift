import CoreLocation
import SwiftUI
import TrackerCore

/// What the Timeline's map shows, from what `TimelineModel` holds: the path (day colors, routes drawn by hand, GPS
/// under roads), the numbered stays, the layers that are on, and where the camera goes for the selection. A plain
/// value, so the map can be worked out away from the model's loading and caching.
struct TimelineMapInput {
    var appearance: MapAppearance
    /// The path as drawn (trips on roads when matched); `path` is the recorded one.
    var drawnPath: [[PathPoint]]
    var path: [[PathPoint]]
    var days: [TimelineDay]
    var dayCount: Int
    var dayColorsOn: Bool
    var layers: MapLayers
    var filter: TimelineFilter
    var routeAvailable: Bool
    var eligibleTrips: [MapMatching.Trip]
    var matching: [Int64: MapMatchedTrip]
    var selectedId: String?
    var selectedPlaceIds: [String]?
    var shownFavorites: [FavoritePlace]
    var selectedFavorite: FavoritePlace?
    var rawPoints: RawGpsPoints?
    var selectedRawPoint: RawGpsPoint?
    var photos: [ImmichPhoto]
    var notes: [TimelineNote]
    var heatmap: [HeatmapPoint]
    var placeVisits: [TimelineEntry]
    var droppedPin: CLLocationCoordinate2D?
    var buildings3D: Bool

    var entries: [TimelineEntry] { days.flatMap(\.entries) }

    func content() -> MapContent {
        var content = MapContent()
        content.lineStyle = MapContent.LineStyle(
            pathWidth: appearance.pathWidth,
            highlightWidth: appearance.highlightedPathWidth,
            outline: appearance.outlineEnabled)
        let drawn = drawnPath
        if dayColorsOn, let colors = appearance.dayColors(count: dayCount) {
            content.path = PathPoint.splitByDay(drawn, dayStarts: days.map(\.start)).map { piece in
                MapContent.Line(coordinates: piece.points.map(\.coordinate), color: colors[min(piece.day, colors.count - 1)])
            }
        } else {
            content.path = drawn.map { MapContent.Line(coordinates: $0.map(\.coordinate), color: appearance.defaultPathColor) }
        }
        content.manualRoutes =
            layers.path
            ? entries.filter(\.manualRoute).reduce(into: [MapContent.Line]()) { lines, entry in
                let line = MapContent.Line(
                    coordinates: entry.manualRouteLine.map {
                        CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude)
                    }, color: "#8b5cf6")
                if !lines.contains(line) { lines.append(line) }
            } : []
        if routeAvailable, layers.route == "both" {
            // Each matched trip's own GPS points, under its route on roads.
            let points = path.flatMap { $0 }.sorted { $0.timestamp < $1.timestamp }
            content.comparison = eligibleTrips.filter { matching[$0.id]?.isMatched == true }.compactMap { trip in
                let own = points.filter { $0.timestamp >= trip.start && $0.timestamp <= trip.end }
                return own.count >= 2 ? MapContent.Line(coordinates: own.map(\.coordinate), color: "#6b7280") : nil
            }
        }
        // Numbers on a single day, where they follow the list; pins across days (like the web), in their day's
        // color with Day Colors on.
        let colors = dayColorsOn ? appearance.dayColors(count: dayCount) : nil
        let stayInputs = days.enumerated().flatMap { dayIndex, day in
            day.entries.filter(filter.matches).compactMap { entry -> MapContent.StayInput? in
                guard case let .stay(_, _, latitude, longitude) = entry.kind, entry.stayNumber != nil else { return nil }
                let placeKey = entry.favoriteId.map { "favorite:\($0)" } ?? entry.geocodingId.map { "geocoding:\($0)" }
                return MapContent.StayInput(
                    id: entry.id, itemId: entry.itemId,
                    number: dayCount == 1 ? entry.stayNumber : nil,
                    color: colors.map { $0[min(dayIndex, $0.count - 1)] }, placeKey: placeKey,
                    coordinate: CLLocationCoordinate2D(latitude: latitude, longitude: longitude))
            }
        }
        content.stays = MapContent.markers(stayInputs, selectedIds: Set([selectedId].compactMap { $0 } + (selectedPlaceIds ?? [])))
        if layers.favorites {
            let selected = selectedFavorite?.id
            content.favorites = shownFavorites.map { favorite in
                var rings: [[CLLocationCoordinate2D]] = []
                if case let .area(areaRings) = favorite.shape {
                    rings = areaRings.map { $0.map { CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude) } }
                }
                return MapContent.Favorite(
                    id: favorite.id, name: favorite.name,
                    coordinate: CLLocationCoordinate2D(
                        latitude: favorite.latitude,
                        longitude: favorite.longitude),
                    rings: rings, selected: favorite.id == selected)
            }
        }
        if layers.rawPoints, let rawPoints {
            content.rawPoints = rawPoints.points.compactMap { point in
                point.id.map {
                    MapContent.RawPoint(
                        id: $0,
                        coordinate: CLLocationCoordinate2D(
                            latitude: point.latitude,
                            longitude: point.longitude))
                }
            }
            content.selectedRawPointId = selectedRawPoint?.id
        }
        if layers.photos {
            content.photos = photos.compactMap { photo in
                guard let latitude = photo.latitude, let longitude = photo.longitude else { return nil }
                return MapContent.Photo(
                    id: photo.id, coordinate: CLLocationCoordinate2D(latitude: latitude, longitude: longitude),
                    thumbnailPath: photo.thumbnailUrl)
            }
        }
        if layers.notes {
            content.notes = notes.compactMap { note in
                guard let latitude = note.latitude, let longitude = note.longitude else { return nil }
                return MapContent.NotePin(id: note.id, coordinate: CLLocationCoordinate2D(latitude: latitude, longitude: longitude))
            }
        }
        if let favorite = selectedFavorite {
            // An area is framed whole; a point is centered.
            if case let .area(rings) = favorite.shape, rings.flatMap({ $0 }).count > 2 {
                content.focus = rings.flatMap { $0 }.map { CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude) }
            } else {
                content.focus = [CLLocationCoordinate2D(latitude: favorite.latitude, longitude: favorite.longitude)]
            }
        }
        if let point = selectedRawPoint {
            content.focus = [CLLocationCoordinate2D(latitude: point.latitude, longitude: point.longitude)]
        }
        content.droppedPin = droppedPin
        content.buildings3D = buildings3D
        content.heatGradient = Dictionary(appearance.heatmapGradient.map { ($0.stop, $0.color) }, uniquingKeysWith: { $1 })
        if layers.heatmap != nil {
            content.heat = MapContent.HeatPoint.layer(heatmap)
        }
        if layers.weather {
            // An overnight stay is on two days: one chip for it.
            var seen = Set<String>()
            content.weather = days.flatMap(\.entries).compactMap { entry in
                guard case let .stay(_, _, latitude, longitude) = entry.kind, let weather = entry.weather,
                    seen.insert(entry.itemId).inserted
                else { return nil }
                let text = weather.averageTemperature.map(Formatting.temperature) ?? Formatting.weatherName(weather.weatherCode)
                return MapContent.WeatherPin(
                    id: entry.itemId, coordinate: CLLocationCoordinate2D(latitude: latitude, longitude: longitude),
                    symbol: Formatting.weatherIcon(weather.weatherCode), text: text)
            }
        }
        if let first = placeVisits.first, case let .stay(_, _, latitude, longitude) = first.kind {
            content.focus = [CLLocationCoordinate2D(latitude: latitude, longitude: longitude)]
        }
        if let entry = entries.first(where: { $0.id == selectedId }) {
            switch entry.kind {
            case let .stay(_, _, latitude, longitude):
                content.focus = [CLLocationCoordinate2D(latitude: latitude, longitude: longitude)]
                // Like the web: the map zooms to the stay (street level, closer if already closer), also when
                // it is already on screen, as a selected trip is fitted.
                content.focusCloseUp = 16
            case let .trip(movement, _, startLatitude, startLongitude, endLatitude, endLongitude):
                // The trip's own part of the path, by time, still split where recording had gaps.
                let pieces = drawn.map { segment in
                    segment.filter { $0.timestamp >= entry.start && $0.timestamp <= entry.end }
                }.filter { $0.count > 1 }
                let start = CLLocationCoordinate2D(latitude: startLatitude, longitude: startLongitude)
                let end = CLLocationCoordinate2D(latitude: endLatitude, longitude: endLongitude)
                content.highlight = Self.tripLines(pieces, car: movement.uppercased() == "CAR", appearance: appearance)
                content.highlightDashed = movement.uppercased() != "CAR"
                content.pathFaded = true
                content.tripEnds = MapContent.TripEnds(
                    start: pieces.first?.first?.coordinate ?? start,
                    end: pieces.last?.last?.coordinate ?? end)
                content.focus = pieces.isEmpty ? [start, end] : pieces.flatMap { $0 }.map(\.coordinate)
            case .gap:
                content.focus = []
            }
        }
        return content
    }

    /// A car trip is colored by speed (runs of one band make one line), like the web; other trips, and car trips when
    /// the user turned speed bands off, are one color.
    static func tripLines(_ pieces: [[PathPoint]], car: Bool, appearance: MapAppearance) -> [MapContent.Line] {
        guard car, let colors = appearance.speedBandColors else {
            return pieces.map { MapContent.Line(coordinates: $0.map(\.coordinate), color: appearance.activePathColor) }
        }
        var lines: [MapContent.Line] = []
        for piece in pieces {
            for (index, band) in SpeedBand.bands(piece).enumerated() {
                let color = colors.color(band)
                if let last = lines.last, last.color == color, index > 0 {
                    lines[lines.count - 1].coordinates.append(piece[index + 1].coordinate)
                } else {
                    lines.append(
                        MapContent.Line(
                            coordinates: [piece[index].coordinate, piece[index + 1].coordinate],
                            color: color))
                }
            }
        }
        return lines
    }
}
