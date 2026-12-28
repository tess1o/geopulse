import MapLibre
import SwiftUI
import TrackerCore

/// Lets the screen ask the map about what is on screen (the area picker's frame).
final class MapProxy {
    weak var map: MLNMapView?
    weak var coordinator: GeoPulseMapView.Coordinator?
    /// Called on every frame the camera moves (pans, zooms, animations), for views drawn over the map.
    var onCameraChange: (() -> Void)?

    /// The map's style has loaded (it draws more than a blank background).
    var isStyleLoaded: Bool { coordinator?.styleLoaded == true }

    /// The tilt before a replay with 3D buildings tilted the map.
    private var pitchBeforeReplay: CGFloat?

    /// Keeps a point in the middle of the visible map (the replay following its dot). With 3D buildings on,
    /// the first call tilts the map and zooms in to street level so they show, like the web's replay.
    func follow(_ coordinate: CLLocationCoordinate2D) {
        guard let map else { return }
        if pitchBeforeReplay == nil, coordinator?.content.buildings3D == true {
            pitchBeforeReplay = map.camera.pitch
            map.setCenter(coordinate, zoomLevel: max(map.zoomLevel, 16), animated: false)
            let camera = map.camera
            camera.pitch = 50
            map.setCamera(camera, animated: false)
        }
        map.setCenter(coordinate, animated: false)
    }

    /// The replay ended: the tilt it added goes.
    func endReplay() {
        guard let pitch = pitchBeforeReplay, let map else { return }
        pitchBeforeReplay = nil
        let camera = map.camera
        camera.pitch = pitch
        map.setCamera(camera, animated: true)
    }

    /// Moves the trip replay dot; nil hides it. Called many times a second, so it bypasses SwiftUI.
    func setReplay(_ coordinate: CLLocationCoordinate2D?) {
        guard let map else { return }
        coordinator?.setReplay(coordinate, on: map)
    }

    /// The route being drawn (many times a second), bypassing SwiftUI.
    func setLiveLines(_ lines: [MapContent.Line]) {
        guard let map else { return }
        coordinator?.setLiveLines(lines, on: map)
    }

    /// Puts a place at a point on screen (the area editor starts with the dropped pin in its middle).
    func place(_ coordinate: CLLocationCoordinate2D, at target: CGPoint, zoom: Double) {
        guard let map else { return }
        // North up: the frame then maps to a rectangle of latitudes and longitudes, not a rotated one.
        map.setDirection(0, animated: false)
        map.setCenter(coordinate, zoomLevel: zoom, animated: false)
        let now = map.convert(coordinate, toPointTo: map)
        // Where the map draws its center: the middle of the part the panel leaves (content inset), not of the view.
        let middle = map.convert(map.centerCoordinate, toPointTo: map)
        let shifted = CGPoint(x: middle.x + now.x - target.x, y: middle.y + now.y - target.y)
        map.setCenter(map.convert(shifted, toCoordinateFrom: map), animated: false)
    }
}

extension UIColor {
    /// "#rrggbb".
    convenience init(hex: String) {
        let value = Int(hex.dropFirst(), radix: 16) ?? 0
        self.init(
            red: CGFloat((value >> 16) & 0xff) / 255, green: CGFloat((value >> 8) & 0xff) / 255,
            blue: CGFloat(value & 0xff) / 255, alpha: 1)
    }
}
