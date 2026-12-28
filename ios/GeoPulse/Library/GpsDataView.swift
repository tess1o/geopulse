import CoreLocation
import SwiftUI
import TrackerCore

// GPS Points (Library → GPS Points), like the web's GPS Data page: the points stored on the server, filtered and
// a page at a time, with corrections and deletions. Every change makes GeoPulse rebuild the timeline from that point on;
// the Timeline follows the rebuild and reloads.

@MainActor
final class GpsDataModel: ObservableObject {
    @Published private(set) var rows: [GpsPointRow] = []
    @Published private(set) var summary: GpsSummary?
    @Published private(set) var total: Int?
    @Published private(set) var loading = false
    @Published private(set) var failure: String?
    @Published var filter = GpsFilter() { didSet { if filter != oldValue { Task { await reload() } } } }
    @Published var sort = GpsSort.newest { didSet { if sort != oldValue { Task { await reload() } } } }
    /// One day only ("Go to day"), in the profile's timezone; nil for every day the filter allows.
    @Published var day: Date? { didSet { if day != oldValue { Task { await reload() } } } }
    /// How far down the list the user is: the number of the lowest row on screen.
    @Published private(set) var position = 0
    /// The rows on screen (List calls onAppear and onDisappear in no particular order).
    private var visible = Set<Int>()

    func rowAppeared(_ index: Int) {
        visible.insert(index)
        position = (visible.max() ?? index) + 1
    }

    func rowDisappeared(_ index: Int) {
        visible.remove(index)
        if let lowest = visible.max() { position = lowest + 1 }
    }

    /// The filter with the chosen day as its time range.
    var effectiveFilter: GpsFilter {
        guard let day else { return filter }
        let calendar = Formatting.calendar
        var result = filter
        let range = DayRange.instants(from: day, to: day, in: calendar)
        result.from = range.start
        result.to = range.end
        return result
    }

    /// The day before (-1) or after (+1) the chosen one.
    func shiftDay(_ step: Int) {
        guard let day else { return }
        let calendar = Formatting.calendar
        if let next = calendar.date(byAdding: .day, value: step, to: day).map(calendar.startOfDay), next <= Date() { self.day = next }
    }
    private var page = -1
    private var hasMore = true
    private var generation = 0
    private var identity: String?

    static let pageSize = 50

    /// Distance and time to the point before each one (of the loaded points), only while the list is in time order:
    /// in another order the point before in time may be on a page not loaded yet.
    var deltas: [Int64: GpsPointRow.Delta] { sort.byTime ? GpsPointRow.deltas(rows) : [:] }

    func reload() async {
        // Times and units follow the GeoPulse profile; this page may be the first one opened.
        if AccountModel.shared.profile == nil { await AccountModel.shared.loadProfile() }
        generation += 1
        page = -1
        hasMore = true
        loading = false
        failure = nil
        // Points of another order, filter or account never mix with the new ones.
        rows = []
        position = 0
        visible = []
        if identity != AccountModel.shared.identity {
            summary = nil
            total = nil
        }
        identity = AccountModel.shared.identity
        await loadMore()
        await loadSummary()
    }

    func loadMore() async {
        guard let client = AccountModel.shared.client, hasMore, !loading else { return }
        loading = true
        failure = nil
        let generation = generation
        defer { if generation == self.generation { loading = false } }
        do {
            let next = try await client.gpsPoints(
                page: page + 1, size: Self.pageSize, sort: sort, filter: effectiveFilter,
                locationTimezones: Formatting.preferences.locationTime)
            guard generation == self.generation, identity == AccountModel.shared.identity else { return }
            // A point uploaded meanwhile shifts the pages: one already listed comes again on the next page.
            let listed = Set(rows.map(\.id))
            rows += next.items.filter { !listed.contains($0.id) }
            page = next.page
            hasMore = next.hasMore
            total = next.totalElements
        } catch {
            guard generation == self.generation else { return }
            AccountModel.shared.handle(error)
            failure = error.localizedDescription
        }
    }

    private func loadSummary() async {
        guard let client = AccountModel.shared.client else { return }
        let generation = generation
        let loaded = try? await client.gpsSummary(effectiveFilter)
        if generation == self.generation { summary = loaded }
    }

    /// Deletes points; the Timeline follows the rebuild.
    /// The client for changing the listed points: point ids belong to one server, so none once another account is in.
    private func writer() throws -> GeoPulseClient {
        guard identity == AccountModel.shared.identity, let client = AccountModel.shared.client else { throw APIError.signedOut }
        return client
    }

    func delete(_ ids: [Int64]) async throws {
        let client = try writer()
        let change = try await client.deleteGpsPoints(ids: ids)
        rows.removeAll { ids.contains($0.id) }
        Task {
            await TimelineModel.shared.followRebuild(jobId: change.timelineJobId, scheduled: change.timelineRegenerationScheduled == true)
        }
        await reload()
    }

    func update(_ row: GpsPointRow, coordinate: CLLocationCoordinate2D, velocity: Double?, accuracy: Double?) async throws {
        let client = try writer()
        let change = try await client.updateGpsPoint(
            id: row.id, latitude: coordinate.latitude, longitude: coordinate.longitude,
            velocity: velocity, accuracy: accuracy)
        Task {
            await TimelineModel.shared.followRebuild(jobId: change.timelineJobId, scheduled: change.timelineRegenerationScheduled == true)
        }
        await reload()
    }
}

struct GpsDataView: View {
    @EnvironmentObject private var account: AccountModel
    @StateObject private var model = GpsDataModel()
    @State private var editMode = EditMode.inactive
    @State private var selection = Set<Int64>()
    @State private var filtering = false
    @State private var confirmingDelete = false
    @State private var actionError: String?
    @State private var debugPoint: GpsPointRow?
    @State private var pickingDay = false

    private var calendar: Calendar { Formatting.calendar }

    var body: some View {
        let deltas = model.deltas
        let tail = Set(model.rows.suffix(10).map(\.id))
        List(selection: $selection) {
            if let day = model.day { dayBar(day) } else if editMode == .inactive { summarySection }
            Section {
                ForEach(Array(model.rows.enumerated()), id: \.element.id) { index, row in
                    NavigationLink {
                        StoredPointDetailView(row: row, model: model)
                    } label: {
                        GpsPointRowView(row: row, delta: deltas[row.id], calendar: calendar)
                    }
                    .onAppear {
                        model.rowAppeared(index)
                        if tail.contains(row.id) { Task { await model.loadMore() } }
                    }
                    .onDisappear { model.rowDisappeared(index) }
                }
                if model.loading {
                    ProgressView().frame(maxWidth: .infinity)
                } else if let failure = model.failure {
                    VStack(alignment: .leading, spacing: 6) {
                        Text(failure).font(.footnote).foregroundStyle(Color(.secondaryLabel))
                        Button("Try Again") { Task { if model.rows.isEmpty { await model.reload() } else { await model.loadMore() } } }
                    }
                } else if model.rows.isEmpty {
                    Text(model.filter.isActive ? "No points match the filters." : "No GPS points yet.")
                        .foregroundStyle(Color(.secondaryLabel))
                }
            } header: {
                if let total = model.total {
                    Text(total == 1 ? "1 point" : "\(total.formatted()) points")
                        + Text(model.day != nil ? " on this day" : model.filter.isActive ? " match" : "")
                }
            }
        }
        .listStyle(.insetGrouped)
        .environment(\.editMode, $editMode)
        .navigationTitle("GPS Points")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItemGroup(placement: .topBarTrailing) {
                if editMode == .inactive {
                    Menu {
                        Picker("Order", selection: $model.sort) {
                            Text("Newest First").tag(GpsSort.newest)
                            Text("Oldest First").tag(GpsSort.oldest)
                            Text("Least Accurate First").tag(GpsSort.leastAccurate)
                            Text("Fastest First").tag(GpsSort.fastest)
                        }
                    } label: {
                        Label("Order", systemImage: "arrow.up.arrow.down")
                    }
                    Button {
                        pickingDay = true
                    } label: {
                        Label("Go to Day", systemImage: model.day == nil ? "calendar" : "calendar.badge.checkmark")
                    }
                    Button {
                        filtering = true
                    } label: {
                        Label(
                            "Filter",
                            systemImage: model.filter.isActive
                                ? "line.3.horizontal.decrease.circle.fill"
                                : "line.3.horizontal.decrease.circle")
                    }
                }
                Button(editMode == .inactive ? "Select" : "Done") {
                    editMode = editMode == .inactive ? .active : .inactive
                    selection = []
                }
                .disabled(model.rows.isEmpty && editMode == .inactive)
            }
            if editMode == .active {
                ToolbarItem(placement: .bottomBar) {
                    Button(selection.count == 1 ? "Delete 1 Point" : "Delete \(selection.count) Points", role: .destructive) {
                        confirmingDelete = true
                    }
                    .disabled(selection.isEmpty)
                }
            }
        }
        .toolbar(editMode == .active ? .hidden : .visible, for: .tabBar)
        .refreshable { await model.reload() }
        .task(id: account.identity ?? "") {
            // Another account: nothing selected or open for the previous one stays.
            selection = []
            editMode = .inactive
            confirmingDelete = false
            debugPoint = nil
            await model.reload()
            #if DEBUG
            // Screenshots: `-debugGpsSelect 3` selects the first 3 points.
            if let count = Int(UserDefaults.standard.string(forKey: "debugGpsSelect") ?? "") {
                editMode = .active
                selection = Set(model.rows.prefix(count).map(\.id))
            }
            if UserDefaults.standard.string(forKey: "debugGpsFilter") == "YES" { filtering = true }
            if let text = UserDefaults.standard.string(forKey: "debugGpsDay"), let date = try? Date(text + "T12:00:00Z", strategy: .iso8601)
            {
                model.day = Formatting.calendar.startOfDay(for: date)
            }
            if let index = Int(UserDefaults.standard.string(forKey: "debugGpsPoint") ?? ""), model.rows.indices.contains(index) {
                debugPoint = model.rows[index]
            }
            #endif
        }
        .sheet(isPresented: $filtering) { GpsFilterSheet(filter: $model.filter) }
        .sheet(isPresented: $pickingDay) {
            GpsDaySheet(
                day: model.day ?? model.summary?.lastPointDate.map(calendar.startOfDay) ?? calendar.startOfDay(for: Date()),
                first: model.summary?.firstPointDate
            ) { model.day = $0 }
        }
        .overlay(alignment: .bottom) {
            // Where the user is in a long list: "1,250 of 48,000".
            if let total = model.total, total > GpsDataModel.pageSize, model.position > 0, editMode == .inactive {
                Text("\(model.position.formatted()) of \(total.formatted())")
                    .font(.footnote.weight(.semibold)).monospacedDigit()
                    .padding(.horizontal, 12).padding(.vertical, 6)
                    .background(.regularMaterial, in: Capsule())
                    .padding(.bottom, 8)
                    .allowsHitTesting(false)
            }
        }
        .navigationDestination(item: $debugPoint) { row in StoredPointDetailView(row: row, model: model) }
        .confirmationDialog(
            selection.count == 1 ? "Delete 1 point?" : "Delete \(selection.count) points?",
            isPresented: $confirmingDelete, titleVisibility: .visible
        ) {
            Button("Delete", role: .destructive) {
                let ids = Array(selection)
                Task {
                    do {
                        try await model.delete(ids)
                        selection = []
                        editMode = .inactive
                    } catch {
                        account.handle(error)
                        actionError = error.localizedDescription
                    }
                }
            }
        } message: {
            Text("They are removed from GeoPulse, and your timeline is rebuilt from the earliest of them. This can't be undone.")
        }
        .alert("Couldn't delete", isPresented: Binding(get: { actionError != nil }, set: { if !$0 { actionError = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(actionError ?? "")
        }
    }

    /// The chosen day, the days around it, and the way back to every day.
    private func dayBar(_ day: Date) -> some View {
        Section {
            HStack {
                Button {
                    model.shiftDay(-1)
                } label: {
                    Image(systemName: "chevron.left").frame(width: 36, height: 32)
                }
                .accessibilityLabel("Previous day")
                Spacer()
                Button {
                    pickingDay = true
                } label: {
                    Text(Formatting.preferences.day(day, in: calendar.timeZone, year: true)).font(.headline)
                }
                Spacer()
                Button {
                    model.shiftDay(1)
                } label: {
                    Image(systemName: "chevron.right").frame(width: 36, height: 32)
                }
                .disabled(calendar.isDate(day, inSameDayAs: Date()))
                .accessibilityLabel("Next day")
            }
            .buttonStyle(.borderless)
            Button("Show All Days") { model.day = nil }
        }
    }

    private var summarySection: some View {
        Section {
            if let summary = model.summary {
                LabeledContent("All points", value: summary.totalPoints.formatted())
                LabeledContent("Today", value: summary.pointsToday.formatted())
                if let first = summary.firstPointDate {
                    LabeledContent("First point", value: Formatting.preferences.day(first, in: calendar.timeZone, year: true))
                }
                if let last = summary.lastPointDate {
                    LabeledContent("Last point", value: Formatting.dayAndTime(last, in: calendar))
                }
                if model.filter.isActive, let filtered = summary.filteredPoints {
                    LabeledContent("Matching the filters", value: filtered.formatted())
                }
            } else {
                ProgressView().frame(maxWidth: .infinity)
            }
        } footer: {
            Text("The points stored on your GeoPulse server, from every source. Tap one to see it on a map, correct it or delete it.")
        }
    }
}

/// "Wed 18 Mar, 14:07:00" · "±7 m · 3 km/h · 54%" · "+60 s · 111 m".
private struct GpsPointRowView: View {
    let row: GpsPointRow
    let delta: GpsPointRow.Delta?
    let calendar: Calendar

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(alignment: .firstTextBaseline) {
                Text(GpsText.time(row, calendar: calendar)).font(.body.weight(.semibold)).monospacedDigit()
                Spacer(minLength: 6)
                if let source = row.sourceType { Text(GpsText.source(source)).font(.caption).foregroundStyle(Color(.secondaryLabel)) }
            }
            Text(GpsText.facts(row)).font(.subheadline).foregroundStyle(Color(.secondaryLabel)).monospacedDigit()
            if let delta {
                Text("+\(Formatting.duration(delta.seconds)) · \(Formatting.distance(delta.meters)) from the point before")
                    .font(.caption).foregroundStyle(Color(.tertiaryLabel)).monospacedDigit()
            }
        }
        .padding(.vertical, 2)
        .accessibilityElement(children: .combine)
    }
}

enum GpsText {
    /// The day and the time with seconds, in the profile timezone (or the point's, with location time on).
    static func time(_ row: GpsPointRow, calendar: Calendar) -> String {
        let zone = Formatting.preferences.locationTime ? (row.locationTimezone?.zone ?? calendar.timeZone) : calendar.timeZone
        return
            "\(Formatting.preferences.day(row.timestamp, in: zone)), \(Formatting.preferences.time(row.timestamp, in: zone, seconds: true))"
    }

    /// "±7 m · 3 km/h · 54% · 18 m up".
    static func facts(_ row: GpsPointRow) -> String {
        let preferences = Formatting.preferences
        return [
            row.accuracy.map { "±" + preferences.shortDistance($0) },
            row.velocity.flatMap { $0 >= 0 ? preferences.speed(kmh: $0) : nil },
            row.battery.flatMap { $0 >= 0 ? "\(Int($0.rounded()))% battery" : nil },
            row.altitude.map { preferences.shortDistance($0) + " up" }
        ]
        .compactMap { $0 }.joined(separator: " · ")
    }

    static func source(_ type: String) -> String {
        switch type.uppercased() {
        case "MOBILE_APP": return "GeoPulse app"
        case "OWNTRACKS": return "OwnTracks"
        case "GPSLOGGER": return "GPSLogger"
        case "HOME_ASSISTANT": return "Home Assistant"
        case "GOOGLE_TIMELINE": return "Google Timeline"
        case "GPX", "CSV", "GEOJSON": return type.uppercased()
        default: return type.replacingOccurrences(of: "_", with: " ").capitalized
        }
    }
}

// MARK: - One point

private struct StoredPointDetailView: View {
    let row: GpsPointRow
    @ObservedObject var model: GpsDataModel
    @State private var editing = false
    @State private var confirmingDelete = false
    @State private var actionError: String?
    @Environment(\.dismiss) private var dismiss

    private var calendar: Calendar { Formatting.calendar }
    private var coordinate: CLLocationCoordinate2D { CLLocationCoordinate2D(latitude: row.latitude, longitude: row.longitude) }

    var body: some View {
        let preferences = Formatting.preferences
        List {
            Section {
                DetailMap(content: mapContent, height: 240, layers: Self.layers)
                    .listRowInsets(EdgeInsets())
            }
            Section {
                LabeledContent("Time", value: GpsText.time(row, calendar: calendar))
                LabeledContent("Position", value: String(format: "%.6f, %.6f", row.latitude, row.longitude))
                if let accuracy = row.accuracy { LabeledContent("Accuracy", value: "±" + preferences.shortDistance(accuracy)) }
                if let velocity = row.velocity, velocity >= 0 { LabeledContent("Speed", value: preferences.speed(kmh: velocity)) }
                if let altitude = row.altitude { LabeledContent("Altitude", value: preferences.shortDistance(altitude)) }
                if let battery = row.battery, battery >= 0 { LabeledContent("Battery", value: "\(Int(battery.rounded()))%") }
                if let source = row.sourceType { LabeledContent("Source", value: GpsText.source(source)) }
            }
            Section {
                Button {
                    showOnTimeline()
                } label: {
                    Label("Show the Day on the Timeline", systemImage: "map")
                }
                Button {
                    editing = true
                } label: {
                    Label("Correct…", systemImage: "pencil")
                }
                Button(role: .destructive) {
                    confirmingDelete = true
                } label: {
                    Label("Delete Point", systemImage: "trash")
                }
            } footer: {
                Text("A correction or deletion makes GeoPulse rebuild your timeline from this point on.")
            }
        }
        .navigationTitle("GPS Point")
        .navigationBarTitleDisplayMode(.inline)
        .sheet(isPresented: $editing) {
            GpsPointEditSheet(row: row) { coordinate, velocity, accuracy in
                try await model.update(row, coordinate: coordinate, velocity: velocity, accuracy: accuracy)
                dismiss()
            }
        }
        .confirmationDialog("Delete this point?", isPresented: $confirmingDelete, titleVisibility: .visible) {
            Button("Delete Point", role: .destructive) {
                Task {
                    do {
                        try await model.delete([row.id])
                        dismiss()
                    } catch {
                        AccountModel.shared.handle(error)
                        actionError = error.localizedDescription
                    }
                }
            }
        } message: {
            Text("Your timeline is rebuilt from this point on. This can't be undone.")
        }
        .alert("Couldn't do it", isPresented: Binding(get: { actionError != nil }, set: { if !$0 { actionError = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(actionError ?? "")
        }
        #if DEBUG
        .onAppear { if UserDefaults.standard.string(forKey: "debugGpsEdit") == "YES" { editing = true } }
        #endif
    }

    private static let layers: MapLayers = {
        var layers = MapLayers()
        layers.rawPoints = true
        return layers
    }()

    private var mapContent: MapContent {
        var content = MapContent()
        content.rawPoints = [MapContent.RawPoint(id: row.id, coordinate: coordinate)]
        content.selectedRawPointId = row.id
        if let accuracy = row.accuracy, accuracy > 0 { content.circle = MapContent.Circle(center: coordinate, radiusMeters: accuracy) }
        content.focus = [coordinate]
        return content
    }

    private func showOnTimeline() {
        let day = calendar.startOfDay(for: row.timestamp)
        AppRouter.shared.showOnTimeline(.days(day, day))
    }
}

/// Correcting a point: a new position (picked on a map), speed and accuracy, like the web's edit dialog.
private struct GpsPointEditSheet: View {
    let row: GpsPointRow
    let onSave: (CLLocationCoordinate2D, Double?, Double?) async throws -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var coordinate: CLLocationCoordinate2D
    /// Speed and accuracy as typed (`GpsPointDraft`: unchanged fields send the stored values back exactly).
    @State private var draft: GpsPointDraft
    @State private var picking = false
    @State private var saving = false
    @State private var failure: String?

    private var preferences: DisplayPreferences { Formatting.preferences }

    init(row: GpsPointRow, onSave: @escaping (CLLocationCoordinate2D, Double?, Double?) async throws -> Void) {
        self.row = row
        self.onSave = onSave
        _coordinate = State(initialValue: CLLocationCoordinate2D(latitude: row.latitude, longitude: row.longitude))
        _draft = State(
            initialValue: GpsPointDraft(
                velocity: row.velocity, accuracy: row.accuracy,
                preferences: Formatting.preferences))
    }

    var body: some View {
        NavigationStack {
            Form {
                Section("Position") {
                    LabeledContent("Latitude", value: String(format: "%.6f", coordinate.latitude))
                    LabeledContent("Longitude", value: String(format: "%.6f", coordinate.longitude))
                    Button {
                        picking = true
                    } label: {
                        Label("Move on the Map…", systemImage: "mappin.and.ellipse")
                    }
                }
                Section {
                    LabeledContent("Speed (\(preferences.speedUnit))") {
                        TextField("Unknown", text: $draft.speed).keyboardType(.decimalPad).multilineTextAlignment(.trailing)
                    }
                    LabeledContent("Accuracy (\(preferences.lengthUnit))") {
                        TextField("Unknown", text: $draft.accuracy).keyboardType(.decimalPad).multilineTextAlignment(.trailing)
                    }
                } footer: {
                    let message = failure ?? draft.problem
                    Text(message ?? "Saving makes GeoPulse rebuild your timeline from this point on.")
                        .foregroundStyle(message == nil ? Color(.secondaryLabel) : Color.red)
                }
            }
            .navigationTitle("Correct the Point")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    if saving { ProgressView() } else { Button("Save", action: save).disabled(draft.values == nil) }
                }
            }
            .sheet(isPresented: $picking) {
                MapPointPicker(start: coordinate) { coordinate = $0 }
            }
        }
        .interactiveDismissDisabled(saving)
    }

    private func save() {
        guard let values = draft.values else { return }
        saving = true
        failure = nil
        Task {
            do {
                try await onSave(coordinate, values.velocity, values.accuracy)
                dismiss()
            } catch {
                AccountModel.shared.handle(error)
                failure = error.localizedDescription
            }
            saving = false
        }
    }
}

// MARK: - Filters

/// Which points to list: a time range, accuracy, speed and sources, like the web's filter panel.
private struct GpsFilterSheet: View {
    @Binding var filter: GpsFilter
    @Environment(\.dismiss) private var dismiss
    @State private var draft: GpsFilter
    @State private var fromOn: Bool
    @State private var toOn: Bool
    @State private var from: Date
    @State private var to: Date
    /// Accuracy and speed limits as typed, in the user's units.
    @State private var limits: GpsLimitsDraft

    private var preferences: DisplayPreferences { Formatting.preferences }

    init(filter: Binding<GpsFilter>) {
        _filter = filter
        let value = filter.wrappedValue
        let calendar = Formatting.calendar
        _draft = State(initialValue: value)
        _fromOn = State(initialValue: value.from != nil)
        _toOn = State(initialValue: value.to != nil)
        _from = State(initialValue: value.from ?? calendar.date(byAdding: .day, value: -7, to: calendar.startOfDay(for: Date())) ?? Date())
        _to = State(initialValue: value.to ?? Date())
        _limits = State(initialValue: GpsLimitsDraft(value, preferences: Formatting.preferences))
    }

    var body: some View {
        NavigationStack {
            Form {
                Section("Time") {
                    Toggle("From", isOn: $fromOn)
                    if fromOn { DatePicker("From", selection: $from).labelsHidden() }
                    Toggle("Until", isOn: $toOn)
                    if toOn { DatePicker("Until", selection: $to, in: (fromOn ? from : .distantPast)...).labelsHidden() }
                }
                Section {
                    range("Accuracy", unit: preferences.lengthUnit, min: $limits.accuracyMin, max: $limits.accuracyMax)
                    range("Speed", unit: preferences.speedUnit, min: $limits.speedMin, max: $limits.speedMax)
                } footer: {
                    if let problem = limits.problem {
                        Text(problem).foregroundStyle(.red)
                    } else {
                        Text("Points less accurate than a few hundred metres, or impossibly fast, are often the ones to delete.")
                    }
                }
                Section("Sources") {
                    ForEach(GpsFilter.allSources, id: \.self) { source in
                        Button {
                            if draft.sourceTypes.contains(source) {
                                draft.sourceTypes.remove(source)
                            } else {
                                draft.sourceTypes.insert(source)
                            }
                        } label: {
                            HStack {
                                Text(GpsText.source(source)).foregroundStyle(Color(.label))
                                Spacer()
                                if draft.sourceTypes.contains(source) { Image(systemName: "checkmark").foregroundStyle(Color.accentColor) }
                            }
                        }
                    }
                }
            }
            .navigationTitle("Filter Points")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) { Button("Apply") { apply() }.disabled(limits.problem != nil) }
                ToolbarItem(placement: .bottomBar) {
                    Button("Clear All", role: .destructive) {
                        filter = GpsFilter()
                        dismiss()
                    }
                }
            }
        }
        .environment(\.locale, Formatting.locale)
        .environment(\.timeZone, Formatting.calendar.timeZone)
    }

    private func range(_ title: String, unit: String, min: Binding<String>, max: Binding<String>) -> some View {
        HStack {
            Text(title)
            Spacer()
            TextField("Min", text: min).keyboardType(.decimalPad).multilineTextAlignment(.trailing).frame(width: 70)
            Text("–").foregroundStyle(Color(.secondaryLabel))
            TextField("Max", text: max).keyboardType(.decimalPad).multilineTextAlignment(.trailing).frame(width: 70)
            Text(unit).foregroundStyle(Color(.secondaryLabel)).frame(minWidth: 36, alignment: .leading)
        }
    }

    private func apply() {
        var result = draft
        result.from = fromOn ? from : nil
        result.to = toOn ? to : nil
        guard let limited = limits.applied(to: result) else { return }
        filter = limited
        dismiss()
    }
}

/// Choosing the day whose points to list.
private struct GpsDaySheet: View {
    @State var day: Date
    let first: Date?
    let onPick: (Date) -> Void
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            DatePicker("Day", selection: $day, in: (first ?? .distantPast)...Date(), displayedComponents: .date)
                .datePickerStyle(.graphical)
                .padding()
                .navigationTitle("Go to Day")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                    ToolbarItem(placement: .confirmationAction) {
                        Button("Show") {
                            onPick(Formatting.calendar.startOfDay(for: day))
                            dismiss()
                        }
                    }
                }
        }
        .environment(\.locale, Formatting.locale)
        .environment(\.timeZone, Formatting.calendar.timeZone)
        .presentationDetents([.medium, .large])
    }
}
