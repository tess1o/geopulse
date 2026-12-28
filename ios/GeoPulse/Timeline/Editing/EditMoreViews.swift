import MapLibre
import SwiftUI
import TrackerCore

// The rest of the web's edit drawer, native: renaming a stay's place, splitting a trip at a stop, drawing a
// trip's route, and rebuilding an item's time range. Each is previewed by the server before it is saved.

/// A map in a form: the trip, what is being placed, and a cross in the middle to point with.
private struct PointingMap: View {
    let content: MapContent
    let proxy: MapProxy
    var height: CGFloat = 300
    @ObservedObject private var account = AccountModel.shared

    var body: some View {
        ZStack {
            GeoPulseMapView(
                style: MapStyle(profile: account.profile, server: AppConfig.serverURL),
                content: content, proxy: proxy)
            Image(systemName: "plus")
                .font(.system(size: 26, weight: .light))
                .foregroundStyle(.red)
                .shadow(color: .white, radius: 1)
                .allowsHitTesting(false)
        }
        .frame(height: height)
        .listRowInsets(EdgeInsets())
    }
}

private extension CLLocationCoordinate2D {
    init(_ point: PathPoint) { self.init(latitude: point.latitude, longitude: point.longitude) }
    init(_ point: RouteDraft.Point) { self.init(latitude: point.latitude, longitude: point.longitude) }
}

// MARK: - Rename place

/// Renaming a stay's place: its favorite (for this stay, from it on, or everywhere) or the known place it is at
/// (everywhere, like the web).
struct RenamePlaceView: View {
    let entry: TimelineEntry
    let calendar: Calendar
    @ObservedObject var model: TimelineModel
    var onDone: () -> Void
    @State private var favorite: FavoritePlace?
    @State private var place: GeocodedPlace?
    @State private var failure: String?

    var body: some View {
        Group {
            if let favorite {
                EditFavoriteForm(
                    favorite: favorite, stay: entry, calendar: calendar,
                    onSave: { name, city, country, scope in
                        do {
                            try await model.editFavorite(
                                favorite, name: name, city: city, country: country,
                                scope: scope, stay: entry)
                        } catch {
                            await model.reloadFavoritesAfterFailure(error)
                            throw error
                        }
                    },
                    onDone: onDone, onCancel: nil)
            } else if let place {
                RenameGeocodedForm(
                    place: place, calendar: calendar,
                    onSave: { name, city, country in
                        try await model.renameGeocodedPlace(id: place.id, name: name, city: city, country: country)
                    }, onDone: onDone)
            } else if let failure {
                ContentUnavailableView(
                    "Couldn't load the place", systemImage: "exclamationmark.triangle",
                    description: Text(failure))
            } else {
                ProgressView()
            }
        }
        .task {
            do {
                if let id = entry.favoriteId {
                    favorite = try await model.favorite(id: id)
                    if favorite == nil { failure = "The favorite was not found." }
                } else if let id = entry.geocodingId, let client = AccountModel.shared.client {
                    place = try await client.geocodedPlace(id: id)
                }
            } catch {
                failure = error.localizedDescription
            }
        }
    }
}

/// A known place's name, city and country, for every stay there.
struct RenameGeocodedForm: View {
    let place: GeocodedPlace
    let calendar: Calendar
    var onSave: (String, String?, String?) async throws -> Void
    var onDone: () -> Void
    @State private var name: String
    @State private var city: String
    @State private var country: String
    @State private var confirming = false
    @State private var saving = false
    @State private var error: String?

    init(
        place: GeocodedPlace, calendar: Calendar, onSave: @escaping (String, String?, String?) async throws -> Void,
        onDone: @escaping () -> Void
    ) {
        self.place = place
        self.calendar = calendar
        self.onSave = onSave
        self.onDone = onDone
        _name = State(initialValue: place.displayName ?? "")
        _city = State(initialValue: place.city ?? "")
        _country = State(initialValue: place.country ?? "")
    }

    private var unchanged: Bool {
        name == (place.displayName ?? "") && city == (place.city ?? "") && country == (place.country ?? "")
    }

    var body: some View {
        Form {
            Section {
                LabeledField(label: "Name", text: $name)
                LabeledField(label: "City", text: $city)
                LabeledField(label: "Country", text: $country)
            } footer: {
                Text("Every stay at this place takes the new details. To name only this stay, change its Place instead.")
            }
        }
        .navigationTitle("Rename Place")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                if saving {
                    ProgressView()
                } else {
                    Button("Save") { confirming = true }
                        .disabled(unchanged || name.trimmingCharacters(in: .whitespaces).isEmpty)
                }
            }
        }
        .disabled(saving)
        .confirmationDialog(
            "Rename \"\(place.displayName ?? "this place")\" for every stay there?", isPresented: $confirming,
            titleVisibility: .visible
        ) {
            Button("Rename Everywhere") { save() }
        }
        .alert("Couldn't rename", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(error ?? "")
        }
    }

    private func save() {
        func clean(_ text: String) -> String? {
            let trimmed = text.trimmingCharacters(in: .whitespaces)
            return trimmed.isEmpty ? nil : trimmed
        }
        saving = true
        Task {
            defer { saving = false }
            do {
                try await onSave(name.trimmingCharacters(in: .whitespaces), clean(city), clean(country))
                onDone()
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}

// MARK: - Split a trip

/// Splitting a trip where it stopped: point at the stop on the trip's path; the stay takes the GPS points around
/// it (times can be adjusted), at a place the user chooses.
struct TripSplitForm: View {
    let entry: TimelineEntry
    let calendar: Calendar
    @ObservedObject var model: TimelineModel
    var onSave: CorrectionSaver
    var onDone: () -> Void
    @StateObject private var previewer = CorrectionPreviewer()
    @State private var proxy = MapProxy()
    @State private var focusId = UUID()
    @State private var path: [PathPoint] = []
    @State private var radius = TripSplit.defaultRadius
    @State private var loadError: String?
    @State private var window: TripSplit.Window?
    @State private var pickError: String?
    @State private var start = Date()
    @State private var end = Date()
    @State private var place: TimelineCorrections.Place?

    var body: some View {
        Form {
            Section {
                PointingMap(content: mapContent, proxy: proxy)
                Button("Stop Here", systemImage: "mappin.and.ellipse", action: pick)
                    .disabled(path.isEmpty)
            } footer: {
                if let loadError {
                    Text(loadError).foregroundStyle(.orange)
                } else if let pickError {
                    Text(pickError).foregroundStyle(.orange)
                } else {
                    Text("Move the map until the cross is on the stop, then tap Stop Here.")
                }
            }
            if window != nil {
                Section("Stay") {
                    DatePicker("From", selection: $start, in: entry.start...entry.end)
                    DatePicker("To", selection: $end, in: entry.start...entry.end)
                    PlacePickerLink(
                        place: $place, around: window.map { CLLocationCoordinate2D($0.point) }, at: start,
                        calendar: calendar)
                }
            }
            PreviewSection(previewer: previewer, calendar: calendar, waiting: waiting)
        }
        .environment(\.timeZone, calendar.timeZone)
        .environment(\.locale, Formatting.locale)
        .navigationTitle("Split Trip")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                if previewer.saving {
                    ProgressView()
                } else {
                    Button("Save") { previewer.save(with: onSave, then: onDone) }
                        .disabled(waiting != nil || !previewer.canSave)
                }
            }
        }
        .disabled(previewer.saving)
        .task {
            do {
                path = try await model.fullPath(of: entry)
                if let client = AccountModel.shared.client {
                    radius = TripSplit.radius(staypointRadius: try? await client.staypointRadius())
                }
            } catch {
                loadError = error.localizedDescription
            }
        }
        .onChange(of: request, initial: true) { _, request in previewer.update(request) }
        .correctionSaveAlert(previewer)
    }

    private var waiting: String? {
        guard window != nil else { return "Choose where the trip stopped." }
        if end <= start { return "The stay must end after it starts." }
        if start <= entry.start || end >= entry.end { return "The stay must be inside the trip." }
        return place == nil ? "Choose the place of the stop." : nil
    }

    /// The split as it would be saved; nil while `waiting` says what is missing.
    private var request: CorrectionRequest? {
        guard waiting == nil, let place else { return nil }
        return CorrectionRequest(
            TripSplit.request(
                tripStart: entry.start, tripEnd: entry.end, start: start, end: end,
                place: place))
    }

    private func pick() {
        guard let center = proxy.map?.centerCoordinate else { return }
        switch TripSplit.window(
            points: path, latitude: center.latitude, longitude: center.longitude, radius: radius,
            tripStart: entry.start, tripEnd: entry.end)
        {
        case .success(let result):
            window = result
            start = result.start
            end = result.end
            pickError = nil
            // A new point: the place starts as a new place there, named by the user or picked from nearby.
            place = nil
        case .failure(let failure):
            pickError = failure.message
        }
    }

    private var mapContent: MapContent {
        var content = MapContent()
        content.focusId = focusId
        let coordinates = path.map(CLLocationCoordinate2D.init)
        if coordinates.count > 1 { content.highlight = [MapContent.Line(coordinates: coordinates, color: "#ef4444")] }
        content.highlightDashed = !entry.isCarTrip
        if let first = coordinates.first, let last = coordinates.last { content.tripEnds = MapContent.TripEnds(start: first, end: last) }
        content.droppedPin = window.map { CLLocationCoordinate2D($0.point) }
        content.focus = coordinates
        return content
    }
}

// MARK: - Route

/// Drawing a trip's route by hand: the trip keeps its times; the server draws it through the points in order.
/// Points are added and removed at the cross in the middle of the map; the ends can be moved there too.
struct RouteEditorForm: View {
    let entry: TimelineEntry
    let calendar: Calendar
    @ObservedObject var model: TimelineModel
    var onSave: CorrectionSaver
    var onDone: () -> Void
    @StateObject private var previewer = CorrectionPreviewer()
    @State private var proxy = MapProxy()
    @State private var focusId = UUID()
    @State private var draft: RouteDraft?
    @State private var original: RouteDraft?
    @State private var loadError: String?
    @State private var confirmingClear = false

    var body: some View {
        Form {
            Section {
                PointingMap(content: mapContent, proxy: proxy, height: 340)
                HStack(spacing: 10) {
                    Button("Add Point", systemImage: "plus.circle", action: add)
                    Spacer()
                    Button("Remove Point", systemImage: "minus.circle", action: remove)
                        .disabled(draft?.via.isEmpty ?? true)
                    Menu {
                        Button("Move Start Here", systemImage: "flag") { moveEnd(start: true) }
                        Button("Move End Here", systemImage: "flag.checkered") { moveEnd(start: false) }
                        Button("Remove All Points", systemImage: "trash", role: .destructive) { confirmingClear = true }
                            .disabled(draft?.via.isEmpty ?? true)
                        if original != nil, draft != original {
                            Button("Start Over", systemImage: "arrow.uturn.backward") { draft = original }
                        }
                    } label: {
                        Image(systemName: "ellipsis.circle").frame(minWidth: 32, minHeight: 32)
                    }
                    .accessibilityLabel("More")
                }
                .buttonStyle(.borderless)
                .labelStyle(.titleAndIcon)
            } footer: {
                if let loadError {
                    Text(loadError).foregroundStyle(.orange)
                } else {
                    Text(
                        "Put the cross where the trip went and tap Add Point; on a point, Remove Point takes it away. "
                            + "\(draft?.via.count ?? 0) point\(draft?.via.count == 1 ? "" : "s") between the start and the end.")
                }
            }
            PreviewSection(previewer: previewer, calendar: calendar, waiting: waiting)
            Section {
            } footer: {
                Text("The trip keeps its times and stays one trip. The route becomes your estimate instead of the GPS points.")
            }
        }
        .environment(\.timeZone, calendar.timeZone)
        .environment(\.locale, Formatting.locale)
        .navigationTitle("Edit Route")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                if previewer.saving {
                    ProgressView()
                } else {
                    Button("Save") { previewer.save(with: onSave, then: onDone) }
                        .disabled(waiting != nil || !previewer.canSave)
                }
            }
        }
        .disabled(previewer.saving)
        .confirmationDialog("Remove all route points?", isPresented: $confirmingClear, titleVisibility: .visible) {
            Button("Remove All", role: .destructive) { draft?.via.removeAll() }
        } message: {
            Text("The route becomes a straight line from the start to the end.")
        }
        .task { await loadDraft() }
        .onChange(of: request, initial: true) { _, request in previewer.update(request) }
        .correctionSaveAlert(previewer)
    }

    private var waiting: String? {
        guard draft != nil else { return loadError == nil ? "Loading the trip…" : "The trip couldn't be loaded." }
        return entry.manualRoute || draft != original ? nil : "Add, remove or move points to change the route."
    }

    /// The route as it would be saved; nil while `waiting` says what is missing.
    private var request: CorrectionRequest? {
        guard waiting == nil, let draft else { return nil }
        return CorrectionRequest(TimelineCorrections.routeRequest(entry, waypoints: draft.line.map { ($0.latitude, $0.longitude) }))
    }

    /// The drawn route, or the trip's GPS path thinned to 200 points; the ends are the trip's ends.
    private func loadDraft() async {
        guard draft == nil, case let .trip(_, _, startLatitude, startLongitude, endLatitude, endLongitude) = entry.kind else { return }
        let manual = entry.manualRouteLine.map { RouteDraft.Point(latitude: $0.latitude, longitude: $0.longitude) }
        var path: [PathPoint] = []
        if manual.count <= 2 {
            do { path = try await model.fullPath(of: entry) } catch { loadError = error.localizedDescription }
        }
        let start = manual.first ?? RouteDraft.Point(latitude: startLatitude, longitude: startLongitude)
        let end = manual.count > 1 ? manual[manual.count - 1] : RouteDraft.Point(latitude: endLatitude, longitude: endLongitude)
        let loaded = RouteDraft(start: start, end: end, via: RouteDraft.initialVia(manualRoute: manual, path: path))
        draft = loaded
        original = loaded
    }

    private var cross: RouteDraft.Point? {
        proxy.map.map { RouteDraft.Point(latitude: $0.centerCoordinate.latitude, longitude: $0.centerCoordinate.longitude) }
    }

    private func add() {
        guard let cross else { return }
        draft?.insert(cross)
    }

    /// The point under the cross (within 24 points on screen).
    private func remove() {
        guard let cross, let map = proxy.map else { return }
        let meters = 24 * map.metersPerPoint(atLatitude: cross.latitude)
        if let index = draft?.nearestVia(to: cross, within: meters) { draft?.via.remove(at: index) }
    }

    private func moveEnd(start: Bool) {
        guard let cross else { return }
        if start { draft?.start = cross } else { draft?.end = cross }
    }

    private var mapContent: MapContent {
        var content = MapContent()
        content.focusId = focusId
        guard let draft else { return content }
        let line = draft.line.map(CLLocationCoordinate2D.init)
        content.highlight = [MapContent.Line(coordinates: line, color: "#8b5cf6")]
        content.highlightDashed = true
        content.tripEnds = MapContent.TripEnds(start: CLLocationCoordinate2D(draft.start), end: CLLocationCoordinate2D(draft.end))
        content.dots = draft.via.map { MapContent.Dot(coordinate: CLLocationCoordinate2D($0), kind: .decision) }
        // Framed once, when the route first loads; edits leave the camera where the user put it.
        content.focus = (original ?? draft).line.map(CLLocationCoordinate2D.init)
        return content
    }
}
