import MapLibre
import SwiftUI
import TrackerCore

/// The map style the web timeline uses (frontend/src/maps/runtime/mapSourceResolver.js,
/// `resolveProfileMapLibreStyle`): in raster mode the user's tiles (or the server's OSM tile proxy),
/// otherwise the user's vector style (or OpenFreeMap Bright).
enum MapStyle: Equatable {
    case url(URL)
    case json(String)

    static let defaultStyleURL = URL(string: "https://tiles.openfreemap.org/styles/bright")!
    /// A vector style (its tiles carry buildings for 3D); raster styles are flat pictures.
    var isVector: Bool { if case .url = self { true } else { false } }
    static let defaultRasterTileURL = "/osm/tiles/{s}/{z}/{x}/{y}.png"

    init(profile: UserProfile?, server: URL?) {
        if profile?.prefersRasterMap == true {
            self = .json(Self.rasterStyle(tileURL: profile?.customMapTileURL ?? Self.defaultRasterTileURL, server: server))
        } else {
            self = .url(profile?.customMapStyleURL ?? Self.defaultStyleURL)
        }
    }

    /// A one-layer style around a `{z}/{x}/{y}` raster tile URL. A root-relative URL is on the GeoPulse
    /// server's origin (like `window.location.origin` on the web); `{s}` becomes one URL per subdomain.
    static func rasterStyle(tileURL: String, server: URL?) -> String {
        var absolute = tileURL
        if tileURL.hasPrefix("/"), let server, let scheme = server.scheme, let host = server.host() {
            absolute = "\(scheme)://\(host)\(server.port.map { ":\($0)" } ?? "")\(tileURL)"
        }
        let tiles =
            absolute.contains("{s}")
            ? ["a", "b", "c"].map { absolute.replacingOccurrences(of: "{s}", with: $0) }
            : [absolute]
        let style: [String: Any] = [
            "version": 8,
            "sources": [
                "profile-raster": [
                    "type": "raster", "tiles": tiles, "tileSize": 256,
                    "attribution": "© OpenStreetMap contributors"
                ]
            ],
            "layers": [["id": "profile-raster", "type": "raster", "source": "profile-raster"]]
        ]
        // Sorted keys: the same input always gives the same string, so the map doesn't reload the style.
        let data = (try? JSONSerialization.data(withJSONObject: style, options: [.sortedKeys])) ?? Data()
        return String(data: data, encoding: .utf8) ?? "{}"
    }
}

/// What the map shows: the day's path, numbered stays, the selected item, and the points of an explanation.
struct MapContent: Equatable {
    /// One marker per place. A place visited once shows the stay's number; a place visited several times
    /// shows a stacked pin with the visit count, so a count is never mistaken for a stay number.
    struct StayMarker: Equatable {
        var ids: [String]
        /// One per stay: an overnight stay shows on several days but is one visit.
        var itemIds: [String]
        /// The stay's number on a single day; nil draws a pin (several days: numbers through a range mean little).
        var number: Int?
        var placeKey: String?
        var coordinate: CLLocationCoordinate2D
        var selected: Bool
        /// The stay's day color ("#rrggbb") with Day Colors on; nil is the usual blue.
        var color: String? = nil

        var visits: Int { itemIds.count }

        static func == (lhs: StayMarker, rhs: StayMarker) -> Bool {
            lhs.ids == rhs.ids && lhs.itemIds == rhs.itemIds && lhs.number == rhs.number && lhs.selected == rhs.selected
                && lhs.color == rhs.color
                && lhs.coordinate.latitude == rhs.coordinate.latitude && lhs.coordinate.longitude == rhs.coordinate.longitude
        }
    }

    struct StayInput {
        var id: String
        var itemId: String
        var number: Int?
        /// The day color, with Day Colors on.
        var color: String? = nil
        /// The favorite or geocoding place, when known: stays share a marker only with the same place.
        var placeKey: String?
        var coordinate: CLLocationCoordinate2D
    }

    /// A GPS point of an explanation.
    struct Dot: Equatable {
        enum Kind: String, CaseIterable { case context, used, leftOut, decision }
        var coordinate: CLLocationCoordinate2D
        var kind: Kind

        static func == (lhs: Dot, rhs: Dot) -> Bool {
            lhs.kind == rhs.kind && lhs.coordinate.latitude == rhs.coordinate.latitude
                && lhs.coordinate.longitude == rhs.coordinate.longitude
        }
    }

    struct Circle: Equatable {
        var center: CLLocationCoordinate2D
        var radiusMeters: Double

        static func == (lhs: Circle, rhs: Circle) -> Bool {
            lhs.radiusMeters == rhs.radiusMeters && lhs.center.latitude == rhs.center.latitude
                && lhs.center.longitude == rhs.center.longitude
        }
    }

    /// A favorite place: a point, or an area drawn as a polygon with its marker in the middle.
    struct Favorite: Equatable {
        var id: Int64
        var name: String
        var coordinate: CLLocationCoordinate2D
        /// Outer rings of an area; empty for a point.
        var rings: [[CLLocationCoordinate2D]]
        var selected: Bool

        static func == (lhs: Favorite, rhs: Favorite) -> Bool {
            lhs.id == rhs.id && lhs.name == rhs.name && lhs.selected == rhs.selected
                && lhs.coordinate.latitude == rhs.coordinate.latitude && lhs.coordinate.longitude == rhs.coordinate.longitude
                && lhs.rings.count == rhs.rings.count
                && zip(lhs.rings, rhs.rings).allSatisfy { a, b in
                    a.count == b.count && zip(a, b).allSatisfy { $0.latitude == $1.latitude && $0.longitude == $1.longitude }
                }
        }
    }

    /// A geofence rule's rectangle: blue and solid while active, gray and dashed while paused (like the web), wider
    /// when selected.
    struct Geofence: Equatable {
        var id: Int64
        var south: Double
        var west: Double
        var north: Double
        var east: Double
        var active: Bool
        var selected: Bool
    }

    /// An Immich photo with a location.
    struct Photo: Equatable {
        var id: String
        var coordinate: CLLocationCoordinate2D
        var thumbnailPath: String?

        static func == (lhs: Photo, rhs: Photo) -> Bool {
            lhs.id == rhs.id && lhs.coordinate.latitude == rhs.coordinate.latitude
                && lhs.coordinate.longitude == rhs.coordinate.longitude
        }
    }

    /// A person on the map (a friend): their initials in their color, with their name under it.
    struct Person: Equatable {
        var id: String
        var name: String
        var initials: String
        /// "#rrggbb".
        var color: String
        var coordinate: CLLocationCoordinate2D
        var selected: Bool
        /// Not seen for a while: drawn faded.
        var stale: Bool

        static func == (lhs: Person, rhs: Person) -> Bool {
            lhs.id == rhs.id && lhs.name == rhs.name && lhs.initials == rhs.initials && lhs.color == rhs.color
                && lhs.selected == rhs.selected && lhs.stale == rhs.stale
                && lhs.coordinate.latitude == rhs.coordinate.latitude && lhs.coordinate.longitude == rhs.coordinate.longitude
        }
    }

    /// A place on the analytics map: a small dot; dots close together on screen merge into a cluster.
    struct PlaceDot: Equatable {
        var id: String
        var coordinate: CLLocationCoordinate2D

        static func == (lhs: PlaceDot, rhs: PlaceDot) -> Bool {
            lhs.id == rhs.id && lhs.coordinate.latitude == rhs.coordinate.latitude
                && lhs.coordinate.longitude == rhs.coordinate.longitude
        }
    }

    /// A note with a location.
    struct NotePin: Equatable {
        var id: String
        var coordinate: CLLocationCoordinate2D

        static func == (lhs: NotePin, rhs: NotePin) -> Bool {
            lhs.id == rhs.id && lhs.coordinate.latitude == rhs.coordinate.latitude
                && lhs.coordinate.longitude == rhs.coordinate.longitude
        }
    }

    /// A recorded GPS point (the raw points layer).
    struct RawPoint: Equatable {
        var id: Int64
        var coordinate: CLLocationCoordinate2D

        static func == (lhs: RawPoint, rhs: RawPoint) -> Bool {
            lhs.id == rhs.id && lhs.coordinate.latitude == rhs.coordinate.latitude
                && lhs.coordinate.longitude == rhs.coordinate.longitude
        }
    }

    /// A line of the path or of the selected trip, in its own color ("#rrggbb").
    struct Line: Equatable {
        var coordinates: [CLLocationCoordinate2D]
        var color: String

        static func == (lhs: Line, rhs: Line) -> Bool {
            lhs.color == rhs.color && lhs.coordinates.count == rhs.coordinates.count
                && zip(lhs.coordinates, rhs.coordinates).allSatisfy {
                    $0.latitude == $1.latitude && $0.longitude == $1.longitude
                }
        }
    }

    /// Widths and the outline, from the user's map appearance.
    struct LineStyle: Equatable {
        var pathWidth: Double = 4
        var highlightWidth: Double = 6
        var outline = false
    }

    /// The start and end of the selected trip.
    struct TripEnds: Equatable {
        var start: CLLocationCoordinate2D
        var end: CLLocationCoordinate2D

        static func == (lhs: TripEnds, rhs: TripEnds) -> Bool {
            lhs.start.latitude == rhs.start.latitude && lhs.start.longitude == rhs.start.longitude
                && lhs.end.latitude == rhs.end.latitude && lhs.end.longitude == rhs.end.longitude
        }
    }

    /// The recorded path: one line per recorded segment, or per day of it with day colors.
    var path: [Line] = []
    /// The GPS lines of trips drawn on roads, to compare ("Both").
    var comparison: [Line] = []
    /// Routes the user drew by hand: violet and dashed, like the web.
    var manualRoutes: [Line] = []
    var lineStyle = LineStyle()
    /// A trip is selected: the rest of the path steps back.
    var pathFaded = false
    var stays: [StayMarker] = []
    /// Zoomed out, nearby stay markers merge into a count (the Timeline). Off where every marker is a ranked place.
    var clusterStays = true
    var favorites: [Favorite] = []
    var geofences: [Geofence] = []
    var rawPoints: [RawPoint] = []
    var photos: [Photo] = []
    var notes: [NotePin] = []
    /// Friends, above everything else.
    var people: [Person] = []
    /// Every place of the analytics map, clustered by MapLibre; `selectedPlaceDot` is drawn on top, never clustered.
    var placeDots: [PlaceDot] = []
    var selectedPlaceDot: PlaceDot?
    /// A pin dropped with a long press.
    var droppedPin: CLLocationCoordinate2D?
    /// Heatmap points with weights 0…1.
    var heat: [HeatPoint] = []
    /// Weather at the stays: an icon and a temperature.
    var weather: [WeatherPin] = []
    var buildings3D = false
    /// The heatmap's colors, from the user's appearance (stop 0…1, "#rrggbb").
    var heatGradient: [Double: String] = [:]

    struct HeatPoint: Equatable {
        var coordinate: CLLocationCoordinate2D
        var weight: Double
        static func == (lhs: HeatPoint, rhs: HeatPoint) -> Bool {
            lhs.weight == rhs.weight && lhs.coordinate.latitude == rhs.coordinate.latitude
                && lhs.coordinate.longitude == rhs.coordinate.longitude
        }
    }

    struct WeatherPin: Equatable {
        var id: String
        var coordinate: CLLocationCoordinate2D
        var symbol: String
        var text: String
        static func == (lhs: WeatherPin, rhs: WeatherPin) -> Bool {
            lhs.id == rhs.id && lhs.symbol == rhs.symbol && lhs.text == rhs.text
        }
    }
    var selectedRawPointId: Int64?
    /// The selected trip: one line per recorded segment, or per run of one speed band for a car trip.
    var highlight: [Line] = []
    /// Trips other than car trips are dashed, like the web.
    var highlightDashed = false
    var tripEnds: TripEnds?
    var dots: [Dot] = []
    var circle: Circle?
    /// Changing this id moves the camera to `focus`.
    var focusId = UUID()
    var focus: [CLLocationCoordinate2D] = []
    /// Zoom at least this close to a single-place `focus`, even when it is in view (a selected stay, like the web).
    var focusCloseUp: Double?
    /// Frame `focus` again when the bottom panel changes height (the Timeline's day stays in view); off where the user
    /// explores the map (Places, Friends) and a panel change must not undo their zoom.
    var refitWhenPanelMoves = true

    static func == (lhs: MapContent, rhs: MapContent) -> Bool {
        lhs.focusId == rhs.focusId && lhs.path == rhs.path && lhs.comparison == rhs.comparison
            && lhs.manualRoutes == rhs.manualRoutes
            && lhs.lineStyle == rhs.lineStyle
            && lhs.pathFaded == rhs.pathFaded && lhs.stays == rhs.stays && lhs.highlight == rhs.highlight
            && lhs.highlightDashed == rhs.highlightDashed && lhs.tripEnds == rhs.tripEnds
            && lhs.dots == rhs.dots && lhs.circle == rhs.circle && lhs.favorites == rhs.favorites
            && lhs.geofences == rhs.geofences
            && lhs.rawPoints == rhs.rawPoints && lhs.selectedRawPointId == rhs.selectedRawPointId
            && lhs.photos == rhs.photos && lhs.notes == rhs.notes && lhs.people == rhs.people
            && lhs.placeDots == rhs.placeDots && lhs.selectedPlaceDot == rhs.selectedPlaceDot
            && lhs.droppedPin?.latitude == rhs.droppedPin?.latitude && lhs.droppedPin?.longitude == rhs.droppedPin?.longitude
            && lhs.heat == rhs.heat && lhs.weather == rhs.weather && lhs.buildings3D == rhs.buildings3D
            && lhs.heatGradient == rhs.heatGradient
    }

    /// One marker per place, in day order (`StayGrouping`): stays of the same favorite or geocoded place; stays
    /// without a known place join a marker within `meters` that has no known place either.
    static func markers(_ stays: [StayInput], selectedIds: Set<String>, within meters: Double = 25) -> [StayMarker] {
        let groups = StayGrouping.groups(
            stays.map {
                StayGrouping.Stay(placeKey: $0.placeKey, latitude: $0.coordinate.latitude, longitude: $0.coordinate.longitude)
            }, within: meters)
        return groups.map { group in
            let members = group.map { stays[$0] }
            let first = members[0]
            var itemIds: [String] = []
            for stay in members where !itemIds.contains(stay.itemId) { itemIds.append(stay.itemId) }
            // Visits on different days: no single day color fits.
            let color = members.allSatisfy { $0.color == first.color } ? first.color : nil
            return StayMarker(
                ids: members.map(\.id), itemIds: itemIds, number: first.number, placeKey: first.placeKey,
                coordinate: first.coordinate, selected: members.contains { selectedIds.contains($0.id) },
                color: color)
        }
    }
}

extension MapContent.HeatPoint {
    /// The heatmap layer of the server's points (`HeatmapPoint.weights`).
    static func layer(_ points: [HeatmapPoint]) -> [MapContent.HeatPoint] {
        zip(points, HeatmapPoint.weights(points)).map { point, weight in
            MapContent.HeatPoint(coordinate: CLLocationCoordinate2D(latitude: point.lat, longitude: point.lng), weight: weight)
        }
    }
}
