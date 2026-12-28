import MapLibre
import SwiftUI
import TrackerCore

struct GeoPulseMapView: UIViewRepresentable {
    let style: MapStyle
    let content: MapContent
    /// Which of the timeline's layers are on.
    var layers = MapLayers()
    /// Height covered by the bottom panel: the camera keeps the content above it.
    var bottomInset: CGFloat = 0
    /// Height of the floating controls at the top right: the compass goes below them.
    var topControlsHeight: CGFloat = 0
    /// Following the user's location; the map turns it off when the user pans.
    var locate: Binding<LocateMode> = .constant(.off)
    /// Changing this id frames `content.focus` (or everything) even when it is in view.
    var recenterId: UUID?
    /// A marker was tapped: the ids of its stays (more than one when several visits share the place).
    var onSelectStays: ([String]) -> Void = { _ in }
    var onSelectFavorite: (Int64) -> Void = { _ in }
    var onSelectRawPoint: (Int64) -> Void = { _ in }
    /// A tap inside a geofence rectangle (the smallest one there).
    var onSelectGeofence: (Int64) -> Void = { _ in }
    /// A photo pin was tapped: the photos it stands for.
    var onSelectPhotos: ([String]) -> Void = { _ in }
    /// A note pin was tapped: the notes it stands for.
    var onSelectNotes: ([String]) -> Void = { _ in }
    /// A long press on the map, or on a favorite.
    var onLongPress: (CLLocationCoordinate2D) -> Void = { _ in }
    var onLongPressFavorite: (Int64) -> Void = { _ in }
    /// A person's marker was tapped: their id.
    var onSelectPerson: (String) -> Void = { _ in }
    /// Show the phone's location (the blue dot) without following it.
    var showsUserLocation = false
    /// A place dot was tapped: its id.
    var onSelectPlaceDot: (String) -> Void = { _ in }
    /// The visible area after the map moved (south, west, north, east).
    var onVisibleBoundsChange: ((south: Double, west: Double, north: Double, east: Double)) -> Void = { _ in }
    /// Gives the screen the map, for turning a frame on screen into coordinates.
    var proxy: MapProxy?
    /// Label images are drawn for the appearance; reading it here re-renders them when it changes.
    @Environment(\.colorScheme) private var colorScheme

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeUIView(context: Context) -> MLNMapView {
        let map: MLNMapView
        switch style {
        case .url(let url): map = MLNMapView(frame: .zero, styleURL: url)
        case .json: map = MLNMapView(frame: .zero, styleURL: nil)
        }
        map.delegate = context.coordinator
        map.logoView.isHidden = true
        map.compassViewPosition = .topRight
        map.showsScale = true
        map.scaleBarPosition = .topLeft
        map.scaleBarMargins = CGPoint(x: 12, y: 12)
        map.scaleBar.alpha = 0
        map.automaticallyAdjustsContentInset = false
        let tap = UITapGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.tapped(_:)))
        // Let the map's own double-tap zoom win over a single tap.
        for double in (map.gestureRecognizers ?? []).compactMap({ $0 as? UITapGestureRecognizer })
        where double.numberOfTapsRequired == 2 {
            tap.require(toFail: double)
        }
        map.addGestureRecognizer(tap)
        let press = UILongPressGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.pressed(_:)))
        press.minimumPressDuration = 0.45
        map.addGestureRecognizer(press)
        context.coordinator.style = style
        context.coordinator.content = content
        context.coordinator.recenterId = recenterId
        // An inline style can finish loading before the delegate is set during initialization.
        if case .json(let json) = style { map.styleJSON = json }
        return map
    }

    func updateUIView(_ map: MLNMapView, context: Context) {
        let coordinator = context.coordinator
        coordinator.onSelectStays = onSelectStays
        coordinator.onSelectFavorite = onSelectFavorite
        coordinator.onSelectGeofence = onSelectGeofence
        coordinator.onSelectRawPoint = onSelectRawPoint
        coordinator.onSelectPhotos = onSelectPhotos
        coordinator.onSelectNotes = onSelectNotes
        coordinator.onLongPress = onLongPress
        coordinator.onLongPressFavorite = onLongPressFavorite
        coordinator.onSelectPerson = onSelectPerson
        coordinator.onSelectPlaceDot = onSelectPlaceDot
        coordinator.onVisibleBoundsChange = onVisibleBoundsChange
        if showsUserLocation, !map.showsUserLocation { map.showsUserLocation = true }
        proxy?.map = map
        proxy?.coordinator = coordinator
        coordinator.proxy = proxy
        coordinator.locate = locate
        coordinator.dark = colorScheme == .dark
        if coordinator.style != style {
            coordinator.style = style
            coordinator.styleLoaded = false
            switch style {
            case .url(let url): map.styleURL = url
            case .json(let json): map.styleJSON = json
            }
        }
        let compassMargins = CGPoint(x: 14, y: topControlsHeight + 22)
        if map.compassViewMargins != compassMargins { map.compassViewMargins = compassMargins }
        let insetChanged = map.contentInset.bottom != bottomInset
        if insetChanged {
            // The camera centers within the part of the map the panel leaves visible.
            map.setContentInset(
                UIEdgeInsets(top: 0, left: 0, bottom: bottomInset, right: 0), animated: false,
                completionHandler: nil)
        }
        let previousFocus = coordinator.content.focusId
        coordinator.content = content
        if coordinator.layers != layers {
            coordinator.layers = layers
            coordinator.applyVisibility(on: map)
        }
        coordinator.render(on: map)

        // Only a screen's own "show all" asks: no id, no request (a default id made on every update recentered each time).
        let recenter = recenterId != nil && coordinator.recenterId != recenterId
        coordinator.recenterId = recenterId
        let focusChanged = content.focusId != previousFocus || recenter
        // Showing something on the timeline beats following the user; a new request to follow beats an
        // unchanged focus. Only a change of the button's value is applied, so a mode the map turned off itself
        // (a pan) isn't turned back on by an update that still carries the old value.
        if focusChanged, coordinator.requestedLocate != .off || map.userTrackingMode != .none {
            coordinator.stopLocating(on: map)
        } else if locate.wrappedValue != coordinator.lastLocateBinding {
            coordinator.requestLocate(locate.wrappedValue, on: map)
        }
        coordinator.lastLocateBinding = locate.wrappedValue
        if focusChanged || !coordinator.didInitialFocus
            || (insetChanged && coordinator.requestedLocate == .off && content.refitWhenPanelMoves)
        {
            coordinator.moveCamera(on: map, force: recenter)
        }
    }

    final class Coordinator: NSObject, MLNMapViewDelegate {
        var style: MapStyle?
        var content = MapContent()
        var layers = MapLayers()
        var styleLoaded = false
        var didInitialFocus = false
        var recenterId: UUID?
        var locate: Binding<LocateMode> = .constant(.off)
        /// The last mode asked for, by the button or by the map itself.
        private(set) var requestedLocate = LocateMode.off
        /// The button's value at the last update.
        var lastLocateBinding = LocateMode.off
        var dark = false
        var onSelectPhotos: ([String]) -> Void = { _ in }
        var onSelectNotes: ([String]) -> Void = { _ in }
        var onLongPress: (CLLocationCoordinate2D) -> Void = { _ in }
        var onLongPressFavorite: (Int64) -> Void = { _ in }
        var onSelectStays: ([String]) -> Void = { _ in }
        var onSelectFavorite: (Int64) -> Void = { _ in }
        var onSelectGeofence: (Int64) -> Void = { _ in }
        var onSelectRawPoint: (Int64) -> Void = { _ in }
        var onSelectPerson: (String) -> Void = { _ in }
        var onSelectPlaceDot: (String) -> Void = { _ in }
        var onVisibleBoundsChange: ((south: Double, west: Double, north: Double, east: Double)) -> Void = { _ in }
        /// Tells overlays drawn over the map (the area editor's handles) that the camera moved.
        weak var proxy: MapProxy?
        private let dotSource = "geopulse-place-dots"
        private let dotLayer = "geopulse-place-dots"
        private let dotClusterLayer = "geopulse-place-dot-clusters"
        private let dotSelectedSource = "geopulse-place-dot-selected"
        private let dotSelectedLayer = "geopulse-place-dot-selected"
        private let personSource = "geopulse-people"
        private let personLayer = "geopulse-people"

        private let pathSource = "geopulse-path"
        private let highlightSource = "geopulse-highlight"
        private let staySource = "geopulse-stays"
        private let circleSource = "geopulse-circle"
        private let favoriteSource = "geopulse-favorites"
        private let areaSource = "geopulse-favorite-areas"
        private let geofenceSource = "geopulse-geofences"
        private let geofenceFillLayer = "geopulse-geofence-fill"
        private let geofenceLineLayer = "geopulse-geofence-line"
        private let geofencePausedLineLayer = "geopulse-geofence-paused-line"
        private let rawSource = "geopulse-raw-points"
        private let rawSelectedSource = "geopulse-raw-selected"
        private let photoSource = "geopulse-photos"
        private let noteSource = "geopulse-notes"
        private let pinSource = "geopulse-dropped-pin"
        private let heatSource = "geopulse-heat"
        private let heatLayer = "geopulse-heat"
        private let weatherSource = "geopulse-weather"
        private let weatherLayer = "geopulse-weather"
        private let buildingsLayer = "geopulse-buildings-3d"
        private let replaySource = "geopulse-replay"
        private let pinLayer = "geopulse-dropped-pin"
        private let noteLayer = "geopulse-note-pins"
        private let photoLayer = "geopulse-photo-pins"
        private let pathLayer = "geopulse-path-line"
        private let pathCasingLayer = "geopulse-path-casing"
        private let highlightLayer = "geopulse-highlight-line"
        private let highlightCasingLayer = "geopulse-highlight-casing"
        private let tripEndsSource = "geopulse-trip-ends"
        private let comparisonSource = "geopulse-comparison"
        private let comparisonLayer = "geopulse-comparison-line"
        private let manualSource = "geopulse-manual-routes"
        private let manualLayer = "geopulse-manual-routes"
        private let tripEndsLayer = "geopulse-trip-ends"
        private let stayLayer = "geopulse-stay-markers"
        private let favoriteIconLayer = "geopulse-favorite-icons"
        private let favoriteLabelLayer = "geopulse-favorite-labels"
        private let areaFillLayer = "geopulse-favorite-area-fill"
        private let areaLineLayer = "geopulse-favorite-area-line"
        private let rawLayer = "geopulse-raw-points"
        private let rawSelectedLayer = "geopulse-raw-selected"
        /// Favorites show their names from this zoom on; further out only the star.
        private let favoriteLabelZoom: Float = 15

        func mapView(_ mapView: MLNMapView, didFinishLoading style: MLNStyle) {
            styleLoaded = true
            // A new style starts with empty sources and no images.
            drawn = nil
            addLayers(to: style)
            applyVisibility(on: mapView)
            render(on: mapView)
            moveCamera(on: mapView, force: false)
        }

        func mapViewDidFinishRenderingFrame(_ mapView: MLNMapView, fullyRendered: Bool) {
            // The style can load before the view is large enough for its first camera fit.
            guard styleLoaded, !didInitialFocus, requestedLocate == .off else { return }
            moveCamera(on: mapView, force: false)
        }

        // The scale shows while the map moves and fades out after, like Maps.
        private var scaleFade: DispatchWorkItem?
        private var boundsReport: DispatchWorkItem?

        func mapView(_ mapView: MLNMapView, regionWillChangeAnimated animated: Bool) {
            scaleFade?.cancel()
            // Profile → Appearance → Scale Bar.
            guard Formatting.preferences.mapScale else {
                mapView.scaleBar.alpha = 0
                return
            }
            UIView.animate(withDuration: 0.15) { mapView.scaleBar.alpha = 1 }
        }

        func mapViewRegionIsChanging(_ mapView: MLNMapView) {
            proxy?.onCameraChange?()
        }

        func mapView(_ mapView: MLNMapView, regionDidChangeAnimated animated: Bool) {
            proxy?.onCameraChange?()
            // Photos are grouped by distance on screen, which changes with the zoom.
            if !content.photos.isEmpty, abs((photoGroupZoom ?? -1) - mapView.zoomLevel) > 0.2 {
                renderPhotos(on: mapView)
            }
            if !content.notes.isEmpty, abs((noteGroupZoom ?? -1) - mapView.zoomLevel) > 0.2 {
                renderNotes(on: mapView)
            }
            // Clusters too, but only while one could form or come apart.
            if !content.stays.isEmpty, let zoom = stayGroupZoom {
                let crossed = (zoom < Self.clusterMaxZoom) != (mapView.zoomLevel < Self.clusterMaxZoom)
                if crossed || (abs(zoom - mapView.zoomLevel) > 0.2 && min(zoom, mapView.zoomLevel) < Self.clusterMaxZoom) {
                    renderStays(on: mapView)
                }
            }
            // Once the map has stopped for a moment, and never from inside a view update.
            boundsReport?.cancel()
            let report = DispatchWorkItem { [weak mapView, weak self] in
                guard let mapView, let self else { return }
                let bounds = mapView.visibleCoordinateBounds
                self.onVisibleBoundsChange((bounds.sw.latitude, bounds.sw.longitude, bounds.ne.latitude, bounds.ne.longitude))
            }
            boundsReport = report
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.3, execute: report)
            scaleFade?.cancel()
            let fade = DispatchWorkItem { [weak mapView] in
                UIView.animate(withDuration: 0.4) { mapView?.scaleBar.alpha = 0 }
            }
            scaleFade = fade
            DispatchQueue.main.asyncAfter(deadline: .now() + 1.5, execute: fade)
        }

        func mapView(_ mapView: MLNMapView, didChange mode: MLNUserTrackingMode, animated: Bool) {
            let new = Self.locateMode(mode)
            requestedLocate = new
            publish(new, from: mapView)
        }

        private static func locateMode(_ mode: MLNUserTrackingMode) -> LocateMode {
            switch mode {
            case .follow: return .follow
            case .followWithHeading, .followWithCourse: return .heading
            default: return .off
            }
        }

        /// Tells the button, after the SwiftUI update (the map also reports from inside our own calls), and
        /// only if the map is still in that mode by then.
        private func publish(_ mode: LocateMode, from map: MLNMapView) {
            guard locate.wrappedValue != mode else { return }
            DispatchQueue.main.async { [weak map, locate] in
                guard let map, Self.locateMode(map.userTrackingMode) == mode, locate.wrappedValue != mode else { return }
                locate.wrappedValue = mode
            }
        }

        func requestLocate(_ mode: LocateMode, on map: MLNMapView) {
            requestedLocate = mode
            switch mode {
            case .off:
                if map.userTrackingMode != .none { map.setUserTrackingMode(.none, animated: false, completionHandler: nil) }
            case .follow:
                // The blue dot stays once the user asked for it; MapLibre only reads locations while on screen.
                map.showsUserLocation = true
                map.setUserTrackingMode(.follow, animated: true, completionHandler: nil)
            case .heading:
                map.showsUserLocation = true
                map.setUserTrackingMode(.followWithHeading, animated: true, completionHandler: nil)
            }
        }

        func stopLocating(on map: MLNMapView) {
            requestLocate(.off, on: map)
            publish(.off, from: map)
        }

        private func addLayers(to style: MLNStyle) {
            let sources = [
                heatSource, comparisonSource, manualSource, pathSource, weatherSource, replaySource, highlightSource, tripEndsSource,
                circleSource, geofenceSource, areaSource, rawSource,
                rawSelectedSource, favoriteSource, noteSource, photoSource, staySource, pinSource, personSource
            ]
            for id in sources { style.addSource(MLNShapeSource(identifier: id, shape: nil, options: nil)) }
            func source(_ id: String) -> MLNSource { style.source(withIdentifier: id)! }

            let geofenceFill = MLNFillStyleLayer(identifier: geofenceFillLayer, source: source(geofenceSource))
            geofenceFill.fillColor = NSExpression(format: "TERNARY(active == YES, %@, %@)", Self.geofenceColor, Self.geofencePausedColor)
            geofenceFill.fillOpacity = NSExpression(format: "TERNARY(selected == YES, 0.28, 0.16)")
            style.addLayer(geofenceFill)
            let geofenceLine = MLNLineStyleLayer(identifier: geofenceLineLayer, source: source(geofenceSource))
            geofenceLine.predicate = NSPredicate(format: "active == YES")
            geofenceLine.lineColor = NSExpression(forConstantValue: Self.geofenceColor)
            geofenceLine.lineWidth = NSExpression(format: "TERNARY(selected == YES, 4, 2)")
            style.addLayer(geofenceLine)
            // Paused rules are dashed, so their state doesn't depend on color alone.
            let pausedLine = MLNLineStyleLayer(identifier: geofencePausedLineLayer, source: source(geofenceSource))
            pausedLine.predicate = NSPredicate(format: "active != YES")
            pausedLine.lineColor = NSExpression(forConstantValue: Self.geofencePausedColor)
            pausedLine.lineWidth = NSExpression(format: "TERNARY(selected == YES, 4, 2)")
            pausedLine.lineDashPattern = NSExpression(forConstantValue: [3, 2])
            style.addLayer(pausedLine)

            let favoriteColor = Self.favoriteColor
            let areaFill = MLNFillStyleLayer(identifier: areaFillLayer, source: source(areaSource))
            areaFill.fillColor = NSExpression(forConstantValue: favoriteColor)
            areaFill.fillOpacity = NSExpression(forConstantValue: 0.18)
            style.addLayer(areaFill)
            let areaLine = MLNLineStyleLayer(identifier: areaLineLayer, source: source(areaSource))
            areaLine.lineColor = NSExpression(forConstantValue: favoriteColor)
            areaLine.lineWidth = NSExpression(forConstantValue: 2)
            areaLine.lineOpacity = NSExpression(forConstantValue: 0.85)
            style.addLayer(areaLine)

            let circleFill = MLNFillStyleLayer(identifier: "geopulse-circle-fill", source: source(circleSource))
            circleFill.fillColor = NSExpression(forConstantValue: UIColor.systemBlue)
            circleFill.fillOpacity = NSExpression(forConstantValue: 0.12)
            style.addLayer(circleFill)
            let circleLine = MLNLineStyleLayer(identifier: "geopulse-circle-line", source: source(circleSource))
            circleLine.lineColor = NSExpression(forConstantValue: UIColor.systemBlue)
            circleLine.lineWidth = NSExpression(forConstantValue: 2)
            circleLine.lineDashPattern = NSExpression(forConstantValue: [3, 2])
            style.addLayer(circleLine)

            // Lines carry their colors ("color", and "outline" for the halo); widths, opacity and dashes are set
            // in applyLineStyle.
            func line(_ id: String, _ sourceId: String, colorKey: String) -> MLNLineStyleLayer {
                let layer = MLNLineStyleLayer(identifier: id, source: source(sourceId))
                layer.lineColor = NSExpression(format: "CAST(\(colorKey), 'UIColor')")
                layer.lineJoin = NSExpression(forConstantValue: "round")
                layer.lineCap = NSExpression(forConstantValue: "round")
                style.addLayer(layer)
                return layer
            }
            // The heatmap under everything else; colors are set in applyHeatGradient.
            let heat = MLNHeatmapStyleLayer(identifier: heatLayer, source: source(heatSource))
            heat.heatmapWeight = NSExpression(forKeyPath: "weight")
            heat.heatmapRadius = NSExpression(
                format: "mgl_interpolate:withCurveType:parameters:stops:($zoomLevel, 'linear', nil, %@)",
                [5: 16, 10: 30, 14: 48, 17: 64])
            // Stronger as one zooms in, like the web (one visit alone still shows around its pin).
            heat.heatmapIntensity = NSExpression(
                format: "mgl_interpolate:withCurveType:parameters:stops:($zoomLevel, 'linear', nil, %@)",
                [0: 1, 9: 1.6, 15: 3])
            heat.heatmapOpacity = NSExpression(forConstantValue: 0.8)
            style.addLayer(heat)

            // The GPS line under a road-snapped trip: thin, gray and dashed, so the route on roads reads first.
            let comparison = line(comparisonLayer, comparisonSource, colorKey: "color")
            comparison.lineWidth = NSExpression(forConstantValue: 2.5)
            comparison.lineDashPattern = NSExpression(forConstantValue: [1.5, 1.5])
            comparison.lineOpacity = NSExpression(forConstantValue: 0.9)
            _ = line(pathCasingLayer, pathSource, colorKey: "outline")
            let manual = line(manualLayer, manualSource, colorKey: "color")
            manual.lineWidth = NSExpression(forConstantValue: 4)
            manual.lineDashPattern = NSExpression(forConstantValue: [1.75, 1.5])
            _ = line(pathLayer, pathSource, colorKey: "color")
            _ = line(highlightCasingLayer, highlightSource, colorKey: "outline")
            _ = line(highlightLayer, highlightSource, colorKey: "color")

            // Raw points: small dark dots with a white ring, so they stay visible on the blue path.
            let raw = MLNCircleStyleLayer(identifier: rawLayer, source: source(rawSource))
            raw.circleRadius = NSExpression(
                format: "mgl_interpolate:withCurveType:parameters:stops:($zoomLevel, 'linear', nil, %@)",
                [10: 2, 15: 3.5, 18: 5])
            raw.circleColor = NSExpression(forConstantValue: UIColor(red: 0.11, green: 0.31, blue: 0.85, alpha: 1))
            raw.circleStrokeColor = NSExpression(forConstantValue: UIColor.white)
            raw.circleStrokeWidth = NSExpression(forConstantValue: 1)
            style.addLayer(raw)
            let rawSelected = MLNCircleStyleLayer(identifier: rawSelectedLayer, source: source(rawSelectedSource))
            rawSelected.circleRadius = NSExpression(forConstantValue: 7)
            rawSelected.circleColor = NSExpression(forConstantValue: UIColor.systemOrange)
            rawSelected.circleStrokeColor = NSExpression(forConstantValue: UIColor.white)
            rawSelected.circleStrokeWidth = NSExpression(forConstantValue: 2.5)
            style.addLayer(rawSelected)

            // Explanation points: one source and layer per kind keeps the styling simple.
            for kind in MapContent.Dot.Kind.allCases {
                let dots = MLNShapeSource(identifier: "geopulse-dots-\(kind.rawValue)", shape: nil, options: nil)
                style.addSource(dots)
                let layer = MLNCircleStyleLayer(identifier: "geopulse-dots-\(kind.rawValue)", source: dots)
                layer.circleRadius = NSExpression(forConstantValue: kind == .decision ? 6 : 4.5)
                layer.circleColor = NSExpression(forConstantValue: Self.dotColor(kind))
                layer.circleStrokeColor = NSExpression(forConstantValue: kind == .leftOut ? UIColor.systemOrange : UIColor.white)
                layer.circleStrokeWidth = NSExpression(forConstantValue: kind == .leftOut ? 2 : 1.5)
                style.addLayer(layer)
            }

            // Favorites: a star; zoomed in, a star with the name. Images, not text, so raster styles work too.
            let icons = MLNSymbolStyleLayer(identifier: favoriteIconLayer, source: source(favoriteSource))
            icons.iconImageName = NSExpression(forKeyPath: "icon")
            icons.iconAllowsOverlap = NSExpression(forConstantValue: true)
            icons.iconIgnoresPlacement = NSExpression(forConstantValue: true)
            icons.maximumZoomLevel = favoriteLabelZoom
            style.addLayer(icons)
            let labels = MLNSymbolStyleLayer(identifier: favoriteLabelLayer, source: source(favoriteSource))
            labels.iconImageName = NSExpression(forKeyPath: "label")
            labels.iconAllowsOverlap = NSExpression(forConstantValue: true)
            labels.iconIgnoresPlacement = NSExpression(forConstantValue: true)
            // The star sits on the place; the name runs to its right.
            labels.iconAnchor = NSExpression(forConstantValue: "left")
            labels.iconOffset = NSExpression(forConstantValue: NSValue(cgVector: CGVector(dx: -13, dy: 0)))
            labels.minimumZoomLevel = favoriteLabelZoom
            style.addLayer(labels)

            // Notes: violet like the web, so they never pass for a stay. Most notes are written at a stay, so the
            // pin stands just left of its place, next to the stay's marker rather than under it.
            let notePins = MLNSymbolStyleLayer(identifier: noteLayer, source: source(noteSource))
            notePins.iconImageName = NSExpression(forKeyPath: "icon")
            notePins.iconAnchor = NSExpression(forConstantValue: "right")
            notePins.iconOffset = NSExpression(forConstantValue: NSValue(cgVector: CGVector(dx: -6, dy: -4)))
            notePins.iconAllowsOverlap = NSExpression(forConstantValue: true)
            notePins.iconIgnoresPlacement = NSExpression(forConstantValue: true)
            style.addLayer(notePins)

            // Photo pins stand on the place, under the stay markers: a stay's number stays readable.
            let photoPins = MLNSymbolStyleLayer(identifier: photoLayer, source: source(photoSource))
            photoPins.iconImageName = NSExpression(forKeyPath: "icon")
            photoPins.iconAnchor = NSExpression(forConstantValue: "bottom")
            photoPins.iconAllowsOverlap = NSExpression(forConstantValue: true)
            photoPins.iconIgnoresPlacement = NSExpression(forConstantValue: true)
            style.addLayer(photoPins)

            // Numbered markers as images: no glyphs needed, so they work on raster styles too.
            let markers = MLNSymbolStyleLayer(identifier: stayLayer, source: source(staySource))
            markers.iconImageName = NSExpression(forKeyPath: "icon")
            markers.iconAllowsOverlap = NSExpression(forConstantValue: true)
            markers.iconIgnoresPlacement = NSExpression(forConstantValue: true)
            markers.symbolSortKey = NSExpression(forKeyPath: "order")
            style.addLayer(markers)

            // A dropped pin stands on its point, like the Maps pin.
            let dropped = MLNSymbolStyleLayer(identifier: pinLayer, source: source(pinSource))
            dropped.iconImageName = NSExpression(forConstantValue: "geopulse-dropped-pin")
            dropped.iconAnchor = NSExpression(forConstantValue: "bottom")
            dropped.iconAllowsOverlap = NSExpression(forConstantValue: true)
            dropped.iconIgnoresPlacement = NSExpression(forConstantValue: true)
            style.setImage(Self.droppedPinImage(), forName: "geopulse-dropped-pin")
            style.addLayer(dropped)

            // Weather above the stays, offset up-right so the stay's number stays readable.
            let weather = MLNSymbolStyleLayer(identifier: weatherLayer, source: source(weatherSource))
            weather.iconImageName = NSExpression(forKeyPath: "icon")
            weather.iconAnchor = NSExpression(forConstantValue: "bottom-left")
            weather.iconOffset = NSExpression(forConstantValue: NSValue(cgVector: CGVector(dx: 8, dy: -8)))
            // Chips that would cover one another give way; zooming in shows them all.
            weather.iconAllowsOverlap = NSExpression(forConstantValue: false)
            style.addLayer(weather)

            // Trip replay: a white-ringed dot that moves along the selected trip.
            let replay = MLNCircleStyleLayer(identifier: "geopulse-replay", source: source(replaySource))
            replay.circleRadius = NSExpression(forConstantValue: 8)
            replay.circleColor = NSExpression(forConstantValue: UIColor.systemBlue)
            replay.circleStrokeColor = NSExpression(forConstantValue: UIColor.white)
            replay.circleStrokeWidth = NSExpression(forConstantValue: 3)
            style.addLayer(replay)

            // Where the selected trip starts (green) and ends (red), above the stays like the web's endpoint
            // markers: a trip begins and ends at a stay, which would hide them.
            let ends = MLNCircleStyleLayer(identifier: tripEndsLayer, source: source(tripEndsSource))
            ends.circleRadius = NSExpression(forConstantValue: 6.5)
            ends.circleColor = NSExpression(format: "CAST(color, 'UIColor')")
            ends.circleStrokeColor = NSExpression(forConstantValue: UIColor.white)
            ends.circleStrokeWidth = NSExpression(forConstantValue: 2.5)
            style.addLayer(ends)

            // Analytics places, like the web's dots layer: orange dots, clusters sized by how many they hold (no
            // numbers: raster styles have no fonts), clustering up to zoom 12 within 28 px.
            let dots = MLNShapeSource(
                identifier: dotSource, shape: nil,
                options: [
                    .clustered: true, .clusterRadius: 28, .maximumZoomLevelForClustering: 12
                ])
            style.addSource(dots)
            let clusters = MLNCircleStyleLayer(identifier: dotClusterLayer, source: dots)
            clusters.predicate = NSPredicate(format: "cluster == YES")
            clusters.circleColor = NSExpression(forConstantValue: UIColor(hex: "#ff8a3d"))
            clusters.circleRadius = NSExpression(format: "mgl_step:from:stops:(point_count, 9, %@)", [10: 12, 50: 15, 200: 18])
            clusters.circleStrokeColor = NSExpression(forConstantValue: UIColor(hex: "#ffe5d0"))
            clusters.circleStrokeWidth = NSExpression(forConstantValue: 3)
            clusters.circleOpacity = NSExpression(forConstantValue: 0.95)
            style.addLayer(clusters)
            let single = MLNCircleStyleLayer(identifier: dotLayer, source: dots)
            single.predicate = NSPredicate(format: "cluster != YES")
            single.circleColor = NSExpression(forConstantValue: UIColor(hex: "#ff5e00"))
            single.circleRadius = NSExpression(forConstantValue: 6)
            single.circleStrokeColor = NSExpression(forConstantValue: UIColor(hex: "#ffe5d0"))
            single.circleStrokeWidth = NSExpression(forConstantValue: 2)
            style.addLayer(single)
            style.addSource(MLNShapeSource(identifier: dotSelectedSource, shape: nil, options: nil))
            let selected = MLNCircleStyleLayer(identifier: dotSelectedLayer, source: source(dotSelectedSource))
            selected.circleColor = NSExpression(forConstantValue: UIColor(hex: "#2563eb"))
            selected.circleRadius = NSExpression(forConstantValue: 10)
            selected.circleStrokeColor = NSExpression(forConstantValue: UIColor.white)
            selected.circleStrokeWidth = NSExpression(forConstantValue: 3)
            style.addLayer(selected)

            // People on top: the disc is the image's middle, so it sits on their position; the selected one first.
            let people = MLNSymbolStyleLayer(identifier: personLayer, source: source(personSource))
            people.iconImageName = NSExpression(forKeyPath: "icon")
            people.iconAllowsOverlap = NSExpression(forConstantValue: true)
            people.iconIgnoresPlacement = NSExpression(forConstantValue: true)
            people.symbolSortKey = NSExpression(forKeyPath: "order")
            style.addLayer(people)
        }

        func applyVisibility(on map: MLNMapView) {
            guard styleLoaded, let style = map.style else { return }
            let visibility: [(String, Bool)] = [
                (pathLayer, layers.path), (pathCasingLayer, layers.path && content.lineStyle.outline),
                (stayLayer, layers.stays),
                (favoriteIconLayer, layers.favorites), (favoriteLabelLayer, layers.favorites),
                (areaFillLayer, layers.favorites), (areaLineLayer, layers.favorites),
                (rawLayer, layers.rawPoints), (rawSelectedLayer, layers.rawPoints),
                (photoLayer, layers.photos), (noteLayer, layers.notes),
                (heatLayer, layers.heatmap != nil), (weatherLayer, layers.weather)
            ]
            for (id, visible) in visibility { style.layer(withIdentifier: id)?.isVisible = visible }
        }

        static func dotColor(_ kind: MapContent.Dot.Kind) -> UIColor {
            switch kind {
            case .context: return .systemGray
            case .used: return .systemBlue
            case .leftOut: return .white
            case .decision: return .systemPurple
            }
        }

        /// The web's geofence blue (#3b82f6) and paused gray (#94a3b8).
        static let geofenceColor = UIColor(red: 0.23, green: 0.51, blue: 0.96, alpha: 1)
        static let geofencePausedColor = UIColor(red: 0.58, green: 0.64, blue: 0.72, alpha: 1)

        /// The web's favorite red (#ff6b6b), a little deeper so white reads on it.
        static let favoriteColor = UIColor(red: 0.93, green: 0.33, blue: 0.36, alpha: 1)

        /// What each source last got, so an update only re-uploads the sources whose data changed (the GPS
        /// points layer alone can hold 10,000 dots).
        private var drawn: MapContent?
        private var drawnDark: Bool?

        func render(on map: MLNMapView) {
            guard styleLoaded, let style = map.style else { return }
            func setShape(_ id: String, _ shape: MLNShape?) {
                (style.source(withIdentifier: id) as? MLNShapeSource)?.shape = shape
            }
            let old = drawn
            let darkChanged = drawnDark != dark
            drawn = content
            drawnDark = dark

            if old?.path != content.path || old == nil {
                setShape(pathSource, MLNShapeCollectionFeature(shapes: content.path.compactMap(lineFeature)))
            }
            if old?.manualRoutes != content.manualRoutes || old == nil {
                setShape(manualSource, MLNShapeCollectionFeature(shapes: content.manualRoutes.compactMap(lineFeature)))
            }
            if old?.comparison != content.comparison || old == nil {
                setShape(comparisonSource, MLNShapeCollectionFeature(shapes: content.comparison.compactMap(lineFeature)))
            }
            if old?.highlight != content.highlight || old == nil {
                setShape(highlightSource, MLNShapeCollectionFeature(shapes: content.highlight.compactMap(lineFeature)))
            }
            if old?.tripEnds != content.tripEnds || old == nil {
                let ends =
                    content.tripEnds.map { ends -> [MLNPointFeature] in
                        let start = point(ends.start)
                        start.attributes = ["color": "#27ae60"]
                        let end = point(ends.end)
                        end.attributes = ["color": "#c0392b"]
                        return [start, end]
                    } ?? []
                setShape(tripEndsSource, MLNShapeCollectionFeature(shapes: ends))
            }
            if old?.lineStyle != content.lineStyle || old?.pathFaded != content.pathFaded
                || old?.highlightDashed != content.highlightDashed || old == nil
            {
                applyLineStyle(on: style)
            }
            if old?.circle != content.circle || old == nil {
                setShape(circleSource, content.circle.map(circlePolygon))
            }
            if old?.dots != content.dots || old == nil {
                for kind in MapContent.Dot.Kind.allCases {
                    setShape(
                        "geopulse-dots-\(kind.rawValue)",
                        MLNShapeCollectionFeature(shapes: content.dots.filter { $0.kind == kind }.map { point($0.coordinate) }))
                }
            }
            if old?.rawPoints != content.rawPoints || old == nil {
                let raw = content.rawPoints.map { rawPoint -> MLNPointFeature in
                    let feature = point(rawPoint.coordinate)
                    feature.attributes = ["id": rawPoint.id]
                    return feature
                }
                setShape(rawSource, MLNShapeCollectionFeature(shapes: raw))
            }
            if old?.selectedRawPointId != content.selectedRawPointId || old?.rawPoints != content.rawPoints || old == nil {
                setShape(
                    rawSelectedSource,
                    MLNShapeCollectionFeature(
                        shapes: content.rawPoints
                            .filter { $0.id == content.selectedRawPointId }.map { point($0.coordinate) }))
            }
            if old?.favorites != content.favorites || old == nil || darkChanged {
                renderFavorites(on: style)
            }
            if old?.geofences != content.geofences || old == nil {
                // Selected last, so it is drawn over the others.
                let shapes = content.geofences.sorted { !$0.selected && $1.selected }.map { fence -> MLNPolygonFeature in
                    let ring = [
                        CLLocationCoordinate2D(latitude: fence.north, longitude: fence.west),
                        CLLocationCoordinate2D(latitude: fence.north, longitude: fence.east),
                        CLLocationCoordinate2D(latitude: fence.south, longitude: fence.east),
                        CLLocationCoordinate2D(latitude: fence.south, longitude: fence.west),
                        CLLocationCoordinate2D(latitude: fence.north, longitude: fence.west)
                    ]
                    let polygon = ring.withUnsafeBufferPointer { MLNPolygonFeature(coordinates: $0.baseAddress!, count: UInt($0.count)) }
                    polygon.attributes = ["geofence": fence.id, "active": fence.active, "selected": fence.selected]
                    return polygon
                }
                setShape(geofenceSource, MLNShapeCollectionFeature(shapes: shapes))
            }
            if old?.stays != content.stays || old == nil {
                renderStays(on: map)
            }
            if old?.photos != content.photos || old == nil {
                renderPhotos(on: map)
            }
            if old?.notes != content.notes || old == nil {
                renderNotes(on: map)
            }
            if old?.people != content.people || old == nil || darkChanged {
                renderPeople(on: style)
            }
            if old?.placeDots != content.placeDots || old == nil {
                setShape(
                    dotSource,
                    MLNShapeCollectionFeature(
                        shapes: content.placeDots.map { dot -> MLNPointFeature in
                            let feature = point(dot.coordinate)
                            feature.attributes = ["dot": dot.id]
                            return feature
                        }))
            }
            if old?.selectedPlaceDot != content.selectedPlaceDot || old == nil {
                setShape(
                    dotSelectedSource,
                    MLNShapeCollectionFeature(
                        shapes: content.selectedPlaceDot.map { dot -> [MLNPointFeature] in
                            let feature = point(dot.coordinate)
                            feature.attributes = ["dot": dot.id]
                            return [feature]
                        } ?? []))
            }
            if old?.heat != content.heat || old == nil {
                let points = content.heat.map { heat -> MLNPointFeature in
                    let feature = point(heat.coordinate)
                    feature.attributes = ["weight": heat.weight]
                    return feature
                }
                setShape(heatSource, MLNShapeCollectionFeature(shapes: points))
            }
            if old?.heatGradient != content.heatGradient || old == nil { applyHeatGradient(on: style) }
            if old?.weather != content.weather || old == nil {
                let pins = content.weather.map { pin -> MLNPointFeature in
                    let name = "geopulse-weather-\(pin.symbol)-\(pin.text)-\(dark)"
                    if style.image(forName: name) == nil {
                        style.setImage(Self.weatherImage(symbol: pin.symbol, text: pin.text, dark: dark), forName: name)
                    }
                    let feature = point(pin.coordinate)
                    feature.attributes = ["icon": name]
                    return feature
                }
                setShape(weatherSource, MLNShapeCollectionFeature(shapes: pins))
            }
            if old?.buildings3D != content.buildings3D || old == nil { applyBuildings(on: map) }
            if old?.droppedPin?.latitude != content.droppedPin?.latitude
                || old?.droppedPin?.longitude != content.droppedPin?.longitude || old == nil
            {
                setShape(pinSource, MLNShapeCollectionFeature(shapes: content.droppedPin.map { [point($0)] } ?? []))
            }
        }

        private func lineFeature(_ line: MapContent.Line) -> MLNPolylineFeature? {
            guard line.coordinates.count > 1 else { return nil }
            let feature = polyline(line.coordinates)
            feature.attributes = ["color": line.color, "outline": MapAppearance.outlineColor(line.color)]
            return feature
        }

        /// Widths from the user's appearance; the path steps back (25 %, like the web) while a trip is selected;
        /// trips other than car trips are dashed.
        private func applyLineStyle(on style: MLNStyle) {
            let lines = content.lineStyle
            let casing: Double = 3
            let pathOpacity = content.pathFaded ? 0.25 : 0.8
            if let path = style.layer(withIdentifier: pathLayer) as? MLNLineStyleLayer {
                path.lineWidth = NSExpression(forConstantValue: lines.pathWidth)
                path.lineOpacity = NSExpression(forConstantValue: pathOpacity)
            }
            if let halo = style.layer(withIdentifier: pathCasingLayer) as? MLNLineStyleLayer {
                halo.lineWidth = NSExpression(forConstantValue: lines.pathWidth + casing)
                halo.lineOpacity = NSExpression(forConstantValue: pathOpacity)
                halo.isVisible = lines.outline && layers.path
            }
            // Dashes are in line widths; the halo's are scaled so they line up with the (narrower) line.
            let dash: [Double]? = content.highlightDashed ? [0.6, 1.8] : nil
            if let highlight = style.layer(withIdentifier: highlightLayer) as? MLNLineStyleLayer {
                highlight.lineWidth = NSExpression(forConstantValue: lines.highlightWidth)
                highlight.lineDashPattern = dash.map { NSExpression(forConstantValue: $0) }
            }
            if let halo = style.layer(withIdentifier: highlightCasingLayer) as? MLNLineStyleLayer {
                let width = lines.highlightWidth + casing
                halo.lineWidth = NSExpression(forConstantValue: width)
                halo.lineDashPattern = dash.map { NSExpression(forConstantValue: $0.map { $0 * lines.highlightWidth / width }) }
                halo.isVisible = lines.outline
            }
        }

        private func renderFavorites(on style: MLNStyle) {
            let traits = UITraitCollection(userInterfaceStyle: dark ? .dark : .light)
            let areas = content.favorites.flatMap { favorite in
                favorite.rings.filter { $0.count >= 3 }.map { ring -> MLNPolygonFeature in
                    let polygon = ring.withUnsafeBufferPointer { MLNPolygonFeature(coordinates: $0.baseAddress!, count: UInt($0.count)) }
                    polygon.attributes = ["favorite": favorite.id]
                    return polygon
                }
            }
            (style.source(withIdentifier: areaSource) as? MLNShapeSource)?.shape = MLNShapeCollectionFeature(shapes: areas)
            let favorites = content.favorites.map { favorite -> MLNPointFeature in
                let icon = "geopulse-favorite\(favorite.selected ? "-selected" : "")"
                if style.image(forName: icon) == nil {
                    style.setImage(Self.favoriteImage(selected: favorite.selected), forName: icon)
                }
                // The name and the appearance are part of the key: a renamed favorite or a switch to dark mode
                // gets a new image instead of a stale one.
                let label = "geopulse-favorite-label-\(favorite.id)-\(favorite.selected)-\(dark)-\(favorite.name)"
                if style.image(forName: label) == nil {
                    style.setImage(
                        Self.favoriteLabelImage(name: favorite.name, selected: favorite.selected, traits: traits),
                        forName: label)
                }
                let feature = point(favorite.coordinate)
                feature.attributes = ["icon": icon, "label": label, "favorite": favorite.id]
                return feature
            }
            (style.source(withIdentifier: favoriteSource) as? MLNShapeSource)?.shape = MLNShapeCollectionFeature(shapes: favorites)
        }

        // MARK: People

        private func renderPeople(on style: MLNStyle) {
            let traits = UITraitCollection(userInterfaceStyle: dark ? .dark : .light)
            let features = content.people.enumerated().map { index, person -> MLNPointFeature in
                let name = "geopulse-person-\(person.initials)-\(person.color)-\(person.selected)-\(person.stale)-\(dark)-\(person.name)"
                if style.image(forName: name) == nil {
                    style.setImage(Self.personImage(person, traits: traits), forName: name)
                }
                let feature = point(person.coordinate)
                feature.attributes = ["icon": name, "person": person.id, "order": person.selected ? 10_000 : index]
                return feature
            }
            (style.source(withIdentifier: personSource) as? MLNShapeSource)?.shape = MLNShapeCollectionFeature(shapes: features)
        }

        // MARK: Stays

        /// Zoomed out, stay markers closer than this on screen merge into a cluster (like the web: 50 px,
        /// below zoom 16). Tapping a cluster zooms in to its stays.
        private static let clusterDistance: Double = 50
        private static let clusterMaxZoom: Double = 16
        private var stayGroupZoom: Double?
        /// The places of each cluster, by its index, for zooming in.
        private var clusterCoordinates: [Int: [CLLocationCoordinate2D]] = [:]
        /// Bumped by every regroup: a tap on a cluster of an older grouping (still on screen for a frame) is
        /// ignored rather than zooming to other stays.
        private var clusterGeneration = 0

        func renderStays(on map: MLNMapView) {
            guard styleLoaded, let style = map.style else { return }
            stayGroupZoom = map.zoomLevel
            clusterCoordinates = [:]
            clusterGeneration += 1
            // The selected marker never joins a cluster: what was chosen stays visible.
            let markers = content.stays
            var groups: [[Int]] = markers.indices.map { [$0] }
            if content.clusterStays, map.zoomLevel < Self.clusterMaxZoom {
                let free = markers.indices.filter { !markers[$0].selected }
                let positions = free.map { index -> (x: Double, y: Double) in
                    let point = map.convert(markers[index].coordinate, toPointTo: map)
                    return (Double(point.x), Double(point.y))
                }
                groups =
                    ScreenGrouping.groups(positions, within: Self.clusterDistance).map { $0.map { free[$0] } }
                    + markers.indices.filter { markers[$0].selected }.map { [$0] }
            }
            var features: [MLNPointFeature] = []
            for group in groups {
                if group.count == 1 {
                    let index = group[0]
                    let marker = markers[index]
                    let name =
                        marker.visits > 1
                        ? "geopulse-place-\(marker.visits)\(marker.selected ? "-selected" : "")"
                        : "geopulse-stay-\(marker.number.map(String.init) ?? "pin")-\(marker.color ?? "blue")\(marker.selected ? "-selected" : "")"
                    if style.image(forName: name) == nil {
                        let image =
                            marker.visits > 1
                            ? Self.placeImage(visits: marker.visits, selected: marker.selected)
                            : Self.markerImage(
                                label: marker.number.map(String.init), selected: marker.selected,
                                color: marker.color.map(UIColor.init(hex:)) ?? .systemBlue)
                        style.setImage(image, forName: name)
                    }
                    let feature = point(marker.coordinate)
                    feature.attributes = [
                        "icon": name, "ids": marker.ids.joined(separator: ","),
                        "order": marker.selected ? 10_000 : index
                    ]
                    features.append(feature)
                } else {
                    // The count is of visits, like the list: an overnight stay is one.
                    let visits = group.reduce(0) { $0 + markers[$1].visits }
                    let coordinates = group.map { markers[$0].coordinate }
                    let clusterIndex = clusterCoordinates.count
                    clusterCoordinates[clusterIndex] = coordinates
                    let name = "geopulse-cluster-\(visits)"
                    if style.image(forName: name) == nil { style.setImage(Self.clusterImage(count: visits), forName: name) }
                    let center = CLLocationCoordinate2D(
                        latitude: coordinates.map(\.latitude).reduce(0, +) / Double(coordinates.count),
                        longitude: coordinates.map(\.longitude).reduce(0, +) / Double(coordinates.count))
                    let feature = point(center)
                    feature.attributes = [
                        "icon": name, "cluster": "\(clusterGeneration):\(clusterIndex)",
                        "order": group.min() ?? 0
                    ]
                    features.append(feature)
                }
            }
            (style.source(withIdentifier: staySource) as? MLNShapeSource)?.shape = MLNShapeCollectionFeature(shapes: features)
        }

        /// Zooms in until the cluster's stays come apart (at most to street level).
        private func expandCluster(_ index: Int, on map: MLNMapView) {
            guard let coordinates = clusterCoordinates[index], !coordinates.isEmpty else { return }
            if Self.span(coordinates) < 100 {
                map.setCenter(Self.center(coordinates), zoomLevel: max(map.zoomLevel + 2, Self.clusterMaxZoom + 1), animated: true)
            } else {
                coordinates.withUnsafeBufferPointer { buffer in
                    map.setVisibleCoordinates(
                        buffer.baseAddress!, count: UInt(buffer.count),
                        edgePadding: UIEdgeInsets(top: 60, left: 60, bottom: 60, right: 60), animated: true)
                }
            }
        }

        // MARK: Notes

        private var noteGroupZoom: Double?

        /// Notes close together on screen share one pin with a count.
        func renderNotes(on map: MLNMapView) {
            guard styleLoaded, let style = map.style else { return }
            noteGroupZoom = map.zoomLevel
            let positions = content.notes.map { note -> (x: Double, y: Double) in
                let point = map.convert(note.coordinate, toPointTo: map)
                return (Double(point.x), Double(point.y))
            }
            let pins = ScreenGrouping.groups(positions, within: 36).map { members -> MLNPointFeature in
                let notes = members.map { content.notes[$0] }
                let name = "geopulse-note-\(notes.count)"
                if style.image(forName: name) == nil { style.setImage(Self.noteImage(count: notes.count), forName: name) }
                let feature = point(notes[0].coordinate)
                // Note ids contain "-": joined with a unit separator.
                feature.attributes = ["icon": name, "notes": notes.map(\.id).joined(separator: "\u{1F}")]
                return feature
            }
            (style.source(withIdentifier: noteSource) as? MLNShapeSource)?.shape = MLNShapeCollectionFeature(shapes: pins)
        }

        // MARK: Photos

        /// Photos closer than this on screen share one pin (the first photo's thumbnail and a count).
        private static let photoGroupDistance: Double = 56
        /// The zoom the photo pins were grouped for.
        private var photoGroupZoom: Double?
        /// The image names showing each photo's thumbnail, refreshed when it loads.
        private var photoImageNames: [String: Set<String>] = [:]

        /// Groups the photos at the current zoom and draws one pin per group.
        func renderPhotos(on map: MLNMapView) {
            guard styleLoaded, let style = map.style else { return }
            photoGroupZoom = map.zoomLevel
            let positions = content.photos.map { photo -> (x: Double, y: Double) in
                let point = map.convert(photo.coordinate, toPointTo: map)
                return (Double(point.x), Double(point.y))
            }
            let groups = ScreenGrouping.groups(positions, within: Self.photoGroupDistance)
            let pins = groups.map { members -> MLNPointFeature in
                let photos = members.map { content.photos[$0] }
                let first = photos[0]
                let name = "geopulse-photo-\(first.id)-\(photos.count)"
                photoImageNames[first.id, default: []].insert(name)
                if style.image(forName: name) == nil {
                    // MapLibre calls the delegate and SwiftUI calls updates on the main thread.
                    let thumbnail = first.thumbnailPath.flatMap { path in
                        MainActor.assumeIsolated { PhotoLoader.shared.cachedThumbnail(path) }
                    }
                    style.setImage(Self.photoPinImage(thumbnail, count: photos.count), forName: name)
                    if thumbnail == nil, let path = first.thumbnailPath {
                        loadThumbnail(path, photoId: first.id, on: map)
                    }
                }
                let feature = point(first.coordinate)
                feature.attributes = ["icon": name, "photos": photos.map(\.id).joined(separator: ",")]
                return feature
            }
            (style.source(withIdentifier: photoSource) as? MLNShapeSource)?.shape = MLNShapeCollectionFeature(shapes: pins)
        }

        private func loadThumbnail(_ path: String, photoId: String, on map: MLNMapView) {
            Task { @MainActor [weak self, weak map] in
                guard let image = await PhotoLoader.shared.thumbnail(path), let self, let style = map?.style else { return }
                for name in self.photoImageNames[photoId] ?? [] {
                    let count = Int(name.split(separator: "-").last ?? "1") ?? 1
                    style.setImage(Self.photoPinImage(image, count: count), forName: name)
                }
            }
        }

        /// Frames `content.focus`, or everything on the map. `force` also moves when the target is in view.
        func moveCamera(on map: MLNMapView, force: Bool) {
            var targets = content.focus
            if targets.isEmpty {
                targets =
                    content.dots.map(\.coordinate) + content.path.flatMap(\.coordinates) + content.stays.map(\.coordinate)
                    + content.people.map(\.coordinate) + content.placeDots.map(\.coordinate)
            }
            guard !targets.isEmpty, map.bounds.width > 0 else { return }
            // The part of the map above the panel. When the panel covers nearly all of it, leave the camera
            // alone: framing into a thin strip only zooms far out.
            let visibleHeight = map.bounds.height - map.contentInset.bottom
            guard visibleHeight > 120 else { return }
            let isSelection = !content.focus.isEmpty && didInitialFocus && !force
            // Loading the style can put the camera back to the style's own view: the first framing counts once the
            // style is in, so the frame after loading isn't mistaken for a selection already in view.
            if styleLoaded { didInitialFocus = true }
            // One camera move per call: a second one would cancel the first's animation. What it is
            // (`MapCamera.move`): a place is centered, a selected stay zoomed to, anything larger fitted.
            let span = Self.span(targets)
            let center = Self.center(targets)
            let visible = CGRect(x: 0, y: 0, width: map.bounds.width, height: visibleHeight).insetBy(dx: 24, dy: 32)
            switch MapCamera.move(
                count: targets.count, span: span, selection: isSelection, force: force,
                inView: visible.contains(map.convert(center, toPointTo: map)), zoom: map.zoomLevel,
                closeUp: content.focus.isEmpty ? nil : content.focusCloseUp)
            {
            case .none:
                return
            case let .center(zoom, animated):
                map.setCenter(center, zoomLevel: zoom, animated: animated)
            case .fit:
                let vertical = min(56, visibleHeight * 0.15)
                let padding = UIEdgeInsets(top: vertical, left: 40, bottom: vertical, right: 40)
                targets.withUnsafeBufferPointer { buffer in
                    map.setVisibleCoordinates(
                        buffer.baseAddress!, count: UInt(buffer.count), edgePadding: padding,
                        animated: true)
                }
            }
        }

        /// The middle of the coordinates' bounding box, the short way round the antimeridian (`Geo.center`).
        private static func center(_ coordinates: [CLLocationCoordinate2D]) -> CLLocationCoordinate2D {
            let center = Geo.center(coordinates.map { ($0.latitude, $0.longitude) }) ?? (0, 0)
            return CLLocationCoordinate2D(latitude: center.latitude, longitude: center.longitude)
        }

        /// Largest distance in meters between the first coordinate and any other.
        private static func span(_ coordinates: [CLLocationCoordinate2D]) -> Double {
            Geo.span(coordinates.map { ($0.latitude, $0.longitude) })
        }

        /// A long press: on a favorite, its card; anywhere else, a dropped pin.
        @objc func pressed(_ gesture: UILongPressGestureRecognizer) {
            guard gesture.state == .began, let map = gesture.view as? MLNMapView, let style = map.style else { return }
            let point = gesture.location(in: map)
            let box = CGRect(x: point.x - 16, y: point.y - 16, width: 32, height: 32)
            let favoriteLayers = Set([favoriteIconLayer, favoriteLabelLayer].filter { style.layer(withIdentifier: $0)?.isVisible == true })
            if !favoriteLayers.isEmpty,
                let id = map.visibleFeatures(in: box, styleLayerIdentifiers: favoriteLayers)
                    .compactMap({ Self.int64($0.attribute(forKey: "favorite")) }).first
            {
                onLongPressFavorite(id)
            } else if style.layer(withIdentifier: areaFillLayer)?.isVisible == true,
                let id = map.visibleFeatures(at: point, styleLayerIdentifiers: [areaFillLayer])
                    .compactMap({ Self.int64($0.attribute(forKey: "favorite")) }).first
            {
                onLongPressFavorite(id)
            } else {
                onLongPress(map.convert(point, toCoordinateFrom: map))
            }
            UIImpactFeedbackGenerator(style: .medium).impactOccurred()
        }

        private func applyHeatGradient(on style: MLNStyle) {
            guard let layer = style.layer(withIdentifier: heatLayer) as? MLNHeatmapStyleLayer, !content.heatGradient.isEmpty else { return }
            // Transparent where there is nothing, then the user's gradient.
            var stops: [NSNumber: UIColor] = [0: UIColor.clear]
            for (stop, hex) in content.heatGradient where stop > 0 { stops[NSNumber(value: stop)] = UIColor(hex: hex) }
            layer.heatmapColor = NSExpression(
                format: "mgl_interpolate:withCurveType:parameters:stops:($heatmapDensity, 'linear', nil, %@)", stops)
        }

        /// Buildings from the style's own vector tiles (OpenMapTiles' "building" layer), raised to their height; the
        /// camera tilts so they read as 3D.
        private func applyBuildings(on map: MLNMapView) {
            guard let style = map.style else { return }
            if style.layer(withIdentifier: buildingsLayer) == nil, content.buildings3D,
                let tiles = style.sources.compactMap({ $0 as? MLNVectorTileSource }).first
            {
                let buildings = MLNFillExtrusionStyleLayer(identifier: buildingsLayer, source: tiles)
                buildings.sourceLayerIdentifier = "building"
                // Rising out of the ground as zoom passes 14, like the web.
                buildings.fillExtrusionHeight = NSExpression(
                    format: "mgl_interpolate:withCurveType:parameters:stops:($zoomLevel, 'linear', nil, %@)",
                    [
                        14: NSExpression(forConstantValue: 0),
                        14.05: NSExpression(format: "TERNARY(render_height != nil, render_height, 8)")
                    ])
                buildings.fillExtrusionBase = NSExpression(format: "TERNARY(render_min_height != nil, render_min_height, 0)")
                buildings.fillExtrusionColor = NSExpression(
                    forConstantValue: dark ? UIColor(white: 0.32, alpha: 1) : UIColor(white: 0.86, alpha: 1))
                buildings.fillExtrusionOpacity = NSExpression(forConstantValue: 0.85)
                buildings.minimumZoomLevel = 14
                // Under the path and the markers.
                if let path = style.layer(withIdentifier: pathCasingLayer) {
                    style.insertLayer(buildings, below: path)
                } else {
                    style.addLayer(buildings)
                }
            }
            style.layer(withIdentifier: buildingsLayer)?.isVisible = content.buildings3D
            // Like the web, turning buildings on doesn't tilt the map (two fingers do, and the replay); turning
            // them off lays a tilted map flat again.
            if !content.buildings3D, map.camera.pitch > 0 {
                let camera = map.camera
                camera.pitch = 0
                map.setCamera(camera, animated: true)
            }
        }

        /// Moves the replay dot (nil hides it).
        func setReplay(_ coordinate: CLLocationCoordinate2D?, on map: MLNMapView) {
            guard styleLoaded, let source = map.style?.source(withIdentifier: replaySource) as? MLNShapeSource else { return }
            source.shape = MLNShapeCollectionFeature(shapes: coordinate.map { [point($0)] } ?? [])
        }

        /// Lines drawn many times a second (the cinematic Rewind's route as it draws), straight into the highlight source.
        func setLiveLines(_ lines: [MapContent.Line], on map: MLNMapView) {
            guard styleLoaded, let source = map.style?.source(withIdentifier: highlightSource) as? MLNShapeSource else { return }
            source.shape = MLNShapeCollectionFeature(shapes: lines.compactMap(lineFeature))
        }

        /// What the finger is on wins over what is merely near it; among equals the order is stays,
        /// favorites, photos, GPS points, then a favorite's area.
        @objc func tapped(_ gesture: UITapGestureRecognizer) {
            guard let map = gesture.view as? MLNMapView, let style = map.style else { return }
            let point = gesture.location(in: map)
            func visible(_ id: String) -> Bool { style.layer(withIdentifier: id)?.isVisible == true }
            func features(_ layers: [String], within radius: CGFloat) -> [MLNFeature] {
                let shown = Set(layers.filter(visible))
                guard !shown.isEmpty else { return [] }
                let box = CGRect(x: point.x - radius, y: point.y - radius, width: radius * 2, height: radius * 2)
                return map.visibleFeatures(in: box, styleLayerIdentifiers: shown)
            }
            func pick(within radius: CGFloat) -> Bool {
                let people = features([personLayer], within: radius).sorted {
                    (($0.attribute(forKey: "order") as? NSNumber)?.intValue ?? 0)
                        > (($1.attribute(forKey: "order") as? NSNumber)?.intValue ?? 0)
                }
                if let id = people.first?.attribute(forKey: "person") as? String {
                    onSelectPerson(id)
                    return true
                }
                // A place dot, then a cluster of them (which zooms in until it comes apart).
                if let id = features([dotSelectedLayer, dotLayer], within: radius).compactMap({ $0.attribute(forKey: "dot") as? String })
                    .first
                {
                    onSelectPlaceDot(id)
                    return true
                }
                if let cluster = features([dotClusterLayer], within: radius).compactMap({ $0 as? MLNPointFeatureCluster }).first,
                    let source = style.source(withIdentifier: dotSource) as? MLNShapeSource
                {
                    let zoom = source.zoomLevel(forExpanding: cluster)
                    map.setCenter(cluster.coordinate, zoomLevel: max(zoom, map.zoomLevel + 1), animated: true)
                    return true
                }
                // The marker drawn on top wins (the selected one has the highest order).
                let stays = features([stayLayer], within: radius).sorted {
                    (($0.attribute(forKey: "order") as? NSNumber)?.intValue ?? 0)
                        > (($1.attribute(forKey: "order") as? NSNumber)?.intValue ?? 0)
                }
                if let top = stays.first {
                    if let cluster = top.attribute(forKey: "cluster") as? String {
                        let parts = cluster.split(separator: ":").compactMap { Int($0) }
                        if parts.count == 2, parts[0] == clusterGeneration { expandCluster(parts[1], on: map) }
                        return true
                    }
                    if let ids = top.attribute(forKey: "ids") as? String {
                        onSelectStays(ids.split(separator: ",").map(String.init))
                        return true
                    }
                }
                if let id = features([favoriteIconLayer, favoriteLabelLayer], within: radius)
                    .compactMap({ Self.int64($0.attribute(forKey: "favorite")) }).first
                {
                    onSelectFavorite(id)
                    return true
                }
                if let ids = features([photoLayer], within: radius).compactMap({ $0.attribute(forKey: "photos") as? String }).first {
                    onSelectPhotos(ids.split(separator: ",").map(String.init))
                    return true
                }
                if let ids = features([noteLayer], within: radius).compactMap({ $0.attribute(forKey: "notes") as? String }).first {
                    onSelectNotes(ids.split(separator: "\u{1F}").map(String.init))
                    return true
                }
                // The dot nearest the finger, not just any in the box.
                let nearest = features([rawLayer], within: min(radius, 14)).min { lhs, rhs in
                    Self.distance(map.convert(lhs.coordinate, toPointTo: map), point)
                        < Self.distance(map.convert(rhs.coordinate, toPointTo: map), point)
                }
                if let id = nearest.flatMap({ Self.int64($0.attribute(forKey: "id")) }) {
                    onSelectRawPoint(id)
                    return true
                }
                return false
            }
            if pick(within: 4) || pick(within: 20) { return }
            if visible(areaFillLayer),
                let id = map.visibleFeatures(at: point, styleLayerIdentifiers: [areaFillLayer])
                    .compactMap({ Self.int64($0.attribute(forKey: "favorite")) }).first
            {
                onSelectFavorite(id)
                return
            }
            // Rectangles in latitude and longitude: inside nested ones, the smallest wins (the outer one is still
            // reachable outside it).
            let tapped = map.convert(point, toCoordinateFrom: map)
            if let smallest = content.geofences
                .filter({ ($0.south...$0.north).contains(tapped.latitude) && ($0.west...$0.east).contains(tapped.longitude) })
                .min(by: { ($0.north - $0.south) * ($0.east - $0.west) < ($1.north - $1.south) * ($1.east - $1.west) })
            {
                onSelectGeofence(smallest.id)
            }
        }

        private static func int64(_ value: Any?) -> Int64? {
            if let number = value as? NSNumber { return number.int64Value }
            return value as? Int64
        }

        private static func distance(_ a: CGPoint, _ b: CGPoint) -> CGFloat { hypot(a.x - b.x, a.y - b.y) }

        private func point(_ coordinate: CLLocationCoordinate2D) -> MLNPointFeature {
            let feature = MLNPointFeature()
            feature.coordinate = coordinate
            return feature
        }

        private func polyline(_ coordinates: [CLLocationCoordinate2D]) -> MLNPolylineFeature {
            coordinates.withUnsafeBufferPointer { buffer in
                MLNPolylineFeature(coordinates: buffer.baseAddress!, count: UInt(buffer.count))
            }
        }

        private func circlePolygon(_ circle: MapContent.Circle) -> MLNPolygonFeature {
            let earth = 6_371_000.0
            let latitude = circle.center.latitude * .pi / 180
            let ring = (0...64).map { step -> CLLocationCoordinate2D in
                let angle = Double(step) / 64 * 2 * .pi
                let dLat = circle.radiusMeters * cos(angle) / earth
                let dLon = circle.radiusMeters * sin(angle) / (earth * cos(latitude))
                return CLLocationCoordinate2D(
                    latitude: circle.center.latitude + dLat * 180 / .pi,
                    longitude: circle.center.longitude + dLon * 180 / .pi)
            }
            return ring.withUnsafeBufferPointer { buffer in
                MLNPolygonFeature(coordinates: buffer.baseAddress!, count: UInt(buffer.count))
            }
        }

    }
}
