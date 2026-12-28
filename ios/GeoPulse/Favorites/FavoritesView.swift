import CoreLocation
import SwiftUI
import TrackerCore

// Library → Favorites, like the web's FavoritesManagementPage.vue: every favorite on a map with a list of places
// under it (one row per place, its periods inside), filtered by status, type and text. Add a point (long-press, the
// cross in the middle, or a search) or an area (shaped by hand in the area editor), edit, move or redraw, change its
// periods, delete, change the city or country of several, re-geocode them. In a batch ("Batch Changes", the web's
// bulk mode) changes wait in a list and are saved together, with one timeline rebuild.

@MainActor
final class FavoritesModel: ObservableObject {
    /// The saved favorites.
    @Published private(set) var favorites: [FavoritePlace] = []
    @Published private(set) var loaded = false
    @Published private(set) var failure: String?
    @Published var queue = FavoriteQueue()
    @Published var queueMode = false
    @Published private(set) var providers: [GeocodingProvider] = []
    @Published private(set) var saving = false
    private var account: String?

    /// The favorites as they will be once the queue is saved.
    var shown: [FavoritePlace] { queue.applied(to: favorites) }

    func load(force: Bool = false) async {
        let identity = AccountModel.shared.identity
        if identity != account {
            account = identity
            favorites = []
            loaded = false
            queue = FavoriteQueue()
            queueMode = false
        }
        guard force || !loaded, let client = AccountModel.shared.client else { return }
        do {
            let loaded = try await client.favorites()
            guard identity == AccountModel.shared.identity else { return }
            favorites = loaded
            self.loaded = true
            failure = nil
        } catch {
            AccountModel.shared.handle(error)
            if !loaded { failure = error.localizedDescription }
        }
        if providers.isEmpty, let found = try? await client.geocodingProviders() { providers = GeocodingProvider.usable(found) }
    }

    /// A change: waits in the queue in queue mode (nil), otherwise saved now; the Timeline follows its rebuild.
    @discardableResult
    func perform(_ change: FavoriteChange) async throws -> TimelineMutation? {
        if queueMode {
            try queue.add(change, favorites: favorites)
            return nil
        }
        let result = try await TimelineModel.shared.changeFavorites { try await $0.apply(change) }
        await load(force: true)
        return result
    }

    /// Saves every waiting change in one request.
    func saveQueue() async throws {
        saving = true
        defer { saving = false }
        var pending = queue
        let saved = favorites
        do {
            _ = try await TimelineModel.shared.changeFavorites { client in try await client.save(&pending, favorites: saved) }
            queue = pending
            queueMode = false
        } catch {
            queue = pending
            throw error
        }
        await load(force: true)
    }

    /// After a refusal: the current favorites, and which waiting changes no longer fit.
    func review() async {
        await load(force: true)
        queue.review(favorites: favorites)
    }

    func changed() async { await load(force: true) }
}

/// The map's mode: looking, or placing a point or shaping an area for a new favorite or a change.
enum FavoriteMapMode: Equatable {
    case browse
    case point(FavoriteMapPurpose)
    /// `around`: where a new area starts (a dropped pin).
    case area(FavoriteMapPurpose, around: FavoritePlace.Coordinate? = nil)

    var purpose: FavoriteMapPurpose? {
        switch self {
        case .browse: return nil
        case let .point(purpose), let .area(purpose, _): return purpose
        }
    }
}

enum FavoriteMapPurpose: Equatable {
    case add
    /// A new position for a point, or a new shape for an area.
    case relocate(FavoritePlace)
}

struct FavoritesView: View {
    @EnvironmentObject private var account: AccountModel
    @StateObject private var model = FavoritesModel()
    @ObservedObject private var timeline = TimelineModel.shared
    @State private var status = FavoriteStatusFilter.active
    @State private var kind = FavoriteKindFilter.all
    @State private var query = ""
    @State private var detent: PanelDetent = .half
    @State private var selectedId: Int64?
    @State private var focusId = UUID()
    @State private var mode = FavoriteMapMode.browse
    @State private var mapProxy = MapProxy()
    @State private var droppedPin: CLLocationCoordinate2D?
    @State private var adding: NewFavorite?
    @State private var relocating: Relocation?
    @State private var editing: FavoritePlace?
    @State private var deleting: FavoritePlace?
    @State private var history: HistoryTarget?
    @State private var searching = false
    @State private var selecting = false
    @State private var selection = Set<String>()
    @State private var bulkEditing = false
    @State private var reGeocoding: FavoriteReconcile.Scope?
    @State private var confirmingSave = false
    @State private var confirmingDiscard = false
    @State private var failure: String?
    @Environment(\.timelineNavigation) private var navigation

    struct NewFavorite: Identifiable {
        let id = UUID()
        var name = ""
        var position: FavoritePlace.Coordinate?
        var shape: AreaShape?
    }

    struct Relocation: Identifiable {
        let id = UUID()
        let favorite: FavoritePlace
        var position: FavoritePlace.Coordinate?
        var shape: AreaShape?
    }

    struct HistoryTarget: Hashable {
        let historyId: String
        let focus: Int64?
        let deleting: Bool
    }

    private var groups: [FavoriteGroup] { FavoritesList.groups(model.shown, status: status, kind: kind, search: query) }

    /// A batch is open: changes wait until Save.
    private var isBatch: Bool { model.queueMode || !model.queue.isEmpty }

    private var allSelected: Bool {
        let ids = groups.map(\.id)
        return !ids.isEmpty && ids.allSatisfy(selection.contains)
    }

    var body: some View {
        Group {
            if model.loaded {
                content
            } else if let failure = model.failure {
                ContentUnavailableView {
                    Label("Couldn't Load Your Favorites", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(failure)
                } actions: {
                    Button("Try Again") { Task { await model.load(force: true) } }
                }
            } else {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .navigationTitle("Favorites")
        .navigationBarTitleDisplayMode(.inline)
        // Leaving would lose a batch's waiting changes, or the selection: Cancel or Done end them first.
        .navigationBarBackButtonHidden(isBatch || selecting)
        .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .automatic), prompt: "Name, city or country")
        .toolbar { toolbar }
        .task(id: account.identity) {
            await model.load()
            #if DEBUG
            debugOpen()
            #endif
        }
        .refreshable { await model.load(force: true) }
        .sheet(item: $adding) { new in
            AddFavoriteSheet(isArea: new.shape != nil, calendar: timeline.calendar, initialName: new.name) { name, from, until in
                let change: FavoriteChange =
                    new.shape.map { .addArea(name: name, shape: $0, validFrom: from, validUntil: until) }
                    ?? .addPoint(name: name, position: new.position ?? .init(latitude: 0, longitude: 0), validFrom: from, validUntil: until)
                try await model.perform(change)
                droppedPin = nil
            }
            .environment(\.favoriteBatch, model.queueMode)
        }
        .sheet(item: $relocating) { relocation in
            RelocateFavoriteSheet(relocation: relocation, calendar: timeline.calendar) { change in try await model.perform(change) }
                .environment(\.favoriteBatch, model.queueMode)
        }
        .sheet(item: $editing) { favorite in
            EditFavoriteSheet(favorite: favorite, calendar: timeline.calendar) { name, city, country, scope in
                let details = FavoriteDetails(name: name, city: city, country: country)
                if let change = FavoriteChange.details(details, of: favorite, scope: scope) { try await model.perform(change) }
            }
            .environment(\.favoriteBatch, model.queueMode)
        }
        .sheet(isPresented: $searching) {
            PlaceSearchSheet(near: mapCenter) { suggestion in
                guard let position = suggestion.position else { return }
                mapProxy.map?.setCenter(
                    CLLocationCoordinate2D(latitude: position.latitude, longitude: position.longitude),
                    zoomLevel: 16, animated: true)
                droppedPin = CLLocationCoordinate2D(latitude: position.latitude, longitude: position.longitude)
                adding = NewFavorite(name: suggestion.title ?? "", position: position)
            }
        }
        .sheet(isPresented: $bulkEditing) {
            FavoritesBulkEditSheet(favorites: selectedFavorites, model: model) {
                selection = []
                selecting = false
            }
        }
        .sheet(item: Binding(get: { reGeocoding.map { ScopeBox(scope: $0) } }, set: { reGeocoding = $0?.scope })) { box in
            FavoritesReGeocodeSheet(scope: box.scope, count: count(of: box.scope), model: model) {
                selection = []
                selecting = false
            }
        }
        .navigationDestination(item: $history) { target in
            FavoriteHistoryView(
                historyId: target.historyId, focus: target.focus, startDeleting: target.deleting,
                model: TimelineModel.shared, queue: model)
        }
        .confirmationDialog(
            deleting.map { "Delete \u{201C}\($0.name)\u{201D}?" } ?? "",
            isPresented: Binding(
                get: { deleting != nil }, set: { if !$0 { deleting = nil } }), titleVisibility: .visible, presenting: deleting
        ) { favorite in
            Button(model.queueMode ? "Add Deletion to Batch" : "Delete Favorite", role: .destructive) { run(.delete(favorite)) }
        } message: { _ in
            Text("Its stays get their address names again, and GeoPulse updates your timeline.")
        }
        .confirmationDialog(saveTitle, isPresented: $confirmingSave, titleVisibility: .visible) {
            Button("Save Changes") { Task { await saveQueue() } }
        } message: {
            Text(saveMessage)
        }
        .confirmationDialog(
            "Discard \(model.queue.count == 1 ? "the waiting change" : "all \(model.queue.count) waiting changes")?",
            isPresented: $confirmingDiscard, titleVisibility: .visible
        ) {
            Button("Discard Changes", role: .destructive) {
                model.queue.removeAll()
                model.queueMode = false
            }
            Button("Keep Editing", role: .cancel) {}
        } message: {
            Text("Nothing in this batch has been saved yet.")
        }
        .saveFailure($failure, title: "Couldn't Change the Favorite")
    }

    private struct ScopeBox: Identifiable {
        let scope: FavoriteReconcile.Scope
        var id: String { "\(scope)" }
    }

    // MARK: Layout

    private var content: some View {
        GeometryReader { geometry in
            ZStack(alignment: .bottom) {
                GeoPulseMapView(
                    style: MapStyle(profile: account.profile, server: AppConfig.serverURL), content: mapContent,
                    layers: MapLayers(path: false, stays: false, favorites: true),
                    bottomInset: mode == .browse ? PanelDetent.height(detent, in: geometry.size.height) : 0,
                    // The compass goes below the batch banner.
                    topControlsHeight: mode == .browse && isBatch ? 64 : 0,
                    onSelectFavorite: { select($0) },
                    onLongPress: { coordinate in if mode == .browse { droppedPin = coordinate } },
                    onLongPressFavorite: { select($0) },
                    proxy: mapProxy
                )
                .ignoresSafeArea(edges: .bottom)
                switch mode {
                case .browse:
                    if let droppedPin {
                        pinCard(droppedPin)
                    } else {
                        BottomPanel(detent: $detent, availableHeight: geometry.size.height) {
                            panelHeader
                        } content: {
                            list
                        }
                    }
                case let .point(purpose):
                    PointPickerOverlay(title: purpose == .add ? "Add Here" : "Move Here") {
                        usePoint(purpose: purpose)
                    } onCancel: {
                        mode = .browse
                    }
                case let .area(purpose, around):
                    AreaEditorOverlay(
                        proxy: mapProxy, initial: initialCorners(purpose),
                        around: around.map { CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude) },
                        title: purpose == .add ? "Next" : "Use Shape",
                        onUse: { usePolygon($0, purpose: purpose) }, onCancel: { mode = .browse })
                }
                if mode == .browse, isBatch, !selecting, detent != .full {
                    VStack {
                        batchBanner
                        Spacer()
                    }
                }
            }
        }
    }

    private var mapCenter: FavoritePlace.Coordinate? {
        mapProxy.map.map { FavoritePlace.Coordinate(latitude: $0.centerCoordinate.latitude, longitude: $0.centerCoordinate.longitude) }
    }

    private var mapContent: MapContent {
        var content = MapContent()
        let shownGroups = groups
        // The area being redrawn is the editor's; its old shape would only get in the way.
        var redrawn: Int64?
        if case let .area(.relocate(favorite), _) = mode { redrawn = favorite.id }
        // Every period the filter shows, and the new favorites waiting in the queue.
        content.favorites =
            shownGroups.flatMap(\.shown).filter { $0.id != redrawn }.map { marker($0, selected: $0.id == selectedId) }
            + model.queue.items.enumerated().compactMap { index, item in
                switch item.change {
                case let .addPoint(name, position, _, _):
                    return MapContent.Favorite(
                        id: -Int64(index + 1), name: name + " (waiting)",
                        coordinate: CLLocationCoordinate2D(latitude: position.latitude, longitude: position.longitude),
                        rings: [], selected: false)
                case let .addArea(name, shape, _, _):
                    return MapContent.Favorite(
                        id: -Int64(index + 1), name: name + " (waiting)",
                        coordinate: CLLocationCoordinate2D(latitude: shape.center.latitude, longitude: shape.center.longitude),
                        rings: [shape.ring.map { CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude) }],
                        selected: false)
                default: return nil
                }
            }
        content.droppedPin = mode == .browse ? droppedPin : nil
        content.focusId = focusId
        if let selectedId, let favorite = model.shown.first(where: { $0.id == selectedId }) {
            content.focus = focusPoints(favorite)
            content.focusCloseUp = favorite.isArea ? nil : 16
        } else if mode == .browse {
            content.focus = shownGroups.flatMap(\.shown).flatMap(focusPoints)
        }
        content.refitWhenPanelMoves = false
        return content
    }

    private func marker(_ favorite: FavoritePlace, selected: Bool) -> MapContent.Favorite {
        var rings: [[CLLocationCoordinate2D]] = []
        if case let .area(areaRings) = favorite.shape {
            rings = areaRings.map { $0.map { CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude) } }
        }
        return MapContent.Favorite(
            id: favorite.id, name: favorite.name,
            coordinate: CLLocationCoordinate2D(latitude: favorite.latitude, longitude: favorite.longitude),
            rings: rings, selected: selected)
    }

    private func focusPoints(_ favorite: FavoritePlace) -> [CLLocationCoordinate2D] {
        if case let .area(rings) = favorite.shape {
            return rings.flatMap { $0.map { CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude) } }
        }
        return [CLLocationCoordinate2D(latitude: favorite.latitude, longitude: favorite.longitude)]
    }

    // MARK: The panel

    private var panelHeader: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline) {
                let shownGroups = groups
                Text(
                    selecting
                        ? (selection.isEmpty ? "Select Places" : "\(selection.count) Selected")
                        : shownGroups.count == 1 ? "1 Place" : "\(shownGroups.count) Places"
                )
                .font(.title3.weight(.semibold))
                let periods = shownGroups.reduce(0) { $0 + $1.versions.count }
                if periods > shownGroups.count, !selecting {
                    Text("\(periods) periods").font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                }
                Spacer()
                filterMenu
            }
            if selecting { selectionActions }
        }
        .padding(.horizontal)
    }

    /// What can be done to the selected places.
    private var selectionActions: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 10) {
                Button {
                    bulkEditing = true
                } label: {
                    Label("City or Country", systemImage: "pencil").frame(maxWidth: .infinity)
                }
                Button {
                    reGeocoding = .selected(selectedFavorites.map(\.id))
                } label: {
                    Label("Re-geocode", systemImage: "arrow.triangle.2.circlepath").frame(maxWidth: .infinity)
                }
                .disabled(model.providers.isEmpty || isBatch)
            }
            .buttonStyle(.bordered)
            .lineLimit(1)
            .minimumScaleFactor(0.8)
            .disabled(selection.isEmpty)
            Text(
                selection.isEmpty
                    ? "Tap places to select them."
                    : isBatch
                        ? "Re-geocoding saves at once, so it can't be part of a batch."
                        : "Changes every stay at the selected places."
            )
            .font(.footnote)
            .foregroundStyle(Color(.secondaryLabel))
        }
    }

    private var filterMenu: some View {
        Menu {
            Picker("Status", selection: $status) {
                ForEach(FavoriteStatusFilter.allCases) { Text($0.title).tag($0) }
            }
            Picker("Type", selection: $kind) {
                ForEach(FavoriteKindFilter.allCases) { Text($0.title).tag($0) }
            }
            if status != .active || kind != .all {
                Button("Clear Filters", systemImage: "xmark.circle") {
                    status = .active
                    kind = .all
                }
            }
        } label: {
            Label(
                filterTitle,
                systemImage: status != .active || kind != .all
                    ? "line.3.horizontal.decrease.circle.fill" : "line.3.horizontal.decrease.circle"
            )
            .font(.subheadline)
        }
    }

    private var filterTitle: String {
        [status == .active ? nil : status.title, kind == .all ? nil : kind.title].compactMap { $0 }.joined(separator: " · ")
            .nonEmpty ?? "Active Now"
    }

    private var list: some View {
        List {
            if !model.queue.isEmpty {
                Section {
                    ForEach(model.queue.items) { item in
                        QueueRow(item: item, queue: model.queue, favorites: model.favorites, calendar: timeline.calendar)
                            .swipeActions { Button("Remove", role: .destructive) { model.queue.remove(item.id) } }
                            .contextMenu {
                                Button("Remove From Queue", systemImage: "trash", role: .destructive) { model.queue.remove(item.id) }
                            }
                    }
                } header: {
                    Text("In This Batch")
                } footer: {
                    if model.queue.needsReview {
                        Text(
                            "GeoPulse refused these changes. Tap Review to load the current favorites and see which changes no longer fit.")
                    } else {
                        Text("Save applies them together with one timeline update; Cancel discards them. Swipe a change to take it out.")
                    }
                }
            }
            let shownGroups = groups
            if shownGroups.isEmpty {
                ContentUnavailableView(
                    query.isEmpty ? "No Favorites" : "No Matches", systemImage: "star",
                    description: Text(
                        query.isEmpty
                            ? "Long-press the map, or tap + to add a point, an area or a place you search for."
                            : "No place here has that name, city or country.")
                )
                .listRowBackground(Color.clear)
            } else {
                Section {
                    ForEach(shownGroups) { group in row(group) }
                }
            }
        }
        .listStyle(.insetGrouped)
        .scrollContentBackground(.hidden)
        .environment(\.editMode, .constant(selecting ? .active : .inactive))
    }

    private func row(_ group: FavoriteGroup) -> some View {
        let favorite = group.representative
        return HStack(spacing: 10) {
            if selecting {
                Image(systemName: selection.contains(group.id) ? "checkmark.circle.fill" : "circle")
                    .font(.title3)
                    .foregroundStyle(selection.contains(group.id) ? Color.accentColor : Color(.tertiaryLabel))
            }
            Button {
                if selecting { toggle(group.id) } else { select(favorite.id) }
            } label: {
                FavoriteRow(
                    group: group, waiting: waiting(group), calendar: timeline.calendar,
                    selected: favorite.id == selectedId)
            }
            .buttonStyle(.plain)
            if !selecting {
                Menu {
                    actions(favorite, group: group)
                } label: {
                    Image(systemName: "ellipsis.circle").font(.title3).foregroundStyle(Color.accentColor)
                        .frame(width: 32, height: 32)
                }
                .accessibilityLabel("Actions for \(favorite.name)")
            }
        }
        .swipeActions(edge: .trailing) {
            if !selecting {
                Button("Delete", systemImage: "trash", role: .destructive) { delete(favorite) }
                Button("Edit", systemImage: "pencil") { editing = favorite }
            }
        }
        .contextMenu { if !selecting { actions(favorite, group: group) } }
    }

    @ViewBuilder
    private func actions(_ favorite: FavoritePlace, group: FavoriteGroup) -> some View {
        Button("Open Place", systemImage: "info.circle") {
            navigation.open(.place(PlaceRef(kind: .favorite, id: favorite.id)))
        }
        Button("Show on Map", systemImage: "map") { select(favorite.id) }
        Divider()
        Button("Edit Details…", systemImage: "pencil") { editing = favorite }
        if favorite.isArea {
            Button("Reshape Area…", systemImage: "pencil.and.outline") { startArea(purpose: .relocate(favorite)) }
        } else {
            Button("Move…", systemImage: "arrow.up.and.down.and.arrow.left.and.right") {
                center(on: favorite)
                mode = .point(.relocate(favorite))
            }
        }
        if let historyId = favorite.historyId {
            Button(group.versions.count > 1 ? "Periods (\(group.versions.count))" : "Periods…", systemImage: "clock.arrow.circlepath") {
                history = HistoryTarget(historyId: historyId, focus: favorite.id, deleting: false)
            }
        }
        Divider()
        Button("Delete…", systemImage: "trash", role: .destructive) { delete(favorite) }
    }

    /// The waiting change of this place, for its row.
    private func waiting(_ group: FavoriteGroup) -> String? {
        let ids = Set(group.versions.map(\.id))
        guard
            let item = model.queue.items.first(where: { item in
                (item.historyId != nil && item.historyId == group.versions.first?.historyId)
                    || (item.id.hasPrefix("update-") && ids.contains(Int64(item.id.dropFirst(7)) ?? -1))
            })
        else { return nil }
        return FavoriteQueue.title(item.change)
    }

    /// A dropped pin: add a favorite point there, or start an area around it.
    private func pinCard(_ coordinate: CLLocationCoordinate2D) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            DroppedPinHeader(coordinate: coordinate) { droppedPin = nil }
            HStack(spacing: 10) {
                Button {
                    adding = NewFavorite(position: .init(latitude: coordinate.latitude, longitude: coordinate.longitude))
                } label: {
                    Label("Add Point", systemImage: "star").frame(maxWidth: .infinity)
                }
                .buttonStyle(.borderedProminent)
                Button {
                    droppedPin = nil
                    startArea(purpose: .add, around: .init(latitude: coordinate.latitude, longitude: coordinate.longitude))
                } label: {
                    Label("Add Area", systemImage: "square.dashed").frame(maxWidth: .infinity)
                }
                .buttonStyle(.bordered)
            }
            .controlSize(.large)
        }
        .padding()
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 20, style: .continuous))
        .padding()
    }

    // MARK: Toolbar

    @ToolbarContentBuilder
    private var toolbar: some ToolbarContent {
        if selecting {
            ToolbarItem(placement: .topBarLeading) {
                Button(allSelected ? "Deselect All" : "Select All") {
                    selection = allSelected ? [] : Set(groups.map(\.id))
                }
                .disabled(groups.isEmpty)
            }
            ToolbarItem(placement: .confirmationAction) {
                Button("Done") {
                    selecting = false
                    selection = []
                }.bold()
            }
        } else {
            if isBatch {
                // A batch is a session, like editing in Photos: it ends with Save or Cancel, not by leaving the page.
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") {
                        if model.queue.isEmpty { model.queueMode = false } else { confirmingDiscard = true }
                    }
                    .disabled(mode != .browse || model.saving)
                }
            }
            ToolbarItemGroup(placement: .primaryAction) {
                Button("Select") {
                    selecting = true
                    droppedPin = nil
                    if detent == .collapsed { detent = .half }
                }
                .disabled(mode != .browse || !model.loaded || groups.isEmpty)
                addMenu
                if isBatch {
                    if model.saving {
                        ProgressView()
                    } else if model.queue.needsReview {
                        Button("Review") { Task { await model.review() } }.bold()
                    } else {
                        Button("Save") { confirmingSave = true }
                            .bold()
                            .disabled(mode != .browse || model.queue.isEmpty || !model.queue.canSave(favorites: model.favorites))
                    }
                } else {
                    moreMenu
                }
            }
        }
    }

    private var addMenu: some View {
        Menu {
            Button("Add Point at Center", systemImage: "plus.viewfinder") {
                droppedPin = nil
                mode = .point(.add)
            }
            Button("Draw an Area", systemImage: "square.dashed") {
                droppedPin = nil
                startArea(purpose: .add)
            }
            Divider()
            Button("Search for a Place…", systemImage: "magnifyingglass") { searching = true }
        } label: {
            Label("Add", systemImage: "plus")
        }
        .disabled(mode != .browse || !model.loaded)
    }

    private var moreMenu: some View {
        Menu {
            Button {
                model.queueMode = true
                droppedPin = nil
            } label: {
                Label {
                    Text("Batch Changes")
                    Text("Make several changes, then save them together with one timeline update")
                } icon: {
                    Image(systemName: "tray.full")
                }
            }
            Divider()
            Button("Re-geocode All (\(groups.count))…", systemImage: "arrow.triangle.2.circlepath") {
                reGeocoding = .all(kind: kind, search: query)
            }
            .disabled(groups.isEmpty || model.providers.isEmpty)
        } label: {
            Label("More", systemImage: "ellipsis.circle")
        }
        .disabled(mode != .browse || !model.loaded)
    }

    /// Over the map while a batch is open: what waits, and the way to see it.
    private var batchBanner: some View {
        let count = model.queue.count
        return Button {
            droppedPin = nil
            withAnimation { detent = .full }
        } label: {
            HStack(spacing: 12) {
                Image(systemName: model.queue.needsReview ? "exclamationmark.triangle.fill" : "tray.full.fill")
                    .font(.title3)
                    .foregroundStyle(.orange)
                VStack(alignment: .leading, spacing: 2) {
                    Text(count == 0 ? "Batch Changes" : count == 1 ? "1 change waiting" : "\(count) changes waiting")
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(Color(.label))
                    Text(
                        model.queue.needsReview
                            ? "GeoPulse refused them. Tap Review to see which no longer fit."
                            : count == 0
                                ? "Add, edit, move or delete favorites. Nothing is saved until you tap Save."
                                : "Tap Save to apply them with one timeline update."
                    )
                    .font(.caption)
                    .foregroundStyle(Color(.secondaryLabel))
                    .multilineTextAlignment(.leading)
                }
                Spacer(minLength: 0)
                if count > 0 {
                    Image(systemName: "chevron.up").font(.footnote.weight(.semibold)).foregroundStyle(Color(.tertiaryLabel))
                }
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
            .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: 16, style: .continuous).stroke(Color.orange.opacity(0.5), lineWidth: 1))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityHint(count > 0 ? "Shows the waiting changes" : "")
        .padding(.horizontal)
        .padding(.top, 8)
    }

    // MARK: Actions

    private var selectedFavorites: [FavoritePlace] {
        groups.filter { selection.contains($0.id) }.map(\.representative)
    }

    private func count(of scope: FavoriteReconcile.Scope) -> Int {
        if case let .selected(ids) = scope { return ids.count }
        return groups.count
    }

    private func toggle(_ id: String) {
        if selection.contains(id) { selection.remove(id) } else { selection.insert(id) }
    }

    private func select(_ id: Int64) {
        guard id > 0 else { return }
        selectedId = selectedId == id ? nil : id
        focusId = UUID()
        droppedPin = nil
    }

    private func center(on favorite: FavoritePlace) {
        mapProxy.map?.setCenter(
            CLLocationCoordinate2D(latitude: favorite.latitude, longitude: favorite.longitude),
            zoomLevel: max(mapProxy.map?.zoomLevel ?? 16, 16), animated: true)
    }

    private func startArea(purpose: FavoriteMapPurpose, around: FavoritePlace.Coordinate? = nil) {
        selectedId = nil
        mode = .area(purpose, around: around)
    }

    /// A redrawn area starts from its own shape.
    private func initialCorners(_ purpose: FavoriteMapPurpose) -> [FavoritePlace.Coordinate] {
        guard case let .relocate(favorite) = purpose, case let .area(rings) = favorite.shape, let ring = rings.first else { return [] }
        return AreaShape(ring: ring).corners
    }

    private func delete(_ favorite: FavoritePlace) {
        // A place with other periods: the history's choices (this period only, or let the previous one cover it).
        if favorite.hasOtherPeriods(in: model.favorites), let historyId = favorite.historyId {
            history = HistoryTarget(historyId: historyId, focus: favorite.id, deleting: true)
        } else {
            deleting = favorite
        }
    }

    private func run(_ change: FavoriteChange) {
        Task {
            do { try await model.perform(change) } catch { failure = error.localizedDescription }
        }
    }

    private func usePoint(purpose: FavoriteMapPurpose) {
        guard let center = mapCenter else { return }
        mode = .browse
        switch purpose {
        case .add: adding = NewFavorite(position: center)
        case let .relocate(favorite): relocating = Relocation(favorite: favorite, position: center)
        }
    }

    private func usePolygon(_ shape: AreaShape, purpose: FavoriteMapPurpose) {
        mode = .browse
        switch purpose {
        case .add: adding = NewFavorite(shape: shape)
        case let .relocate(favorite): relocating = Relocation(favorite: favorite, shape: shape)
        }
    }

    private var saveTitle: String { model.queue.count == 1 ? "Save 1 Change?" : "Save \(model.queue.count) Changes?" }

    private var saveMessage: String {
        let counts = model.queue.counts
        let parts = [
            counts.points > 0 ? (counts.points == 1 ? "1 new favorite" : "\(counts.points) new favorites") : nil,
            counts.areas > 0 ? (counts.areas == 1 ? "1 new area" : "\(counts.areas) new areas") : nil,
            counts.edits > 0 ? (counts.edits == 1 ? "1 change" : "\(counts.edits) changes") : nil,
            counts.removals > 0 ? (counts.removals == 1 ? "1 removal" : "\(counts.removals) removals") : nil
        ]
        return parts.compactMap { $0 }.joined(separator: ", ") + ". GeoPulse saves them together and updates your timeline once."
    }

    private func saveQueue() async {
        do {
            try await model.saveQueue()
        } catch {
            failure =
                FavoriteHistoryText.Failure(error).localizedDescription
                + " Tap Review to see which changes no longer fit."
        }
    }

    #if DEBUG
    /// Screenshots: `-debugFavorites queue|select|area|reshape|point|search|pin|history|relocate`.
    private func debugOpen() {
        switch UserDefaults.standard.string(forKey: "debugFavorites") {
        case "queue":
            model.queueMode = true
            if let first = model.favorites.first {
                try? model.queue.add(
                    .edit(first, FavoriteDetails(name: first.name + " (new name)", city: first.city, country: first.country)),
                    favorites: model.favorites)
            }
            try? model.queue.add(
                .addPoint(
                    name: "Corner Café", position: .init(latitude: 51.515, longitude: -0.11), validFrom: nil,
                    validUntil: nil), favorites: model.favorites)
            detent = .full
        case "select":
            selecting = true
            selection = Set(groups.prefix(1).map(\.id))
        case "area":
            if let center = model.favorites.first {
                Task {
                    // After the map has its style and framed the favorites.
                    try? await Task.sleep(for: .seconds(3))
                    startArea(purpose: .add, around: .init(latitude: center.latitude, longitude: center.longitude))
                }
            }
        case "reshape":
            if let area = model.favorites.first(where: \.isArea) {
                Task {
                    try? await Task.sleep(for: .seconds(3))
                    startArea(purpose: .relocate(area))
                }
            }
        case "history":
            model.queueMode = true
            if let first = model.favorites.first, let historyId = first.historyId {
                try? model.queue.add(.delete(first), favorites: model.favorites)
                history = HistoryTarget(historyId: historyId, focus: first.id, deleting: false)
            }
        case "relocate":
            if let first = model.favorites.first {
                relocating = Relocation(favorite: first, position: .init(latitude: first.latitude + 0.001, longitude: first.longitude))
            }
        case "point": mode = .point(.add)
        case "search": searching = true
        case "pin":
            droppedPin = model.favorites.first.map { CLLocationCoordinate2D(latitude: $0.latitude + 0.003, longitude: $0.longitude) }
        default: break
        }
    }
    #endif
}

extension String {
    var nonEmpty: String? { isEmpty ? nil : self }
}

/// The Favorites page has a batch open: the sheets' Save adds to it instead.
private struct FavoriteBatchKey: EnvironmentKey {
    static let defaultValue = false
}

extension EnvironmentValues {
    var favoriteBatch: Bool {
        get { self[FavoriteBatchKey.self] }
        set { self[FavoriteBatchKey.self] = newValue }
    }
}

// MARK: - Rows

/// A place: its name and type, its status and periods, city and country.
struct FavoriteRow: View {
    let group: FavoriteGroup
    let waiting: String?
    let calendar: Calendar
    var selected = false

    var body: some View {
        let favorite = group.representative
        let status = FavoritesList.status(favorite, at: Date())
        HStack(alignment: .top, spacing: 12) {
            Image(systemName: favorite.isArea ? "square.dashed" : "star.fill")
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(.white)
                .frame(width: 30, height: 30)
                .background(Color(GeoPulseMapView.Coordinator.favoriteColor), in: RoundedRectangle(cornerRadius: 7, style: .continuous))
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(favorite.name).font(.body.weight(selected ? .semibold : .regular)).foregroundStyle(Color(.label)).lineLimit(1)
                    if status != .active { StatusTag(text: status == .past ? "Past" : "Scheduled", color: status == .past ? .gray : .blue) }
                    if group.versions.count > 1 { StatusTag(text: "\(group.versions.count) periods", color: .purple) }
                }
                let place = [favorite.city, favorite.country].compactMap { $0 }.joined(separator: ", ")
                if !place.isEmpty { Text(place).font(.subheadline).foregroundStyle(Color(.secondaryLabel)).lineLimit(1) }
                if favorite.validFrom != nil || favorite.validUntil != nil {
                    Text(FavoriteHistoryText.period(favorite, calendar: calendar)).font(.footnote).foregroundStyle(Color(.tertiaryLabel))
                }
                if let waiting {
                    Label(waiting + " waiting", systemImage: "tray.full").font(.footnote).foregroundStyle(.orange)
                }
            }
            Spacer(minLength: 0)
        }
        .contentShape(Rectangle())
        .padding(.vertical, 2)
    }
}

private struct StatusTag: View {
    let text: String
    let color: Color
    var body: some View {
        Text(text).font(.caption2.weight(.semibold)).foregroundStyle(color)
            .padding(.horizontal, 6).padding(.vertical, 2)
            .background(color.opacity(0.16), in: Capsule())
    }
}

/// A waiting change: what it does, and why it can't be saved when it can't.
struct QueueRow: View {
    let item: FavoriteQueue.Item
    let queue: FavoriteQueue
    let favorites: [FavoritePlace]
    let calendar: Calendar

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text(FavoriteQueue.title(item.change)).font(.footnote.weight(.semibold)).foregroundStyle(.orange)
                Spacer()
            }
            Text(FavoriteQueue.name(item.change)).font(.body)
            ForEach(Array(queue.rows(item, favorites: favorites).enumerated()), id: \.offset) { _, row in
                Text(describe(row)).font(.footnote).foregroundStyle(Color(.secondaryLabel))
            }
            if let failure = queue.failures[item.id] {
                FieldProblem(text: FavoriteHistoryText.Failure(failure).localizedDescription)
            } else if let problem = queue.problem(item, favorites: favorites) {
                FieldProblem(text: problem)
            }
        }
        .padding(.vertical, 2)
    }

    private func describe(_ row: FavoriteQueue.Row) -> String {
        func period(_ snapshot: FavoriteQueue.Snapshot) -> String {
            FavoriteHistoryText.period(from: snapshot.validFrom, until: snapshot.validUntil, calendar: calendar)
        }
        func place(_ snapshot: FavoriteQueue.Snapshot) -> String {
            [snapshot.city, snapshot.country].compactMap { $0 }.joined(separator: ", ")
        }
        switch (row.before, row.after) {
        case let (nil, after?): return "New: \(after.name) · \(period(after))"
        case let (before?, nil): return "Removed: \(before.name) · \(period(before))"
        case let (before?, after?):
            var parts: [String] = []
            if before.name != after.name { parts.append("\(before.name) → \(after.name)") }
            if place(before) != place(after) {
                parts.append("\(place(before).nonEmpty ?? "No city") → \(place(after).nonEmpty ?? "No city")")
            }
            if before.validFrom != after.validFrom || before.validUntil != after.validUntil {
                parts.append("\(after.name): \(period(before)) → \(period(after))")
            }
            return parts.isEmpty ? "\(after.name): location changes" : parts.joined(separator: " · ")
        case (nil, nil): return ""
        }
    }
}

// MARK: - Map overlays

/// A cross in the middle of the map: move the map under it, then use the spot.
struct PointPickerOverlay: View {
    let title: String
    var onUse: () -> Void
    var onCancel: () -> Void

    var body: some View {
        GeometryReader { geometry in
            ZStack {
                Image(systemName: "plus")
                    .font(.system(size: 34, weight: .light))
                    .foregroundStyle(Color(GeoPulseMapView.Coordinator.favoriteColor))
                    .shadow(color: .black.opacity(0.5), radius: 2)
                    .position(x: geometry.size.width / 2, y: geometry.size.height / 2)
                    .allowsHitTesting(false)
                VStack {
                    hint("Move the map until the cross is on the spot.")
                    Spacer()
                    HStack(spacing: 12) {
                        Button("Cancel", role: .cancel, action: onCancel).buttonStyle(.bordered)
                        Button(title, action: onUse).buttonStyle(.borderedProminent)
                    }
                    .controlSize(.large)
                    .padding(10)
                    .background(.regularMaterial, in: Capsule())
                    .padding(.bottom, max(24, geometry.size.height * 0.08))
                }
                .padding(.horizontal)
            }
        }
    }
}

private func hint(_ text: String) -> some View {
    Text(text)
        .font(.subheadline.weight(.medium))
        .multilineTextAlignment(.center)
        .padding(.horizontal, 14)
        .padding(.vertical, 8)
        .background(.regularMaterial, in: Capsule())
        .padding(.top, 12)
}
