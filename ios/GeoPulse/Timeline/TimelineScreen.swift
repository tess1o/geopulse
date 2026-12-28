import SwiftUI
import TrackerCore
import os

/// Native Timeline: a full-height map with the day in a draggable bottom panel (same information and
/// layout as the web's mobile timeline, with native controls). Tapping a row focuses the map; tapping a
/// numbered marker selects its row.
struct TimelineScreen: View {
    @EnvironmentObject private var account: AccountModel
    @EnvironmentObject private var router: AppRouter
    @Environment(\.scenePhase) private var scenePhase
    @ObservedObject private var model = TimelineModel.shared
    @State private var detent: PanelDetent = .half
    @State private var pickingDate = false
    @State private var signingIn = false
    @State private var scrollTarget: String?
    /// Where the list scrolls when it appears again after a card is closed.
    @State private var pendingScroll: String?
    @State private var explaining: TimelineEntry?
    @State private var shareURL: URL?
    @State private var exportError: String?
    @State private var locate = LocateMode.off
    /// Changing it frames the selection or the whole range ("show all").
    @State private var recenterId = UUID()
    @State private var viewingPhotos: PhotoViewerItem?
    @State private var browsingNotes: NotesBrowserItem?
    /// The item a new note is being written for.
    @State private var addingNote: TimelineEntry?
    /// A new favorite: at the dropped pin, or the area picked with the frame.
    @State private var newFavorite: NewFavorite?
    @State private var editingFavorite: FavoritePlace?
    /// The item whose corrections are open.
    @State private var editingEntry: TimelineEntry?
    @State private var debugEditOp: String?
    /// A missing activity being added: in a data gap or at another time, from a point (a dropped pin).
    @State private var fillingGap: GapFillItem?

    struct GapFillItem: Identifiable {
        let id = UUID()
        let title: String
        /// The gap to start in; nil for another time.
        let gap: GapFill.Gap?
        let suggestion: CLLocationCoordinate2D?
    }
    @State private var deletingFavorite: FavoritePlace?
    @State private var favoriteError: String?
    /// The area picker's frame is over the map.
    @State private var pickingArea = false
    /// Where the area being drawn starts (the dropped pin).
    @State private var areaAround: CLLocationCoordinate2D?
    @State private var mapProxy = MapProxy()
    /// Held, not observed: it changes every frame while playing; only its bar watches it.
    @State private var replayer = TripReplayPlayer()

    struct NewFavorite: Identifiable {
        let id = UUID()
        var point: CLLocationCoordinate2D?
        var area: AreaShape?
    }
    /// The list's name filter (the filter menu's "Filter by Name…") is open above the list.
    @State private var searching = false
    /// The global search (navigation bar), with the text to start with.
    @State private var globalSearch: GlobalSearchRequest?
    /// What was picked in it: opened once the sheet has gone (a web page or another tab can't open under it).
    @State private var searchPick: GlobalSearch.Hit?

    struct GlobalSearchRequest: Identifiable {
        let id = UUID()
        var query = ""
    }
    @FocusState private var searchFocused: Bool
    /// Place, city, country and history pages pushed over the map.
    @State private var routes: [TimelineRoute] = []
    @State private var started = false

    var body: some View {
        NavigationStack(path: $routes) {
            GeometryReader { geometry in
                ZStack(alignment: .bottom) {
                    GeoPulseMapView(
                        style: MapStyle(profile: account.profile, server: AppConfig.serverURL),
                        content: model.mapContent,
                        layers: model.layers,
                        bottomInset: PanelDetent.height(detent, in: geometry.size.height),
                        topControlsHeight: MapControls.height + 10,
                        locate: $locate,
                        recenterId: recenterId,
                        onSelectStays: { ids in
                            // Several stays at the place: show the place and its visits.
                            let stays = Set(model.entries.filter { ids.contains($0.id) }.map(\.itemId))
                            if stays.count <= 1, let id = ids.first {
                                show(id)
                            } else {
                                model.showPlace(ids)
                                if detent != .half { detent = .half }
                            }
                        },
                        onSelectFavorite: { id in
                            model.selectFavorite(id)
                            if detent != .half { detent = .half }
                        },
                        onSelectRawPoint: { id in
                            model.selectRawPoint(id)
                            if detent == .collapsed { detent = .half }
                        },
                        onSelectPhotos: { ids in
                            let photos = model.photos.filter { ids.contains($0.id) }
                            if !photos.isEmpty { viewingPhotos = PhotoViewerItem(photos: photos, start: 0) }
                        },
                        onSelectNotes: { ids in
                            let notes = model.notes.filter { ids.contains($0.id) }
                            if !notes.isEmpty { browsingNotes = NotesBrowserItem(notes: notes) }
                        },
                        onLongPress: { coordinate in
                            guard !pickingArea else { return }
                            model.dropPin(at: coordinate)
                            if detent != .half { detent = .half }
                        },
                        onLongPressFavorite: { id in
                            guard !pickingArea else { return }
                            model.selectFavorite(id)
                            if detent != .half { detent = .half }
                        },
                        proxy: mapProxy
                    )
                    .ignoresSafeArea(edges: .bottom)
                    .overlay(alignment: .topTrailing) {
                        if !pickingArea {
                            MapControls(
                                layers: $model.layers, locate: $locate, loading: model.layerLoading,
                                photosAvailable: model.immichEnabled, multiDay: model.dayCount > 1,
                                dayColorsOn: model.dayColorsOn, routeAvailable: model.routeAvailable,
                                buildingsAvailable: MapStyle(profile: account.profile, server: AppConfig.serverURL).isVector,
                                buildingsOn: model.buildings3D,
                                showAllLabel: showAllLabel,
                                onShowAll: { recenterId = UUID() }
                            )
                            .padding(.top, 10)
                            .padding(.trailing, 10)
                            // At full height the panel covers the map: the controls would only peek out.
                            .opacity(detent == .full ? 0 : 1)
                            .allowsHitTesting(detent != .full)
                            .accessibilityHidden(detent == .full)
                            .animation(.easeInOut(duration: 0.2), value: detent)
                        }
                    }
                    .overlay {
                        if pickingArea {
                            AreaEditorOverlay(
                                proxy: mapProxy, around: areaAround, title: "Next",
                                onUse: { shape in
                                    pickingArea = false
                                    newFavorite = NewFavorite(area: shape)
                                }, onCancel: { pickingArea = false })
                        }
                    }
                    .overlay(alignment: .top) {
                        if let note = mapNote, !pickingArea {
                            MapNote(text: note).padding(.top, 10).padding(.horizontal, 70)
                        }
                    }

                    BottomPanel(detent: $detent, availableHeight: geometry.size.height) {
                        panelHeader
                            .environment(\.stayBadgeTint, model.selectedEntry.flatMap { model.dayColor(of: $0) })
                    } content: {
                        panelContent
                    }
                    .environment(\.stayNumbersShown, model.dayCount == 1)
                    // The area picker uses the whole map.
                    .opacity(pickingArea ? 0 : 1)
                    .allowsHitTesting(!pickingArea)
                }
            }
            .navigationTitle(title)
            .navigationBarTitleDisplayMode(.inline)
            .navigationDestination(for: TimelineRoute.self) { route in destination(route) }
            // Pickers in the sheets follow the user's clock and date order.
            .environment(\.locale, Formatting.locale)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button(model.dayCount == 1 ? "Previous day" : "Previous days", systemImage: "chevron.left") {
                        Task { await model.shift(days: -1) }
                    }
                }
                ToolbarItem(placement: .principal) {
                    // Looks tappable: a calendar icon and a chevron next to the date open the day/range picker.
                    Button {
                        pickingDate = true
                    } label: {
                        HStack(spacing: 6) {
                            Image(systemName: "calendar").font(.subheadline.weight(.semibold)).foregroundStyle(Color.accentColor)
                            Text(title).font(.headline).foregroundStyle(Color(.label))
                            Image(systemName: "chevron.down").font(.caption.weight(.bold)).foregroundStyle(Color(.secondaryLabel))
                        }
                        .padding(.horizontal, 12)
                        .padding(.vertical, 6)
                        .background(Color(.tertiarySystemFill), in: Capsule())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Choose days, \(title)")
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button(model.dayCount == 1 ? "Next day" : "Next days", systemImage: "chevron.right") {
                        Task { await model.shift(days: 1) }
                    }
                    .disabled(model.reachesToday)
                }
                // Like the web's navbar search: everything you've been to, your periods and pages.
                ToolbarItem(placement: .topBarTrailing) {
                    Button("Search", systemImage: "magnifyingglass") { globalSearch = GlobalSearchRequest() }
                }
            }
            .sheet(
                item: $globalSearch,
                onDismiss: {
                    if let hit = searchPick {
                        searchPick = nil
                        open(hit)
                    }
                }
            ) { request in
                GlobalSearchView(initialQuery: request.query, labels: model.labels, calendar: model.calendar) { searchPick = $0 }
            }
            .sheet(isPresented: $pickingDate) { datePicker }
            .sheet(isPresented: $signingIn) { SignInFlow() }
            .sheet(item: $explaining) { entry in
                ExplanationSheet(entry: entry, calendar: model.calendar)
                    .presentationDetents([.large])
            }
            .shareSheet($shareURL)
            .fullScreenCover(item: $viewingPhotos) { item in PhotoViewer(item: item, calendar: model.calendar) }
            .sheet(item: $browsingNotes) { item in
                NotesBrowser(
                    item: item, calendar: model.calendar, current: { model.notes },
                    onUpdate: { try await model.updateNote($0, title: $1, content: $2) },
                    onDelete: { try await model.deleteNote($0) }
                )
                .presentationDetents([.medium, .large])
            }
            .sheet(item: $newFavorite) { draft in
                AddFavoriteSheet(isArea: draft.area != nil, calendar: model.calendar) { name, from, until in
                    if let area = draft.area {
                        try await model.addFavoriteArea(name: name, shape: area, from: from, until: until)
                    } else if let point = draft.point {
                        try await model.addFavoritePoint(name: name, at: point, from: from, until: until)
                    }
                    // Show what was added.
                    if !model.layers.favorites { model.layers.favorites = true }
                }
            }
            .sheet(item: $fillingGap) { item in
                GapFillSheet(
                    title: item.title, gaps: model.gaps, initial: item.gap,
                    rangeStart: model.day, rangeEnd: model.rangeEnd,
                    around: { model.placesAround($0) },
                    suggestion: item.suggestion, calendar: model.calendar,
                    onSave: { try await model.saveCorrection($0) })
            }
            .sheet(item: $editingEntry) { entry in
                EditItemSheet(
                    entry: entry, neighbours: model.neighbours(of: entry), calendar: model.calendar, model: model,
                    onSave: { try await model.saveCorrection($0) },
                    startWith: debugEditOp)
            }
            .sheet(item: $editingFavorite) { favorite in
                EditFavoriteSheet(favorite: favorite, calendar: model.calendar) { name, city, country, scope in
                    do {
                        try await model.editFavorite(favorite, name: name, city: city, country: country, scope: scope)
                    } catch {
                        // The sheet keeps the typed text; a 409 loads the current revision for the next try.
                        await model.reloadFavoritesAfterFailure(error)
                        throw error
                    }
                }
            }
            .confirmationDialog(
                deletingFavorite.map { "Delete \"\($0.name)\"?" } ?? "",
                isPresented: Binding(get: { deletingFavorite != nil }, set: { if !$0 { deletingFavorite = nil } }),
                titleVisibility: .visible, presenting: deletingFavorite
            ) { favorite in
                if favorite.hasOtherPeriods(in: model.favorites), let historyId = favorite.historyId {
                    // Like the web: a place with other periods is changed in its history.
                    Button("Choose in Its Periods…") {
                        routes.append(.favoriteHistory(id: historyId, focus: favorite.id, deleting: true))
                    }
                } else {
                    Button("Delete Favorite", role: .destructive) {
                        Task {
                            do { try await model.deleteFavorite(favorite) } catch {
                                await model.reloadFavoritesAfterFailure(error)
                                favoriteError = error.localizedDescription
                            }
                        }
                    }
                }
            } message: { favorite in
                Text(
                    favorite.hasOtherPeriods(in: model.favorites)
                        ? "This place has other periods. Delete this one from its history so the others stay right."
                        : "Visits here get their address names again, and GeoPulse updates your timeline.")
            }
            .alert(
                "Couldn't change the favorite",
                isPresented: Binding(
                    get: { favoriteError != nil },
                    set: { if !$0 { favoriteError = nil } })
            ) {
                Button("OK", role: .cancel) {}
            } message: {
                Text(favoriteError ?? "")
            }
            .sheet(item: $addingNote) { entry in
                NoteEditorView(heading: "New Note", memos: model.memos?.isOn == true ? model.memos : nil) {
                    title, content, destination, visibility in
                    var draft = NoteDraft.attached(to: entry, title: title, content: content)
                    draft.destination = destination
                    draft.visibility = visibility
                    try await model.saveNote(draft)
                }
            }
            .alert(
                "Couldn't export the GPX",
                isPresented: Binding(
                    get: { exportError != nil },
                    set: { if !$0 { exportError = nil } })
            ) {
                Button("OK", role: .cancel) {}
            } message: {
                Text(exportError ?? "")
            }
            .task {
                // The root appears again whenever a pushed page closes: start up only once (a second load here
                // would cancel the one opening a stay from that page).
                guard !started else { return }
                started = true
                replayer.proxy = mapProxy
                await model.load()
                await applyDebugArguments()
                // Another tab asked for something before the Timeline was first shown.
                if let request = router.timelineRequest { handle(request) }
            }
            .onChange(of: router.timelineRequest) { _, request in
                if started, let request { handle(request) }
            }
            // The app runs for days in the background: reload what is shown when it is seen again, after this
            // iPhone uploads, and while it stays open (TimelineRefresh decides whether it is due).
            .onChange(of: scenePhase) { _, phase in
                if phase == .active { refreshIfShown(.foreground) }
            }
            .onChange(of: router.tab) { _, tab in
                if tab == .timeline { refreshIfShown(.tabShown) }
            }
            // Only the upload time: observing the whole tracker would redraw the page on every fix.
            .onReceive(TrackerController.shared.$uploadStatus.map(\.lastSuccessAt).removeDuplicates().dropFirst()) {
                _ in refreshIfShown(.upload)
            }
            .task(id: scenePhase == .active && router.tab == .timeline) {
                guard scenePhase == .active, router.tab == .timeline else { return }
                while !Task.isCancelled {
                    try? await Task.sleep(for: .seconds(TimelineRefresh.minInterval))
                    guard !Task.isCancelled else { return }
                    await model.refreshIfStale(.tick)
                }
            }
            // The replay belongs to the trip in the card.
            .onChange(of: model.selectedId) { replayer.stop() }
            .onChange(of: account.identity) { old, new in
                // A different account or server: nothing loaded for the old one may stay, sheets included.
                globalSearch = nil
                searchPick = nil
                explaining = nil
                shareURL = nil
                viewingPhotos = nil
                browsingNotes = nil
                addingNote = nil
                // Nothing started for the old account may save under the new one.
                editingEntry = nil
                fillingGap = nil
                newFavorite = nil
                editingFavorite = nil
                deletingFavorite = nil
                routes = []
                pickingArea = false
                PhotoLoader.shared.clear()
                exportError = nil
                if old != nil { model.reset() }
                if new != nil || old != nil { Task { await model.load(force: true) } }
            }
        }
        .environment(\.timelineNavigation, navigation)
    }

    private func refreshIfShown(_ trigger: TimelineRefresh.Trigger) {
        guard started, scenePhase == .active, router.tab == .timeline else { return }
        Task { await model.refreshIfStale(trigger) }
    }

    /// How the panel and the pushed pages open pages and go back to a stay.
    private var navigation: TimelineNavigation {
        TimelineNavigation(
            open: { routes.append($0) },
            showStay: { id, start in handle(.stay(id, start)) },
            close: { routes = [] })
    }

    /// A stay or days asked for by a page or another tab: the pages close and the Timeline shows it.
    private func handle(_ request: AppRouter.TimelineRequest) {
        router.timelineRequest = nil
        routes = []
        if detent != .half { detent = .half }
        switch request {
        case let .stay(id, start): Task { await model.showVisit(serverId: id, at: start) }
        case let .days(from, to): Task { await model.show(from: from, to: to) }
        }
    }

    /// A search result: a place, city or country page, a label's days, or a page (another tab, or the web UI).
    private func open(_ hit: GlobalSearch.Hit) {
        switch hit.target {
        case let .place(ref): routes.append(.place(ref))
        case let .city(name): routes.append(.city(name))
        case let .country(name): routes.append(.country(name))
        case let .label(label):
            routes = []
            if detent != .half { detent = .half }
            Task { await model.show(label: label) }
        case let .page(.web(path)): router.openWeb(path)
        case let .page(.admin(page)):
            switch page {
            case .overview: routes.append(.admin(.overview))
            case .settings: routes.append(.admin(.settings))
            case .backups: routes.append(.admin(.backups))
            case .users: routes.append(.admin(.users))
            case .invitations: routes.append(.admin(.invitations))
            case .oidcProviders: routes.append(.admin(.oidcProviders))
            case .auditLogs: routes.append(.admin(.auditLogs))
            case .campaigns: routes.append(.admin(.campaigns))
            }
        case let .page(.app(screen)):
            switch screen {
            case .timeline: routes = []
            case .gpsData: routes.append(.gpsData)
            case .geocoding: routes.append(.geocoding)
            case .favorites: routes.append(.favorites)
            case .sharedLinks: routes.append(.sharedLinks)
            case .openSharedLink: routes.append(.openSharedLink)
            case .settings: routes.append(.settings)
            case .tracking: routes.append(.tracking)
            case .trackingSettings: routes.append(.trackingSettings)
            case .log: routes.append(.log)
            case .timelinePreferences: routes.append(.timelinePreferences)
            case .geofences: routes.append(.geofences)
            case .dataExportImport: routes.append(.dataExportImport)
            case .friends: router.tab = .friends
            case .trips: router.tab = .trips
            case .dashboard, .places, .journeys, .rewind:
                // The Insights tab shows the section it stored.
                if let section = InsightsSection(rawValue: screen.rawValue) {
                    UserDefaults.standard.set(section.rawValue, forKey: "insightsSection")
                }
                router.tab = .insights
            }
        }
    }

    private func destination(_ route: TimelineRoute) -> some View {
        TimelineRouteDestination(route: route, model: model)
    }

    private var showAllLabel: String {
        if model.selectedId != nil || model.selectedPlaceIds != nil || model.mapPick != nil { return "Show Selection" }
        return model.dayCount == 1 ? "Show Whole Day" : "Show All \(model.dayCount) Days"
    }

    /// Edits an item; a data gap is filled in instead (the whole gap, like the web's gap card).
    private func edit(_ entry: TimelineEntry) {
        if entry.apiKind == .dataGap {
            guard entry.canFill else { return }
            fillingGap = GapFillItem(
                title: "Fill In", gap: GapFill.Gap(id: entry.itemId, start: entry.start, end: entry.end),
                suggestion: nil)
        } else {
            editingEntry = entry
        }
    }

    /// The map's "Add missing activity…": offered on every map like the web, in the only gap or at a time the
    /// user sets.
    private func addMissingActivity(at pin: CLLocationCoordinate2D) {
        fillingGap = GapFillItem(title: "Add Missing Activity", gap: GapFill.initialGap(model.gaps), suggestion: pin)
    }

    /// The area editor: the panel steps aside and the shape starts around the pin, at street zoom.
    private func startAreaPicker(around pin: CLLocationCoordinate2D) {
        areaAround = pin
        pickingArea = true
    }

    /// Says when the map doesn't show everything a layer asked for.
    private var mapNote: String? {
        if let rebuild = model.rebuild {
            if let failed = rebuild.failed { return failed }
            return "Updating your timeline… \(rebuild.percent.map { "\($0)%" } ?? "")"
        }
        if let error = model.layerError { return "Couldn't load the layer: \(error)" }
        if model.pendingMatches > 0 {
            return model.pendingMatches == 1 ? "Matching a trip to roads…" : "Matching \(model.pendingMatches) trips to roads…"
        }
        if model.layers.rawPoints, let raw = model.rawPoints, raw.limited {
            return "\(raw.points.count.formatted()) of \(raw.totalCount.formatted()) GPS points"
        }
        return nil
    }

    private var title: String {
        if model.isToday { return "Today" }
        if model.dayCount == 1 { return Formatting.day(model.day, in: model.calendar) }
        return Formatting.range(from: model.day, to: model.lastDay, in: model.calendar)
    }

    /// Screenshots in the simulator (debug builds only): `-debugDay 2026-03-16 -debugSelect 2
    /// -debugPanel full -debugExplain YES`.
    /// Screenshots and simulator checks: `-debugDay 2026-03-16 -debugSelect 2 …` (see `TimelineDebugLaunch`).
    private func applyDebugArguments() async {
        #if DEBUG
        let launch = TimelineDebugLaunch()
        if let range = launch.range(in: model.calendar) { await model.show(from: range.from, to: range.to) }
        if let index = launch.int("debugSelect"), model.entries.indices.contains(index) {
            show(model.entries[index].id)
            if launch.flag("debugExplain") { explaining = model.entries[index] }
        }
        if launch.flag("debugPicker") { pickingDate = true }
        if let layers = launch.layers { model.layers = layers }
        await model.loadLayers()
        // A load started by `load()` may still be running; this call doesn't wait for it.
        for _ in 0..<50 where model.loadingAnything { try? await Task.sleep(for: .milliseconds(100)) }
        if let seconds = launch.double("debugReplay"), let entry = model.selectedEntry, let replay = model.replay(for: entry) {
            replayer.start(replay, entryId: entry.id)
            replayer.pause()
            replayer.seek(seconds)
        }
        if let query = launch.string("debugSearch") {
            model.filter.query = query
            searching = true
        }
        if let query = launch.string("debugGlobalSearch") { globalSearch = GlobalSearchRequest(query: query) }
        let filtered = launch.hiding(in: model.filter)
        if filtered != model.filter { model.filter = filtered }
        if let pin = launch.coordinate("debugDropPin") {
            model.dropPin(at: pin)
            try? await Task.sleep(for: .seconds(1.5))
            if launch.flag("debugAreaPicker"), let pin = model.droppedPin { startAreaPicker(around: pin) }
            if launch.flag("debugNewFavorite") { newFavorite = NewFavorite(point: model.droppedPin) }
            if launch.flag("debugAddActivity"), let pin = model.droppedPin { addMissingActivity(at: pin) }
            if let name = launch.string("debugCreateFavorite"), let pin = model.droppedPin {
                // The add-favorite sheet's save, without typing: exercises the rebuild that follows.
                Task { try? await model.addFavoritePoint(name: name, at: pin, from: nil, until: nil) }
            }
        }
        if let id = launch.int64("debugEditFavorite"), let favorite = model.favorites.first(where: { $0.id == id }) {
            model.selectFavorite(id)
            if launch.flag("debugEditSheet") { editingFavorite = favorite }
        }
        // The card's previous/next arrows, after the selection's camera move: `-debugSelect 2 -debugStep 1`.
        if let offset = launch.int("debugStep") {
            try? await Task.sleep(for: .seconds(2))
            model.step(offset)
        }
        debugEditOp = launch.string("debugEditOp")
        if let index = launch.int("debugEdit"), model.entries.indices.contains(index) { edit(model.entries[index]) }
        if launch.flag("debugNotes"), !model.notes.isEmpty { browsingNotes = NotesBrowserItem(notes: model.notes) }
        if let index = launch.int("debugAddNote"), model.entries.indices.contains(index) { addingNote = model.entries[index] }
        if let index = launch.int("debugPhoto"), model.photos.indices.contains(index) {
            viewingPhotos = PhotoViewerItem(photos: model.photos, start: index)
        }
        if let id = launch.int64("debugFavorite") { model.selectFavorite(id) }
        if let index = launch.int("debugRawPoint"), let points = model.rawPoints?.points,
            points.indices.contains(index), let id = points[index].id
        {
            model.selectRawPoint(id)
        }
        if let index = launch.int("debugPlace"), model.entries.indices.contains(index),
            let marker = model.mapContent.stays.first(where: { $0.ids.contains(model.entries[index].id) })
        {
            model.showPlace(marker.ids)
            if let visit = launch.int("debugPlaceVisit"), model.placeVisits.indices.contains(visit) {
                model.selectFromPlace(model.placeVisits[visit].id)
            }
        }
        switch launch.route {
        case let .page(route)?: routes = [route]
        case let .history(id, deleting)?:
            if let favorite = try? await model.favorite(id: id), let historyId = favorite.historyId {
                routes = [.favoriteHistory(id: historyId, focus: id, deleting: deleting)]
            }
        case nil: break
        }
        switch launch.string("debugPanel") {
        case "collapsed": detent = .collapsed
        case "full": detent = .full
        default: break
        }
        #endif
    }

    /// Select an item: the map frames it and the panel shows its card.
    /// Half height keeps both the card and the selected place on the map in view.
    private func show(_ id: String) {
        model.select(id)
        if detent != .half { detent = .half }
    }

    private func closeDetail() {
        pendingScroll = model.selectedId ?? pendingScroll
        model.clearSelection()
    }

    private func exportGPX(_ entry: TimelineEntry) {
        let identity = account.identity
        Task {
            do {
                let url = try await TimelineActions.exportGPX(entry)
                // The account changed while downloading: don't offer the old account's file.
                guard account.identity == identity else { return }
                shareURL = url
            } catch {
                guard account.identity == identity else { return }
                account.handle(error)
                exportError = error.localizedDescription
            }
        }
    }

    // MARK: - Panel

    @ViewBuilder
    private var panelHeader: some View {
        if let pin = model.droppedPin {
            DroppedPinHeader(coordinate: pin, onClose: closeDetail)
        } else if let favorite = model.selectedFavorite {
            let visits = model.visits(of: favorite)
            FavoriteHeader(
                favorite: favorite, visits: visits.count, timeInRange: model.timeInRange(of: visits),
                singleDay: model.dayCount == 1, onClose: closeDetail)
        } else if let point = model.selectedRawPoint {
            GpsPointHeader(point: point, calendar: model.calendar, onClose: closeDetail)
        } else if model.selectedPlaceIds != nil {
            PlaceVisitsHeader(
                visits: model.placeVisits, timeInRange: model.placeTimeInRange,
                singleDay: model.dayCount == 1, onClose: closeDetail)
        } else if let entry = model.selectedEntry, let index = model.selectedIndex {
            EntryDetailHeader(
                entry: entry, canGoBack: index > 0, canGoForward: index < model.visibleEntries.count - 1,
                backTitle: model.returnPlaceName, onBack: { model.backToPlace() },
                onStep: { model.step($0) }, onClose: closeDetail)
        } else if let summary = model.shownSummary, model.state == .loaded, !model.entries.isEmpty {
            HStack(spacing: 4) {
                DaySummaryView(summary: summary).frame(maxWidth: .infinity)
                TimelineFilterMenu(filter: $model.filter, movements: model.movements, onFilterByName: startNameFilter)
            }
        } else if model.state == .loading {
            ProgressView().frame(height: 22)
        } else {
            Text(model.state == .signedOut ? "Signed out" : "No timeline")
                .font(.subheadline).foregroundStyle(.secondary)
        }
    }

    @ViewBuilder
    private var panelContent: some View {
        switch model.state {
        case .signedOut:
            ContentUnavailableView {
                Label("Sign in to see your timeline", systemImage: "person.crop.circle.badge.exclamationmark")
            } description: {
                Text("Tracking keeps running; only reading your timeline needs a sign-in.")
            } actions: {
                Button("Sign in") { signingIn = true }.buttonStyle(.borderedProminent)
            }
        case .failed(let message):
            ContentUnavailableView {
                Label("Couldn't load the timeline", systemImage: "exclamationmark.triangle")
            } description: {
                Text(message)
            } actions: {
                Button("Try again") { Task { await model.load(force: true) } }
            }
        case .idle:
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        case .loading where model.entries.isEmpty:
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        default:
            if let pin = model.droppedPin {
                DroppedPinView(
                    lookup: model.lookup, failed: model.lookupFailed, calendar: model.calendar,
                    onAddFavorite: { newFavorite = NewFavorite(point: pin) },
                    onAddArea: { startAreaPicker(around: pin) },
                    onAddActivity: { addMissingActivity(at: pin) },
                    onOpenFavorite: { id in
                        if !model.layers.favorites { model.layers.favorites = true }
                        Task {
                            await model.loadLayers()
                            model.selectFavorite(id)
                        }
                    },
                    onOpenVisit: { visit in
                        Task { await model.showVisit(serverId: visit.id, at: visit.timestamp) }
                    },
                    coordinate: pin,
                    streetView: account.profile?.panoramaxViewer(latitude: pin.latitude, longitude: pin.longitude))
            } else if let favorite = model.selectedFavorite {
                FavoriteDetailView(
                    favorite: favorite, visits: model.visits(of: favorite), calendar: model.calendar,
                    onSelect: { show($0) },
                    onEdit: { editingFavorite = favorite },
                    onDelete: { deletingFavorite = favorite })
            } else if let point = model.selectedRawPoint {
                GpsPointDetailView(point: point)
            } else if model.selectedPlaceIds != nil {
                PlaceVisitsView(
                    visits: model.placeVisits, calendar: model.calendar,
                    onSelect: { model.selectFromPlace($0) })
            } else if let entry = model.selectedEntry {
                let photos = model.photos(for: entry)
                EntryDetailView(
                    entry: entry, calendar: model.calendar,
                    onExplain: { explaining = entry }, onExportGPX: { exportGPX(entry) },
                    photos: photos,
                    onOpenPhoto: { viewingPhotos = PhotoViewerItem(photos: photos, start: $0) },
                    speedColors: entry.isCarTrip ? model.appearance.speedBandColors : nil,
                    notes: model.notes(for: entry),
                    roadMatch: model.matching(for: entry),
                    routeMode: model.layers.route,
                    onOpenNote: { browsingNotes = NotesBrowserItem(notes: [$0]) },
                    onAddNote: { addingNote = entry },
                    onEdit: { edit(entry) },
                    replay: model.replay(for: entry),
                    player: replayer,
                    onReplay: { if detent == .full { detent = .half } }
                )
                .id(entry.id)
            } else if model.entries.isEmpty {
                ContentUnavailableView(
                    "Nothing on this day", systemImage: "calendar",
                    description: Text("New points show up once GeoPulse has processed them."))
            } else {
                VStack(spacing: 0) {
                    if searching || !model.filter.query.isEmpty { searchField }
                    if model.visibleDays.allSatisfy({ $0.entries.isEmpty }) {
                        if model.filter.isSearching {
                            // The filter only looks at the shown days; the global search looks everywhere.
                            let text = model.filter.query.trimmingCharacters(in: .whitespaces)
                            ContentUnavailableView {
                                Label("Nothing Here Matches \"\(text)\"", systemImage: "magnifyingglass")
                            } description: {
                                Text("The filter only looks at \(model.dayCount == 1 ? "this day" : "these days").")
                            } actions: {
                                Button("Search Everywhere") { globalSearch = GlobalSearchRequest(query: text) }
                                    .buttonStyle(.borderedProminent)
                                Button("Clear Filters") { clearFilters() }
                            }
                        } else {
                            ContentUnavailableView {
                                Label("Nothing matches", systemImage: "line.3.horizontal.decrease.circle")
                            } description: {
                                Text("The filters hide everything on \(model.dayCount == 1 ? "this day" : "these days").")
                            } actions: {
                                Button("Clear Filters") { clearFilters() }
                            }
                        }
                    } else {
                        list
                    }
                }
            }
        }
    }

    /// The filter menu's "Filter by Name…": the field opens over the list, the panel at full height for the keyboard.
    private func startNameFilter() {
        searching = true
        detent = .full
        searchFocused = true
    }

    /// The list's name filter (the web's filter popover field): a clear button in the field, Cancel next to it. The
    /// rows narrow as you type; the global search is the navigation bar's.
    private var searchField: some View {
        HStack(spacing: 10) {
            HStack(spacing: 6) {
                Image(systemName: "magnifyingglass").foregroundStyle(Color(.secondaryLabel))
                TextField("Filter by place or movement", text: $model.filter.query)
                    .focused($searchFocused)
                    .submitLabel(.search)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                if !model.filter.query.isEmpty {
                    Button {
                        model.filter.query = ""
                    } label: {
                        Image(systemName: "xmark.circle.fill").foregroundStyle(Color(.tertiaryLabel))
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Clear text")
                }
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 8)
            .background(Color(.tertiarySystemFill), in: RoundedRectangle(cornerRadius: 10))
            Button("Cancel") {
                model.filter.query = ""
                searching = false
                searchFocused = false
            }
        }
        .padding(.horizontal)
        .padding(.top, 8)
        .padding(.bottom, 4)
        // Typing needs the room above the keyboard.
        .onChange(of: searchFocused) { _, focused in
            if focused, detent != .full { detent = .full }
        }
    }

    private func clearFilters() {
        model.filter = TimelineFilter()
        searching = false
        searchFocused = false
    }

    private var list: some View {
        let days = model.visibleDays
        let dayColors = model.dayColorsOn ? model.appearance.dayColors(count: model.dayCount) : nil
        let labelsByDay = model.labelsByDay(days)
        return ScrollViewReader { proxy in
            List {
                if days.count == 1, let labels = labelsByDay.first {
                    if !labels.isEmpty {
                        LabelChips(labels: labels) { label in Task { await model.show(label: label) } }
                            .listRowBackground(Color.clear)
                            .listRowSeparator(.hidden)
                    }
                    rows(days[0].entries)
                } else {
                    // One section per day, its header pinned while scrolling.
                    ForEach(Array(days.enumerated()), id: \.element.start) { index, day in
                        if !day.entries.isEmpty {
                            Section {
                                rows(day.entries)
                                    .environment(\.stayBadgeTint, dayColors.map { Color(hex: $0[min(index, $0.count - 1)]) })
                            } header: {
                                DayHeader(
                                    day: day, calendar: model.calendar,
                                    color: dayColors.map { $0[min(index, $0.count - 1)] },
                                    labels: labelsByDay[index],
                                    onLabel: { label in Task { await model.show(label: label) } })
                            }
                        }
                    }
                }
            }
            .listStyle(.plain)
            .scrollContentBackground(.hidden)
            .refreshable { await model.refresh() }
            .onChange(of: scrollTarget) { _, target in
                guard let target else { return }
                withAnimation { proxy.scrollTo(target, anchor: .top) }
                scrollTarget = nil
            }
            .onAppear {
                // Back from a card: show the row that was open.
                guard let target = pendingScroll else { return }
                pendingScroll = nil
                DispatchQueue.main.async { proxy.scrollTo(target, anchor: .center) }
            }
        }
    }

    private func rows(_ entries: [TimelineEntry]) -> some View {
        ForEach(entries) { entry in
            Button {
                show(entry.id)
            } label: {
                TimelineRow(
                    entry: entry, calendar: model.calendar, photoCount: model.visiblePhotos(for: entry).count,
                    noteCount: model.visibleNotes(for: entry).count)
            }
            .buttonStyle(.plain)
            .id(entry.id)
            .listRowBackground(Color.clear)
            .contextMenu { menu(for: entry) }
        }
    }

    /// Long-press menu: the web card menu's actions.
    @ViewBuilder
    private func menu(for entry: TimelineEntry) -> some View {
        Button("Show on Map", systemImage: "map") { show(entry.id) }
        Button("Add Note", systemImage: "square.and.pencil") { addingNote = entry }
        Button(
            entry.isStay ? "Why This Stay?" : entry.isTrip ? "Why This Trip?" : "Why a Data Gap?",
            systemImage: "questionmark.circle"
        ) { explaining = entry }
        .disabled(entry.serverId == nil)
        if entry.isStay, let place = PlaceRef(favoriteId: entry.favoriteId, geocodingId: entry.geocodingId) {
            Button("About This Place", systemImage: "mappin.and.ellipse") { routes.append(.place(place)) }
        }
        if let city = entry.city {
            Button("About \(city)", systemImage: "building.2") { routes.append(.city(city)) }
        }
        if let country = entry.country {
            Button("About \(country)", systemImage: "globe") { routes.append(.country(country)) }
        }
        if entry.isStay {
            Button("Open in Maps", systemImage: "map.circle") { TimelineActions.openInMaps(entry) }
        }
        if entry.apiKind != .dataGap {
            Button("Export as GPX", systemImage: "square.and.arrow.up") { exportGPX(entry) }
                .disabled(entry.serverId == nil)
        }
        if entry.canFill || entry.apiKind != .dataGap {
            Divider()
            Button(entry.apiKind == .dataGap ? "Fill In…" : "Edit…", systemImage: "pencil") { edit(entry) }
        }
    }

    private var datePicker: some View {
        RangePickerView(
            calendar: model.calendar, start: model.day, end: model.lastDay,
            labels: TimelineLabel.presets(model.labels)
        ) { from, to in
            Task { await model.show(from: from, to: to) }
        }
        .presentationDetents([.medium, .large])
    }
}

// MARK: - Bottom panel

enum PanelDetent: CaseIterable {
    case collapsed, half, full

    static func height(_ detent: PanelDetent, in available: CGFloat) -> CGFloat {
        switch detent {
        case .collapsed: return 88
        case .half: return available * 0.45
        case .full: return available * 0.9
        }
    }
}

// MARK: - Rows

/// A day's section header in a multi-day range: the date and its totals.
private struct DayHeader: View {
    let day: TimelineDay
    let calendar: Calendar
    /// The day's path color, when the map shows day colors.
    var color: String?
    var labels: [TimelineLabel] = []
    var onLabel: (TimelineLabel) -> Void = { _ in }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                if let color {
                    Capsule().fill(Color(hex: color)).frame(width: 14, height: 5).accessibilityHidden(true)
                }
                Text(Formatting.day(day.start, in: calendar)).font(.subheadline.weight(.semibold))
                Spacer()
                Text(totals).font(.caption).foregroundStyle(Color(.secondaryLabel)).monospacedDigit()
            }
            if !labels.isEmpty { LabelChips(labels: labels, onTap: onLabel) }
        }
        .padding(.vertical, 4)
    }

    private var totals: String {
        var parts: [String] = []
        if day.summary.distanceMeters > 0 { parts.append(Formatting.distance(day.summary.distanceMeters)) }
        if day.summary.stays > 0 { parts.append(day.summary.stays == 1 ? "1 stay" : "\(day.summary.stays) stays") }
        return parts.joined(separator: " · ")
    }
}

struct DaySummaryView: View {
    let summary: DaySummary

    var body: some View {
        HStack(spacing: 16) {
            if summary.distanceMeters > 0 || summary.movingSeconds > 0 {
                Label(Formatting.distance(summary.distanceMeters), systemImage: "point.topleft.down.to.point.bottomright.curvepath")
                Label(Formatting.duration(summary.movingSeconds), systemImage: "timer")
            }
            if summary.stays > 0 {
                Label(summary.stays == 1 ? "1 stay" : "\(summary.stays) stays", systemImage: "mappin.and.ellipse")
            }
            if summary.distanceMeters == 0 && summary.stays == 0 {
                Text("No stays or trips").foregroundStyle(.secondary)
            }
        }
        .font(.subheadline.weight(.medium))
        .labelStyle(.titleAndIcon)
        .lineLimit(1)
        .minimumScaleFactor(0.8)
    }
}

struct TimelineRow: View {
    let entry: TimelineEntry
    let calendar: Calendar
    var photoCount = 0
    var noteCount = 0

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            badge
            VStack(alignment: .leading, spacing: 3) {
                if entry.startsBeforeDay {
                    (Text(Image(systemName: "moon.fill")) + Text(" Continued from \(Formatting.dayAndTime(entry.start, in: calendar))"))
                        .font(.caption).foregroundStyle(.secondary)
                }
                HStack(alignment: .firstTextBaseline) {
                    Text(title).font(.body.weight(.semibold)).lineLimit(2)
                    Spacer(minLength: 4)
                    if let weather = entry.weather { WeatherChip(weather: weather) }
                }
                if let subtitle { Text(subtitle).font(.subheadline).foregroundStyle(.secondary).lineLimit(1) }
                HStack(spacing: 8) {
                    Text(timeLine)
                    if photoCount > 0 {
                        (Text(Image(systemName: "photo")) + Text(" \(photoCount)"))
                            .accessibilityLabel(photoCount == 1 ? "1 photo" : "\(photoCount) photos")
                    }
                    if noteCount > 0 {
                        (Text(Image(systemName: "note.text")) + Text(" \(noteCount)"))
                            .accessibilityLabel(noteCount == 1 ? "1 note" : "\(noteCount) notes")
                    }
                }
                .font(.footnote).foregroundStyle(.secondary).monospacedDigit()
                if entry.startsBeforeDay || entry.endsAfterDay, entry.apiKind != .dataGap {
                    Text("Total \(Formatting.duration(entry.duration))").font(.footnote).foregroundStyle(.secondary)
                }
                if entry.endsAfterDay {
                    (Text(Image(systemName: "arrow.turn.down.right")) + Text(" Continues into the next day"))
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
        }
        .padding(.vertical, 6)
        .contentShape(Rectangle())
    }

    @ViewBuilder
    private var badge: some View {
        switch entry.kind {
        case .stay:
            StayBadge(number: entry.stayNumber)
        case let .trip(movement, _, _, _, _, _):
            Image(systemName: Formatting.movementIcon(movement))
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(.orange)
                .frame(width: 32, height: 32)
                .background(Color.orange.opacity(0.15), in: Circle())
        case .gap:
            Image(systemName: entry.gapIcon)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(.secondary)
                .frame(width: 32, height: 32)
                .background(Color.secondary.opacity(0.15), in: Circle())
        }
    }

    private var title: String { entry.title }

    private var subtitle: String? {
        switch entry.kind {
        case let .stay(_, place, _, _): return place
        case let .trip(_, distance, _, _, _, _): return Formatting.distance(distance)
        case .gap: return entry.likelyStaySubtitle
        }
    }

    private var timeLine: String {
        let range =
            "\(Formatting.time(entry.visibleStart, in: calendar, zone: entry.startZone)) – "
            + "\(Formatting.time(entry.visibleEnd, in: calendar, zone: entry.endZone))"
        let prefix = entry.startsBeforeDay || entry.endsAfterDay ? "On this day " : ""
        return "\(prefix)\(range) · \(Formatting.duration(entry.visibleDuration))"
    }
}

private struct WeatherChip: View {
    let weather: WeatherSummary

    var body: some View {
        HStack(spacing: 3) {
            let icon = Formatting.weatherIcon(weather.weatherCode)
            // Multicolor only for sun icons: a multicolor cloud is white and disappears on light backgrounds.
            if icon.contains("sun") {
                Image(systemName: icon).symbolRenderingMode(.multicolor)
            } else {
                Image(systemName: icon).symbolRenderingMode(.hierarchical).foregroundStyle(Color(.secondaryLabel))
            }
            if let temperature = weather.averageTemperature {
                Text(Formatting.temperature(temperature))
            }
        }
        .font(.caption.weight(.medium))
        .padding(.horizontal, 7)
        .padding(.vertical, 3)
        .background(Color.secondary.opacity(0.12), in: Capsule())
    }
}

// MARK: - Formatting

// MARK: - Filters and labels

/// The filter button of the panel header: kinds of items, trips by movement, and a name filter, like the web's
/// filter popover. Filled while a filter is on, so a shortened list is never a surprise.
private struct TimelineFilterMenu: View {
    @Binding var filter: TimelineFilter
    let movements: [String]
    var onFilterByName: () -> Void

    var body: some View {
        Menu {
            Section("Show") {
                Toggle(isOn: $filter.showStays) { Label("Stays", systemImage: "mappin.and.ellipse") }
                Toggle(isOn: $filter.showTrips) { Label("Trips", systemImage: "arrow.triangle.swap") }
                Toggle(isOn: $filter.showGaps) { Label("Data Gaps", systemImage: "questionmark.circle") }
            }
            if movements.count > 1 {
                Section("Trips By") {
                    ForEach(movements, id: \.self) { movement in
                        Toggle(
                            isOn: Binding(
                                get: { !filter.hiddenMovements.contains(movement) },
                                set: { shown in
                                    if shown { filter.hiddenMovements.remove(movement) } else { filter.hiddenMovements.insert(movement) }
                                })
                        ) {
                            Label(Formatting.movementLabel(movement), systemImage: Formatting.movementIcon(movement))
                        }
                        .disabled(!filter.showTrips)
                    }
                }
            }
            Section {
                Button("Filter by Name…", systemImage: "text.magnifyingglass", action: onFilterByName)
                    .menuActionDismissBehavior(.enabled)
                if filter.isActive {
                    Button("Clear Filters", systemImage: "xmark.circle", role: .destructive) { filter = TimelineFilter() }
                        .menuActionDismissBehavior(.enabled)
                }
            }
        } label: {
            Image(systemName: filter.isActive ? "line.3.horizontal.decrease.circle.fill" : "line.3.horizontal.decrease.circle")
                .font(.title3)
                .foregroundStyle(filter.isActive ? Color.accentColor : Color(.secondaryLabel))
                .frame(width: 44, height: 44)
                .contentShape(Rectangle())
        }
        .menuActionDismissBehavior(.disabled)
        .accessibilityLabel("Filter")
        .accessibilityValue(filter.isActive ? "\(filter.activeCount) on" : "Off")
    }
}

/// Named periods in their colors; tapping one shows its days.
struct LabelChips: View {
    let labels: [TimelineLabel]
    var onTap: (TimelineLabel) -> Void

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                ForEach(labels) { label in
                    Button {
                        onTap(label)
                    } label: {
                        HStack(spacing: 4) {
                            Image(systemName: "tag.fill").font(.caption2)
                            Text(label.name).font(.caption.weight(.semibold)).lineLimit(1)
                        }
                        .foregroundStyle(.white)
                        .padding(.horizontal, 9)
                        .padding(.vertical, 5)
                        .background(Color(hex: label.hexColor), in: Capsule())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Show the period \(label.name)")
                }
            }
        }
        .scrollClipDisabled()
    }
}
