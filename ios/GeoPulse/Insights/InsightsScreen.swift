import CoreLocation
import SwiftUI
import TrackerCore

// The Insights tab: the Dashboard, Places (the web's Location Analytics), Journey Insights and Rewind, one at a time,
// switched at the top. Place, city and country pages open in this tab; a stay opens on the Timeline.

enum InsightsSection: String, CaseIterable, Identifiable {
    case dashboard, places, journeys, rewind

    var id: String { rawValue }

    var title: String {
        switch self {
        case .dashboard: return "Dashboard"
        case .places: return "Places"
        case .journeys: return "Journeys"
        case .rewind: return "Rewind"
        }
    }
}

struct InsightsScreen: View {
    @EnvironmentObject private var account: AccountModel
    @AppStorage("insightsSection") private var section = InsightsSection.dashboard
    @State private var routes: [TimelineRoute] = []
    @State private var signingIn = false

    var body: some View {
        NavigationStack(path: $routes) {
            Group {
                if !account.isSignedIn {
                    ContentUnavailableView {
                        Label("Sign in to see your insights", systemImage: "chart.bar.xaxis")
                    } description: {
                        Text("Your statistics, places, journeys and Rewind come from your GeoPulse account.")
                    } actions: {
                        Button("Sign In") { signingIn = true }.buttonStyle(.borderedProminent)
                    }
                } else {
                    switch section {
                    case .dashboard: DashboardView()
                    case .places: PlacesAnalyticsView()
                    case .journeys: JourneyInsightsView()
                    case .rewind: RewindView()
                    }
                }
            }
            .sheet(isPresented: $signingIn) { SignInFlow() }
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .principal) {
                    Picker("Section", selection: $section) {
                        ForEach(InsightsSection.allCases) { Text($0.title).tag($0) }
                    }
                    .pickerStyle(.segmented)
                    .fixedSize()
                }
            }
            .navigationDestination(for: TimelineRoute.self) { route in
                TimelineRouteDestination(route: route, model: TimelineModel.shared)
            }
        }
        .environment(
            \.timelineNavigation,
            TimelineNavigation(
                open: { routes.append($0) },
                showStay: { id, start in AppRouter.shared.showOnTimeline(.stay(id, start)) },
                close: { routes = [] })
        )
        .environment(\.locale, Formatting.locale)
        .onChange(of: account.identity) { _, _ in routes = [] }
        #if DEBUG
        .onAppear {
            // Screenshots: `-debugInsights places`.
            if let name = UserDefaults.standard.string(forKey: "debugInsights"), let debug = InsightsSection(rawValue: name) {
                section = debug
            }
        }
        #endif
    }
}

// MARK: - Places (Location Analytics)

@MainActor
final class PlacesAnalyticsModel: ObservableObject {
    @Published private(set) var places: [MapPlace] = []
    @Published private(set) var cities: [CitySummary]?
    @Published private(set) var countries: [CountrySummary]?
    @Published private(set) var loaded = false
    @Published private(set) var failure: String?
    @Published var selectedId: String?
    /// What the map shows: only the list of places in view watches it, so moving the map doesn't redraw the map.
    let viewport = Viewport()

    @MainActor
    final class Viewport: ObservableObject {
        @Published var bounds: MapPlace.Bounds?
    }
    private var identity: String?

    static let inViewLimit = 60

    var inView: [MapPlace] { MapPlace.inView(places, bounds: viewport.bounds, limit: Self.inViewLimit) }
    var selected: MapPlace? { selectedId.flatMap { id in places.first { $0.id == id } } }

    func load(force: Bool = false) async {
        let identity = AccountModel.shared.identity
        if identity != self.identity {
            places = []
            cities = nil
            countries = nil
            loaded = false
            selectedId = nil
            failure = nil
            self.identity = identity
        } else if loaded, !force {
            return
        }
        guard let client = AccountModel.shared.client, AccountModel.shared.isSignedIn, identity != nil else { return }
        if AccountModel.shared.profile == nil { await AccountModel.shared.loadProfile() }
        do {
            async let places = client.mapPlaces()
            async let cities = client.cities()
            async let countries = client.countries()
            let (loadedPlaces, loadedCities, loadedCountries) = try await (places, cities, countries)
            #if DEBUG
            if let delay = Double(UserDefaults.standard.string(forKey: "debugPlacesDelay") ?? "") {
                try? await Task.sleep(for: .seconds(delay))
            }
            #endif
            guard identity == AccountModel.shared.identity else { return }
            self.places = loadedPlaces
            self.cities = loadedCities
            self.countries = loadedCountries
            loaded = true
            failure = nil
        } catch {
            guard identity == AccountModel.shared.identity else { return }
            AccountModel.shared.handle(error)
            failure = error.localizedDescription
        }
    }

    func mapContent(focusId: UUID) -> MapContent {
        var content = MapContent()
        content.focusId = focusId
        content.refitWhenPanelMoves = false
        content.placeDots = places.filter { $0.id != selectedId }.map {
            MapContent.PlaceDot(id: $0.id, coordinate: CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude))
        }
        if let selected {
            let coordinate = CLLocationCoordinate2D(latitude: selected.latitude, longitude: selected.longitude)
            content.selectedPlaceDot = MapContent.PlaceDot(id: selected.id, coordinate: coordinate)
            content.focus = [coordinate]
        } else {
            // Where the user has been lately: the places of the last 90 days of visits, else all of them.
            let latest = places.compactMap(\.lastVisit).max() ?? Date()
            let recent = places.filter { ($0.lastVisit ?? .distantPast) > latest.addingTimeInterval(-90 * 86_400) }
            content.focus = (recent.isEmpty ? places : recent).map {
                CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude)
            }
        }
        return content
    }
}

struct PlacesAnalyticsView: View {
    enum Mode: String, CaseIterable { case map, cities, countries }

    @EnvironmentObject private var account: AccountModel
    @StateObject private var model = PlacesAnalyticsModel()
    @AppStorage("placesMode") private var mode = Mode.map
    @State private var detent: PanelDetent = .half
    @State private var focusId = UUID()
    @State private var query = ""
    @State private var results: [PlaceSearchResult]?
    @State private var mapProxy = MapProxy()
    @Environment(\.timelineNavigation) private var navigation

    var body: some View {
        VStack(spacing: 0) {
            Picker("Show", selection: $mode) {
                Text("Map").tag(Mode.map)
                Text(model.cities.map { "Cities (\($0.count))" } ?? "Cities").tag(Mode.cities)
                Text(model.countries.map { "Countries (\($0.count))" } ?? "Countries").tag(Mode.countries)
            }
            .pickerStyle(.segmented)
            .padding(.horizontal)
            .padding(.bottom, 8)
            .opacity(results == nil ? 1 : 0)
            .frame(height: results == nil ? nil : 0)
            Group {
                if let results {
                    SearchResultsList(results: results, query: query)
                } else if !model.loaded {
                    if let failure = model.failure {
                        ContentUnavailableView {
                            Label("Couldn't load your places", systemImage: "exclamationmark.triangle")
                        } description: {
                            Text(failure)
                        } actions: {
                            Button("Try Again") { Task { await model.load(force: true) } }
                        }
                    } else {
                        ProgressView().frame(maxHeight: .infinity)
                    }
                } else {
                    // The map stays under the lists, so going back to it keeps where the user had moved it.
                    ZStack {
                        map
                            .opacity(mode == .map ? 1 : 0)
                            .allowsHitTesting(mode == .map)
                            .accessibilityHidden(mode != .map)
                        switch mode {
                        case .map: EmptyView()
                        case .cities: citiesList.background(Color(.systemGroupedBackground))
                        case .countries: countriesList.background(Color(.systemGroupedBackground))
                        }
                    }
                }
            }
            .frame(maxHeight: .infinity)
        }
        .background(Color(.systemGroupedBackground))
        .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always), prompt: "Places, cities, countries")
        .task(id: "\(query)|\(account.identity ?? "")") { await search() }
        .task(id: account.identity ?? "") {
            #if DEBUG
            // `-debugPlacesEarly YES`: the camera move happens 2 s after opening, before slow places arrive.
            if UserDefaults.standard.string(forKey: "debugPlacesEarly") == "YES" {
                let camera = (UserDefaults.standard.string(forKey: "debugPlacesCamera") ?? "").split(separator: ",").compactMap {
                    Double($0)
                }
                Task {
                    try? await Task.sleep(for: .seconds(2))
                    if camera.count == 3 {
                        mapProxy.map?.setCenter(
                            CLLocationCoordinate2D(latitude: camera[0], longitude: camera[1]), zoomLevel: camera[2], animated: false)
                    }
                }
            }
            #endif
            await model.load()
            #if DEBUG
            if let name = UserDefaults.standard.string(forKey: "debugPlacesMode"), let debug = Mode(rawValue: name) { mode = debug }
            if let query = UserDefaults.standard.string(forKey: "debugPlacesSearch") { self.query = query }
            if let index = Int(UserDefaults.standard.string(forKey: "debugPlaceDot") ?? ""), model.inView.indices.contains(index) {
                select(model.inView[index].id)
            }
            // `-debugPlacesCamera 51.507,-0.124,12`: move the map there 4 s after loading (like a user zooming in).
            let camera = (UserDefaults.standard.string(forKey: "debugPlacesCamera") ?? "").split(separator: ",").compactMap { Double($0) }
            if camera.count == 3 {
                try? await Task.sleep(for: .seconds(4))
                mapProxy.map?.setCenter(
                    CLLocationCoordinate2D(latitude: camera[0], longitude: camera[1]), zoomLevel: camera[2], animated: false)
                if UserDefaults.standard.string(forKey: "debugPlacesPanel") == "collapsed" {
                    try? await Task.sleep(for: .seconds(3))
                    detent = .collapsed
                }
            }
            #endif
        }
        .refreshable { await model.load(force: true) }
    }

    /// The search, after a pause in typing; nil while the field holds less than 2 characters.
    private func search() async {
        let text = query.trimmingCharacters(in: .whitespaces)
        // Another account's results never stay.
        results = nil
        guard text.count >= 2 else { return }
        try? await Task.sleep(for: .milliseconds(250))
        guard !Task.isCancelled, let client = AccountModel.shared.client else { return }
        do {
            let found = try await client.searchLocations(text)
            if !Task.isCancelled { results = found }
        } catch {
            AccountModel.shared.handle(error)
            if !Task.isCancelled { results = [] }
        }
    }

    private func select(_ id: String?) {
        model.selectedId = id
        guard id != nil else { return }
        focusId = UUID()
        if detent == .collapsed { detent = .half }
    }

    // MARK: Map

    private var map: some View {
        GeometryReader { geometry in
            ZStack(alignment: .bottom) {
                GeoPulseMapView(
                    style: MapStyle(profile: account.profile, server: AppConfig.serverURL),
                    content: model.mapContent(focusId: focusId), layers: MapLayers(),
                    bottomInset: PanelDetent.height(detent, in: geometry.size.height),
                    onSelectPlaceDot: { select($0) },
                    onVisibleBoundsChange: { bounds in
                        let new = MapPlace.Bounds(
                            south: bounds.south, west: bounds.west, north: bounds.north,
                            east: bounds.east)
                        if model.viewport.bounds != new { model.viewport.bounds = new }
                    },
                    proxy: mapProxy
                )
                .ignoresSafeArea(edges: .bottom)
                BottomPanel(detent: $detent, availableHeight: geometry.size.height) {
                    PlacesInViewHeader(model: model, viewport: model.viewport, navigation: navigation)
                } content: {
                    PlacesInViewList(model: model, viewport: model.viewport) { select($0) }
                }
            }
        }
    }

    // MARK: Cities and countries

    private var citiesList: some View {
        List(model.cities ?? []) { city in
            Button {
                navigation.open(.city(city.cityName))
            } label: {
                AreaRow(
                    icon: "building.2", tint: .blue, title: city.cityName,
                    subtitle: [city.country, city.uniquePlaces == 1 ? "1 place" : "\(city.uniquePlaces) places"]
                        .compactMap { $0 }.joined(separator: " · "),
                    detail: Formatting.visitsAndTime(city.visitCount, city.totalDuration))
            }
            .buttonStyle(.plain)
        }
        .listStyle(.insetGrouped)
        .overlay { if model.cities?.isEmpty == true { ContentUnavailableView("No cities yet", systemImage: "building.2") } }
    }

    private var countriesList: some View {
        List(model.countries ?? []) { country in
            Button {
                navigation.open(.country(country.countryName))
            } label: {
                AreaRow(
                    icon: "globe.europe.africa", tint: .green, title: country.countryName,
                    subtitle: [
                        country.cityCount == 1 ? "1 city" : "\(country.cityCount) cities",
                        country.uniquePlaces == 1 ? "1 place" : "\(country.uniquePlaces) places"
                    ].joined(separator: " · "),
                    detail: Formatting.visitsAndTime(country.visitCount, country.totalDuration),
                    flag: CountryFlags.emoji(for: country.countryName))
            }
            .buttonStyle(.plain)
        }
        .listStyle(.insetGrouped)
        .overlay { if model.countries?.isEmpty == true { ContentUnavailableView("No countries yet", systemImage: "globe") } }
    }
}

/// A city or country in a list: its name, what it holds, and the time spent there.
private struct AreaRow: View {
    let icon: String
    let tint: Color
    let title: String
    let subtitle: String
    let detail: String
    /// A country's flag instead of the icon.
    var flag: String?

    var body: some View {
        HStack(spacing: 12) {
            if let flag {
                Text(flag).font(.title2).frame(width: 34, height: 34)
            } else {
                Image(systemName: icon)
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(.white)
                    .frame(width: 34, height: 34)
                    .background(tint, in: Circle())
            }
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.body.weight(.semibold)).foregroundStyle(Color(.label))
                Text(subtitle).font(.subheadline).foregroundStyle(Color(.secondaryLabel)).lineLimit(1)
                Text(detail).font(.footnote).foregroundStyle(Color(.secondaryLabel)).monospacedDigit()
            }
            Spacer(minLength: 0)
            Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(Color(.tertiaryLabel))
        }
        .padding(.vertical, 2)
        .contentShape(Rectangle())
    }
}

/// What the search found: places, cities and countries, each opening its page.
private struct SearchResultsList: View {
    let results: [PlaceSearchResult]
    let query: String
    @Environment(\.timelineNavigation) private var navigation

    var body: some View {
        List {
            if results.isEmpty {
                Text("Nothing visited matches \"\(query)\".").foregroundStyle(Color(.secondaryLabel))
            }
            ForEach(results) { result in
                Button {
                    switch result.target {
                    case let .place(ref): navigation.open(.place(ref))
                    case let .city(name): navigation.open(.city(name))
                    case let .country(name): navigation.open(.country(name))
                    case nil: break
                    }
                } label: {
                    AreaRow(
                        icon: icon(result), tint: tint(result), title: result.displayName ?? result.name ?? "Place",
                        subtitle: kind(result),
                        detail: result.visitCount.map { $0 == 1 ? "1 visit" : "\($0) visits" } ?? "",
                        flag: result.target.flatMap { if case let .country(name) = $0 { CountryFlags.emoji(for: name) } else { nil } })
                }
                .buttonStyle(.plain)
                .disabled(result.target == nil)
            }
        }
        .listStyle(.insetGrouped)
    }

    private func kind(_ result: PlaceSearchResult) -> String {
        switch result.target {
        case .city: return "City"
        case .country: return "Country"
        case let .place(ref): return ref.kind == .favorite ? "Favorite" : "Place"
        case nil: return ""
        }
    }

    private func icon(_ result: PlaceSearchResult) -> String {
        switch result.target {
        case .city: return "building.2"
        case .country: return "globe.europe.africa"
        case let .place(ref): return ref.kind == .favorite ? "star.fill" : "mappin"
        case nil: return "mappin"
        }
    }

    private func tint(_ result: PlaceSearchResult) -> Color {
        switch result.target {
        case .city: return .blue
        case .country: return .green
        case let .place(ref): return ref.kind == .favorite ? Color(GeoPulseMapView.Coordinator.favoriteColor) : .orange
        case nil: return .gray
        }
    }
}

/// Above the places in view: the selected place (open it, or close), or how many places are in view.
private struct PlacesInViewHeader: View {
    @ObservedObject var model: PlacesAnalyticsModel
    @ObservedObject var viewport: PlacesAnalyticsModel.Viewport
    let navigation: TimelineNavigation

    @ViewBuilder var body: some View {
        if let place = model.selected {
            HStack(alignment: .top, spacing: 12) {
                VStack(alignment: .leading, spacing: 3) {
                    Text(place.locationName ?? "Place").font(.title3.weight(.semibold)).lineLimit(2)
                    Text(PlacesInViewList.detail(place)).font(.subheadline).foregroundStyle(Color(.secondaryLabel)).lineLimit(2)
                }
                Spacer(minLength: 4)
                if let ref = place.ref {
                    Button("Open") { navigation.open(.place(ref)) }.buttonStyle(.borderedProminent)
                }
                CloseButton { model.selectedId = nil }
            }
        } else {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text(model.inView.count == 1 ? "1 Place in View" : "\(model.inView.count) Places in View").font(.headline)
                    Text(
                        model.inView.count >= PlacesAnalyticsModel.inViewLimit
                            ? "The \(PlacesAnalyticsModel.inViewLimit) visited last. Zoom in for others."
                            : "\(model.places.count) places in all, latest visit first."
                    )
                    .font(.footnote).foregroundStyle(Color(.secondaryLabel))
                }
                Spacer()
            }
        }
    }
}

/// The places in view, latest visit first; tap one to select it on the map.
private struct PlacesInViewList: View {
    @ObservedObject var model: PlacesAnalyticsModel
    @ObservedObject var viewport: PlacesAnalyticsModel.Viewport
    let onSelect: (String) -> Void

    var body: some View {
        let shown = model.inView
        return ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
                if shown.isEmpty {
                    Text("No places here. Move or zoom out the map.").font(.subheadline)
                        .foregroundStyle(Color(.secondaryLabel)).padding(.vertical, 12)
                }
                ForEach(shown) { place in
                    Button {
                        onSelect(place.id)
                    } label: {
                        HStack(spacing: 12) {
                            Image(systemName: place.type == "favorite" ? "star.fill" : "mappin")
                                .font(.subheadline.weight(.semibold))
                                .foregroundStyle(.white)
                                .frame(width: 32, height: 32)
                                .background(
                                    place.type == "favorite" ? Color(GeoPulseMapView.Coordinator.favoriteColor) : Color.orange,
                                    in: Circle())
                            VStack(alignment: .leading, spacing: 2) {
                                Text(place.locationName ?? "Place").font(.body.weight(.semibold)).lineLimit(1)
                                    .foregroundStyle(Color(.label))
                                Text(Self.detail(place)).font(.subheadline).foregroundStyle(Color(.secondaryLabel)).lineLimit(1)
                            }
                            Spacer(minLength: 0)
                        }
                        .padding(.vertical, 8)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .background(place.id == model.selectedId ? Color.accentColor.opacity(0.12) : .clear)
                    Divider().padding(.leading, 44)
                }
            }
            .padding(.horizontal)
            .padding(.vertical, 6)
        }
    }

    /// "London, United Kingdom · 12 visits · last Wed 18 Mar".
    static func detail(_ place: MapPlace) -> String {
        let area = [place.city, place.country].compactMap { $0 }.joined(separator: ", ")
        var parts = [area.isEmpty ? nil : area, place.visitCount == 1 ? "1 visit" : "\(place.visitCount) visits"].compactMap { $0 }
        if let last = place.lastVisit {
            let calendar = Formatting.calendar
            parts.append(
                "last "
                    + Formatting.preferences.day(
                        last, in: calendar.timeZone,
                        year: !calendar.isDate(last, equalTo: Date(), toGranularity: .year)))
        }
        return parts.joined(separator: " · ")
    }
}
