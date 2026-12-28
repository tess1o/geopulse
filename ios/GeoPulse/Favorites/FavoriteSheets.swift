import CoreLocation
import SwiftUI
import TrackerCore

// Sheets of the Favorites page: a moved point or a redrawn area (everywhere, or from a date like the web's edit
// scopes), a place search to add a favorite, and the city/country edit and re-geocoding of several favorites.

/// A new position or shape for a favorite: a correction everywhere, or the place changed on a date.
struct RelocateFavoriteSheet: View {
    let relocation: FavoritesView.Relocation
    let calendar: Calendar
    var perform: (FavoriteChange) async throws -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var fromDate = false
    @State private var from = Date()
    @State private var saving = false
    @State private var failure: String?
    @Environment(\.favoriteBatch) private var batch

    private var favorite: FavoritePlace { relocation.favorite }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    LabeledContent("Favorite", value: favorite.name)
                    if let position = relocation.position {
                        LabeledContent("New Position", value: String(format: "%.5f, %.5f", position.latitude, position.longitude))
                    }
                    if let shape = relocation.shape {
                        LabeledContent("New Area", value: shape.corners.count == 4 ? "4 corners" : "\(shape.corners.count) corners")
                    }
                }
                Section {
                    Picker("Change", selection: $fromDate) {
                        Text("Fix Everywhere").tag(false)
                        Text("Changed On a Date").tag(true)
                    }
                    .pickerStyle(.segmented)
                    if fromDate {
                        DatePicker("From", selection: $from, in: dateRange)
                    }
                } footer: {
                    Text(
                        fromDate
                            ? "Stays before this date keep the old location; from then on visits match the new one."
                            : batch
                                ? "A correction: visits are matched again at the new location once you save the batch."
                                : "A correction: visits are matched again at the new location, and GeoPulse updates your timeline.")
                }
                if let failure {
                    Section { FieldProblem(text: failure) }
                }
            }
            .environment(\.timeZone, calendar.timeZone)
            .environment(\.locale, Formatting.locale)
            .navigationTitle(relocation.shape != nil ? "Redraw Area" : "Move Favorite")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() }.disabled(saving) }
                ToolbarItem(placement: .confirmationAction) {
                    if saving { ProgressView() } else { Button(batch ? "Add to Batch" : "Save") { Task { await save() } }.bold() }
                }
            }
            .interactiveDismissDisabled(saving)
        }
    }

    private var dateRange: ClosedRange<Date> {
        let lower = favorite.validFrom ?? .distantPast
        let upper = (favorite.validUntil ?? .distantFuture).addingTimeInterval(-60)
        return lower...max(lower, upper)
    }

    private func save() async {
        let details = FavoriteDetails(
            name: favorite.name, city: favorite.city, country: favorite.country,
            position: relocation.position, shape: relocation.shape)
        saving = true
        failure = nil
        defer { saving = false }
        do {
            try await perform(fromDate ? .split(favorite, from: from, details) : .edit(favorite, details))
            dismiss()
        } catch {
            failure = error.localizedDescription
        }
    }
}

/// A place to add, by name: the user's addresses and the server's search provider, nearest the map first.
struct PlaceSearchSheet: View {
    let near: FavoritePlace.Coordinate?
    var onChoose: (PlaceSuggestion) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""
    @State private var found: PlaceSuggestions?
    @State private var failure: String?
    @State private var searching = false

    var body: some View {
        NavigationStack {
            List {
                if let found {
                    let places = found.addable
                    if places.isEmpty {
                        ContentUnavailableView(
                            "No Places Found", systemImage: "magnifyingglass",
                            description: Text(
                                found.externalStatus == "OK" || found.externalStatus == nil
                                    ? "Try another name." : (found.externalMessage ?? "The search provider didn't answer."))
                        )
                        .listRowBackground(Color.clear)
                    }
                    ForEach(places) { place in
                        Button {
                            onChoose(place)
                            dismiss()
                        } label: {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(place.title ?? "Place").foregroundStyle(Color(.label))
                                if let subtitle = place.subtitle {
                                    Text(subtitle).font(.footnote).foregroundStyle(Color(.secondaryLabel))
                                }
                            }
                        }
                    }
                } else if let failure {
                    Label(failure, systemImage: "exclamationmark.triangle").foregroundStyle(.orange)
                } else if searching {
                    ProgressView().frame(maxWidth: .infinity).listRowBackground(Color.clear)
                } else {
                    Text("Type at least two letters of a place or an address.")
                        .foregroundStyle(Color(.secondaryLabel))
                        .listRowBackground(Color.clear)
                }
            }
            .listStyle(.insetGrouped)
            .navigationTitle("Find a Place")
            .navigationBarTitleDisplayMode(.inline)
            .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always), prompt: "Place or address")
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } } }
            .task(id: query) { await search() }
            #if DEBUG
            // Screenshots: `-debugFavoritesSearch museum`.
            .onAppear { if query.isEmpty, let text = UserDefaults.standard.string(forKey: "debugFavoritesSearch") { query = text } }
            #endif
        }
    }

    private func search() async {
        let text = query.trimmingCharacters(in: .whitespaces)
        found = nil
        failure = nil
        guard text.count >= 2 else { return }
        try? await Task.sleep(for: .milliseconds(350))
        guard !Task.isCancelled, let client = AccountModel.shared.client else { return }
        searching = true
        defer { searching = false }
        do {
            let result = try await client.searchPlacesToAdd(text, near: near)
            if !Task.isCancelled { found = result }
        } catch {
            AccountModel.shared.handle(error)
            if !Task.isCancelled { failure = error.localizedDescription }
        }
    }
}

/// The city and/or country of several favorites, with the typo check of Addresses. In queue mode the edits wait.
struct FavoritesBulkEditSheet: View {
    let favorites: [FavoritePlace]
    @ObservedObject var model: FavoritesModel
    var onSaved: () -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var edit = GeocodingBulkEdit()
    @State private var existing = DistinctValues()
    @State private var typos: [GeocodingBulkEdit.Typo] = []
    @State private var saving = false
    @State private var failure: String?

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Toggle("Change City", isOn: $edit.changeCity.animation())
                    if edit.changeCity {
                        TextField("City", text: $edit.city).autocorrectionDisabled()
                        SuggestionButtons(text: $edit.city, values: existing.cities)
                    }
                }
                Section {
                    Toggle("Change Country", isOn: $edit.changeCountry.animation())
                    if edit.changeCountry {
                        TextField("Country", text: $edit.country).autocorrectionDisabled()
                        SuggestionButtons(text: $edit.country, values: existing.countries)
                    }
                } footer: {
                    Text(
                        model.queueMode
                            ? "The edits wait in the batch until you save it."
                            : favorites.count == 1
                                ? "Changes 1 favorite and every stay there." : "Changes \(favorites.count) favorites and every stay there.")
                }
                if let failure { Section { FieldProblem(text: failure) } }
            }
            .navigationTitle(favorites.count == 1 ? "Edit 1 Favorite" : "Edit \(favorites.count) Favorites")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() }.disabled(saving) }
                ToolbarItem(placement: .confirmationAction) {
                    if saving {
                        ProgressView()
                    } else {
                        Button(model.queueMode ? "Add to Batch" : "Save") {
                            typos = edit.typos(existing)
                            if typos.isEmpty { Task { await save() } }
                        }
                        .disabled(edit.problem != nil)
                    }
                }
            }
            .confirmationDialog(
                "Possible Typo", isPresented: Binding(get: { !typos.isEmpty }, set: { if !$0 { typos = [] } }),
                titleVisibility: .visible
            ) {
                ForEach(typos, id: \.field) { typo in
                    ForEach(typo.suggestions, id: \.self) { suggestion in
                        Button("Use \u{201C}\(suggestion)\u{201D}") {
                            if typo.field == "city" { edit.city = suggestion } else { edit.country = suggestion }
                        }
                    }
                }
                Button("Save Anyway") { Task { await save() } }
            } message: {
                Text(typos.map { "No favorite has the \($0.field) \u{201C}\($0.value)\u{201D} yet." }.joined(separator: "\n"))
            }
            .task {
                if let client = AccountModel.shared.client, let values = try? await client.favoriteDistinctValues() { existing = values }
            }
            .interactiveDismissDisabled(saving)
        }
    }

    private func save() async {
        saving = true
        failure = nil
        defer { saving = false }
        do {
            if model.queueMode {
                for favorite in favorites { try await model.perform(.edit(favorite, edit.details(for: favorite))) }
            } else {
                guard let client = AccountModel.shared.client else { return }
                let result = try await client.bulkEditFavorites(ids: favorites.map(\.id), edit)
                await model.changed()
                await TimelineModel.shared.load(force: true)
                if let failed = result.failedCount, failed > 0 {
                    failure =
                        "Changed \((result.successCount ?? 0).formatted()) of \((result.totalRequested ?? favorites.count).formatted()); \(failed.formatted()) failed."
                    return
                }
            }
            onSaved()
            dismiss()
        } catch {
            AccountModel.shared.handle(error)
            failure = error.localizedDescription
        }
    }
}

/// Favorites' city and country from a geocoding provider, as a background job with its progress.
struct FavoritesReGeocodeSheet: View {
    let scope: FavoriteReconcile.Scope
    let count: Int
    @ObservedObject var model: FavoritesModel
    var onDone: () -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var provider: String?
    @State private var jobId: String?
    @State private var job: GeocodingJob?
    @State private var starting = false
    @State private var failure: String?

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    LabeledContent("Favorites", value: count.formatted())
                    GeocodingProviderPicker(providers: model.providers, selection: $provider)
                        .disabled(jobId != nil)
                } footer: {
                    Text("Each favorite keeps its name and gets the provider's city and country for its location.")
                }
                if let jobId {
                    Section("Progress") {
                        GeocodingJobProgress(jobId: jobId, load: { client, id in try await client.favoriteReconcileJob(id: id) }) {
                            finished in
                            job = finished
                            Task { await model.changed() }
                        }
                    }
                }
                if let failure { Section { FieldProblem(text: failure) } }
            }
            .navigationTitle(scopeTitle)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    if jobId == nil { Button("Cancel") { dismiss() } }
                }
                ToolbarItem(placement: .confirmationAction) {
                    if job != nil {
                        Button("Done") {
                            onDone()
                            dismiss()
                        }
                    } else if jobId == nil {
                        if starting {
                            ProgressView()
                        } else {
                            Button("Start") { Task { await start() } }.disabled(provider == nil)
                        }
                    }
                }
            }
            .interactiveDismissDisabled(jobId != nil && job == nil)
        }
    }

    private var scopeTitle: String {
        if case .all = scope { return "Re-geocode All" }
        return count == 1 ? "Re-geocode 1 Favorite" : "Re-geocode \(count) Favorites"
    }

    private func start() async {
        guard let provider, let client = AccountModel.shared.client else { return }
        starting = true
        failure = nil
        defer { starting = false }
        do {
            jobId = try await client.reGeocodeFavorites(provider: provider, scope: scope)
        } catch {
            AccountModel.shared.handle(error)
            failure = error.localizedDescription
        }
    }
}
