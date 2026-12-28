import CoreLocation
import MapLibre
import SwiftUI
import TrackerCore

/// A shape editor's overlay over the map (favorite areas, geofence rectangles): converts between the overlay's
/// points and coordinates (the map converts from window points; the overlay knows where it sits in the window),
/// starts a new shape as a square in the free space (`EditorFrame`), and frames an existing one.
@MainActor
struct MapEditorGeometry {
    let proxy: MapProxy
    /// The overlay's place in the window.
    let origin: CGPoint
    let frame: EditorFrame

    /// Only `proxy` and `origin` matter for converting points; the rest frames shapes.
    init(proxy: MapProxy, origin: CGPoint, size: CGSize = .zero, topSpace: CGFloat = 0, bottomSpace: CGFloat = 0) {
        self.proxy = proxy
        self.origin = origin
        frame = EditorFrame(width: size.width, height: size.height, topSpace: topSpace, bottomSpace: bottomSpace)
    }

    var middle: CGPoint { CGPoint(x: frame.middle.x, y: frame.middle.y) }

    func screen(_ coordinate: CLLocationCoordinate2D) -> CGPoint {
        guard let map = proxy.map else { return .zero }
        let point = map.convert(coordinate, toPointTo: nil)
        return CGPoint(x: point.x - origin.x, y: point.y - origin.y)
    }

    func coordinate(_ point: CGPoint) -> CLLocationCoordinate2D? {
        guard let map = proxy.map else { return nil }
        let coordinate = map.convert(CGPoint(x: point.x + origin.x, y: point.y + origin.y), toCoordinateFrom: nil)
        return CLLocationCoordinate2DIsValid(coordinate) ? coordinate : nil
    }

    /// A new square's corners on the map, clockwise from the top left; empty when the map can't place them.
    func startSquare() -> [CLLocationCoordinate2D] {
        let corners = frame.startSquare.compactMap { coordinate(CGPoint(x: $0.x, y: $0.y)) }
        return corners.count == 4 ? corners : []
    }

    /// Shows existing corners between the hint and the controls; a small shape isn't worth zooming in past street level.
    func frame(_ corners: [CLLocationCoordinate2D], on map: MLNMapView) {
        guard !corners.isEmpty else { return }
        let padding = frame.fitPadding
        var coordinates = corners
        coordinates.withUnsafeMutableBufferPointer { buffer in
            map.setVisibleCoordinates(
                buffer.baseAddress!, count: UInt(buffer.count),
                edgePadding: UIEdgeInsets(
                    top: padding.top, left: padding.left,
                    bottom: padding.bottom, right: padding.right),
                animated: false)
        }
        if map.zoomLevel > EditorFrame.maximumZoom { map.setZoomLevel(EditorFrame.maximumZoom, animated: false) }
    }

    /// Puts `target` in the middle of the free space at `zoom`.
    func center(_ target: CLLocationCoordinate2D, zoom: Double, on map: MLNMapView) {
        proxy.place(target, at: map.convert(CGPoint(x: middle.x + origin.x, y: middle.y + origin.y), from: nil), zoom: zoom)
    }
}

/// The bottom of a shape editor: its tools (Undo, Reset, …), then Cancel and the button that uses the shape.
struct MapEditorControls<Tools: View, Header: View>: View {
    let useTitle: String
    let canUse: Bool
    var onCancel: () -> Void
    var onUse: () -> Void
    @ViewBuilder var header: Header
    @ViewBuilder var tools: Tools

    var body: some View {
        VStack(spacing: 10) {
            header
            HStack(spacing: 8) { tools }
            HStack(spacing: 12) {
                Button(role: .cancel, action: onCancel) { Text("Cancel").frame(maxWidth: .infinity) }
                    .buttonStyle(.bordered)
                Button(action: onUse) { Text(useTitle).bold().frame(maxWidth: .infinity) }
                    .buttonStyle(.borderedProminent)
                    .disabled(!canUse)
            }
            .controlSize(.large)
        }
        .padding(12)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 24, style: .continuous))
    }
}

extension MapEditorControls where Header == EmptyView {
    init(
        useTitle: String, canUse: Bool, onCancel: @escaping () -> Void, onUse: @escaping () -> Void,
        @ViewBuilder tools: () -> Tools
    ) {
        self.init(useTitle: useTitle, canUse: canUse, onCancel: onCancel, onUse: onUse, header: { EmptyView() }, tools: tools)
    }
}

/// The hint at the top of a shape editor; red when the shape can't be used yet.
struct MapEditorHint: View {
    let text: String
    var isProblem = false

    var body: some View {
        Text(text)
            .font(.subheadline.weight(.medium))
            .foregroundStyle(isProblem ? Color.red : Color(.label))
            .multilineTextAlignment(.center)
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            .background(.regularMaterial, in: Capsule())
            .padding(.top, 12)
            .allowsHitTesting(false)
    }
}
