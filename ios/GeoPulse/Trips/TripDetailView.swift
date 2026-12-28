import CoreLocation
import SwiftUI
import TrackerCore

// A trip's page, like the web's TripWorkspacePage.vue without the plan: its days on a map, totals, places, photos
// and stays, with editing and deleting for the owner.

/// What a trip's page and its lists show. One per trip, kept while the app runs, so the lists pushed from the page
/// (all days, all places) use what the page loaded.
@MainActor
final class TripDetailModel: ObservableObject {
    @Published private(set) var trip: TravelTrip?
    @Published private(set) var summary: TripSummary?
    @Published private(set) var timeline: Timeline?
    @Published private(set) var path: [[PathPoint]] = []
    @Published private(set) var days: [TimelineDay] = []
    @Published private(set) var places: [TripPlace] = []
    @Published private(set) var failure: String?
    @Published private(set) var loading = false
    let photos = PlacePhotos()
    let stays = StayList(pageSize: 5)
    let tripId: Int64
    private var generation = 0

    private static var models: [Int64: TripDetailModel] = [:]
    private static var identity: String?

    static func model(for id: Int64) -> TripDetailModel {
        // Another account: nothing loaded for the previous one is reused.
        if identity != AccountModel.shared.identity {
            models = [:]
            identity = AccountModel.shared.identity
        }
        if let model = models[id] { return model }
        let model = TripDetailModel(tripId: id)
        models[id] = model
        return model
    }

    private init(tripId: Int64) {
        self.tripId = tripId
    }

    var calendar: Calendar { Formatting.calendar }

    /// The data is the owner's; place pages and the Timeline are the signed-in user's own.
    var owned: Bool { trip?.owned != false }

    func load(_ known: TravelTrip? = nil) async {
        // Models belong to one account (`model(for:)`): a load that outlives a sign-in changes nothing.
        guard Self.identity == AccountModel.shared.identity, let client = AccountModel.shared.client else {
            failure = APIError.signedOut.localizedDescription
            return
        }
        if trip == nil, let known { trip = known }
        generation += 1
        let generation = self.generation
        loading = true
        defer { if generation == self.generation { loading = false } }
        do {
            let trip = try await client.trip(id: tripId)
            guard generation == self.generation, Self.identity == AccountModel.shared.identity else { return }
            self.trip = trip
            failure = nil
            // Before it starts (or without dates) there is nothing recorded to show.
            guard let range = trip.range, range.start <= Date() else {
                clear()
                return
            }
            let zones = Formatting.preferences.locationTime && trip.owned
            async let summary = try? client.tripSummary(id: tripId)
            async let timeline = client.tripTimeline(id: tripId, locationTimezones: zones)
            // The user's own trip: the path as the Timeline loads it, split where recording stopped. A shared trip's
            // path is only readable through the trip.
            async let path = trip.owned ? client.path(from: range.start, to: range.end) : client.tripPath(id: tripId)
            let (loadedSummary, loadedTimeline, loadedPath) = try await (summary, timeline, path)
            guard generation == self.generation, Self.identity == AccountModel.shared.identity else { return }
            let dayStarts = trip.days(in: calendar)
            let rangeEnd = dayStarts.last.flatMap { TravelTrip.nextDay(after: $0, in: calendar) } ?? range.end
            self.summary = loadedSummary
            self.timeline = loadedTimeline
            self.path = loadedPath
            days = TimelineDay.days(timeline: loadedTimeline, dayStarts: dayStarts, rangeEnd: rangeEnd)
            places = TripPlace.places(of: loadedTimeline.stays, within: range)
            stays.fetch = StaysSource.trip(tripId, name: trip.name).fetcher(client)
            await stays.reload()
            await photos.load(PhotoQuery.trip(trip))
        } catch {
            guard generation == self.generation, Self.identity == AccountModel.shared.identity else { return }
            AccountModel.shared.handle(error)
            if case .http(404, _, _) = error as? APIError {
                trip = nil
                clear()
                failure = "This trip no longer exists."
            } else if trip == nil || timeline == nil {
                failure = error.localizedDescription
            }
        }
    }

    func changed(_ trip: TravelTrip) {
        self.trip = trip
    }

    private func clear() {
        summary = nil
        timeline = nil
        path = []
        days = []
        places = []
        stays.fetch = nil
        Task { await photos.load(nil) }
    }

    // MARK: Map

    /// The day colors of the trip's days (the profile's palette), or nil for a one-day trip.
    var dayColors: [String]? {
        MapAppearance(preferences: AccountModel.shared.profile?.preferences).dayColors(count: days.count)
    }

    /// The days as rows, empty days in a row together.
    var dayRuns: [TripDayRun] { TripDayRun.runs(days.map { day in day.entries.allSatisfy { $0.apiKind == .dataGap } }) }

    func dayColor(_ index: Int) -> String? {
        dayColors.map { $0[min(index, $0.count - 1)] }
    }

    /// The path in day colors and the places numbered like the list.
    func mapContent(focusId: UUID) -> MapContent? {
        guard !path.isEmpty || !places.isEmpty else { return nil }
        let appearance = MapAppearance(preferences: AccountModel.shared.profile?.preferences)
        var content = MapContent()
        content.focusId = focusId
        content.clusterStays = false
        content.lineStyle = MapContent.LineStyle(
            pathWidth: appearance.pathWidth, highlightWidth: appearance.highlightedPathWidth,
            outline: appearance.outlineEnabled)
        if let colors = dayColors {
            content.path = PathPoint.splitByDay(path, dayStarts: days.map(\.start)).map { piece in
                MapContent.Line(coordinates: piece.points.map(\.coordinate), color: colors[min(piece.day, colors.count - 1)])
            }
        } else {
            content.path = path.filter { $0.count >= 2 }.map {
                MapContent.Line(coordinates: $0.map(\.coordinate), color: appearance.defaultPathColor)
            }
        }
        let inputs = places.enumerated().map { index, place in
            MapContent.StayInput(
                id: place.id, itemId: place.id, number: index + 1, placeKey: place.id,
                coordinate: CLLocationCoordinate2D(latitude: place.latitude, longitude: place.longitude))
        }
        content.stays = MapContent.markers(inputs, selectedIds: [])
        content.photos = photos.mapPhotos
        content.focus = content.path.flatMap(\.coordinates) + inputs.map(\.coordinate)
        return content
    }
}

struct TripDetailView: View {
    let tripId: Int64
    @ObservedObject var trips: TripsModel
    @Binding var routes: [TripsRoute]
    @StateObject private var model: TripDetailModel
    @State private var focusId = UUID()
    @State private var editing = false
    @State private var confirmingDelete = false
    @State private var actionError: String?
    @State private var viewingPhotos: PhotoViewerItem?
    @Environment(\.timelineNavigation) private var navigation

    init(tripId: Int64, trips: TripsModel, routes: Binding<[TripsRoute]>) {
        self.tripId = tripId
        self.trips = trips
        _routes = routes
        _model = StateObject(wrappedValue: TripDetailModel.model(for: tripId))
    }

    private var calendar: Calendar { model.calendar }
    #if DEBUG
    private static var debugDone = false
    #endif

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                if let trip = model.trip {
                    VStack(alignment: .leading, spacing: 16) {
                        if let content = model.mapContent(focusId: focusId) {
                            DetailMap(
                                content: content, height: 280,
                                onSelectStays: { ids in openPlace(ids.first) },
                                onSelectPhotos: { viewingPhotos = model.photos.viewer(ids: $0) })
                        }
                        header(trip)
                        actions(trip)
                        if model.timeline != nil, let failure = model.failure {
                            // A refresh failed: what is shown is from before.
                            Label("Couldn't refresh: \(failure)", systemImage: "exclamationmark.triangle")
                                .font(.footnote).foregroundStyle(Color(.secondaryLabel))
                        }
                        if let notes = trip.notes?.trimmingCharacters(in: .whitespacesAndNewlines), !notes.isEmpty {
                            DetailCard(title: "Notes") {
                                Text(notes).font(.subheadline).fixedSize(horizontal: false, vertical: true)
                            }
                        }
                        if trip.range == nil {
                            notice(
                                "No dates yet", icon: "calendar.badge.plus",
                                text: trip.owned
                                    ? "Set the dates and GeoPulse shows where you went, with your stays and photos."
                                    : "The owner hasn't set the dates yet.")
                        } else if trip.currentStatus() == .upcoming {
                            notice(
                                TripText.when(trip, in: calendar) ?? "Upcoming", icon: "calendar",
                                text: "Once the trip starts, its days, places and photos show here.")
                        } else if model.timeline != nil {
                            statsCard
                            if !model.days.isEmpty { daysCard.id("days") }
                            if !model.places.isEmpty { placesCard.id("places") }
                            PlacePhotosCard(
                                photos: model.photos, title: "Photos of \(trip.name)", calendar: calendar,
                                viewing: $viewingPhotos
                            )
                            .id("photos")
                            if model.owned {
                                StaysSection(list: model.stays, source: .trip(trip.id, name: trip.name), calendar: calendar)
                                    .id("stays")
                            }
                        } else if model.loading {
                            ProgressView().frame(maxWidth: .infinity).padding(.top, 20)
                        } else if let failure = model.failure {
                            DetailCard(title: "Couldn't load the trip's days") {
                                Text(failure).font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                                Button("Try Again") { Task { await model.load() } }
                            }
                        }
                    }
                    .padding(.horizontal)
                    .padding(.bottom, 24)
                } else if let failure = model.failure {
                    ContentUnavailableView {
                        Label("Couldn't load the trip", systemImage: "exclamationmark.triangle")
                    } description: {
                        Text(failure)
                    } actions: {
                        Button("Try Again") { Task { await model.load() } }
                    }
                    .padding(.top, 60)
                } else {
                    ProgressView().frame(maxWidth: .infinity).padding(.top, 80)
                }
            }
            .onChange(of: model.timeline == nil) { debugScroll(proxy) }
        }
        .background(Color(.systemGroupedBackground))
        .navigationTitle(model.trip?.name ?? "Trip")
        .navigationBarTitleDisplayMode(.inline)
        .refreshable { await model.load() }
        .task {
            await model.load(trips.trip(tripId))
            #if DEBUG
            // The page appears again when its tab is shown again: screenshot actions run once.
            guard !Self.debugDone else { return }
            Self.debugDone = true
            if UserDefaults.standard.string(forKey: "debugTripPage") == "edit" { editing = true }
            if UserDefaults.standard.string(forKey: "debugTripPage") == "delete" { confirmingDelete = true }
            // `-debugTripOpen day:12` (that day on the Timeline), `timeline` (the whole trip), `place:0`, `stay:0`.
            if let open = UserDefaults.standard.string(forKey: "debugTripOpen"), let trip = model.trip {
                let parts = open.split(separator: ":").map(String.init)
                let index = Int(parts.last ?? "") ?? 0
                switch parts.first {
                case "day" where model.days.indices.contains(index):
                    AppRouter.shared.showOnTimeline(.days(model.days[index].start, model.days[index].start))
                case "timeline":
                    showOnTimeline(trip)
                    // `-debugTripReturn YES`: back to Trips a few seconds later (the trip page must still be open).
                    if UserDefaults.standard.bool(forKey: "debugTripReturn") {
                        DispatchQueue.main.asyncAfter(deadline: .now() + 4) { AppRouter.shared.tab = .trips }
                    }
                case "place": openPlace(model.places.indices.contains(index) ? model.places[index].id : nil)
                case "stay" where model.stays.stays.indices.contains(index):
                    navigation.showStay(model.stays.stays[index].id, model.stays.stays[index].timestamp)
                default: break
                }
            }
            #endif
        }
        .onChange(of: model.places.count) { focusId = UUID() }
        .sheet(isPresented: $editing) {
            if let trip = model.trip {
                TripEditSheet(trip: trip) { draft in
                    guard let client = AccountModel.shared.client else { throw APIError.signedOut }
                    let identity = AccountModel.shared.identity
                    let updated = try await client.updateTrip(id: trip.id, draft)
                    guard identity == AccountModel.shared.identity else { return }
                    Task { await TimelineModel.shared.labelsChanged() }
                    model.changed(updated)
                    trips.replace(updated)
                    await model.load()
                }
            }
        }
        .confirmationDialog(
            model.trip.map { "Delete \"\($0.name)\"?" } ?? "", isPresented: $confirmingDelete,
            titleVisibility: .visible
        ) {
            if model.trip?.timelineLabelId != nil {
                Button("Delete Trip Only", role: .destructive) { delete(label: false) }
                Button("Delete Trip and Its Label", role: .destructive) { delete(label: true) }
            } else {
                Button("Delete Trip", role: .destructive) { delete(label: false) }
            }
        } message: {
            Text(
                model.trip?.timelineLabelId != nil
                    ? "The trip has a timeline label with its name and dates. Keep the label on your timeline, or delete it too."
                    : "Your timeline stays as it is.")
        }
        .fullScreenCover(item: $viewingPhotos) { item in PhotoViewer(item: item, calendar: calendar) }
        .alert("Couldn't do it", isPresented: Binding(get: { actionError != nil }, set: { if !$0 { actionError = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(actionError ?? "")
        }
    }

    // MARK: Parts

    private func header(_ trip: TravelTrip) -> some View {
        HStack(alignment: .top, spacing: 12) {
            Image(systemName: "suitcase.fill")
                .font(.headline)
                .foregroundStyle(.white)
                .frame(width: 40, height: 40)
                .background(Color(hex: trip.color ?? "#3b82f6"), in: Circle())
            VStack(alignment: .leading, spacing: 6) {
                Text(trip.name).font(.title2.weight(.bold)).fixedSize(horizontal: false, vertical: true)
                Text(TripText.dates(trip, in: calendar)).font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                HStack(spacing: 6) {
                    let status = trip.currentStatus()
                    Tag(
                        text: status == .active ? (TripText.when(trip, in: calendar) ?? status.title) : status.title,
                        tint: tint(status))
                    if !trip.owned { Tag(text: "Shared by \(trip.ownerFullName ?? "a friend")", tint: .purple) }
                }
            }
            Spacer(minLength: 0)
        }
    }

    private func tint(_ status: TripStatus) -> Color {
        switch status {
        case .active: return .green
        case .upcoming: return .blue
        case .completed: return Color(.secondaryLabel)
        case .unplanned: return .orange
        case .cancelled: return .red
        }
    }

    @ViewBuilder private func actions(_ trip: TravelTrip) -> some View {
        let showsTimeline = trip.owned && (trip.range.map { $0.start <= Date() } ?? false)
        if showsTimeline || trip.owned {
            HStack(spacing: 10) {
                if showsTimeline {
                    ActionButton(title: "Timeline", icon: "map") { showOnTimeline(trip) }
                }
                if trip.owned {
                    ActionButton(title: trip.range == nil ? "Set Dates" : "Edit", icon: "pencil") { editing = true }
                    Menu {
                        Button("Delete Trip", systemImage: "trash", role: .destructive) { confirmingDelete = true }
                    } label: {
                        ActionLabel(title: "More", icon: "ellipsis.circle")
                    }
                    .buttonStyle(.bordered)
                    .buttonBorderShape(.roundedRectangle(radius: 12))
                }
            }
        }
    }

    private func notice(_ title: String, icon: String, text: String) -> some View {
        DetailCard(title: title) {
            Label(text, systemImage: icon).font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    private var statsCard: some View {
        let distance = model.summary?.totalDistanceMeters ?? model.days.reduce(0) { $0 + $1.summary.distanceMeters }
        let moving = model.summary?.totalTripDurationSeconds ?? model.days.reduce(0) { $0 + $1.summary.movingSeconds }
        let stays = model.timeline?.stays.count ?? 0
        let items: [(String, String, String, Color)] = [
            ("Distance", Formatting.distance(distance), "point.topleft.down.to.point.bottomright.curvepath", .blue),
            ("Moving", Formatting.duration(moving), "timer", .orange),
            ("Stays", "\(stays)", "mappin.and.ellipse", .green),
            ("Places", "\(model.places.count)", "building.2", .red)
        ]
        return DetailCard(title: "Statistics") {
            Grid(horizontalSpacing: 10, verticalSpacing: 10) {
                ForEach(0..<2, id: \.self) { row in
                    GridRow {
                        ForEach(items[(row * 2)..<(row * 2 + 2)], id: \.0) { item in
                            VStack(alignment: .leading, spacing: 4) {
                                Label(item.0, systemImage: item.2).font(.caption.weight(.medium)).foregroundStyle(item.3).lineLimit(1)
                                Text(item.1).font(.title3.weight(.semibold).monospacedDigit()).lineLimit(1).minimumScaleFactor(0.7)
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
    }

    private static let inlineDays = 6
    private static let inlinePlaces = 5

    private var daysCard: some View {
        DetailCard(
            title: model.days.count == 1 ? "1 Day" : "\(model.days.count) Days",
            subtitle: model.owned ? "Tap a day to see it on the Timeline." : nil
        ) {
            let runs = model.dayRuns
            VStack(spacing: 0) {
                ForEach(Array(runs.prefix(Self.inlineDays).enumerated()), id: \.offset) { index, run in
                    if index > 0 { Divider() }
                    TripDayRunRow(run: run, model: model)
                }
                if runs.count > Self.inlineDays {
                    Divider()
                    allButton("All \(model.days.count) Days") { routes.append(.days(tripId)) }
                }
            }
        }
    }

    private var placesCard: some View {
        DetailCard(
            title: model.places.count == 1 ? "1 Place" : "\(model.places.count) Places",
            subtitle: "Where you spent the most time, numbered like the map."
        ) {
            VStack(spacing: 0) {
                ForEach(Array(model.places.prefix(Self.inlinePlaces).enumerated()), id: \.element.id) { index, place in
                    if index > 0 { Divider().padding(.leading, 40) }
                    TripPlaceRow(place: place, number: index + 1, tappable: model.owned)
                }
                if model.places.count > Self.inlinePlaces {
                    Divider()
                    allButton("All \(model.places.count) Places") { routes.append(.places(tripId)) }
                }
            }
        }
    }

    private func allButton(_ title: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack {
                Text(title).font(.body.weight(.medium))
                Spacer()
                Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(Color(.tertiaryLabel))
            }
            .padding(.vertical, 11)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .foregroundStyle(Color.accentColor)
    }

    // MARK: Actions

    private func openPlace(_ id: String?) {
        guard model.owned, let place = model.places.first(where: { $0.id == id }), let ref = place.ref else { return }
        navigation.open(.place(ref))
    }

    /// The trip's days on the Timeline (its first 31, the Timeline's longest range).
    private func showOnTimeline(_ trip: TravelTrip) {
        let days = trip.days(in: calendar)
        guard let first = days.first, let last = days.prefix(TimelineModel.maxDays).last else { return }
        AppRouter.shared.showOnTimeline(.days(first, min(last, calendar.startOfDay(for: Date()))))
    }

    private func delete(label: Bool) {
        Task {
            do {
                guard let client = AccountModel.shared.client else { throw APIError.signedOut }
                let identity = AccountModel.shared.identity
                try await client.deleteTrip(id: tripId, deletingLabel: label)
                guard identity == AccountModel.shared.identity else { return }
                Task { await TimelineModel.shared.labelsChanged() }
                trips.removed(tripId)
                routes.removeAll()
            } catch {
                AccountModel.shared.handle(error)
                actionError = error.localizedDescription
            }
        }
    }
}

/// A day of a trip, or days in a row with nothing recorded.
struct TripDayRunRow: View {
    let run: TripDayRun
    @ObservedObject var model: TripDetailModel

    var body: some View {
        switch run {
        case let .day(index):
            let day = model.days[index]
            TripDayRow(
                day: day, number: index + 1, color: model.dayColor(index), calendar: model.calendar,
                tappable: model.owned
            ) {
                AppRouter.shared.showOnTimeline(.days(day.start, day.start))
            }
        case let .empty(first, last):
            HStack(spacing: 12) {
                Capsule().fill(Color(.tertiaryLabel)).frame(width: 5, height: 34)
                VStack(alignment: .leading, spacing: 2) {
                    Text(
                        "Days \(first + 1)–\(last + 1) · \(Formatting.range(from: model.days[first].start, to: model.days[last].start, in: model.calendar))"
                    )
                    .font(.body.weight(.semibold))
                    Text("Nothing recorded").font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                }
                Spacer(minLength: 0)
            }
            .padding(.vertical, 9)
            .accessibilityElement(children: .combine)
        }
    }
}

/// A day of a trip: its color on the map, its date and totals.
struct TripDayRow: View {
    let day: TimelineDay
    let number: Int
    let color: String?
    let calendar: Calendar
    let tappable: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 12) {
                Capsule().fill(Color(hex: color ?? "#007bff")).frame(width: 5, height: 34)
                VStack(alignment: .leading, spacing: 2) {
                    Text("Day \(number) · \(Formatting.day(day.start, in: calendar))").font(.body.weight(.semibold))
                        .foregroundStyle(Color(.label))
                    Text(totals).font(.subheadline).foregroundStyle(Color(.secondaryLabel)).lineLimit(1)
                }
                Spacer(minLength: 0)
                if tappable {
                    Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(Color(.tertiaryLabel))
                }
            }
            .padding(.vertical, 9)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!tappable)
        .accessibilityElement(children: .combine)
    }

    private var totals: String {
        var parts: [String] = []
        if day.summary.distanceMeters > 0 { parts.append(Formatting.distance(day.summary.distanceMeters)) }
        if day.summary.stays > 0 { parts.append(day.summary.stays == 1 ? "1 stay" : "\(day.summary.stays) stays") }
        let first = day.entries.first { $0.isStay }.map(\.title)
        if let first { parts.append(first) }
        return parts.isEmpty ? "Nothing recorded" : parts.joined(separator: " · ")
    }
}

/// A place of a trip, numbered like the map; it opens the place's page.
struct TripPlaceRow: View {
    let place: TripPlace
    let number: Int
    let tappable: Bool
    @Environment(\.timelineNavigation) private var navigation

    var body: some View {
        Button {
            if let ref = place.ref { navigation.open(.place(ref)) }
        } label: {
            RankedRow(
                number: number, title: place.name,
                detail: [Formatting.visitsAndTime(place.visits, place.seconds), place.city].compactMap { $0 }.joined(separator: " · "),
                icon: place.ref?.kind == .favorite ? "star.fill" : nil)
        }
        .buttonStyle(.plain)
        .disabled(!tappable || place.ref == nil)
    }
}

/// Every day of a trip.
struct TripDaysView: View {
    let tripId: Int64
    @ObservedObject private var model: TripDetailModel

    init(tripId: Int64) {
        self.tripId = tripId
        model = TripDetailModel.model(for: tripId)
    }

    var body: some View {
        List {
            ForEach(Array(model.dayRuns.enumerated()), id: \.offset) { _, run in
                TripDayRunRow(run: run, model: model)
            }
        }
        .navigationTitle("Days of \(model.trip?.name ?? "the Trip")")
        .navigationBarTitleDisplayMode(.inline)
    }
}

/// Every place of a trip, by time spent.
struct TripPlacesView: View {
    let tripId: Int64
    @ObservedObject private var model: TripDetailModel

    init(tripId: Int64) {
        self.tripId = tripId
        model = TripDetailModel.model(for: tripId)
    }

    var body: some View {
        List {
            ForEach(Array(model.places.enumerated()), id: \.element.id) { index, place in
                TripPlaceRow(place: place, number: index + 1, tappable: model.owned)
            }
        }
        .navigationTitle("Places of \(model.trip?.name ?? "the Trip")")
        .navigationBarTitleDisplayMode(.inline)
    }
}

// MARK: - Editing

/// A new trip, or changing one: name, days, color, notes; a trip with dates can be marked cancelled.
struct TripEditSheet: View {
    let trip: TravelTrip?
    let onSave: (TripDraft) async throws -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var draft: TripDraft
    @State private var hasDates: Bool
    @State private var firstDay: Date
    @State private var lastDay: Date
    @State private var color: Color
    @State private var saving = false
    @State private var failure: String?

    static let colors = ["#3b82f6", "#10b981", "#f59e0b", "#ef4444", "#8b5cf6", "#ec4899", "#06b6d4", "#84cc16"]

    init(trip: TravelTrip?, onSave: @escaping (TripDraft) async throws -> Void) {
        self.trip = trip
        self.onSave = onSave
        var draft = trip.map(TripDraft.init) ?? TripDraft()
        if trip == nil { draft.color = Self.colors.randomElement() ?? "#3b82f6" }
        _draft = State(initialValue: draft)
        let calendar = Formatting.calendar
        let today = calendar.startOfDay(for: Date())
        _hasDates = State(initialValue: trip == nil || trip?.range != nil)
        _firstDay = State(initialValue: trip?.range.map { calendar.startOfDay(for: $0.start) } ?? today)
        _lastDay = State(
            initialValue: trip?.range.map { calendar.startOfDay(for: $0.end.addingTimeInterval(-0.001)) }
                ?? (calendar.date(byAdding: .day, value: 2, to: today) ?? today))
        _color = State(initialValue: Color(hex: draft.color))
    }

    /// A trip with dates keeps them (the server doesn't take them away again).
    private var canRemoveDates: Bool { trip?.range == nil }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("Name", text: $draft.name)
                }
                Section {
                    if canRemoveDates {
                        Toggle("Dates", isOn: $hasDates)
                    }
                    if hasDates {
                        DatePicker("First Day", selection: $firstDay, displayedComponents: .date)
                        DatePicker("Last Day", selection: $lastDay, in: firstDay..., displayedComponents: .date)
                    }
                } footer: {
                    Text(
                        hasDates
                            ? "Whole days in your GeoPulse timezone. The trip also shows as a label on your timeline."
                            : "Add dates later, once you know them.")
                }
                Section("Color") {
                    HStack(spacing: 10) {
                        ForEach(Self.colors, id: \.self) { hex in
                            Button {
                                color = Color(hex: hex)
                            } label: {
                                Circle().fill(Color(hex: hex)).frame(width: 28, height: 28)
                                    .overlay(Circle().stroke(Color(.label), lineWidth: hex == color.hex ? 2.5 : 0).padding(-3))
                            }
                            .buttonStyle(.plain)
                            .accessibilityLabel("Color \(hex)")
                        }
                        Spacer(minLength: 0)
                        ColorPicker("Other Color", selection: $color, supportsOpacity: false).labelsHidden()
                    }
                }
                Section("Notes") {
                    TextField("Notes", text: $draft.notes, axis: .vertical).lineLimit(3...8)
                }
                if let trip, hasDates {
                    if trip.status == .cancelled {
                        // The server keeps a cancellation whatever status is sent (TripService.applyTripUpdate).
                        Section {
                            LabeledContent("Status", value: "Cancelled")
                        } footer: {
                            Text("GeoPulse can't undo a cancellation.")
                        }
                    } else {
                        Section {
                            Toggle("Cancelled", isOn: $draft.cancelled)
                        } footer: {
                            Text(
                                draft.cancelled
                                    ? "A cancelled trip can't be made active again."
                                    : "Otherwise the trip is upcoming, now or past by its dates.")
                        }
                    }
                }
                if let failure {
                    Section { Text(failure).foregroundStyle(.red) }
                }
            }
            .navigationTitle(trip == nil ? "New Trip" : "Edit Trip")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    if saving {
                        ProgressView()
                    } else {
                        Button(trip == nil ? "Create" : "Save", action: save).disabled(current.problem != nil)
                    }
                }
            }
            .onChange(of: firstDay) { _, first in if lastDay < first { lastDay = first } }
        }
        .environment(\.locale, Formatting.locale)
        .environment(\.timeZone, Formatting.calendar.timeZone)
        .interactiveDismissDisabled(saving)
    }

    /// The draft with the chosen days and color.
    private var current: TripDraft {
        var draft = draft
        draft.color = color.hex
        let calendar = Formatting.calendar
        if let range = trip?.range, hasDates, calendar.isDate(firstDay, inSameDayAs: range.start),
            calendar.isDate(lastDay, inSameDayAs: range.end.addingTimeInterval(-0.001))
        {
            // The days weren't changed: the trip keeps its own start and end (a label's may be at any time of day),
            // so saving the name or notes doesn't move it or its label.
            draft.startTime = range.start
            draft.endTime = range.end
        } else if hasDates {
            let range = TripDraft.range(firstDay: firstDay, lastDay: lastDay, in: calendar)
            draft.startTime = range.start
            draft.endTime = range.end
        } else {
            draft.startTime = nil
            draft.endTime = nil
            draft.cancelled = false
        }
        return draft
    }

    private func save() {
        let draft = current
        if let problem = draft.problem {
            failure = problem
            return
        }
        saving = true
        failure = nil
        Task {
            do {
                try await onSave(draft)
                dismiss()
            } catch {
                AccountModel.shared.handle(error)
                failure = error.localizedDescription
            }
            saving = false
        }
    }
}

extension Color {
    /// "#rrggbb" of the color in sRGB.
    var hex: String {
        var red: CGFloat = 0
        var green: CGFloat = 0
        var blue: CGFloat = 0
        var alpha: CGFloat = 0
        UIColor(self).getRed(&red, green: &green, blue: &blue, alpha: &alpha)
        func byte(_ value: CGFloat) -> Int { Int((min(1, max(0, value)) * 255).rounded()) }
        return String(format: "#%02x%02x%02x", byte(red), byte(green), byte(blue))
    }
}
