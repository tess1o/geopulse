import Combine
import CoreLocation
import Foundation
import SwiftUI
import TrackerCore

/// Loads a range of days (one by default) of the timeline, its path and weather, in the user's GeoPulse
/// timezone, and splits it into days like the web.
/// What a page that changed something on the server needs from the Timeline: follow the rebuild it started.
@MainActor
protocol TimelineFollowing: AnyObject {
    func followMutation(_ change: TimelineMutation) async
    func followRebuild(jobId: String?, scheduled: Bool) async
}

@MainActor
final class TimelineModel: ObservableObject, TimelineFollowing {
    enum State: Equatable {
        case idle, loading, loaded, signedOut
        case failed(String)
    }

    nonisolated static let maxDays = 31

    /// The first day of the range (start of day in the profile timezone).
    @Published private(set) var day: Date
    /// How many days the range covers (1 = a single day).
    @Published private(set) var dayCount = 1
    @Published private(set) var days: [TimelineDay] = []
    /// Totals of the whole range (each place counted once).
    @Published private(set) var rangeSummary: DaySummary?
    @Published private(set) var state: State = .idle
    @Published private(set) var selectedId: String?
    /// A place with several visits was tapped on the map: the rows of those visits (all days).
    @Published private(set) var selectedPlaceIds: [String]?
    /// A visit opened from a place card: where "Back" returns to.
    @Published private(set) var returnPlaceIds: [String]?
    @Published private(set) var mapContent = MapContent()

    /// A favorite or a GPS point tapped on the map; shown in the panel instead of the list.
    enum MapPick: Equatable {
        case favorite(Int64)
        case point(Int64)
        /// A pin dropped with a long press.
        case pin(Double, Double)
    }

    @Published private(set) var mapPick: MapPick?
    /// The map's layers; turning one on loads its data.
    @Published var layers = MapLayers.load() {
        didSet {
            guard layers != oldValue else { return }
            layers.save()
            if case .favorite = mapPick, !layers.favorites { mapPick = nil }
            if case .point = mapPick, !layers.rawPoints { mapPick = nil }
            if !layers.favorites { layerErrors["favorites"] = nil }
            if !layers.rawPoints { layerErrors["points"] = nil }
            updateMap(keepCamera: true)
            Task { await loadLayers() }
        }
    }
    /// Data a layer loaded, with what it belongs to: an account, or an account and a range. It shows only
    /// while that is still what's on screen, so nothing of another day or account is ever drawn.
    struct Keyed<Value> {
        var key: String
        var value: Value
    }

    @Published private var favoritesData: Keyed<[FavoritePlace]>?
    @Published private var rawPointsData: Keyed<RawGpsPoints>?
    @Published private var immichData: Keyed<Bool>?
    @Published private var photosData: Keyed<[ImmichPhoto]>?
    @Published private var labelsData: Keyed<[TimelineLabel]>?
    @Published private var notesData: Keyed<[TimelineNote]>?
    @Published private var memosData: Keyed<MemosSettings?>?
    @Published private var matchingData: Keyed<[Int64: MapMatchedTrip]>?
    /// Keyed by range and heatmap layer (stays or trips).
    @Published private var heatmapData: Keyed<[HeatmapPoint]>?

    /// Road matching is on for the user and the server.
    var mapMatchingOn: Bool { AccountModel.shared.profile?.mapMatchingOn == true }

    /// The shown trips, once each (an overnight trip shows on two days).
    var mapTrips: [MapMatching.Trip] { MapMatching.trips(of: entries) }

    /// The trips to match: not the excluded movement types, and not routes drawn by hand (like the web).
    private var eligibleTrips: [MapMatching.Trip] {
        MapMatching.eligible(entries, excluded: AccountModel.shared.profile?.preferences?.mapMatchingExcludedMovementTypes ?? [])
    }

    /// What road matching did with each shown trip.
    var matching: [Int64: MapMatchedTrip] {
        mapMatchingOn && matchingData?.key == rangeKey ? matchingData?.value ?? [:] : [:]
    }

    /// Every trip has its final answer: roads can be drawn.
    var matchingSettled: Bool { MapMatching.settled(eligibleTrips.map(\.id), matching) }

    /// Trips still being matched.
    var pendingMatches: Int { matching.values.filter(\.isPending).count }

    /// Some trip is drawn on roads: the route choice applies.
    var routeAvailable: Bool { matchingSettled && matching.values.contains(where: \.isMatched) }

    /// The road matching of a trip, for its card.
    func matching(for entry: TimelineEntry) -> MapMatchedTrip? {
        guard entry.isTrip, let id = entry.serverId else { return nil }
        return matching[id]
    }

    /// The path as drawn: trips on roads when matched (unless the user picked the GPS line).
    private var drawnPath: [[PathPoint]] {
        guard routeAvailable, layers.route != "raw" else { return path }
        // All shown trips: those not matched (or left out of matching) keep their GPS points.
        return MapMatching.activePath(raw: path, trips: mapTrips, matched: matching)
    }

    /// Asks the server for the trips' roads, then asks again for queued ones until all have an answer.
    private func loadMatching(rangeId: String, force: Bool) async {
        // A rebuild replaces the trips (new ids): matching waits for it, then runs with the new ones.
        guard mapMatchingOn, rebuild == nil, let client = AccountModel.shared.client else { return }
        let ids = eligibleTrips.map(\.id)
        let flight = "matching|\(rangeId)"
        guard !ids.isEmpty, force || matchingData?.key != rangeId, !inFlight.contains(flight) else { return }
        inFlight.insert(flight)
        defer { inFlight.remove(flight) }
        var resolved: [Int64: MapMatchedTrip] = [:]
        do {
            for start in stride(from: 0, to: ids.count, by: MapMatching.batchSize) {
                let batch = Array(ids[start..<min(ids.count, start + MapMatching.batchSize)])
                let answer = try await client.mapMatching(tripIds: batch)
                guard answer.enabled else { return }
                resolved = MapMatching.merge(resolved, answer.trips)
            }
            guard rangeId == rangeKey else { return }
            matchingData = Keyed(key: rangeId, value: resolved)
            updateMap(keepCamera: true)
            var attempt = 0
            while attempt < 20 {
                let pending = resolved.values.filter { $0.isPending && $0.targetId != nil }
                guard !pending.isEmpty else { break }
                try await Task.sleep(for: .seconds(MapMatching.pollDelay(pending, attempt: attempt)))
                attempt += 1
                guard rangeId == rangeKey else { return }
                let targets = pending.compactMap(\.targetId)
                do {
                    for start in stride(from: 0, to: targets.count, by: MapMatching.batchSize) {
                        let batch = Array(targets[start..<min(targets.count, start + MapMatching.batchSize)])
                        resolved = MapMatching.merge(resolved, try await client.mapMatchingStatus(targetIds: batch))
                    }
                } catch {
                    // A failed check is tried again at the next turn.
                    TrackerController.shared.log("Road matching check failed: \(error.localizedDescription)")
                    continue
                }
                guard rangeId == rangeKey else { return }
                matchingData = Keyed(key: rangeId, value: resolved)
                updateMap(keepCamera: true)
            }
        } catch {
            TrackerController.shared.log("Road matching failed: \(error.localizedDescription)")
        }
        // Whatever is still waiting now (gave up, or the request failed) is drawn as recorded: the map must not
        // wait for it, nor say forever that it is matching.
        guard rangeId == rangeKey, !resolved.isEmpty || matchingData?.key != rangeId else { return }
        var final = matchingData?.key == rangeId ? matchingData?.value ?? resolved : resolved
        for id in eligibleTrips.map(\.id) where final[id].map({ !MapMatching.terminal.contains($0.status) }) ?? true {
            final[id] = MapMatchedTrip(tripId: id, status: "UNAVAILABLE", targetId: final[id]?.targetId)
        }
        matchingData = Keyed(key: rangeId, value: final)
        updateMap(keepCamera: true)
    }

    /// The notes of the shown days (GeoPulse's and Memos').
    var notes: [TimelineNote] { notesData?.key == rangeKey ? notesData?.value ?? [] : [] }
    /// Memos is set up and on: new notes can go there.
    var memos: MemosSettings? { memosData?.key == accountKey ? memosData?.value ?? nil : nil }

    /// The notes of an item, all of it (its card).
    func notes(for entry: TimelineEntry) -> [TimelineNote] {
        TimelineNote.notes(notes, for: entry, from: entry.start, to: entry.end)
    }

    /// The notes of the part of an item on its row's day.
    func visibleNotes(for entry: TimelineEntry) -> [TimelineNote] {
        TimelineNote.notes(notes, for: entry, from: entry.visibleStart, to: entry.visibleEnd)
    }

    func saveNote(_ draft: NoteDraft) async throws {
        guard let client = AccountModel.shared.client else { throw APIError.signedOut }
        let created = try await client.createNote(draft)
        applyNotes { $0.append(created) }
        await reloadNotes()
    }

    func updateNote(_ note: TimelineNote, title: String?, content: String) async throws {
        guard let client = AccountModel.shared.client, let id = note.noteId else { throw APIError.signedOut }
        let updated = try await client.updateNote(id: id, NoteUpdate(title: title, content: content))
        applyNotes { notes in notes = notes.map { $0.id == note.id ? updated : $0 } }
        await reloadNotes()
    }

    func deleteNote(_ note: TimelineNote) async throws {
        guard let client = AccountModel.shared.client, let id = note.noteId else { throw APIError.signedOut }
        try await client.deleteNote(id: id)
        applyNotes { notes in notes.removeAll { $0.id == note.id } }
        await reloadNotes()
    }

    /// Bumped by every change the app makes to notes: a load that started before it is stale.
    private var notesVersion = 0

    /// A change shows at once, before the reload confirms it.
    private func applyNotes(_ change: (inout [TimelineNote]) -> Void) {
        notesVersion += 1
        guard var notes = notesData, notes.key == rangeKey else { return }
        change(&notes.value)
        notesData = notes
        updateMap(keepCamera: true)
    }

    /// Loads the range's notes again after a change. Its own request (not shared with one that started
    /// before the change), and kept only if no newer change came meanwhile.
    private func reloadNotes() async {
        guard let client = AccountModel.shared.client else { return }
        let from = day
        let last = rangeEnd.addingTimeInterval(-0.001)
        let rangeId = rangeKey
        let version = notesVersion
        guard let notes = try? await client.notes(from: from, to: last),
            rangeId == rangeKey, version == notesVersion
        else { return }
        notesData = Keyed(key: rangeId, value: notes)
        updateMap(keepCamera: true)
    }

    /// What the list and the map's markers show. Kept when the days change, like the web.
    @Published var filter = TimelineFilter() {
        didSet {
            guard filter != oldValue else { return }
            if let entry = selectedEntry, !filter.matches(entry) { clearSelection() }
            updateMap(keepCamera: true)
        }
    }

    /// The days with only the items the filter lets through.
    var visibleDays: [TimelineDay] {
        guard filter.isActive else { return days }
        return days.map { day in
            var copy = day
            copy.entries = day.entries.filter(filter.matches)
            return copy
        }
    }

    /// The movement types of the shown trips, for the filter.
    var movements: [String] {
        Array(
            Set(
                entries.compactMap { entry -> String? in
                    if case let .trip(movement, _, _, _, _, _) = entry.kind { return movement.uppercased() }
                    return nil
                })
        ).sorted()
    }

    /// The user's named periods (labels), newest first.
    var labels: [TimelineLabel] { labelsData?.key == accountKey ? labelsData?.value ?? [] : [] }

    /// The labels that touch a day (or any span).
    func labels(from: Date, to: Date) -> [TimelineLabel] {
        labels.filter { $0.overlaps(from: from, to: to) }.sorted { $0.startTime < $1.startTime }
    }

    /// The labels to show on each of the shown days: each once, on the first day with items it covers, and
    /// none that is exactly the shown period (it is already on screen).
    func labelsByDay(_ days: [TimelineDay]) -> [[TimelineLabel]] {
        TimelineSummary.labelChips(
            perDay: days.map { labels(from: $0.start, to: $0.end) },
            dayHasItems: days.map { !$0.entries.isEmpty }, skip: isShowing)
    }

    /// The shown days are the label's days.
    func isShowing(_ label: TimelineLabel) -> Bool {
        guard let range = label.range(calendar: calendar, maxDays: Self.maxDays) else { return false }
        return range.from == day && calendar.isDate(range.to, inSameDayAs: lastDay)
    }

    /// Shows a label's days (its first 31 when longer).
    func show(label: TimelineLabel) async {
        guard let range = label.range(calendar: calendar, maxDays: Self.maxDays) else { return }
        await show(from: range.from, to: range.to)
    }
    /// Layers loading now, and the last error of each.
    @Published private var loadingLayers: Set<String> = []
    @Published private var layerErrors: [String: String] = [:]
    private var inFlight: Set<String> = []

    /// Every version of every favorite (the shown range picks its versions).
    var favorites: [FavoritePlace] { favoritesData?.key == accountKey ? favoritesData?.value ?? [] : [] }
    var rawPoints: RawGpsPoints? { rawPointsData?.key == rangeKey ? rawPointsData?.value : nil }
    private var heatmapKey: String? { layers.heatmap.map { "\(rangeKey)|\($0)" } }
    /// The shown heatmap layer's points.
    var heatmap: [HeatmapPoint] { heatmapKey != nil && heatmapData?.key == heatmapKey ? heatmapData?.value ?? [] : [] }
    /// 3D buildings: the user's choice on this device, else their profile's default; vector styles only.
    var buildings3D: Bool {
        let profile = AccountModel.shared.profile
        return MapStyle(profile: profile, server: AppConfig.serverURL).isVector
            && (layers.buildings3D ?? profile?.preferences?.enable3dBuildingsByDefault ?? false)
    }
    /// The user has Immich set up: photos show in cards, and the map offers a photos layer.
    var immichEnabled: Bool { immichData?.key == accountKey && immichData?.value == true }
    /// The Immich photos of the shown days, oldest first.
    var photos: [ImmichPhoto] { immichEnabled && photosData?.key == rangeKey ? photosData?.value ?? [] : [] }
    /// A layer that is on is loading (labels, Immich status and photos for the cards load quietly).
    /// Anything is loading, also quietly (debug screenshots wait for it).
    var loadingAnything: Bool { !loadingLayers.isEmpty }

    var layerLoading: Bool {
        (layers.favorites && loadingLayers.contains("favorites")) || (layers.rawPoints && loadingLayers.contains("points"))
            || (layers.photos && loadingLayers.contains("photos")) || (layers.notes && loadingLayers.contains("notes"))
            || (layers.heatmap != nil && loadingLayers.contains("heatmap"))
    }
    /// The error of a layer that is on (the cards' notes and photos don't put a note over the map).
    var layerError: String? {
        let on: [String: Bool] = [
            "favorites": layers.favorites, "points": layers.rawPoints, "photos": layers.photos,
            "notes": layers.notes, "heatmap": layers.heatmap != nil
        ]
        return layerErrors.filter { on[$0.key] ?? true }.sorted { $0.key < $1.key }.first?.value
    }

    private var accountKey: String { AccountModel.shared.identity ?? "" }
    private var rangeKey: String { "\(accountKey)|\(day.timeIntervalSince1970)|\(dayCount)" }

    /// The photos taken during a timeline item, oldest first.
    func photos(for entry: TimelineEntry) -> [ImmichPhoto] {
        ImmichPhoto.taken(photos, from: entry.start, to: entry.end)
    }

    /// The photos taken during the part of an item on its row's day.
    func visiblePhotos(for entry: TimelineEntry) -> [ImmichPhoto] {
        ImmichPhoto.taken(photos, from: entry.visibleStart, to: entry.visibleEnd)
    }

    var entries: [TimelineEntry] { days.flatMap(\.entries) }
    var selectedEntry: TimelineEntry? { entries.first { $0.id == selectedId } }
    /// The rows the filter lets through, in order.
    var visibleEntries: [TimelineEntry] { filter.isActive ? entries.filter(filter.matches) : entries }
    /// Where the selected row is among the visible rows (previous/next skip what the filter hides).
    var selectedIndex: Int? { visibleEntries.firstIndex { $0.id == selectedId } }

    /// The header's totals: of everything, or of the rows the filter shows (like the web).
    var shownSummary: DaySummary? { filter.isActive ? DaySummary(entries: visibleEntries) : rangeSummary }

    /// The visits of a place, one per stay (an overnight stay shows on two days but is one visit), newest first.
    func visits(of ids: [String]) -> [TimelineEntry] {
        var seen = Set<String>()
        return entries.filter { ids.contains($0.id) && seen.insert($0.itemId).inserted }
            .sorted { $0.start > $1.start }
    }

    var placeVisits: [TimelineEntry] { visits(of: selectedPlaceIds ?? []) }

    /// The name of the place "Back" returns to.
    var returnPlaceName: String? { returnPlaceIds.flatMap { visits(of: $0).first?.stayName } }

    /// Time spent at the selected place within the shown days (overlapping visits counted once).
    var placeTimeInRange: TimeInterval { timeInRange(of: placeVisits) }

    /// Time spent in `visits` within the shown days, overlapping visits counted once.
    func timeInRange(of visits: [TimelineEntry]) -> TimeInterval {
        TimelineSummary.time(in: visits.map { ($0.start, $0.end) }, from: day, to: rangeEnd)
    }

    private var path: [[PathPoint]] = []
    private var loadedKey: String?
    /// Only the newest request may publish its result.
    private var requestId = 0
    /// Until the user picks a day, "the day" is today in the profile timezone (known after the profile loads).
    private var followsToday = true
    /// When the shown days last loaded, for the reloads the page does by itself (`refreshIfStale`).
    private var lastLoadedAt: Date?

    /// One for the app: the Timeline shows it, and the place pages other tabs open change favorites through it
    /// (its rebuild state and reload after a change are the Timeline's).
    static let shared = TimelineModel()

    private init() {
        day = Calendar.current.startOfDay(for: Date())
        // Another account (or none): its rebuild is no longer this one's to follow.
        accountChanges = AccountModel.shared.$identity.removeDuplicates().dropFirst().sink { [weak self] _ in
            self?.rebuildFollow?.cancel()
            self?.rebuildFollow = nil
            self?.rebuild = nil
        }
    }

    private var accountChanges: AnyCancellable?

    /// Calendar in the user's GeoPulse timezone, so "a day" matches the web UI.
    var calendar: Calendar { Formatting.calendar }

    var isToday: Bool { dayCount == 1 && calendar.isDate(day, inSameDayAs: Date()) }

    /// The last day of the range.
    var lastDay: Date { calendar.date(byAdding: .day, value: dayCount - 1, to: day) ?? day }

    /// True when the range already reaches today: there is nothing later to show.
    var reachesToday: Bool { lastDay >= calendar.startOfDay(for: Date()) }

    /// The end of the range (the midnight after the last day).
    var rangeEnd: Date { calendar.date(byAdding: .day, value: dayCount, to: day) ?? day }

    /// The favorites as they were during the shown days.
    var shownFavorites: [FavoritePlace] { FavoritePlace.shown(favorites, from: day, to: rangeEnd) }

    var selectedFavorite: FavoritePlace? {
        guard case let .favorite(id) = mapPick else { return nil }
        return favorites.first { $0.id == id }
    }

    var selectedRawPoint: RawGpsPoint? {
        guard case let .point(id) = mapPick else { return nil }
        return rawPoints?.points.first { $0.id == id }
    }

    /// The visits to a favorite in the shown days, newest first.
    func visits(of favorite: FavoritePlace) -> [TimelineEntry] {
        visits(of: visibleEntries.filter { $0.favoriteId == favorite.id }.map(\.id))
    }

    /// GPS points were corrected or deleted elsewhere (GPS Data): follow the rebuild GeoPulse started, then reload, like
    /// after a change made on the Timeline.
    /// `scheduled` without a job: it waits for the rebuild that is running (the server queues it).
    func followRebuild(jobId: String?, scheduled: Bool) async {
        // Here the job is this change's own rebuild: with an id there is nothing queued behind it to wait for.
        await followMutation(TimelineMutation(jobId: jobId, queued: jobId == nil && scheduled))
    }

    /// Trips create, change and delete timeline labels: load them again so the chips and the day picker's periods
    /// follow.
    func labelsChanged() async {
        guard let client = AccountModel.shared.client else { return }
        let key = accountKey
        guard let labels = try? await client.timelineLabels(), key == accountKey else { return }
        labelsData = Keyed(key: key, value: labels)
        updateMap(keepCamera: true)
    }

    /// The account changed (sign-out, another user or server): drop everything loaded for the old one.
    func reset() {
        requestId += 1
        selectedPlaceIds = nil
        returnPlaceIds = nil
        days = []
        rangeSummary = nil
        path = []
        selectedId = nil
        loadedKey = nil
        lastLoadedAt = nil
        followsToday = true
        mapContent = MapContent()
        mapPick = nil
        favoritesData = nil
        rawPointsData = nil
        immichData = nil
        photosData = nil
        labelsData = nil
        notesData = nil
        memosData = nil
        matchingData = nil
        filter = TimelineFilter()
        layerErrors = [:]
        state = .idle
    }

    func show(day newDay: Date) async {
        await show(from: newDay, to: newDay)
    }

    /// Shows `from` through `to` (whole days, at most `maxDays`).
    func show(from: Date, to: Date) async {
        let start = calendar.startOfDay(for: min(from, to))
        let end = calendar.startOfDay(for: max(from, to))
        let count = (calendar.dateComponents([.day], from: start, to: end).day ?? 0) + 1
        dayCount = min(Self.maxDays, max(1, count))
        followsToday = dayCount == 1 && calendar.isDate(start, inSameDayAs: Date())
        day = start
        await load(force: true)
    }

    /// The previous (-1) or next (+1) range of the same length.
    func shift(days direction: Int) async {
        guard let start = calendar.date(byAdding: .day, value: direction * dayCount, to: day),
            let end = calendar.date(byAdding: .day, value: dayCount - 1, to: start)
        else { return }
        await show(from: start, to: min(end, Date()))
    }

    /// `quietly`: the same days again, by the page itself (`refreshIfStale`): no loading state, and what is open
    /// (the card, a place, a favorite or point, the pin) and the camera stay. A failure is only logged.
    func load(force: Bool = false, quietly: Bool = false) async {
        let account = AccountModel.shared
        requestId += 1
        let request = requestId
        guard account.isSignedIn, let client = account.client else {
            state = .signedOut
            return
        }
        if account.profile == nil { await account.loadProfile() }
        guard request == requestId else { return }

        // Today in the profile timezone, not device-local midnight converted to it.
        day = calendar.startOfDay(for: followsToday ? Date() : day)
        let key = "\(account.identity ?? "")|\(day.timeIntervalSince1970)|\(dayCount)"
        guard force || loadedKey != key || state != .loaded else { return }

        if !quietly { state = .loading }
        let from = day
        let dayStarts = (0..<dayCount).compactMap { calendar.date(byAdding: .day, value: $0, to: from) }
        let to = DayRange.adding(days: dayCount, to: day, in: calendar)
        do {
            // The server's ranges include their end: ask up to just before the next midnight.
            let last = to.addingTimeInterval(-0.001)
            async let timeline = client.timeline(from: from, to: last, locationTimezones: Formatting.preferences.locationTime)
            async let segments = client.path(from: from, to: last)
            let (loadedTimeline, loadedPath) = try await (timeline, segments)
            guard request == requestId else { return }

            path = loadedPath
            days = TimelineDay.days(timeline: loadedTimeline, dayStarts: dayStarts, rangeEnd: to)
            if quietly {
                // Keep what is open while it still exists.
                let ids = Set(entries.map(\.id))
                if let id = selectedId, !ids.contains(id) { selectedId = nil }
                selectedPlaceIds = selectedPlaceIds.map { $0.filter(ids.contains) }.flatMap { $0.isEmpty ? nil : $0 }
                returnPlaceIds = returnPlaceIds.map { $0.filter(ids.contains) }.flatMap { $0.isEmpty ? nil : $0 }
            } else {
                selectedId = nil
                selectedPlaceIds = nil
                returnPlaceIds = nil
                mapPick = nil
            }
            rangeSummary = TimelineDay(timeline: loadedTimeline, dayStart: from, dayEnd: to).summary
            loadedKey = key
            lastLoadedAt = Date()
            state = .loaded
            updateMap(keepCamera: quietly)
            // A quiet reload is for what changed on the server: the layers of these days too (new GPS points,
            // photos, notes, the new trips' roads).
            Task { await loadLayers(force: quietly) }

            // Weather is extra: the day shows without it, and it fills in when it arrives.
            if let bounds = TimelineDay.weatherBounds(of: loadedTimeline),
                let samples = try? await client.weather(
                    from: from, to: last, minLatitude: bounds.minLatitude,
                    minLongitude: bounds.minLongitude,
                    maxLatitude: bounds.maxLatitude,
                    maxLongitude: bounds.maxLongitude),
                !samples.isEmpty, request == requestId
            {
                days = TimelineDay.days(timeline: loadedTimeline, dayStarts: dayStarts, rangeEnd: to, weather: samples)
            }
        } catch {
            guard request == requestId else { return }
            account.handle(error)
            if quietly, (error as? APIError) != .signedOut {
                // What is on screen stays; the next reload tries again.
                TrackerController.shared.log("Timeline refresh failed: \(error.localizedDescription)")
                return
            }
            if (error as? APIError) == .signedOut {
                state = .signedOut
            } else {
                state = .failed(error.localizedDescription)
                TrackerController.shared.log("Timeline failed to load: \(error.localizedDescription)")
            }
        }
    }

    func select(_ id: String) {
        selectedId = id
        selectedPlaceIds = nil
        returnPlaceIds = nil
        mapPick = nil
        updateMap()
    }

    func selectFavorite(_ id: Int64) {
        selectedId = nil
        selectedPlaceIds = nil
        returnPlaceIds = nil
        mapPick = .favorite(id)
        updateMap()
    }

    func selectRawPoint(_ id: Int64) {
        selectedId = nil
        selectedPlaceIds = nil
        returnPlaceIds = nil
        mapPick = .point(id)
        updateMap()
    }

    /// The page's own reloads: when it is seen again, after an upload and while it stays open (`TimelineRefresh`).
    func refreshIfStale(_ trigger: TimelineRefresh.Trigger) async {
        switch state {
        case .loaded:
            break
        case .failed:
            // Seen again after a failure: try again, as pull to refresh would.
            if trigger == .foreground || trigger == .tabShown { await load(force: true) }
            return
        case .idle, .loading, .signedOut:
            return
        }
        let now = Date()
        switch TimelineRefresh.decide(
            trigger: trigger, lastLoadedAt: lastLoadedAt, now: now, rangeStart: day, rangeEnd: rangeEnd,
            todayStart: calendar.startOfDay(for: now), followsToday: followsToday)
        {
        case .none:
            return
        case .newDay:
            TrackerController.shared.log("Timeline: a new day, showing today")
            await load(force: true)
        case .refresh:
            await load(force: true, quietly: true)
        }
    }

    /// Pull to refresh: the timeline and everything the layers loaded.
    func refresh() async {
        // Units or the clock may have changed on the web.
        await AccountModel.shared.loadProfile()
        await load(force: true)
        await loadLayers(force: true)
    }

    /// Loads what the shown days need and don't have yet: favorites once per account, GPS points and photos
    /// once per range, each on its own (one failing doesn't hold up another). Failures show as a note; the
    /// timeline itself is unaffected.
    func loadLayers(force: Bool = false) async {
        let account = AccountModel.shared
        guard state == .loaded, let client = account.client else { return }
        // Everything a request belongs to is captured now: a range change while one waits must not file
        // its result under the new range.
        let from = day
        let last = rangeEnd.addingTimeInterval(-0.001)
        let accountId = accountKey
        let rangeId = rangeKey
        await withTaskGroup(of: Void.self) { group in
            if layers.favorites {
                group.addTask { @MainActor in
                    await self.fetch(
                        "favorites", key: accountId, current: { self.accountKey },
                        loaded: self.favoritesData?.key, force: force,
                        load: { try await client.favorites() },
                        store: { self.favoritesData = $0 })
                }
            }
            if let heatLayer = layers.heatmap, let heatKey = heatmapKey {
                group.addTask { @MainActor in
                    await self.fetch(
                        "heatmap", key: heatKey, current: { self.heatmapKey ?? "" },
                        loaded: self.heatmapData?.key, force: force,
                        load: { try await client.heatmap(from: from, to: last, layer: heatLayer) },
                        store: { self.heatmapData = $0 })
                }
            }
            if layers.rawPoints {
                group.addTask { @MainActor in
                    await self.fetch(
                        "points", key: rangeId, current: { self.rangeKey },
                        loaded: self.rawPointsData?.key, force: force,
                        load: { try await client.rawPoints(from: from, to: last) },
                        store: { self.rawPointsData = $0 })
                }
            }
            group.addTask { @MainActor in
                await self.fetch(
                    "labels", key: accountId, current: { self.accountKey },
                    loaded: self.labelsData?.key, force: force, quiet: true,
                    load: { try await client.timelineLabels() },
                    store: { self.labelsData = $0 })
            }
            // Matching may poll for minutes: it runs on its own, so a refresh doesn't wait for it.
            Task { @MainActor in await self.loadMatching(rangeId: rangeId, force: force) }
            // Notes fill the cards and rows, so they load whether the map layer is on or not.
            group.addTask { @MainActor in
                let version = self.notesVersion
                await self.fetch(
                    "notes", key: rangeId, current: { self.rangeKey },
                    loaded: self.notesData?.key, force: force,
                    load: { try await client.notes(from: from, to: last) },
                    store: { notes in
                        // A note changed while this loaded: the reload after it has the truth.
                        if version == self.notesVersion { self.notesData = notes }
                    })
            }
            group.addTask { @MainActor in
                await self.fetch(
                    "memos", key: accountId, current: { self.accountKey },
                    loaded: self.memosData?.key, force: force, quiet: true,
                    load: { try await client.memosSettings() },
                    store: { self.memosData = $0 })
            }
            // Photos also fill the cards, so they load whether the map layer is on or not.
            group.addTask { @MainActor in
                await self.fetch(
                    "immich", key: accountId, current: { self.accountKey },
                    loaded: self.immichData?.key, force: force, quiet: true,
                    load: { try await client.immichEnabled() },
                    store: { self.immichData = $0 })
                guard self.immichEnabled else { return }
                await self.fetch(
                    "photos", key: rangeId, current: { self.rangeKey },
                    loaded: self.photosData?.key, force: force,
                    load: { try await client.photos(from: from, to: last).sorted { $0.takenAt < $1.takenAt } },
                    store: { self.photosData = $0 })
            }
        }
    }

    /// Loads one layer's data for `key` unless it is loaded or loading. A result is kept only if `key` is
    /// still current when it arrives. `quiet`: a failure is logged but not shown.
    private func fetch<Value>(
        _ name: String, key: String, current: () -> String, loaded: String?, force: Bool,
        quiet: Bool = false, load: () async throws -> Value,
        store: (Keyed<Value>) -> Void
    ) async {
        let flight = "\(name)|\(key)"
        guard force || loaded != key, !inFlight.contains(flight) else { return }
        inFlight.insert(flight)
        loadingLayers.insert(name)
        defer {
            inFlight.remove(flight)
            if !inFlight.contains(where: { $0.hasPrefix(name + "|") }) { loadingLayers.remove(name) }
        }
        do {
            let value = try await load()
            guard key == current() else { return }
            store(Keyed(key: key, value: value))
            layerErrors[name] = nil
            updateMap(keepCamera: true)
        } catch {
            guard key == current() else { return }
            AccountModel.shared.handle(error)
            if !quiet { layerErrors[name] = error.localizedDescription }
            TrackerController.shared.log("Couldn't load \(name) for the map: \(error.localizedDescription)")
        }
    }

    /// A visit opened from the place card; "Back" returns to the card.
    func selectFromPlace(_ id: String) {
        let place = selectedPlaceIds
        select(id)
        returnPlaceIds = place
    }

    func backToPlace() {
        guard let place = returnPlaceIds else { return }
        showPlace(place)
    }

    /// A marker shared by several visits: show the place and its visits.
    func showPlace(_ ids: [String]) {
        selectedId = nil
        selectedPlaceIds = ids
        returnPlaceIds = nil
        mapPick = nil
        updateMap()
    }

    /// Back to the whole day.
    func clearSelection() {
        selectedId = nil
        selectedPlaceIds = nil
        returnPlaceIds = nil
        mapPick = nil
        updateMap()
    }

    // MARK: - Dropped pin, favorites and rebuilds

    /// "Was I here?" for the dropped pin.
    @Published private(set) var lookup: LocationLookup?
    @Published private(set) var lookupFailed = false
    /// A timeline rebuild the app started (after a favorite change), while it runs.
    @Published private(set) var rebuild: RebuildState?

    struct RebuildState: Equatable {
        var percent: Int?
        var step: String?
        var failed: String?
    }

    var droppedPin: CLLocationCoordinate2D? {
        guard case let .pin(latitude, longitude) = mapPick else { return nil }
        return CLLocationCoordinate2D(latitude: latitude, longitude: longitude)
    }

    /// A long press on the map: a pin there, and what the timeline knows about the place.
    func dropPin(at coordinate: CLLocationCoordinate2D) {
        selectedId = nil
        selectedPlaceIds = nil
        returnPlaceIds = nil
        mapPick = .pin(coordinate.latitude, coordinate.longitude)
        lookup = nil
        lookupFailed = false
        updateMap(keepCamera: true)
        guard let client = AccountModel.shared.client else { return }
        Task {
            do {
                let result = try await client.locationLookup(latitude: coordinate.latitude, longitude: coordinate.longitude)
                guard droppedPin?.latitude == coordinate.latitude, droppedPin?.longitude == coordinate.longitude else { return }
                lookup = result
            } catch {
                AccountModel.shared.handle(error)
                lookupFailed = true
            }
        }
    }

    /// Opens the day of an earlier stay and selects it ("Was I here?").
    func showVisit(serverId: Int64, at time: Date) async {
        let visitDay = calendar.startOfDay(for: time)
        if dayCount != 1 || day != visitDay { await show(from: visitDay, to: visitDay) }
        guard let entry = entries.first(where: { $0.serverId == serverId && $0.isStay }) else { return }
        // A stay the filters hide has no row or marker: show everything again.
        if !filter.matches(entry) { filter = TimelineFilter() }
        select(entry.id)
    }

    /// The data gaps of the shown days that can be filled (completed, cut to the days, each once).
    var gaps: [GapFill.Gap] { GapFill.gaps(in: entries, from: day, to: rangeEnd) }

    /// The stays just before and after a gap: a trip filling it starts and ends there.
    func placesAround(_ gap: GapFill.Gap) -> (before: TimelineCorrections.Place?, after: TimelineCorrections.Place?) {
        guard let entry = entries.first(where: { $0.itemId == gap.id }) else { return (nil, nil) }
        let around = neighbours(of: entry)
        return (around.previous.flatMap(TimelineCorrections.Place.init(stay:)), around.next.flatMap(TimelineCorrections.Place.init(stay:)))
    }

    /// The items around one, for its corrections.
    func neighbours(of entry: TimelineEntry) -> TimelineCorrections.Neighbours {
        TimelineCorrections.neighbours(of: entry, in: entries)
    }

    /// Saves a correction (built and previewed by the edit form, see `CorrectionPreviewer`) and follows the rebuild.
    func saveCorrection(_ body: Data) async throws {
        guard let client = AccountModel.shared.client else { throw APIError.signedOut }
        let result = try await client.saveCorrection(body)
        Task { await afterCorrection(result) }
    }

    /// The timeline changed on the server (a correction, an undo): follow the rebuild, then load again.
    func afterCorrection(_ result: CorrectionSaved) async {
        await followRebuild(jobId: result.timelineJobId, scheduled: result.timelineJobQueued == true)
    }

    func addFavoritePoint(name: String, at coordinate: CLLocationCoordinate2D, from: Date?, until: Date?) async throws {
        guard let client = AccountModel.shared.client else { throw APIError.signedOut }
        let result = try await client.addFavoritePoint(
            name: name, latitude: coordinate.latitude,
            longitude: coordinate.longitude, validFrom: from, validUntil: until)
        await afterFavoriteChange(result)
    }

    func addFavoriteArea(name: String, shape: AreaShape, from: Date?, until: Date?) async throws {
        guard let client = AccountModel.shared.client else { throw APIError.signedOut }
        let result = try await client.apply(.addArea(name: name, shape: shape, validFrom: from, validUntil: until))
        await afterFavoriteChange(result)
    }

    /// New details of a favorite, by scope (`FavoriteChange.details`). `stay`: the stay a stay-only rename is for.
    func editFavorite(
        _ favorite: FavoritePlace, name: String, city: String?, country: String?, scope: FavoriteEditScope,
        stay: TimelineEntry? = nil
    ) async throws {
        let details = FavoriteDetails(name: name, city: city, country: country)
        guard let change = FavoriteChange.details(details, of: favorite, scope: scope) else {
            guard let stay, let request = TimelineCorrections.renameStayRequest(stay, favoriteId: favorite.id, name: name)
            else { return }
            try await saveCorrection(CorrectionRequest(request).body)
            return
        }
        guard let client = AccountModel.shared.client else { throw APIError.signedOut }
        await afterFavoriteChange(try await client.apply(change))
    }

    /// A favorite change failed: if the place changed meanwhile (409), load the favorites again so the next try
    /// sends the current revision.
    func reloadFavoritesAfterFailure(_ error: Error) async {
        if case let .http(status, _, _) = error as? APIError, status == 409 { await loadLayers(force: true) }
    }

    /// The favorite (the version) a stay is at, loading the favorites if the layer hasn't.
    func favorite(id: Int64) async throws -> FavoritePlace? {
        if let known = favorites.first(where: { $0.id == id }) { return known }
        guard let client = AccountModel.shared.client else { throw APIError.signedOut }
        return try await client.favorites().first { $0.id == id }
    }

    /// Renames a known place everywhere; the stays follow on the server, so the days load again.
    /// A shared provider result becomes the user's own copy: the answer has its (new) id.
    @discardableResult
    func renameGeocodedPlace(id: Int64, name: String, city: String?, country: String?) async throws -> GeocodedPlace {
        guard let client = AccountModel.shared.client else { throw APIError.signedOut }
        let place = try await client.renameGeocodedPlace(id: id, name: name, city: city, country: country)
        await load(force: true)
        return place
    }

    /// A trip's recorded points, not simplified (splitting it, drawing its route).
    func fullPath(of entry: TimelineEntry) async throws -> [PathPoint] {
        guard let client = AccountModel.shared.client else { throw APIError.signedOut }
        return try await client.fullPath(from: entry.start, to: entry.end)
    }

    func deleteFavorite(_ favorite: FavoritePlace) async throws {
        guard let client = AccountModel.shared.client else { throw APIError.signedOut }
        let result = try await client.deleteFavorite(id: favorite.id, expectedRevision: favorite.historyRevision)
        if case .favorite(favorite.id) = mapPick { mapPick = nil }
        await afterFavoriteChange(result)
    }

    /// A favorite change from a place page or a favorite's history: it returns once the server saved it (with the
    /// histories it touched); the rebuild it started runs on in the background, and the days load again after it.
    @discardableResult
    func changeFavorites(_ change: (GeoPulseClient) async throws -> TimelineMutation) async throws -> TimelineMutation {
        guard let client = AccountModel.shared.client else { throw APIError.signedOut }
        let result = try await change(client)
        // Pages watching the rebuild see it start now, not when the follower first polls.
        if result.jobId != nil || result.queued == true { rebuild = RebuildState(percent: 0) }
        Task { await afterFavoriteChange(result) }
        return result
    }

    /// New details for a favorite version: corrected everywhere, or from a date on (a new version).
    @discardableResult
    func saveFavoriteDetails(
        _ favorite: FavoritePlace, name: String, city: String?, country: String?,
        scope: FavoriteEditScope
    ) async throws -> TimelineMutation {
        guard
            let change = FavoriteChange.details(
                FavoriteDetails(name: name, city: city, country: country), of: favorite,
                scope: scope)
        else { return TimelineMutation() }
        return try await changeFavorites { try await $0.apply(change) }
    }

    /// Favorites changed on the server: show them, and follow the timeline rebuild it started.
    private func afterFavoriteChange(_ result: TimelineMutation) async {
        if case .pin = mapPick { mapPick = nil }
        await followMutation(result)
    }

    /// A change on the server (favorites, timeline preferences): follow the rebuild it started, or the one it waits
    /// behind (`queued`), then load the days again; without either, load at once. A newer change takes over: the
    /// older follow is cancelled, so it can't touch the newer one's banner.
    func followMutation(_ change: TimelineMutation) async {
        rebuildFollow?.cancel()
        guard TimelineRebuildFollower.needsFollowing(change) else {
            rebuildFollow = nil
            await reloadAfterChange()
            return
        }
        // Pages watching the rebuild see it start now, not when the follower first polls.
        rebuild = RebuildState(percent: 0)
        let follow = Task { await self.follow(change) }
        rebuildFollow = follow
        await follow.value
    }

    /// The rebuild being followed; cancelled by a newer change and by an account change.
    private var rebuildFollow: Task<Void, Never>?

    private func follow(_ change: TimelineMutation) async {
        guard let client = AccountModel.shared.client, let session = AccountModel.shared.identity else { return }
        let follower = TimelineRebuildFollower(client: client)
        do {
            let outcome = try await follower.follow(change) { progress in
                await MainActor.run {
                    guard !Task.isCancelled, AccountModel.shared.isCurrent(session) else { return }
                    self.rebuild = RebuildState(percent: progress.percent, step: progress.step)
                }
            }
            guard !Task.isCancelled, AccountModel.shared.isCurrent(session) else { return }
            switch outcome {
            case .completed:
                rebuild = nil
                await reloadAfterChange()
            case .failed(let message):
                rebuild = RebuildState(failed: message)
                try await Task.sleep(for: .seconds(4))
                rebuild = nil
            case .timedOut:
                rebuild = RebuildState(failed: "The timeline is still updating. Pull down to load it again later.")
                await reloadAfterChange()
                try await Task.sleep(for: .seconds(4))
                rebuild = nil
            }
        } catch {
            // Cancelled: a newer change or another account owns the banner now.
            guard !Task.isCancelled, AccountModel.shared.isCurrent(session) else { return }
            rebuild = nil
            AccountModel.shared.handle(error, session: session)
        }
    }

    /// Loads the days again after a change (names and stays may have changed), keeping what was open if the same days
    /// are still on screen and it still exists.
    private func reloadAfterChange() async {
        let selected = selectedId
        let range = rangeKey
        await load(force: true)
        await loadLayers(force: true)
        if range == rangeKey, let selected, entries.contains(where: { $0.id == selected }) { select(selected) }
    }

    /// The previous (-1) or next (+1) item of the day.
    func step(_ offset: Int) {
        let rows = visibleEntries
        guard let index = selectedIndex, rows.indices.contains(index + offset) else { return }
        select(rows[index + offset].id)
    }

    /// The user's map colors and widths (their GeoPulse profile).
    var appearance: MapAppearance { MapAppearance(preferences: AccountModel.shared.profile?.preferences) }

    /// The day color of an item's row, with Day Colors on.
    func dayColor(of entry: TimelineEntry) -> Color? {
        guard dayColorsOn, let colors = appearance.dayColors(count: dayCount),
            let index = days.firstIndex(where: { $0.entries.contains { $0.id == entry.id } })
        else { return nil }
        return Color(hex: colors[min(index, colors.count - 1)])
    }

    /// Day colors apply to a range of several days, when the user or their profile turned them on.
    var dayColorsOn: Bool { dayCount > 1 && (layers.dayColors ?? appearance.dayColorsByDefault) }

    /// `keepCamera`: only what is drawn changed (a layer), so the camera stays where the user put it.
    private func updateMap(keepCamera: Bool = false) {
        var content = TimelineMapInput(
            appearance: appearance, drawnPath: drawnPath, path: path, days: days, dayCount: dayCount,
            dayColorsOn: dayColorsOn, layers: layers, filter: filter, routeAvailable: routeAvailable,
            eligibleTrips: eligibleTrips, matching: matching, selectedId: selectedId, selectedPlaceIds: selectedPlaceIds,
            shownFavorites: shownFavorites, selectedFavorite: selectedFavorite, rawPoints: rawPoints,
            selectedRawPoint: selectedRawPoint, photos: photos, notes: notes, heatmap: heatmap, placeVisits: placeVisits,
            droppedPin: droppedPin, buildings3D: buildings3D
        ).content()
        if keepCamera { content.focusId = mapContent.focusId }
        mapContent = content
    }
}

extension TimelineModel {
    /// The points a trip replays along: its part of the drawn path (on roads when matched).
    func replay(for entry: TimelineEntry) -> TripReplay? {
        guard case .trip = entry.kind else { return nil }
        return TripReplay(points: drawnPath.flatMap { $0 }.filter { $0.timestamp >= entry.start && $0.timestamp <= entry.end })
    }

}

extension PathPoint {
    var coordinate: CLLocationCoordinate2D { CLLocationCoordinate2D(latitude: latitude, longitude: longitude) }
}
