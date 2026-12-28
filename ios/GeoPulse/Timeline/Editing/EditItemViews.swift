import SwiftUI
import TrackerCore

// Correcting a stay or trip, like the web's edit drawer: pick a change, fill it in, see the server's preview of
// the result, save. Saving rebuilds the timeline; the history can undo it.

/// Saves a correction (with the preview token) and follows the rebuild.

/// The changes for one item.
struct EditItemSheet: View {
    let entry: TimelineEntry
    let neighbours: TimelineCorrections.Neighbours
    let calendar: Calendar
    @ObservedObject var model: TimelineModel
    var onSave: CorrectionSaver
    /// Debug screenshots: open one change directly (an operation, or ROUTE, SPLIT_TRIP, RENAME, REBUILD).
    var startWith: String? = nil
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        if let startWith {
            NavigationStack {
                switch startWith {
                case "ROUTE": RouteEditorForm(entry: entry, calendar: calendar, model: model, onSave: onSave, onDone: { dismiss() })
                case "SPLIT_TRIP": TripSplitForm(entry: entry, calendar: calendar, model: model, onSave: onSave, onDone: { dismiss() })
                case "RENAME": RenamePlaceView(entry: entry, calendar: calendar, model: model, onDone: { dismiss() })
                case "REBUILD": rebuildForm
                default:
                    if let op = TimelineCorrections.Op(rawValue: startWith) {
                        CorrectionForm(
                            op: op, title: "Change", entry: entry, neighbours: neighbours, calendar: calendar,
                            onSave: {
                                try await onSave($0)
                                dismiss()
                            })
                    }
                }
            }
        } else {
            sheet
        }
    }

    private var sheet: some View {
        NavigationStack {
            List {
                Section {
                    HStack(spacing: 12) {
                        EntryBadge(entry: entry)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(entry.title).font(.headline)
                            Text("\(Formatting.day(entry.start, in: calendar)) · \(Formatting.visitTimes(entry, in: calendar))")
                                .font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                        }
                    }
                }
                Section {
                    if entry.isStay {
                        link(.setPlace, "Place", "mappin.and.ellipse", value: entry.locationName)
                        link(.setLabel, "Stay Label", "tag", value: entry.visitName ?? "None")
                    }
                    if case let .trip(movement, _, _, _, _, _) = entry.kind {
                        link(.setTripType, "Movement", Formatting.movementIcon(movement), value: Formatting.movementLabel(movement))
                    }
                    if entry.duration > 0 { link(.resize, "Times", "clock", value: Formatting.visitTimes(entry, in: calendar)) }
                    if entry.isTrip, entry.duration > 0 {
                        push("Route", "scribble.variable", value: entry.manualRoute ? "Drawn by you" : "From GPS") {
                            RouteEditorForm(entry: entry, calendar: calendar, model: model, onSave: onSave, onDone: { dismiss() })
                        }
                    }
                } header: {
                    Text("Details")
                } footer: {
                    if entry.isStay, entry.favoriteId == nil, entry.geocodingId == nil {
                        Text("This place isn't a favorite or a known place: change Place to name it for this stay.")
                    }
                }
                Section("Changes") {
                    if entry.isStay, entry.favoriteId != nil || entry.geocodingId != nil {
                        push("Rename Place", "pencil", value: nil) {
                            RenamePlaceView(entry: entry, calendar: calendar, model: model, onDone: { dismiss() })
                        }
                    }
                    if entry.isStay, entry.duration > 120 { link(.placeStay, "Split Stay", "arrow.left.and.right", value: nil) }
                    if entry.isTrip, entry.duration > 120, !entry.manualRoute {
                        push("Split Trip with a Stop", "mappin.and.ellipse", value: nil) {
                            TripSplitForm(entry: entry, calendar: calendar, model: model, onSave: onSave, onDone: { dismiss() })
                        }
                    }
                    if neighbours.mergePrevious != nil || neighbours.mergeNext != nil {
                        link(.merge, entry.isStay ? "Merge Stays" : "Merge Trips", "link", value: nil)
                    }
                    if entry.duration > 0, !entry.manualRoute {
                        push("Rebuild This Time", "arrow.triangle.2.circlepath", value: nil) { rebuildForm }
                    }
                    link(.clear, entry.duration == 0 ? "Dismiss" : "Remove", "trash", value: nil)
                }
                if entry.editCount > 0 {
                    Section {
                        NavigationLink {
                            CorrectionHistoryView(entry: entry, calendar: calendar, onDone: { dismiss() })
                        } label: {
                            Label(entry.editCount == 1 ? "1 Change" : "\(entry.editCount) Changes", systemImage: "clock.arrow.circlepath")
                        }
                    }
                }
            }
            .navigationTitle(entry.isStay ? "Edit Stay" : entry.isTrip ? "Edit Trip" : "Edit")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Done") { dismiss() } } }
        }
    }

    /// "Rebuild this interval": what happened in the item's time, as stays and trips. Time left uncovered keeps
    /// what it was.
    private var rebuildForm: some View {
        var activity: GapFill.Activity
        switch entry.kind {
        case .stay:
            activity = GapFill.Activity(
                kind: .stay, start: entry.start, end: entry.end,
                place: TimelineCorrections.Place(stay: entry), visitName: entry.visitName ?? "")
        case let .trip(movement, _, startLatitude, startLongitude, endLatitude, endLongitude):
            activity = GapFill.Activity(
                kind: .trip, start: entry.start, end: entry.end, movement: movement,
                from: neighbours.previous.flatMap(TimelineCorrections.Place.init(stay:))
                    ?? TimelineCorrections.Place(latitude: startLatitude, longitude: startLongitude, name: "Start"),
                to: neighbours.next.flatMap(TimelineCorrections.Place.init(stay:))
                    ?? TimelineCorrections.Place(latitude: endLatitude, longitude: endLongitude, name: "End"))
        case .gap:
            activity = GapFill.Activity(kind: .stay, start: entry.start, end: entry.end)
        }
        let interval = DateInterval(start: entry.start, end: entry.end)
        return ActivityBatchForm(
            title: "Rebuild", context: interval, window: interval,
            before: neighbours.previous.flatMap(TimelineCorrections.Place.init(stay:)),
            after: neighbours.next.flatMap(TimelineCorrections.Place.init(stay:)),
            suggestion: nil, initial: [activity], calendar: calendar, onSave: onSave,
            onDone: { dismiss() }, onCancel: nil
        ) {
            Section {
                TimeRangeText(interval: interval, calendar: calendar)
            } header: {
                Text("This time")
            } footer: {
                Text("Describe what happened in this time. Time you leave uncovered keeps what it was.")
            }
        }
    }

    private func push<Destination: View>(
        _ title: String, _ icon: String, value: String?,
        @ViewBuilder destination: @escaping () -> Destination
    ) -> some View {
        NavigationLink {
            destination()
        } label: {
            LabeledContent {
                if let value { Text(value).lineLimit(1) }
            } label: {
                Label(title, systemImage: icon)
            }
        }
    }

    private func link(_ op: TimelineCorrections.Op, _ title: String, _ icon: String, value: String?) -> some View {
        NavigationLink {
            CorrectionForm(
                op: op, title: title, entry: entry, neighbours: neighbours, calendar: calendar,
                onSave: { request in
                    try await onSave(request)
                    dismiss()
                })
        } label: {
            LabeledContent {
                if let value { Text(value).lineLimit(1) }
            } label: {
                Label(title, systemImage: icon)
            }
        }
    }
}

/// One change: its inputs (a `CorrectionDraft`), the server's preview of the result, and Save.
struct CorrectionForm: View {
    let op: TimelineCorrections.Op
    let title: String
    let entry: TimelineEntry
    let neighbours: TimelineCorrections.Neighbours
    let calendar: Calendar
    var onSave: CorrectionSaver

    /// Filled from the item once: coming back from the place picker must not reset the choice.
    @State private var draft: CorrectionDraft
    @StateObject private var previewer = CorrectionPreviewer()

    init(
        op: TimelineCorrections.Op, title: String, entry: TimelineEntry, neighbours: TimelineCorrections.Neighbours,
        calendar: Calendar, onSave: @escaping CorrectionSaver
    ) {
        self.op = op
        self.title = title
        self.entry = entry
        self.neighbours = neighbours
        self.calendar = calendar
        self.onSave = onSave
        _draft = State(initialValue: CorrectionDraft(op: op, entry: entry, neighbours: neighbours))
    }

    var body: some View {
        Form {
            inputs
            PreviewSection(previewer: previewer, calendar: calendar, waiting: draft.problem, showsNotes: true)
        }
        .environment(\.timeZone, calendar.timeZone)
        .environment(\.locale, Formatting.locale)
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                if previewer.saving {
                    ProgressView()
                } else {
                    Button("Save") { previewer.save(with: onSave) }
                        .disabled(!previewer.canSave)
                }
            }
        }
        .disabled(previewer.saving)
        .onChange(of: draft.request, initial: true) { _, request in previewer.update(request) }
        .correctionSaveAlert(previewer, title: "Couldn't save the change")
    }

    // MARK: Inputs

    @ViewBuilder
    private var inputs: some View {
        switch op {
        case .setLabel:
            Section {
                TextField("Label for this stay", text: $draft.label)
            } footer: {
                Text(
                    "Shown instead of \"\(entry.locationName ?? "the place")\" for this stay only. Leave it empty to show the place's name."
                )
            }
        case .setPlace:
            Section {
                PlacePickerLink(place: $draft.place, around: coordinate, at: entry.start, calendar: calendar)
            } footer: {
                Text("Where this stay was. A favorite or a known place keeps its own name.")
            }
        case .setTripType:
            Section {
                Picker("Movement", selection: $draft.movement) {
                    ForEach(TimelineCorrections.movementTypes, id: \.self) { type in
                        Label(Formatting.movementLabel(type), systemImage: Formatting.movementIcon(type)).tag(type)
                    }
                }
                .pickerStyle(.inline)
                .labelsHidden()
            }
        case .resize:
            Section {
                DatePicker("Start", selection: $draft.start)
                DatePicker("End", selection: $draft.end)
            } footer: {
                Text("The items before and after move with it.")
            }
        case .placeStay:
            Section {
                DatePicker(
                    "Split at", selection: $draft.splitAt, in: entry.start.addingTimeInterval(60)...entry.end.addingTimeInterval(-60))
                PlacePickerLink(place: $draft.place, around: coordinate, at: draft.splitAt, calendar: calendar)
            } footer: {
                Text("From this time on, the stay was at another place.")
            }
        case .merge:
            Section {
                Picker("Merge with", selection: $draft.mergeNext) {
                    if let previous = neighbours.mergePrevious { Text("Before · \(previous.title)").tag(false) }
                    if let next = neighbours.mergeNext { Text("After · \(next.title)").tag(true) }
                }
                .pickerStyle(.inline)
                .labelsHidden()
            } footer: {
                Text("The two become one, with what was between them.")
            }
        case .clear:
            if entry.duration == 0 {
                Section {
                    Text("This trip has no recorded points. Dismissing it joins the stays around it.")
                        .foregroundStyle(Color(.secondaryLabel))
                }
            } else {
                Section {
                    Picker("Then", selection: $draft.resolution) {
                        ForEach(draft.resolutions, id: \.self) { Text(resolutionTitle($0)).tag($0) }
                    }
                    .pickerStyle(.inline)
                    .labelsHidden()
                } header: {
                    Text("Its time becomes")
                }
            }
        }
    }

    private func resolutionTitle(_ resolution: TimelineCorrections.Resolution) -> String {
        switch resolution {
        case .merge: return "Join the items before and after"
        case .extendPrevious: return "Part of \(neighbours.previous?.title ?? "the item before")"
        case .extendNext: return "Part of \(neighbours.next?.title ?? "the item after")"
        case .gap: return "A data gap"
        case .dismiss: return "Dismissed"
        }
    }

    private var coordinate: CLLocationCoordinate2D? {
        if case let .stay(_, _, latitude, longitude) = entry.kind {
            return CLLocationCoordinate2D(latitude: latitude, longitude: longitude)
        }
        return nil
    }
}

/// An event of a preview: what it is, when.
struct PreviewEventRow: View {
    let event: CorrectionPreview.Event
    let calendar: Calendar

    var body: some View {
        HStack(spacing: 10) {
            Image(systemName: icon)
                .foregroundStyle(event.type == "STAY" ? Color.blue : event.type == "TRIP" ? Color.orange : Color(.secondaryLabel))
                .frame(width: 22)
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.subheadline.weight(.semibold))
                Text(
                    "\(Formatting.time(event.start, in: calendar)) – \(Formatting.time(event.end, in: calendar)) · "
                        + Formatting.duration(event.end.timeIntervalSince(event.start))
                )
                .font(.caption).monospacedDigit().foregroundStyle(Color(.secondaryLabel))
            }
        }
    }

    private var icon: String {
        switch event.type {
        case "STAY": return "mappin.circle.fill"
        case "TRIP": return Formatting.movementIcon(event.label ?? "")
        default: return "questionmark.circle"
        }
    }

    private var title: String {
        switch event.type {
        case "STAY":
            if let label = event.label, let place = event.locationName, label != place { return "\(label) · \(place)" }
            return event.locationName ?? event.label ?? "Stay"
        case "TRIP": return Formatting.movementLabel(event.label ?? "")
        default: return "No data"
        }
    }
}

/// A row that opens the place picker and shows the chosen place.
struct PlacePickerLink: View {
    @Binding var place: TimelineCorrections.Place?
    let around: CLLocationCoordinate2D?
    let at: Date
    let calendar: Calendar
    var title = "Place"

    var body: some View {
        NavigationLink {
            PlacePicker(place: $place, around: around)
        } label: {
            LabeledContent(title) { Text(place?.name ?? "Choose").lineLimit(1) }
        }
    }
}

/// Choosing a place: places near the stay, any visited place by name, or a new place at the stay's point
/// (or one chosen on the map).
struct PlacePicker: View {
    @Binding var place: TimelineCorrections.Place?
    let around: CLLocationCoordinate2D?
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""
    @State private var nearby: [TimelineCorrections.Place] = []
    @State private var results: [PlaceSearchResult] = []
    @State private var newName = ""
    /// A point chosen on the map for the new place.
    @State private var chosenPoint: CLLocationCoordinate2D?
    @State private var choosingOnMap = false

    var body: some View {
        List {
            if query.trimmingCharacters(in: .whitespaces).count >= 2 {
                Section("Places") {
                    if results.isEmpty { Text("No visited place matches.").foregroundStyle(Color(.secondaryLabel)) }
                    ForEach(results) { result in
                        choice(
                            result.place,
                            detail: [
                                result.category == "favorite" ? "Favorite" : nil,
                                result.visitCount.map { $0 == 1 ? "1 visit" : "\($0) visits" }
                            ]
                            .compactMap { $0 }.joined(separator: " · "))
                    }
                }
            } else if !nearby.isEmpty {
                Section("Near This Stay") {
                    ForEach(Array(nearby.enumerated()), id: \.offset) { _, option in
                        choice(option, detail: option.favoriteId != nil ? "Favorite" : nil)
                    }
                }
            }
            Section {
                TextField("Name", text: $newName)
                Button {
                    choosingOnMap = true
                } label: {
                    LabeledContent("Point") {
                        Text(newPoint.map { String(format: "%.4f, %.4f", $0.latitude, $0.longitude) } ?? "Choose on Map")
                    }
                }
                Button("Use This Place") {
                    guard let point = newPoint else { return }
                    place = TimelineCorrections.Place(
                        latitude: point.latitude, longitude: point.longitude,
                        name: newName.trimmingCharacters(in: .whitespaces))
                    dismiss()
                }
                .disabled(newName.trimmingCharacters(in: .whitespaces).isEmpty || newPoint == nil)
            } header: {
                Text("A New Place")
            } footer: {
                Text(
                    around == nil
                        ? "A place of its own at a point you choose." : "A place of its own, at the stay's point unless you choose another."
                )
            }
        }
        .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always), prompt: "Find a visited place")
        .navigationTitle("Place")
        .navigationBarTitleDisplayMode(.inline)
        .task { await loadNearby() }
        .sheet(isPresented: $choosingOnMap) {
            MapPointPicker(start: newPoint) { chosenPoint = $0 }
        }
        .task(id: query) {
            let text = query.trimmingCharacters(in: .whitespaces)
            guard text.count >= 2, let client = AccountModel.shared.client else {
                results = []
                return
            }
            try? await Task.sleep(for: .milliseconds(250))
            results = (try? await client.searchPlaces(text)) ?? []
        }
    }

    private func choice(_ option: TimelineCorrections.Place, detail: String?) -> some View {
        Button {
            place = option
            dismiss()
        } label: {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text(option.name).foregroundStyle(Color(.label))
                    if let detail, !detail.isEmpty { Text(detail).font(.caption).foregroundStyle(Color(.secondaryLabel)) }
                }
                Spacer()
                if option.same(as: place) { Image(systemName: "checkmark").foregroundStyle(Color.accentColor) }
            }
        }
    }

    private var newPoint: CLLocationCoordinate2D? { chosenPoint ?? around }

    /// Favorites and known places around the stay ("Was I here?" at its point).
    private func loadNearby() async {
        guard let around, let client = AccountModel.shared.client,
            let lookup = try? await client.locationLookup(latitude: around.latitude, longitude: around.longitude)
        else { return }
        var options: [TimelineCorrections.Place] = (lookup.favoriteMatches ?? []).map {
            TimelineCorrections.Place(favoriteId: $0.id, name: $0.name ?? "Favorite")
        }
        for match in lookup.visitMatches ?? [] {
            let option = TimelineCorrections.Place(
                favoriteId: match.favoriteId, geocodingId: match.favoriteId == nil ? match.geocodingId : nil,
                name: match.name ?? "Place")
            if option.favoriteId != nil || option.geocodingId != nil, !options.contains(where: { $0.same(as: option) }) {
                options.append(option)
            }
        }
        nearby = options
    }
}

/// The corrections of an item, newest first: undo a change, or bring an undone one back.
struct CorrectionHistoryView: View {
    let entry: TimelineEntry
    let calendar: Calendar
    var onDone: () -> Void
    @EnvironmentObject private var account: AccountModel
    @State private var corrections: [TimelineCorrection]?
    @State private var working: String?
    @State private var error: String?

    var body: some View {
        List {
            if let corrections {
                if corrections.isEmpty { Text("No changes here.").foregroundStyle(Color(.secondaryLabel)) }
                ForEach(corrections) { correction in
                    HStack {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(Self.title(correction.op)).font(.body.weight(.semibold))
                            Text(
                                [
                                    correction.createdAt.map { "Made \(Formatting.dayAndTime($0, in: calendar))" },
                                    correction.status == "UNDONE" ? "Undone" : nil
                                ].compactMap { $0 }.joined(separator: " · ")
                            )
                            .font(.caption).foregroundStyle(Color(.secondaryLabel))
                        }
                        Spacer()
                        if working == correction.groupId {
                            ProgressView()
                        } else if correction.status == "UNDONE" {
                            Button("Restore") { run(correction, undo: false) }.buttonStyle(.bordered)
                        } else if correction.status == "IN_EFFECT" {
                            Button("Undo") { run(correction, undo: true) }.buttonStyle(.bordered)
                        } else {
                            Text("Replaced").font(.caption).foregroundStyle(Color(.secondaryLabel))
                        }
                    }
                }
            } else {
                ProgressView().frame(maxWidth: .infinity)
            }
        }
        .navigationTitle("Changes")
        .navigationBarTitleDisplayMode(.inline)
        .task { await load() }
        .alert("Couldn't change it", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(error ?? "")
        }
    }

    private func load() async {
        guard let client = account.client else { return }
        let all = (try? await client.corrections(from: entry.start, to: entry.end)) ?? []
        // One row per correction group, newest first.
        var seen = Set<String>()
        corrections = all.reversed().filter { seen.insert($0.groupId).inserted }
    }

    private func run(_ correction: TimelineCorrection, undo: Bool) {
        guard let client = account.client else { return }
        working = correction.groupId
        Task {
            defer { working = nil }
            do {
                let result =
                    undo
                    ? try await client.undoCorrection(groupId: correction.groupId)
                    : try await client.restoreCorrection(groupId: correction.groupId)
                await load()
                onDone()
                // The Timeline follows the rebuild, whether or not its screen has been shown yet.
                await TimelineModel.shared.afterCorrection(result)
            } catch {
                self.error = error.localizedDescription
            }
        }
    }

    static func title(_ op: String) -> String {
        switch op {
        case "SET_LABEL": return "Stay label"
        case "SET_PLACE": return "Place"
        case "SET_TRIP_TYPE": return "Movement"
        case "RESIZE": return "Times"
        case "PLACE_STAY": return "Stay split or added"
        case "PLACE_TRIP": return "Trip added"
        case "MERGE": return "Merged"
        case "CLEAR": return "Removed"
        case "SET_ROUTE": return "Route"
        default: return op.capitalized
        }
    }
}
