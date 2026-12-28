import CoreLocation
import SwiftUI
import TrackerCore

// Screens pushed from the Timeline, like the web's place, city and country pages: what the user did there over
// all time, and the way back to any of those stays on the Timeline.

/// A screen pushed from the Timeline.
enum TimelineRoute: Hashable {
    case place(PlaceRef)
    case city(String)
    case country(String)
    /// A favorite's periods; `deleting` opens the delete choices for `focus` right away.
    case favoriteHistory(id: String, focus: Int64?, deleting: Bool)
    /// Every stay of a place, city or country.
    case stays(StaysSource)
    /// Every photo of one, in a grid.
    case photos(PhotoQuery, title: String)
    // Library's pages, opened from Library or the search.
    /// The points stored on the server.
    case gpsData
    /// Addresses (reverse geocoding management).
    case geocoding
    case favorites
    /// Geofence rules, events and templates.
    case geofences
    case sharedLinks
    /// Paste a received link; needs no account.
    case openSharedLink
    case dataExportImport
    /// The account, preferences and connected apps.
    case settings
    /// Timeline Processing: how stays, trips and movement types are found.
    case timelinePreferences
    // This iPhone's tracker.
    case tracking, trackingSettings, log
    /// Administration and its pages.
    case admin(AdminRoute)
}

/// How these screens open each other and go back to the Timeline.
struct TimelineNavigation {
    var open: (TimelineRoute) -> Void = { _ in }
    /// Back to the Timeline, showing that stay (its server id and start).
    var showStay: (Int64, Date) -> Void = { _, _ in }
    /// Back to the Timeline: what the screens showed is gone.
    var close: () -> Void = {}
}

private struct TimelineNavigationKey: EnvironmentKey { static let defaultValue = TimelineNavigation() }

extension EnvironmentValues {
    var timelineNavigation: TimelineNavigation {
        get { self[TimelineNavigationKey.self] }
        set { self[TimelineNavigationKey.self] = newValue }
    }
}

/// The page of a route, in any tab's navigation stack.
struct TimelineRouteDestination: View {
    let route: TimelineRoute
    @ObservedObject var model: TimelineModel

    var body: some View {
        switch route {
        case let .place(place): PlaceDetailsView(place: place, model: model)
        case let .city(name): CityDetailsView(name: name, model: model)
        case let .country(name): CountryDetailsView(name: name, model: model)
        case let .favoriteHistory(id, focus, deleting):
            FavoriteHistoryView(historyId: id, focus: focus, startDeleting: deleting, model: model)
        case let .stays(source): StaysListView(source: source, model: model)
        case let .photos(query, title): PhotoGridView(query: query, title: title, calendar: model.calendar)
        case .gpsData: GpsDataView()
        case .geocoding: GeocodingView()
        case .favorites: FavoritesView()
        case .geofences: GeofencesView()
        case .sharedLinks: SharedLinksView()
        case .openSharedLink: SharedLinkEntryView()
        case .dataExportImport: DataExportImportView()
        case .settings: SettingsView()
        case .timelinePreferences: TimelinePreferencesView()
        case .tracking: TrackingStatusView()
        case .trackingSettings: TrackingSettingsView()
        case .log: LogView()
        case .admin(let page): AdminRouteDestination(route: page)
        }
    }
}

// MARK: - Place

/// A favorite or a known place: its statistics over all time, its stays, and editing it.
struct PlaceDetailsView: View {
    @State var place: PlaceRef
    @ObservedObject var model: TimelineModel
    @StateObject private var stays = StayList(pageSize: 5)
    @State private var details: PlaceDetails?
    @State private var failure: String?
    @State private var editingFavorite: FavoritePlace?
    @State private var renaming: GeocodedPlace?
    @State private var addingFavorite = false
    @State private var actionError: String?
    @State private var focusId = UUID()
    @StateObject private var photos = PlacePhotos()
    /// Bumped by every load: an older one finishing late doesn't overwrite a newer one.
    @State private var loadGeneration = 0
    @State private var viewingPhotos: PhotoViewerItem?
    @Environment(\.timelineNavigation) private var navigation

    private var calendar: Calendar { model.calendar }

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                if let details {
                    VStack(alignment: .leading, spacing: 16) {
                        if let content = mapContent(details) {
                            DetailMap(content: content, onSelectPhotos: { openPhotos($0) })
                        }
                        header(details)
                        actions(details)
                        if model.rebuild != nil { RebuildBanner(rebuild: model.rebuild) }
                        if let related = details.relatedFavorite { relatedNotice(related) }
                        if let history = details.history, history.versions.count > 1 { historyCard(history, details: details) }
                        PlacePhotosCard(
                            photos: photos, title: "Photos at \(details.locationName ?? "This Place")", calendar: calendar,
                            viewing: $viewingPhotos
                        )
                        .id("photos")
                        if let statistics = details.statistics, details.relatedFavorite == nil {
                            PlaceStatsCard(statistics: statistics, calendar: calendar, zone: placeZone(details))
                        }
                        if details.relatedFavorite == nil {
                            StaysSection(
                                list: stays, source: .place(place, name: details.locationName ?? "This Place"),
                                calendar: calendar
                            ).id("stays")
                        }
                    }
                    .padding(.horizontal)
                    .padding(.bottom, 24)
                } else if let failure {
                    ContentUnavailableView {
                        Label("Couldn't load the place", systemImage: "exclamationmark.triangle")
                    } description: {
                        Text(failure)
                    } actions: {
                        Button("Try Again") { Task { await load() } }
                    }
                    .padding(.top, 60)
                } else {
                    ProgressView().frame(maxWidth: .infinity).padding(.top, 80)
                }
            }
            .onChange(of: stays.stays.isEmpty) {
                debugScroll(proxy)
                #if DEBUG
                // `-debugPlaceStay 1`: that stay, back on the Timeline (like tapping its row).
                if let index = Int(UserDefaults.standard.string(forKey: "debugPlaceStay") ?? ""), stays.stays.indices.contains(index) {
                    let stay = stays.stays[index]
                    DispatchQueue.main.asyncAfter(deadline: .now() + 1) { navigation.showStay(stay.id, stay.timestamp) }
                }
                #endif
            }
        }
        .background(Color(.systemGroupedBackground))
        .navigationTitle(details?.locationName ?? "Place")
        .navigationBarTitleDisplayMode(.inline)
        .refreshable { await load() }
        .task(id: place) { await load() }
        // A rebuild changes the stays and statistics: show them once it is done.
        .onChange(of: model.rebuild == nil) { _, done in if done { Task { await load() } } }
        .sheet(item: $editingFavorite) { favorite in
            EditFavoriteSheet(favorite: favorite, calendar: calendar) { name, city, country, scope in
                // The revision now: a failed save loads the place again.
                var current = favorite
                current.historyRevision = details?.history?.revision ?? favorite.historyRevision
                do {
                    try await model.saveFavoriteDetails(current, name: name, city: city, country: country, scope: scope)
                    await load()
                } catch {
                    await load()
                    throw error
                }
            }
        }
        .sheet(item: $renaming) { geocoded in
            NavigationStack {
                RenameGeocodedForm(
                    place: geocoded, calendar: calendar,
                    onSave: { name, city, country in
                        let renamed = try await model.renameGeocodedPlace(id: geocoded.id, name: name, city: city, country: country)
                        // A shared address result became the user's own copy: follow it.
                        if renamed.id != place.id { place = PlaceRef(kind: .geocoding, id: renamed.id) } else { await load() }
                    }, onDone: { renaming = nil }
                )
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) { Button("Cancel") { renaming = nil } }
                }
            }
        }
        .sheet(isPresented: $addingFavorite) {
            AddFavoriteSheet(isArea: false, calendar: calendar, initialName: details?.locationName ?? "") { name, from, until in
                guard let center = details?.geometry?.center else { throw APIError.invalidResponse("the place has no position") }
                try await model.changeFavorites { client in
                    try await client.addFavoritePoint(
                        name: name, latitude: center.latitude, longitude: center.longitude,
                        validFrom: from, validUntil: until)
                }
                await load()
            }
        }
        .fullScreenCover(item: $viewingPhotos) { item in PhotoViewer(item: item, calendar: calendar) }
        .alert("Couldn't open it", isPresented: Binding(get: { actionError != nil }, set: { if !$0 { actionError = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(actionError ?? "")
        }
    }

    private func load() async {
        guard let client = AccountModel.shared.client else {
            failure = APIError.signedOut.localizedDescription
            return
        }
        let place = self.place
        let zones = Formatting.preferences.locationTime
        loadGeneration += 1
        let generation = loadGeneration
        do {
            let loaded = try await client.placeDetails(place, locationTimezones: zones)
            guard place == self.place, generation == loadGeneration else { return }
            if details?.geometry != loaded.geometry { focusId = UUID() }
            details = loaded
            failure = nil
            stays.fetch = StaysSource.place(place, name: "").fetcher(client)
            // Photos from the first to the last stay at or near the place (the web's search window).
            Task {
                let window = try? await client.placePhotoWindow(place)
                guard place == self.place else { return }
                await photos.load(PhotoQuery.place(loaded, window: window))
            }
            await stays.reload()
        } catch {
            guard place == self.place, generation == loadGeneration else { return }
            AccountModel.shared.handle(error)
            if case .http(404, _, _) = error as? APIError {
                // Deleted (a favorite's period removed in its history): what was shown is gone.
                details = nil
                failure = "This place no longer exists."
            } else if details == nil {
                failure = error.localizedDescription
            }
        }
    }

    /// Photo pins tapped on the map: those photos, full screen.
    private func openPhotos(_ ids: [String]) {
        viewingPhotos = photos.viewer(ids: ids)
    }

    private func placeZone(_ details: PlaceDetails) -> TimeZone {
        (Formatting.preferences.locationTime ? details.locationTimezone?.zone : nil) ?? calendar.timeZone
    }

    // MARK: Parts

    private func header(_ details: PlaceDetails) -> some View {
        let isFavorite = details.ref?.kind == .favorite
        let isArea = details.geometry?.isArea == true
        return HStack(alignment: .top, spacing: 12) {
            Image(systemName: isFavorite ? (isArea ? "square.dashed" : "star.fill") : "mappin")
                .font(.headline.weight(.semibold))
                .foregroundStyle(.white)
                .frame(width: 40, height: 40)
                .background(isFavorite ? Color(GeoPulseMapView.Coordinator.favoriteColor) : Color.blue, in: Circle())
            VStack(alignment: .leading, spacing: 6) {
                Text(details.locationName ?? "Place").font(.title2.weight(.bold)).fixedSize(horizontal: false, vertical: true)
                CityCountryLinks(city: details.city, country: details.country)
                HStack(spacing: 6) {
                    Tag(
                        text: isFavorite ? (isArea ? "Favorite Area" : "Favorite") : "Address",
                        tint: isFavorite ? Color(GeoPulseMapView.Coordinator.favoriteColor) : .blue)
                    if let history = details.history, let version = details.version,
                        version.validFrom != nil || version.validUntil != nil,
                        let status = FavoriteHistoryText.status(version, in: history, calendar: calendar)
                    {
                        Tag(text: status, tint: FavoriteHistoryText.tint(version))
                    }
                }
            }
            Spacer(minLength: 0)
        }
    }

    private func actions(_ details: PlaceDetails) -> some View {
        HStack(spacing: 10) {
            if details.ref?.kind == .favorite {
                if details.canEdit != false, let history = details.history, let version = details.version {
                    ActionButton(title: "Edit", icon: "pencil") {
                        editingFavorite = version.favorite(historyId: history.id, revision: history.revision)
                    }
                    ActionButton(title: history.versions.count > 1 ? "Periods" : "History", icon: "clock.arrow.circlepath") {
                        navigation.open(.favoriteHistory(id: history.id, focus: details.id, deleting: false))
                    }
                }
            } else {
                ActionButton(title: "Rename", icon: "pencil") { openRename(details) }
                ActionButton(title: "Add Favorite", icon: "star") { addingFavorite = true }
            }
            if let center = details.geometry?.center {
                ActionButton(title: "Maps", icon: "map") {
                    var components = URLComponents(string: "maps://")!
                    components.queryItems = [
                        URLQueryItem(name: "q", value: details.locationName ?? "Place"),
                        URLQueryItem(name: "ll", value: "\(center.latitude),\(center.longitude)")
                    ]
                    if let url = components.url { UIApplication.shared.open(url) }
                }
            }
        }
    }

    private func openRename(_ details: PlaceDetails) {
        Task {
            do {
                guard let client = AccountModel.shared.client else { throw APIError.signedOut }
                renaming = try await client.geocodedPlace(id: details.id)
            } catch {
                AccountModel.shared.handle(error)
                actionError = error.localizedDescription
            }
        }
    }

    /// An address whose stays are named after a favorite around it.
    private func relatedNotice(_ related: PlaceDetails.RelatedFavorite) -> some View {
        DetailCard(title: related.reason == "contains_point" ? "Inside a Favorite Area" : "Near a Favorite") {
            Text(
                related.reason == "contains_point"
                    ? "This address is inside \"\(related.name ?? "a favorite")\", so stays here are named after the favorite."
                    : "Stays here are named after \"\(related.name ?? "a favorite")\" nearby"
                        + (related.distanceMeters.map { $0 >= 1 ? ", \(Formatting.distance($0)) away." : "." } ?? ".")
            )
            .font(.subheadline)
            .foregroundStyle(Color(.secondaryLabel))
            .fixedSize(horizontal: false, vertical: true)
            Button {
                navigation.open(.place(PlaceRef(kind: .favorite, id: related.id)))
            } label: {
                Label("Open \(related.name ?? "Favorite")", systemImage: "star.fill")
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.bordered)
        }
    }

    /// The place's other periods, like the web's "Names over time" card; the numbers here are this period's.
    private func historyCard(_ history: FavoriteHistory, details: PlaceDetails) -> some View {
        DetailCard(
            title: "Names Over Time",
            subtitle: details.version.map {
                "Stays and statistics here are for \($0.name), "
                    + FavoriteHistoryText.period($0, calendar: calendar).lowercasedFirst + "."
            }
        ) {
            VStack(spacing: 0) {
                ForEach(Array(history.rows.enumerated()), id: \.offset) { index, row in
                    if index > 0 { Divider() }
                    switch row {
                    case let .version(version) where version.id == details.id:
                        HistoryRowLabel(version: version, history: history, calendar: calendar, current: true)
                    case let .version(version):
                        Button {
                            navigation.open(.place(PlaceRef(kind: .favorite, id: version.id)))
                        } label: {
                            HistoryRowLabel(version: version, history: history, calendar: calendar, chevron: true)
                        }
                        .buttonStyle(.plain)
                    case let .gap(from, until):
                        GapRow(from: from, until: until, calendar: calendar)
                    }
                }
            }
        }
    }

    private func mapContent(_ details: PlaceDetails) -> MapContent? {
        guard let geometry = details.geometry, let center = geometry.center else { return nil }
        var content = MapContent()
        content.clusterStays = false
        let coordinate = CLLocationCoordinate2D(latitude: center.latitude, longitude: center.longitude)
        let ring = geometry.ring.map { CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude) }
        if details.ref?.kind == .favorite {
            content.favorites = [
                MapContent.Favorite(
                    id: details.id, name: details.locationName ?? "", coordinate: coordinate,
                    rings: ring.isEmpty ? [] : [ring], selected: true)
            ]
        } else {
            content.stays = MapContent.markers(
                [
                    MapContent.StayInput(
                        id: "place", itemId: "place", number: nil, placeKey: "place",
                        coordinate: coordinate)
                ], selectedIds: [])
        }
        content.photos = photos.mapPhotos
        content.focus = ring.isEmpty ? [coordinate] : ring
        content.focusId = focusId
        return content
    }
}

// MARK: - Shared parts

/// Screenshots (debug builds): `-debugScroll stays` scrolls a page to its stays once they load.
func debugScroll(_ proxy: ScrollViewProxy) {
    #if DEBUG
    guard let target = UserDefaults.standard.string(forKey: "debugScroll") else { return }
    DispatchQueue.main.asyncAfter(deadline: .now() + 0.5) { proxy.scrollTo(target, anchor: .top) }
    #endif
}

/// A small map at the top of a page.
struct DetailMap: View {
    let content: MapContent
    var height: CGFloat = 220
    var onSelectStays: ([String]) -> Void = { _ in }
    var onSelectPhotos: ([String]) -> Void = { _ in }
    /// Other layers than the default ones (a heatmap).
    var layers: MapLayers?
    @ObservedObject private var account = AccountModel.shared
    /// A favorite's marker and area, and photos, are drawn (the Timeline's layers for them are off by default).
    private static let layers: MapLayers = {
        var layers = MapLayers()
        layers.favorites = true
        layers.photos = true
        return layers
    }()

    var body: some View {
        GeoPulseMapView(
            style: MapStyle(profile: account.profile, server: AppConfig.serverURL),
            content: content, layers: layers ?? Self.layers, onSelectStays: onSelectStays, onSelectPhotos: onSelectPhotos
        )
        .frame(height: height)
        .clipShape(RoundedRectangle(cornerRadius: 16))
    }
}

/// A colored capsule: "Favorite", "Since 16 Mar 2026".
struct Tag: View {
    let text: String
    let tint: Color

    var body: some View {
        Text(text)
            .font(.caption.weight(.semibold))
            .lineLimit(1)
            .padding(.horizontal, 8)
            .padding(.vertical, 3)
            .foregroundStyle(tint)
            .background(tint.opacity(0.18), in: Capsule())
    }
}

/// "London, United Kingdom", each a link to its page.
struct CityCountryLinks: View {
    let city: String?
    let country: String?
    @Environment(\.timelineNavigation) private var navigation

    var body: some View {
        if city != nil || country != nil {
            HStack(spacing: 0) {
                if let city {
                    Button(city) { navigation.open(.city(city)) }
                }
                if city != nil, country != nil { Text(", ").foregroundStyle(Color(.secondaryLabel)) }
                if let country {
                    Button(country) { navigation.open(.country(country)) }
                }
            }
            .font(.subheadline.weight(.medium))
            .buttonStyle(.plain)
            .foregroundStyle(Color.accentColor)
            .lineLimit(1)
        }
    }
}

/// A rebuild after a change is running: the numbers update when it is done.
struct RebuildBanner: View {
    let rebuild: TimelineModel.RebuildState?

    var body: some View {
        HStack(spacing: 10) {
            if rebuild?.failed == nil { ProgressView() } else { Image(systemName: "exclamationmark.triangle").foregroundStyle(.orange) }
            Text(rebuild?.failed ?? "Updating your timeline… \(rebuild?.percent.map { "\($0)%" } ?? "")")
                .font(.subheadline)
            Spacer(minLength: 0)
        }
        .padding(12)
        .background(Color(.secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 12))
    }
}

/// Counts and durations over all time.
struct PlaceStatsCard: View {
    let statistics: PlaceStatistics
    let calendar: Calendar
    /// The place's own timezone in location time; first and last stay dates use it.
    var zone: TimeZone?

    var body: some View {
        DetailCard(title: "Statistics") {
            tiles
            VStack(spacing: 0) {
                ForEach(Array(facts.enumerated()), id: \.offset) { index, fact in
                    if index > 0 { Divider() }
                    LabeledContent(fact.0) {
                        Text(fact.1).monospacedDigit().foregroundStyle(Color(.label))
                    }
                    .font(.subheadline)
                    .padding(.vertical, 9)
                }
            }
        }
    }

    private var tiles: some View {
        var items = [
            ("Visits", "\(statistics.totalVisits)", "number", Color.blue),
            ("Time Spent", Formatting.duration(statistics.totalDuration), "clock", Color.orange),
            ("Average", statistics.averageDuration.map(Formatting.duration) ?? "–", "chart.bar", Color.green)
        ]
        if let places = statistics.uniquePlaces { items.append(("Places", "\(places)", "mappin.and.ellipse", Color.red)) }
        let columns = items.count == 4 ? 2 : 3
        return Grid(horizontalSpacing: 10, verticalSpacing: 10) {
            ForEach(0..<(items.count + columns - 1) / columns, id: \.self) { row in
                GridRow {
                    ForEach(items[(row * columns)..<min(items.count, row * columns + columns)], id: \.0) { item in
                        VStack(alignment: .leading, spacing: 4) {
                            Label(item.0, systemImage: item.2)
                                .font(.caption.weight(.medium))
                                .foregroundStyle(item.3)
                                .lineLimit(1)
                                .minimumScaleFactor(0.8)
                            Text(item.1)
                                .font(.title3.weight(.semibold).monospacedDigit())
                                .lineLimit(1)
                                .minimumScaleFactor(0.7)
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(10)
                        .background(Color(.tertiarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 12))
                        .accessibilityElement(children: .combine)
                    }
                }
            }
        }
    }

    private var facts: [(String, String)] {
        let zone = zone ?? calendar.timeZone
        func day(_ date: Date?) -> String { date.map { Formatting.preferences.day($0, in: zone, year: true) } ?? "–" }
        var rows: [(String, String)] = []
        if statistics.totalVisits > 0 {
            rows += [("First Stay", day(statistics.firstVisit)), ("Last Stay", day(statistics.lastVisit))]
        }
        rows += [
            ("This Week", "\(statistics.visitsThisWeek ?? 0)"), ("This Month", "\(statistics.visitsThisMonth ?? 0)"),
            ("This Year", "\(statistics.visitsThisYear ?? 0)")
        ]
        if statistics.totalVisits > 1 {
            rows += [
                ("Shortest Stay", statistics.minDuration.map(Formatting.duration) ?? "–"),
                ("Longest Stay", statistics.maxDuration.map(Formatting.duration) ?? "–")
            ]
        }
        if let patterns = statistics.visitPatterns {
            if let day = patterns.mostCommonDayOfWeek { rows.append(("Usual Day", day.capitalized)) }
            if let period = patterns.mostCommonArrivalPeriod { rows.append(("Usual Arrival", period.capitalized)) }
            if let days = patterns.averageDaysBetweenVisits {
                let rounded = Int(days.rounded())
                rows.append(("How Often", rounded < 1 ? "More than once a day" : rounded == 1 ? "Every day" : "Every \(rounded) days"))
            }
        }
        return rows
    }
}

/// Whose stays a list shows.
enum StaysSource: Hashable {
    case place(PlaceRef, name: String)
    case city(String)
    case country(String)
    /// The stays of a trip (from its timeline; the server has no pages of them).
    case trip(Int64, name: String)

    var title: String {
        switch self {
        case let .place(_, name): return "Stays at \(name)"
        case let .city(name), let .country(name): return "Stays in \(name)"
        case let .trip(_, name): return "Stays During \(name)"
        }
    }

    /// Cities and countries: which place each stay was at.
    var showsPlaceName: Bool { if case .place = self { return false } else { return true } }

    /// Page, page size, order → that page of stays.
    func fetcher(_ client: GeoPulseClient) -> (Int, Int, VisitOrder) async throws -> Page<PlaceVisit> {
        let zones = Formatting.preferences.locationTime
        switch self {
        case let .place(place, _):
            return { try await client.placeVisits(place, page: $0, size: $1, order: $2, locationTimezones: zones) }
        case let .city(name):
            return { try await client.cityVisits(name, page: $0, size: $1, order: $2, locationTimezones: zones) }
        case let .country(name):
            return { try await client.countryVisits(name, page: $0, size: $1, order: $2, locationTimezones: zones) }
        case let .trip(id, _):
            // Loaded once, then paged on the phone.
            let stays = LoadOnce {
                try await client.tripTimeline(id: id, locationTimezones: zones).stays.compactMap(PlaceVisit.init(stay:))
            }
            return { PlaceVisit.page(try await stays.value(), page: $0, size: $1, order: $2) }
        }
    }
}

/// A value loaded the first time it is asked for; a failed load is tried again next time.
actor LoadOnce<Value: Sendable> {
    private let load: @Sendable () async throws -> Value
    private var loaded: Value?

    init(_ load: @escaping @Sendable () async throws -> Value) {
        self.load = load
    }

    func value() async throws -> Value {
        if let loaded { return loaded }
        let value = try await load()
        loaded = value
        return value
    }
}

/// The stays of a place, city or country, a page at a time.
@MainActor
final class StayList: ObservableObject {
    @Published private(set) var stays: [PlaceVisit] = []
    @Published private(set) var total: Int?
    @Published private(set) var loading = false
    @Published private(set) var error: String?
    @Published private(set) var order = VisitOrder.newest
    /// Page, page size, order.
    var fetch: ((Int, Int, VisitOrder) async throws -> Page<PlaceVisit>)?
    private let size: Int
    private var page = -1
    private var hasMore = true
    private var generation = 0

    /// `pageSize`: a page's preview needs only its first few stays.
    init(pageSize: Int = 50) {
        size = pageSize
    }

    private var pageSize: Int {
        #if DEBUG
        let debugSize = UserDefaults.standard.integer(forKey: "debugStayPage")
        if debugSize > 0, size > 5 { return debugSize }
        #endif
        return size
    }

    func reload() async {
        generation += 1
        page = -1
        hasMore = true
        loading = false
        error = nil
        await loadMore(replacing: true)
    }

    func setOrder(_ order: VisitOrder) {
        guard order != self.order else { return }
        self.order = order
        Task { await reload() }
    }

    func loadMore(replacing: Bool = false) async {
        guard let fetch, hasMore, !loading else { return }
        loading = true
        let generation = self.generation
        defer { if generation == self.generation { loading = false } }
        do {
            let next = try await fetch(page + 1, pageSize, order)
            guard generation == self.generation else { return }
            stays = (replacing ? [] : stays) + next.items
            page = next.page
            hasMore = next.hasMore
            total = next.totalElements
        } catch {
            guard generation == self.generation else { return }
            AccountModel.shared.handle(error)
            self.error = error.localizedDescription
        }
    }
}

/// A page's latest stays (a few), and the way to all of them.
struct StaysSection: View {
    @ObservedObject var list: StayList
    let source: StaysSource
    let calendar: Calendar
    @Environment(\.timelineNavigation) private var navigation

    var body: some View {
        DetailCard(
            title: list.total.map { $0 == 1 ? "1 Stay" : "\($0) Stays" } ?? "Stays",
            subtitle: list.stays.isEmpty ? nil : "The latest. Tap one to see it on the Timeline."
        ) {
            VStack(spacing: 0) {
                ForEach(Array(list.stays.enumerated()), id: \.element.id) { index, stay in
                    if index > 0 { Divider() }
                    Button {
                        navigation.showStay(stay.id, stay.timestamp)
                    } label: {
                        StayRow(stay: stay, calendar: calendar, showsPlaceName: source.showsPlaceName)
                    }
                    .buttonStyle(.plain)
                }
                if let total = list.total, total > list.stays.count {
                    Divider()
                    Button {
                        navigation.open(.stays(source))
                    } label: {
                        HStack {
                            Text("All \(total) Stays").font(.body.weight(.medium))
                            Spacer()
                            Image(systemName: "chevron.right").font(.footnote.weight(.semibold))
                                .foregroundStyle(Color(.tertiaryLabel))
                        }
                        .padding(.vertical, 11)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .foregroundStyle(Color.accentColor)
                }
                if list.loading && list.stays.isEmpty {
                    ProgressView().frame(maxWidth: .infinity).padding(.vertical, 12)
                } else if let error = list.error {
                    VStack(spacing: 8) {
                        Text(error).font(.footnote).foregroundStyle(Color(.secondaryLabel)).multilineTextAlignment(.center)
                        Button("Try Again") { Task { await list.reload() } }
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 8)
                } else if list.stays.isEmpty, !list.loading {
                    Text("No stays yet.").font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
        }
    }
}

/// Every stay of a place, city or country: a list that loads more as it scrolls, by month when ordered by time.
struct StaysListView: View {
    let source: StaysSource
    @ObservedObject var model: TimelineModel
    @StateObject private var list = StayList()
    @Environment(\.timelineNavigation) private var navigation

    private struct Month: Identifiable {
        let id: String
        let title: String
        var stays: [PlaceVisit]
    }

    var body: some View {
        let calendar = model.calendar
        // Stays near the end load the next page as they come into view.
        let tail = Set(list.stays.suffix(10).map(\.id))
        List {
            if list.order == .longest {
                Section { rows(list.stays, tail: tail, calendar: calendar) }
            } else {
                ForEach(months(calendar)) { month in
                    Section(month.title) { rows(month.stays, tail: tail, calendar: calendar) }
                }
            }
            if list.loading {
                ProgressView().frame(maxWidth: .infinity).listRowBackground(Color.clear)
            } else if let error = list.error {
                Section {
                    Text(error).font(.footnote).foregroundStyle(Color(.secondaryLabel))
                    Button("Try Again") { Task { await list.loadMore() } }
                }
            } else if list.stays.isEmpty {
                Text("No stays yet.").foregroundStyle(Color(.secondaryLabel)).listRowBackground(Color.clear)
            }
        }
        .listStyle(.insetGrouped)
        .navigationTitle(source.title)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Menu {
                    Picker("Order", selection: Binding(get: { list.order }, set: { list.setOrder($0) })) {
                        Text("Newest First").tag(VisitOrder.newest)
                        Text("Oldest First").tag(VisitOrder.oldest)
                        Text("Longest First").tag(VisitOrder.longest)
                    }
                } label: {
                    Label("Order", systemImage: "arrow.up.arrow.down")
                }
            }
        }
        .refreshable { await list.reload() }
        .task {
            guard list.fetch == nil, let client = AccountModel.shared.client else { return }
            list.fetch = source.fetcher(client)
            await list.reload()
        }
    }

    private func rows(_ stays: [PlaceVisit], tail: Set<Int64>, calendar: Calendar) -> some View {
        ForEach(stays) { stay in
            Button {
                navigation.showStay(stay.id, stay.timestamp)
            } label: {
                StayRow(stay: stay, calendar: calendar, showsPlaceName: source.showsPlaceName)
            }
            .buttonStyle(.plain)
            .onAppear {
                if tail.contains(stay.id) { Task { await list.loadMore() } }
            }
        }
    }

    /// Consecutive stays of one month together ("March 2026"), in the list's order.
    private func months(_ calendar: Calendar) -> [Month] {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.timeZone = calendar.timeZone
        formatter.dateFormat = "LLLL yyyy"
        var months: [Month] = []
        for stay in list.stays {
            let parts = calendar.dateComponents([.year, .month], from: stay.timestamp)
            let id = "\(parts.year ?? 0)-\(parts.month ?? 0)"
            if months.last?.id == id {
                months[months.count - 1].stays.append(stay)
            } else {
                months.append(Month(id: id, title: formatter.string(from: stay.timestamp), stays: [stay]))
            }
        }
        return months
    }
}

/// "Wed 18 Mar            56m"
/// "09:00 – 09:56"
struct StayRow: View {
    let stay: PlaceVisit
    let calendar: Calendar
    let showsPlaceName: Bool

    var body: some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline) {
                    Text(
                        showsPlaceName
                            ? (stay.locationName ?? "Place") : Formatting.stayDays(from: stay.timestamp, to: stay.end, in: calendar)
                    )
                    .font(.body.weight(.semibold))
                    .lineLimit(2)
                    Spacer(minLength: 8)
                    Text(Formatting.duration(stay.stayDuration)).font(.body.weight(.semibold)).monospacedDigit()
                }
                .foregroundStyle(Color(.label))
                Text(showsPlaceName ? "\(Formatting.stayDays(from: stay.timestamp, to: stay.end, in: calendar)) · \(times)" : times)
                    .font(.subheadline)
                    .monospacedDigit()
                    .foregroundStyle(Color(.secondaryLabel))
            }
            Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(Color(.tertiaryLabel))
        }
        .padding(.vertical, 9)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }

    private var times: String {
        let sameDay = DayRange.isOneDay(start: stay.timestamp, end: stay.end, in: calendar)
        return "\(Formatting.time(stay.timestamp, in: calendar, zone: stay.locationTimezone)) \(sameDay ? "–" : "→") "
            + Formatting.time(stay.end, in: calendar, zone: stay.locationTimezone)
    }
}

/// A place ranked in a city or country: its number on the map, name, visits and time.
struct RankedRow: View {
    let number: Int
    let title: String
    let detail: String
    var icon: String?

    var body: some View {
        HStack(spacing: 12) {
            Text("\(number)")
                .font(.footnote.weight(.bold).monospacedDigit())
                .foregroundStyle(.white)
                .frame(width: 28, height: 28)
                .background(Circle().fill(Color.accentColor))
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 4) {
                    if let icon { Image(systemName: icon).font(.caption).foregroundStyle(Color(GeoPulseMapView.Coordinator.favoriteColor)) }
                    Text(title).font(.subheadline.weight(.medium)).lineLimit(2).foregroundStyle(Color(.label))
                }
                Text(detail).font(.caption).foregroundStyle(Color(.secondaryLabel))
            }
            Spacer(minLength: 0)
            Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(Color(.tertiaryLabel))
        }
        .padding(.vertical, 8)
        .contentShape(Rectangle())
    }
}

extension String {
    var lowercasedFirst: String { prefix(1).lowercased() + dropFirst() }
}
