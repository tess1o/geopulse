import CoreLocation
import SwiftUI
import TrackerCore

// Drawing a favorite area over the map. The shape starts as a rectangle (or the area being redrawn) and is shaped by
// hand, like a shape in Keynote: drag a corner, pull a "+" between two corners out into a new corner, drag the middle
// to move it all, or trace the outline with a finger. The map still pans and zooms under it; the handles follow.

/// Re-renders the editor (and only it) when the map's camera moves.
@MainActor
final class MapCameraTicker: ObservableObject {
    @Published var tick = 0
}

struct AreaEditorOverlay: View {
    let proxy: MapProxy
    /// The corners of the area being redrawn; empty starts a rectangle in the middle of the map.
    var initial: [FavoritePlace.Coordinate] = []
    /// Where a new area starts (a dropped pin): the map moves there.
    var around: CLLocationCoordinate2D?
    /// The main button: "Next" for a new area, "Use Shape" for a redrawn one.
    let title: String
    var onUse: (AreaShape) -> Void
    var onCancel: () -> Void

    @StateObject private var camera = MapCameraTicker()
    @State private var corners: [CLLocationCoordinate2D] = []
    @State private var history: [[CLLocationCoordinate2D]] = []
    @State private var selected: Int?
    @State private var tracing = false
    @State private var trace: [CGPoint] = []
    @State private var traceTooSmall = false
    @State private var drag: Drag?
    @State private var started = false

    private struct Drag {
        enum Kind: Equatable {
            case corner(Int)
            case edge(Int)
            case whole
        }
        var kind: Kind
        /// The corners on screen when the finger went down.
        var start: [CGPoint]
        var moved = false
    }

    private static let space = "areaEditor"
    private static let color = Color(GeoPulseMapView.Coordinator.favoriteColor)
    /// Room for the hint at the top and the controls at the bottom: shapes start and fit between them.
    private static let topSpace: CGFloat = 70
    private static let bottomSpace: CGFloat = 200
    private static let maxCorners = 500

    var body: some View {
        GeometryReader { geometry in
            let origin = geometry.frame(in: .global).origin
            // Read so the handles move with the map.
            let _ = camera.tick
            let points = corners.map { screen($0, origin: origin) }
            let problem = corners.count >= 3 ? shape.problem : nil
            ZStack {
                outline(points, problem: problem)
                if tracing {
                    traceSurface(origin: origin)
                } else {
                    handles(points, origin: origin)
                }
                VStack {
                    hint(problem: problem)
                    Spacer()
                    controls(size: geometry.size, origin: origin, problem: problem)
                        .padding(.bottom, max(16, geometry.size.height * 0.04))
                }
                .padding(.horizontal)
            }
            .coordinateSpace(name: Self.space)
            .onAppear { start(size: geometry.size, origin: origin) }
            .onDisappear { proxy.onCameraChange = nil }
        }
    }

    private var shape: AreaShape {
        AreaShape(corners: corners.map { FavoritePlace.Coordinate(latitude: $0.latitude, longitude: $0.longitude) })
    }

    // MARK: Drawing

    private func outline(_ points: [CGPoint], problem: String?) -> some View {
        ZStack {
            if points.count >= 3 {
                let polygon = Path { path in
                    path.addLines(points)
                    path.closeSubpath()
                }
                polygon.fill((problem == nil ? Self.color : .red).opacity(tracing ? 0.08 : 0.2))
                polygon.stroke(
                    (problem == nil ? Self.color : .red).opacity(tracing ? 0.4 : 1),
                    style: StrokeStyle(lineWidth: 3, lineJoin: .round))
            }
            if trace.count >= 2 {
                Path { $0.addLines(trace) }
                    .stroke(Self.color, style: StrokeStyle(lineWidth: 4, lineCap: .round, lineJoin: .round))
                    .shadow(color: .black.opacity(0.3), radius: 1)
            }
        }
        .allowsHitTesting(false)
    }

    @ViewBuilder
    private func handles(_ points: [CGPoint], origin: CGPoint) -> some View {
        let middles = AreaDrawing.midpoints(points.map { AreaDrawing.Point(x: $0.x, y: $0.y) })
        if corners.count < Self.maxCorners {
            ForEach(middles.indices, id: \.self) { index in
                let a = points[index]
                let b = points[(index + 1) % points.count]
                // A "+" on an edge too short to grab would only cover its corners.
                if hypot(a.x - b.x, a.y - b.y) >= 56 {
                    EdgeHandle()
                        .gesture(dragGesture(.edge(index), origin: origin))
                        .position(x: middles[index].x, y: middles[index].y)
                        .accessibilityLabel("Add a corner between corners \(index + 1) and \((index + 1) % points.count + 1)")
                        .accessibilityAddTraits(.isButton)
                        .accessibilityAction { insertCorner(after: index, origin: origin) }
                }
            }
        }
        ForEach(points.indices, id: \.self) { index in
            CornerHandle(selected: selected == index)
                .gesture(dragGesture(.corner(index), origin: origin))
                .position(points[index])
                .accessibilityLabel("Corner \(index + 1)")
                .accessibilityValue(selected == index ? "Selected" : "")
                .accessibilityAddTraits(.isButton)
                .accessibilityAction { selected = selected == index ? nil : index }
        }
        if points.count >= 3, let middle = moveHandlePosition(points) {
            MoveHandle()
                .gesture(dragGesture(.whole, origin: origin))
                .position(middle)
                .accessibilityLabel("Move the whole area")
        }
    }

    /// The middle of the shape, when it is big enough on screen for a handle there not to crowd the corners.
    private func moveHandlePosition(_ points: [CGPoint]) -> CGPoint? {
        let xs = points.map(\.x)
        let ys = points.map(\.y)
        guard let minX = xs.min(), let maxX = xs.max(), let minY = ys.min(), let maxY = ys.max(),
            maxX - minX >= 110, maxY - minY >= 110
        else { return nil }
        let middle = CGPoint(x: xs.reduce(0, +) / CGFloat(xs.count), y: ys.reduce(0, +) / CGFloat(ys.count))
        // Not on top of a corner or an edge's "+".
        let crowded = points.contains { hypot($0.x - middle.x, $0.y - middle.y) < 50 }
        return crowded ? nil : middle
    }

    private func dragGesture(_ kind: Drag.Kind, origin: CGPoint) -> some Gesture {
        DragGesture(minimumDistance: 0, coordinateSpace: .named(Self.space))
            .onChanged { value in
                var current = drag ?? Drag(kind: kind, start: corners.map { screen($0, origin: origin) })
                let moved = value.translation
                if !current.moved {
                    // Below a few points it is still a tap.
                    guard hypot(moved.width, moved.height) > 4 else {
                        drag = current
                        return
                    }
                    current.moved = true
                    history.append(corners)
                    switch current.kind {
                    case let .edge(index):
                        // Pulling a "+" out makes a corner there.
                        let a = current.start[index]
                        let b = current.start[(index + 1) % current.start.count]
                        let middle = CGPoint(x: (a.x + b.x) / 2, y: (a.y + b.y) / 2)
                        current.start.insert(middle, at: index + 1)
                        corners.insert(coordinate(middle, origin: origin) ?? corners[index], at: index + 1)
                        current.kind = .corner(index + 1)
                        selected = index + 1
                        UISelectionFeedbackGenerator().selectionChanged()
                    case let .corner(index):
                        selected = index
                    case .whole:
                        selected = nil
                    }
                }
                drag = current
                switch current.kind {
                case let .corner(index):
                    guard current.start.indices.contains(index), corners.indices.contains(index) else { return }
                    let start = current.start[index]
                    if let position = coordinate(CGPoint(x: start.x + moved.width, y: start.y + moved.height), origin: origin) {
                        corners[index] = position
                    }
                case .whole:
                    let shifted = current.start.compactMap {
                        coordinate(CGPoint(x: $0.x + moved.width, y: $0.y + moved.height), origin: origin)
                    }
                    if shifted.count == corners.count { corners = shifted }
                case .edge:
                    break
                }
            }
            .onEnded { _ in
                defer { drag = nil }
                guard let current = drag, !current.moved else { return }
                // A tap: a corner is selected (for Remove), a "+" adds its corner.
                switch current.kind {
                case let .corner(index): selected = selected == index ? nil : index
                case let .edge(index): insertCorner(after: index, origin: origin)
                case .whole: selected = nil
                }
            }
    }

    private func traceSurface(origin: CGPoint) -> some View {
        // Takes every touch, so the map stays still while the finger draws.
        Color.clear
            .contentShape(Rectangle())
            .gesture(
                DragGesture(minimumDistance: 0, coordinateSpace: .named(Self.space))
                    .onChanged { value in
                        if trace.last.map({ hypot($0.x - value.location.x, $0.y - value.location.y) >= 2 }) ?? true {
                            trace.append(value.location)
                        }
                    }
                    .onEnded { _ in finishTrace(origin: origin) }
            )
            .accessibilityHidden(true)
    }

    // MARK: Hint and controls

    private func hint(problem: String?) -> some View {
        let text: String
        if tracing {
            text =
                traceTooSmall
                ? "That was too small for an area. Draw around the whole place."
                : "Draw around the area with one finger."
        } else if let problem {
            text = problem
        } else if selected != nil {
            text = "Drag the corner to move it, or tap Remove."
        } else {
            text = "Drag the corners to fit the area. Drag a + to add a corner."
        }
        return MapEditorHint(text: text, isProblem: problem != nil && !tracing)
    }

    private func controls(size: CGSize, origin: CGPoint, problem: String?) -> some View {
        MapEditorControls(
            useTitle: title, canUse: corners.count >= 3 && problem == nil && !tracing,
            onCancel: onCancel, onUse: { onUse(shape) }
        ) {
            ActionButton(title: "Undo", icon: "arrow.uturn.backward", action: undo)
                .disabled(history.isEmpty || tracing)
            ActionButton(title: tracing ? "Stop" : "Draw", icon: tracing ? "xmark" : "hand.draw") {
                tracing.toggle()
                trace = []
                traceTooSmall = false
                selected = nil
            }
            .tint(tracing ? Self.color : nil)
            ActionButton(title: "Remove", icon: "minus.circle") { removeSelected() }
                .disabled(selected == nil || corners.count <= 3 || tracing)
                .accessibilityLabel("Remove corner")
            ActionButton(title: "Reset", icon: "rectangle.dashed") {
                history.append(corners)
                corners = geometry(size: size, origin: origin).startSquare()
                selected = nil
            }
            .disabled(tracing)
            .accessibilityLabel("Start again with a rectangle")
        }
    }

    // MARK: Changes

    private func undo() {
        guard let previous = history.popLast() else { return }
        corners = previous
        selected = nil
    }

    private func removeSelected() {
        guard let index = selected, corners.indices.contains(index), corners.count > 3 else { return }
        history.append(corners)
        corners.remove(at: index)
        selected = nil
    }

    private func insertCorner(after index: Int, origin: CGPoint) {
        guard corners.indices.contains(index), corners.count < Self.maxCorners else { return }
        let a = screen(corners[index], origin: origin)
        let b = screen(corners[(index + 1) % corners.count], origin: origin)
        guard let middle = coordinate(CGPoint(x: (a.x + b.x) / 2, y: (a.y + b.y) / 2), origin: origin) else { return }
        history.append(corners)
        corners.insert(middle, at: index + 1)
        selected = index + 1
        UISelectionFeedbackGenerator().selectionChanged()
    }

    private func finishTrace(origin: CGPoint) {
        let found = AreaDrawing.corners(fromTrace: trace.map { AreaDrawing.Point(x: $0.x, y: $0.y) })
        trace = []
        let traced = found.compactMap { coordinate(CGPoint(x: $0.x, y: $0.y), origin: origin) }
        guard traced.count >= 3, traced.count == found.count else {
            traceTooSmall = true
            return
        }
        history.append(corners)
        corners = traced
        selected = nil
        tracing = false
        traceTooSmall = false
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
    }

    // MARK: The map

    private func start(size: CGSize, origin: CGPoint) {
        proxy.onCameraChange = { [weak camera] in camera?.tick &+= 1 }
        guard !started, let map = proxy.map else { return }
        started = true
        let editor = geometry(size: size, origin: origin)
        if !initial.isEmpty {
            corners = initial.map { CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude) }
            editor.frame(corners, on: map)
            return
        }
        // Street level, so the first rectangle is about a building or a block, not a city.
        if let target = around ?? (map.zoomLevel < 15 ? editor.coordinate(editor.middle) : nil) {
            editor.center(target, zoom: around == nil ? 16 : max(map.zoomLevel, 17), on: map)
        }
        corners = editor.startSquare()
    }

    private func geometry(size: CGSize, origin: CGPoint) -> MapEditorGeometry {
        MapEditorGeometry(proxy: proxy, origin: origin, size: size, topSpace: Self.topSpace, bottomSpace: Self.bottomSpace)
    }

    private func screen(_ coordinate: CLLocationCoordinate2D, origin: CGPoint) -> CGPoint {
        MapEditorGeometry(proxy: proxy, origin: origin).screen(coordinate)
    }

    private func coordinate(_ point: CGPoint, origin: CGPoint) -> CLLocationCoordinate2D? {
        MapEditorGeometry(proxy: proxy, origin: origin).coordinate(point)
    }
}

// MARK: - Handles

/// A corner: a white disc with the area's color, filled when selected. 44 pt to grab.
private struct CornerHandle: View {
    let selected: Bool

    var body: some View {
        Circle()
            .fill(selected ? Color(GeoPulseMapView.Coordinator.favoriteColor) : .white)
            .overlay(Circle().stroke(selected ? .white : Color(GeoPulseMapView.Coordinator.favoriteColor), lineWidth: 3))
            .frame(width: selected ? 26 : 22, height: selected ? 26 : 22)
            .shadow(color: .black.opacity(0.35), radius: 2, y: 1)
            .frame(width: 44, height: 44)
            .contentShape(Circle())
            .animation(.easeOut(duration: 0.12), value: selected)
    }
}

/// Halfway along an edge: pull it out (or tap it) for a new corner.
private struct EdgeHandle: View {
    var body: some View {
        Image(systemName: "plus")
            .font(.system(size: 10, weight: .bold))
            .foregroundStyle(Color(GeoPulseMapView.Coordinator.favoriteColor))
            .frame(width: 18, height: 18)
            .background(Circle().fill(.white.opacity(0.9)))
            .overlay(Circle().stroke(Color(GeoPulseMapView.Coordinator.favoriteColor).opacity(0.6), lineWidth: 1.5))
            .shadow(color: .black.opacity(0.25), radius: 1.5, y: 1)
            .frame(width: 40, height: 40)
            .contentShape(Circle())
    }
}

/// The middle: drag it to move the whole area.
private struct MoveHandle: View {
    var body: some View {
        Image(systemName: "arrow.up.and.down.and.arrow.left.and.right")
            .font(.system(size: 13, weight: .semibold))
            .foregroundStyle(Color(GeoPulseMapView.Coordinator.favoriteColor))
            .frame(width: 32, height: 32)
            .background(.regularMaterial, in: Circle())
            .shadow(color: .black.opacity(0.25), radius: 2, y: 1)
            .frame(width: 44, height: 44)
            .contentShape(Circle())
    }
}
