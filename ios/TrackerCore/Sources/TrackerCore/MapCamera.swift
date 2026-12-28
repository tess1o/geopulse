import Foundation

/// What a map does when asked to show something (`GeoPulseMapView`'s camera): nothing, center on it, or fit it.
public enum CameraMove: Equatable, Sendable {
    case none
    case center(zoom: Double, animated: Bool)
    case fit
}

public enum MapCamera {
    /// Where the camera goes for the targets.
    /// - Parameters:
    ///   - count: how many coordinates to show; `span`: the largest distance in meters from the first to any other.
    ///   - selection: something was picked after the first framing (not "show all", not the first view).
    ///   - force: frame even when in view ("show all").
    ///   - inView: the targets' center is on screen above the panel.
    ///   - zoom: the map's zoom now.
    ///   - closeUp: zoom at least this far into a single place (a selected timeline stay); nil leaves a place that
    ///     is already in view alone (a favorite or a GPS point tapped on the map).
    public static func move(
        count: Int, span: Double, selection: Bool, force: Bool, inView: Bool, zoom: Double,
        closeUp: Double? = nil
    ) -> CameraMove {
        // Anything smaller than a block is centered at street zoom instead of fitted (fitting would zoom in to
        // single buildings).
        guard count == 1 || span < 150 else { return .fit }
        // A selected stay: like the web, always centered at least this close, even when already on screen.
        if let closeUp { return .center(zoom: max(zoom, closeUp), animated: selection || force) }
        if selection {
            // A tapped place: leave the camera alone when it is already in view above the panel; otherwise pan to
            // it, keeping the zoom (unless zoomed out to a whole region).
            if inView { return .none }
            return .center(zoom: zoom < 12 ? 14 : zoom, animated: true)
        }
        // A day at a single place: a neighbourhood view of it.
        return .center(zoom: force ? max(zoom, 15) : (span < 30 ? 14 : 16), animated: force)
    }
}

/// Distances and centres on the globe, without Core Location (the package runs on the Mac and in CI as it is).
public enum Geo {
    public typealias Coordinate = (latitude: Double, longitude: Double)

    /// Great-circle distance in metres.
    public static func distance(_ latitudeA: Double, _ longitudeA: Double, _ latitudeB: Double, _ longitudeB: Double) -> Double {
        SpeedBand.haversine(
            PathPoint(latitude: latitudeA, longitude: longitudeA, timestamp: .distantPast),
            PathPoint(latitude: latitudeB, longitude: longitudeB, timestamp: .distantPast))
    }

    /// The middle of the coordinates' bounding box, the short way round: points on both sides of the antimeridian
    /// (179.9° and −179.9°) are centred at ±180°, not at 0° on the other side of the world.
    public static func center(_ coordinates: [Coordinate]) -> Coordinate? {
        guard let first = coordinates.first else { return nil }
        let latitudes = coordinates.map(\.latitude)
        var longitudes = coordinates.map(\.longitude)
        guard let west = longitudes.min(), let east = longitudes.max() else { return first }
        if east - west > 180 {
            // Shorter across the antimeridian: count the western ones as east of it.
            longitudes = longitudes.map { $0 < 0 ? $0 + 360 : $0 }
        }
        var longitude = (longitudes.min()! + longitudes.max()!) / 2
        if longitude > 180 { longitude -= 360 }
        return ((latitudes.min()! + latitudes.max()!) / 2, longitude)
    }

    /// The largest distance in metres from the first coordinate to any other.
    public static func span(_ coordinates: [Coordinate]) -> Double {
        guard let first = coordinates.first else { return 0 }
        return coordinates.map { distance(first.latitude, first.longitude, $0.latitude, $0.longitude) }.max() ?? 0
    }
}

/// Stays that share one numbered marker on the map: the same favorite or known place (`placeKey`), or, without one,
/// within `meters` of a marker that has no known place either. Markers keep the order of their first stay.
public enum StayGrouping {
    public struct Stay: Equatable, Sendable {
        public var placeKey: String?
        public var latitude: Double
        public var longitude: Double

        public init(placeKey: String?, latitude: Double, longitude: Double) {
            self.placeKey = placeKey
            self.latitude = latitude
            self.longitude = longitude
        }
    }

    /// The indices of `stays` per marker.
    public static func groups(_ stays: [Stay], within meters: Double = 25) -> [[Int]] {
        var groups: [[Int]] = []
        for (index, stay) in stays.enumerated() {
            let match = groups.firstIndex { group in
                let first = stays[group[0]]
                if let key = stay.placeKey { return first.placeKey == key }
                return first.placeKey == nil
                    && Geo.distance(first.latitude, first.longitude, stay.latitude, stay.longitude) <= meters
            }
            if let match { groups[match].append(index) } else { groups.append([index]) }
        }
        return groups
    }
}

extension HeatmapPoint {
    /// Each point's weight on the heatmap: its time (or visits) against the most of any, eased so that short stays
    /// still show, and never quite nothing.
    public static func weights(_ points: [HeatmapPoint]) -> [Double] {
        let values = points.map { $0.durationSeconds ?? Double($0.visits ?? 1) }
        let most = max(values.max() ?? 1, 1)
        return values.map { max(0.05, pow(min(1, $0 / most), 0.6)) }
    }
}

/// Groups points that are closer than a distance on screen, in order: each point joins the first group
/// whose first point is within `distance`, or starts a new one. Used for photo pins at the current zoom.
public enum ScreenGrouping {
    public static func groups(_ points: [(x: Double, y: Double)], within distance: Double) -> [[Int]] {
        var groups: [(x: Double, y: Double, members: [Int])] = []
        for (index, point) in points.enumerated() {
            if let match = groups.firstIndex(where: { hypot($0.x - point.x, $0.y - point.y) <= distance }) {
                groups[match].members.append(index)
            } else {
                groups.append((point.x, point.y, [index]))
            }
        }
        return groups.map(\.members)
    }
}
