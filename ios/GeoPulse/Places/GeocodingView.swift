import SwiftUI
import TrackerCore

// Addresses (Library → Addresses, or the search), like the web's Reverse Geocoding
// Management page: the addresses your stays use, a page at a time, searched, filtered by provider and ordered.
// Tap one for its place page; edit it, re-geocode it with a provider (choosing among the provider's candidates),
// or select several to change their city or country or re-geocode them together. Normalization rules rename
// countries and cities. Every change reaches the stays at those places, so the Timeline loads again after it.

@MainActor
final class GeocodingModel: ObservableObject {
    @Published private(set) var rows: [GeocodingResult] = []
    @Published private(set) var total: Int?
    /// How many places "Re-geocode All" covers: the provider filter only (the server ignores the search there).
    @Published private(set) var allCount: Int?
    @Published private(set) var loading = false
    @Published private(set) var failure: String?
    @Published var query = GeocodingQuery() { didSet { if query != oldValue { Task { await reload() } } } }
    /// The providers the user's addresses come from (the filter).
    @Published private(set) var providersInUse: [String] = []
    /// The server's providers (re-geocoding uses the enabled ones).
    @Published private(set) var providers: [GeocodingProvider] = []
    @Published private(set) var rules: [NormalizationRule]?
    @Published private(set) var rulesFailure: String?
    private var page = -1
    private var hasMore = true
    private var generation = 0
    private var identity: String?

    static let pageSize = 50

    var usableProviders: [GeocodingProvider] { GeocodingProvider.usable(providers) }

    func reload() async {
        if AccountModel.shared.profile == nil { await AccountModel.shared.loadProfile() }
        generation += 1
        page = -1
        hasMore = true
        loading = false
        failure = nil
        rows = []
        if identity != AccountModel.shared.identity {
            total = nil
            allCount = nil
            rules = nil
            providers = []
            providersInUse = []
        }
        identity = AccountModel.shared.identity
        await loadMore()
        await loadDetails()
    }

    func loadMore() async {
        guard let client = AccountModel.shared.client, hasMore, !loading else { return }
        loading = true
        failure = nil
        let generation = generation
        defer { if generation == self.generation { loading = false } }
        do {
            let next = try await client.geocodingResults(query, page: page + 1, limit: Self.pageSize)
            guard generation == self.generation, identity == AccountModel.shared.identity else { return }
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

    /// The providers, the rules and the count for "Re-geocode All".
    private func loadDetails() async {
        guard let client = AccountModel.shared.client else { return }
        let generation = generation
        async let inUse = try? client.geocodingProvidersInUse()
        async let enabled = try? client.geocodingProviders()
        async let everything = try? client.geocodingResults(GeocodingQuery(provider: query.provider), page: 0, limit: 1)
        let (used, all, count) = await (inUse, enabled, everything)
        guard generation == self.generation else { return }
        if let used { providersInUse = used }
        if let all { providers = all }
        allCount = query.trimmedSearch.isEmpty ? total : count?.totalElements
        await loadRules()
    }

    func loadRules() async {
        guard let client = AccountModel.shared.client else { return }
        do {
            rules = try await client.normalizationRules()
            rulesFailure = nil
        } catch {
            AccountModel.shared.handle(error)
            rulesFailure = error.localizedDescription
        }
    }

    /// The client for changing the listed places: their ids belong to one account.
    func writer() throws -> GeoPulseClient {
        guard identity == AccountModel.shared.identity, let client = AccountModel.shared.client else { throw APIError.signedOut }
        return client
    }

    /// After a change: the list, and the Timeline, whose stays show these names.
    func changed() async {
        await reload()
        await TimelineModel.shared.load(force: true)
    }
}

struct GeocodingView: View {
    @EnvironmentObject private var account: AccountModel
    @StateObject private var model = GeocodingModel()
    @State private var searchText = ""
    @State private var editMode = EditMode.inactive
    @State private var selection = Set<Int64>()
    @State private var renaming: GeocodingResult?
    @State private var choosing: GeocodingResult?
    @State private var reGeocoding: ReGeocodeRequest?
    @State private var bulkEditing = false
    #if DEBUG
    @State private var debugRules = false
    #endif

    struct ReGeocodeRequest: Identifiable {
        let id = UUID()
        let scope: GeocodingReconcile.Scope
        let count: Int
    }

    var body: some View {
        let tail = Set(model.rows.suffix(10).map(\.id))
        List(selection: $selection) {
            if editMode == .inactive && model.query.trimmedSearch.isEmpty {
                Section {
                    NavigationLink {
                        NormalizationRulesView(model: model)
                    } label: {
                        LabeledContent {
                            if let rules = model.rules { Text(rules.count.formatted()) }
                        } label: {
                            Label("Normalization Rules", systemImage: "character.book.closed")
                        }
                    }
                } footer: {
                    Text(
                        "Changing the geocoding provider in GeoPulse only affects new addresses. Re-geocode places to refresh the ones you have."
                    )
                }
            }
            Section {
                ForEach(model.rows) { row in
                    NavigationLink(value: TimelineRoute.place(PlaceRef(kind: .geocoding, id: row.id))) {
                        GeocodingRow(row: row)
                    }
                    .contextMenu { menu(for: row) }
                    .swipeActions(edge: .trailing) {
                        Button("Re-geocode", systemImage: "arrow.triangle.2.circlepath") { choosing = row }.tint(.blue)
                        Button("Edit", systemImage: "pencil") { renaming = row }.tint(.orange)
                    }
                    .onAppear { if tail.contains(row.id) { Task { await model.loadMore() } } }
                }
                if model.loading {
                    ProgressView().frame(maxWidth: .infinity)
                } else if let failure = model.failure {
                    VStack(alignment: .leading, spacing: 6) {
                        Text(failure).font(.footnote).foregroundStyle(Color(.secondaryLabel))
                        Button("Try Again") { Task { if model.rows.isEmpty { await model.reload() } else { await model.loadMore() } } }
                    }
                }
            } header: {
                if let total = model.total {
                    Text(total == 1 ? "1 place" : "\(total.formatted()) places") + Text(model.query.isFiltered ? " match" : "")
                }
            }
        }
        .listStyle(.insetGrouped)
        .overlay {
            if !model.loading, model.failure == nil, model.rows.isEmpty, model.total != nil {
                if model.query.isFiltered {
                    ContentUnavailableView.search(text: model.query.trimmedSearch)
                } else {
                    ContentUnavailableView(
                        "No Addresses Yet", systemImage: "mappin.slash",
                        description: Text("Places get an address once GeoPulse has geocoded your stays."))
                }
            }
        }
        .environment(\.editMode, $editMode)
        .navigationTitle("Addresses")
        .navigationBarTitleDisplayMode(.inline)
        .searchable(text: $searchText, placement: .navigationBarDrawer(displayMode: .always), prompt: "Place, city or country")
        .task(id: searchText) {
            // Like the web: the list follows the text after a pause in typing.
            if searchText != model.query.search { try? await Task.sleep(for: .milliseconds(500)) }
            guard !Task.isCancelled else { return }
            model.query.search = searchText
        }
        .toolbar {
            ToolbarItemGroup(placement: .topBarTrailing) {
                if editMode == .inactive { optionsMenu }
                Button(editMode == .inactive ? "Select" : "Done") {
                    editMode = editMode == .inactive ? .active : .inactive
                    selection = []
                }
                .disabled(model.rows.isEmpty && editMode == .inactive)
            }
            if editMode == .active {
                ToolbarItemGroup(placement: .bottomBar) {
                    Button("Edit City or Country") { bulkEditing = true }
                        .disabled(selection.isEmpty)
                    Spacer()
                    Button("Re-geocode") {
                        reGeocoding = ReGeocodeRequest(scope: .selected(Array(selection)), count: selection.count)
                    }
                    .disabled(selection.isEmpty)
                }
            }
        }
        .toolbar(editMode == .active ? .hidden : .visible, for: .tabBar)
        .refreshable { await model.reload() }
        .task(id: account.identity ?? "") {
            selection = []
            editMode = .inactive
            renaming = nil
            choosing = nil
            reGeocoding = nil
            bulkEditing = false
            await model.reload()
            #if DEBUG
            applyDebugArguments()
            #endif
        }
        .sheet(item: $renaming) { row in
            NavigationStack {
                RenameGeocodedForm(
                    place: row.asPlace, calendar: Formatting.calendar,
                    onSave: { name, city, country in
                        _ = try model.writer()
                        try await TimelineModel.shared.renameGeocodedPlace(id: row.id, name: name, city: city, country: country)
                        await model.reload()
                    }, onDone: { renaming = nil }
                )
                .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Cancel") { renaming = nil } } }
            }
        }
        .sheet(item: $choosing) { row in GeocodingCandidatesSheet(row: row, model: model) }
        .sheet(
            item: $reGeocoding,
            onDismiss: {
                selection = []
                editMode = .inactive
            }
        ) { request in
            ReGeocodeSheet(scope: request.scope, count: request.count, model: model)
        }
        .sheet(isPresented: $bulkEditing) {
            GeocodingBulkEditSheet(ids: Array(selection), model: model) {
                selection = []
                editMode = .inactive
            }
        }
        #if DEBUG
        .navigationDestination(isPresented: $debugRules) { NormalizationRulesView(model: model) }
        #endif
    }

    /// Order, provider and "Re-geocode All".
    private var optionsMenu: some View {
        Menu {
            Picker("Order", selection: $model.query.sort) {
                Text("Last Used").tag(GeocodingSort.lastAccessedAt)
                Text("Name").tag(GeocodingSort.displayName)
                Text("City").tag(GeocodingSort.city)
                Text("Country").tag(GeocodingSort.country)
                Text("Provider").tag(GeocodingSort.providerName)
                Text("Added").tag(GeocodingSort.createdAt)
            }
            Picker("Direction", selection: $model.query.ascending) {
                Text(model.query.sort == .lastAccessedAt || model.query.sort == .createdAt ? "Newest First" : "Z to A").tag(false)
                Text(model.query.sort == .lastAccessedAt || model.query.sort == .createdAt ? "Oldest First" : "A to Z").tag(true)
            }
            if model.providersInUse.count > 1 || model.query.provider != nil {
                Picker("Provider", selection: $model.query.provider) {
                    Text("All Providers").tag(String?.none)
                    ForEach(model.providersInUse, id: \.self) { Text($0).tag(Optional($0)) }
                }
                .pickerStyle(.menu)
            }
            Section {
                Button(allLabel, systemImage: "arrow.triangle.2.circlepath") {
                    reGeocoding = ReGeocodeRequest(scope: model.query.reconcileAllScope, count: model.allCount ?? 0)
                }
                .disabled((model.allCount ?? 0) == 0 || model.usableProviders.isEmpty)
            }
        } label: {
            Label("Options", systemImage: model.query.provider != nil ? "line.3.horizontal.decrease.circle.fill" : "ellipsis.circle")
        }
    }

    /// "Re-geocode All 120…", or "… All 40 from Photon…": the search doesn't narrow it.
    private var allLabel: String {
        let count = model.allCount.map { " \($0.formatted())" } ?? ""
        if let provider = model.query.provider { return "Re-geocode All\(count) from \(provider)…" }
        return "Re-geocode All\(count)…"
    }

    @ViewBuilder
    private func menu(for row: GeocodingResult) -> some View {
        Button("Edit…", systemImage: "pencil") { renaming = row }
        Button("Re-geocode…", systemImage: "arrow.triangle.2.circlepath") { choosing = row }
        if let latitude = row.latitude, let longitude = row.longitude {
            Button("Copy Coordinates", systemImage: "doc.on.doc") {
                UIPasteboard.general.string = String(format: "%.6f, %.6f", latitude, longitude)
            }
        }
    }

    #if DEBUG
    /// Screenshots: `-debugGeocoding rules|edit|candidates|all|select:3|bulk:3|regeocode:3`, `-debugGeocodingSearch tower`.
    private func applyDebugArguments() {
        if let text = UserDefaults.standard.string(forKey: "debugGeocodingSearch") { searchText = text }
        let value = UserDefaults.standard.string(forKey: "debugGeocoding") ?? ""
        let parts = value.split(separator: ":")
        let count = parts.count > 1 ? Int(parts[1]) ?? 1 : 1
        switch parts.first {
        case "rules": debugRules = true
        case "edit": renaming = model.rows.first
        case "candidates": choosing = model.rows.first
        case "all": reGeocoding = ReGeocodeRequest(scope: model.query.reconcileAllScope, count: model.allCount ?? 0)
        case "select", "bulk", "regeocode":
            editMode = .active
            selection = Set(model.rows.prefix(count).map(\.id))
            if parts.first == "bulk" { bulkEditing = true }
            if parts.first == "regeocode" { reGeocoding = ReGeocodeRequest(scope: .selected(Array(selection)), count: selection.count) }
        default: break
        }
    }
    #endif
}

/// An address: its name, city and country, provider and when a stay last used it.
private struct GeocodingRow: View {
    let row: GeocodingResult

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(row.displayName ?? "Unnamed place").font(.body.weight(.semibold)).lineLimit(2)
            let area = [row.city, row.country].compactMap { $0 }.filter { !$0.isEmpty }
            Text(area.isEmpty ? "No city or country" : area.joined(separator: ", "))
                .font(.subheadline).foregroundStyle(Color(.secondaryLabel)).lineLimit(1)
            HStack(spacing: 6) {
                if let provider = row.providerName { Text(provider) }
                if let used = row.lastAccessedAt {
                    Text("·")
                    Text("used \(used.formatted(.relative(presentation: .named)))")
                }
                if row.userSpecific == true {
                    Text("Edited")
                        .font(.caption2.weight(.semibold))
                        .padding(.horizontal, 6).padding(.vertical, 2)
                        .background(Color.orange.opacity(0.2), in: Capsule())
                        .foregroundStyle(.orange)
                }
            }
            .font(.footnote).foregroundStyle(Color(.secondaryLabel)).lineLimit(1)
        }
        .padding(.vertical, 2)
    }
}

// MARK: - Re-geocoding

/// The enabled providers, the primary one marked.
struct GeocodingProviderPicker: View {
    let providers: [GeocodingProvider]
    @Binding var selection: String?

    var body: some View {
        Picker("Provider", selection: $selection) {
            Text("Choose").tag(String?.none)
            ForEach(providers) { provider in
                Text(
                    (provider.displayName ?? provider.name)
                        + (provider.isPrimary == true ? " (Primary)" : provider.isFallback == true ? " (Fallback)" : "")
                )
                .tag(Optional(provider.name))
            }
        }
    }
}

/// One place with a provider: the provider's candidates near it, and the one to use (the web's candidate dialog).
struct GeocodingCandidatesSheet: View {
    let row: GeocodingResult
    @ObservedObject var model: GeocodingModel
    @Environment(\.dismiss) private var dismiss
    @State private var provider: String?
    @State private var preview: GeocodingCandidates?
    @State private var selected: Int?
    @State private var loading = false
    @State private var saving = false
    @State private var failure: String?

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    LabeledContent("Now", value: row.displayName ?? "Unnamed place")
                } footer: {
                    Text("Saving changes every stay at this place.")
                }
                Section {
                    GeocodingProviderPicker(providers: model.usableProviders, selection: $provider)
                    Button {
                        Task { await load() }
                    } label: {
                        HStack {
                            Text("Find Candidates")
                            if loading {
                                Spacer()
                                ProgressView()
                            }
                        }
                    }
                    .disabled(provider == nil || loading || saving)
                } footer: {
                    if model.usableProviders.isEmpty { Text("GeoPulse has no geocoding provider turned on.") }
                }
                if let failure {
                    Section { Label(failure, systemImage: "exclamationmark.triangle").foregroundStyle(.orange) }
                }
                if let preview {
                    Section {
                        if preview.candidates.isEmpty {
                            Text("The provider found nothing here. Try another one.").foregroundStyle(Color(.secondaryLabel))
                        }
                        ForEach(preview.candidates) { candidate in
                            Button {
                                selected = candidate.id
                            } label: {
                                candidateRow(candidate)
                            }
                            .buttonStyle(.plain)
                        }
                    } header: {
                        Text(preview.candidates.count == 1 ? "The Provider Found One Place" : "Choose the Right Place")
                    }
                }
            }
            .navigationTitle("Re-geocode")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() }.disabled(saving) }
                ToolbarItem(placement: .confirmationAction) {
                    if saving {
                        ProgressView()
                    } else {
                        Button("Save") { Task { await save() } }.disabled(selected == nil || preview == nil || loading)
                    }
                }
            }
            .onChange(of: provider) {
                preview = nil
                selected = nil
                failure = nil
            }
            .interactiveDismissDisabled(saving)
            #if DEBUG
            // Screenshots: `-debugGeocodingProvider Photon` loads that provider's candidates.
            .task {
                guard let name = UserDefaults.standard.string(forKey: "debugGeocodingProvider") else { return }
                provider = name
                await load()
            }
            #endif
        }
    }

    private func candidateRow(_ candidate: GeocodingCandidates.Candidate) -> some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: selected == candidate.id ? "checkmark.circle.fill" : "circle")
                .foregroundStyle(selected == candidate.id ? Color.accentColor : Color(.tertiaryLabel))
                .font(.title3)
            VStack(alignment: .leading, spacing: 2) {
                Text(candidate.displayName ?? "Unnamed").font(.body.weight(.semibold)).foregroundStyle(Color(.label))
                if let category = candidate.category {
                    Text(category.replacingOccurrences(of: "_", with: " ").capitalized).font(.caption).foregroundStyle(
                        Color(.secondaryLabel))
                }
                if let address = candidate.address, address != candidate.displayName {
                    Text(address).font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                }
                let area = [candidate.city, candidate.country].compactMap { $0 }.joined(separator: ", ")
                if !area.isEmpty { Text(area).font(.subheadline).foregroundStyle(Color(.secondaryLabel)) }
                if let distance = candidate.distanceMeters {
                    Text("\(Formatting.distance(distance)) from the recorded point").font(.footnote).foregroundStyle(Color(.secondaryLabel))
                }
            }
            Spacer(minLength: 0)
        }
        .contentShape(Rectangle())
    }

    private func load() async {
        guard let provider else { return }
        loading = true
        failure = nil
        preview = nil
        selected = nil
        defer { loading = false }
        do {
            let found = try await model.writer().geocodingCandidates(id: row.id, provider: provider)
            guard provider == self.provider else { return }
            preview = found
            selected = found.candidates.first?.id
        } catch {
            AccountModel.shared.handle(error)
            failure = error.localizedDescription
        }
    }

    private func save() async {
        guard let preview, let selected else { return }
        saving = true
        failure = nil
        defer { saving = false }
        do {
            _ = try await model.writer().chooseGeocodingCandidate(id: row.id, previewId: preview.previewId, candidateId: selected)
            await model.changed()
            dismiss()
        } catch {
            AccountModel.shared.handle(error)
            // An expired or outdated preview: the candidates must be loaded again.
            self.preview = nil
            self.selected = nil
            failure = error.localizedDescription
        }
    }
}

/// Several places, or all, with a provider: a background job with its progress (the web's reconcile dialog).
struct ReGeocodeSheet: View {
    let scope: GeocodingReconcile.Scope
    let count: Int
    @ObservedObject var model: GeocodingModel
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
                    LabeledContent("Places", value: count.formatted())
                    if case let .all(filter?) = scope { LabeledContent("Now From", value: filter) }
                    GeocodingProviderPicker(providers: model.usableProviders, selection: $provider)
                        .disabled(jobId != nil)
                } footer: {
                    Text(
                        "Each place gets the provider's name, city and country, and every stay there follows. Changing the provider in GeoPulse doesn't do this by itself."
                    )
                }
                if let jobId {
                    Section("Progress") {
                        GeocodingJobProgress(jobId: jobId) { finished in
                            job = finished
                            Task { await model.changed() }
                        }
                    }
                }
                if let failure {
                    Section { Label(failure, systemImage: "exclamationmark.triangle").foregroundStyle(.orange) }
                }
            }
            .navigationTitle(title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    if jobId == nil { Button("Cancel") { dismiss() } }
                }
                ToolbarItem(placement: .confirmationAction) {
                    if job != nil {
                        Button("Done") { dismiss() }
                    } else if jobId == nil {
                        if starting {
                            ProgressView()
                        } else {
                            Button("Start") { Task { await start() } }.disabled(provider == nil)
                        }
                    }
                }
            }
            // Running, the job goes on without the sheet; the list reloads when it ends, so the sheet stays until then.
            .interactiveDismissDisabled(jobId != nil && job == nil)
        }
    }

    private var title: String {
        if case .all = scope { return "Re-geocode All" }
        return count == 1 ? "Re-geocode 1 Place" : "Re-geocode \(count) Places"
    }

    private func start() async {
        guard let provider else { return }
        starting = true
        failure = nil
        defer { starting = false }
        do {
            jobId = try await model.writer().reGeocode(provider: provider, scope: scope)
        } catch {
            AccountModel.shared.handle(error)
            failure = error.localizedDescription
        }
    }
}

/// A geocoding job's progress, polled every second like the web, until it ends.
struct GeocodingJobProgress: View {
    let jobId: String
    var summary: ((GeocodingJob) -> String)?
    /// How to read the job (favorites' re-geocoding has its own endpoint).
    var load: (GeoPulseClient, String) async throws -> GeocodingJob = { client, id in try await client.geocodingJob(id: id) }
    var onFinish: (GeocodingJob) -> Void
    @State private var job: GeocodingJob?
    @State private var failure: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            ProgressView(value: Double(job?.progressPercentage ?? 0), total: 100)
                .tint(job?.failed == true ? .orange : job?.isFinished == true ? .green : .accentColor)
            if let job {
                Text(progressText(job)).font(.subheadline).monospacedDigit()
                if job.isFinished {
                    Label(
                        resultText(job),
                        systemImage: job.failed || (job.failedCount ?? 0) > 0 ? "exclamationmark.triangle.fill" : "checkmark.circle.fill"
                    )
                    .foregroundStyle(job.failed || (job.failedCount ?? 0) > 0 ? .orange : .green)
                    .font(.subheadline)
                }
            } else if failure == nil {
                Text("Starting…").font(.subheadline).foregroundStyle(Color(.secondaryLabel))
            }
            if let failure { Label(failure, systemImage: "exclamationmark.triangle").foregroundStyle(.orange).font(.subheadline) }
        }
        .padding(.vertical, 4)
        .task(id: jobId) {
            while !Task.isCancelled {
                guard let client = AccountModel.shared.client else { return }
                do {
                    let current = try await load(client, jobId)
                    job = current
                    if current.isFinished {
                        onFinish(current)
                        return
                    }
                } catch {
                    AccountModel.shared.handle(error)
                    failure = error.localizedDescription
                    return
                }
                try? await Task.sleep(for: .seconds(1))
            }
        }
    }

    private func progressText(_ job: GeocodingJob) -> String {
        let processed = job.processedItems ?? 0
        let total = job.totalItems ?? 0
        return total > 0
            ? "\(processed.formatted()) of \(total.formatted()) · \(job.progressPercentage ?? 0)%" : "\(job.progressPercentage ?? 0)%"
    }

    private func resultText(_ job: GeocodingJob) -> String {
        if job.failed { return job.errorMessage ?? "The job failed." }
        if let summary { return summary(job) }
        let success = job.successCount ?? 0
        let failed = job.failedCount ?? 0
        return failed > 0
            ? "Updated \(success.formatted()) of \((job.totalItems ?? 0).formatted()); \(failed.formatted()) failed."
            : "Updated \(success.formatted()) of \((job.totalItems ?? 0).formatted())."
    }
}

// MARK: - Bulk edit

/// The city and/or country of several places at once, with a check for values that look like typos.
struct GeocodingBulkEditSheet: View {
    let ids: [Int64]
    @ObservedObject var model: GeocodingModel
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
                    Text(ids.count == 1 ? "Changes 1 place and every stay there." : "Changes \(ids.count) places and every stay there.")
                }
                if let failure {
                    Section { Label(failure, systemImage: "exclamationmark.triangle").foregroundStyle(.orange) }
                }
            }
            .navigationTitle(ids.count == 1 ? "Edit 1 Place" : "Edit \(ids.count) Places")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() }.disabled(saving) }
                ToolbarItem(placement: .confirmationAction) {
                    if saving {
                        ProgressView()
                    } else {
                        Button("Save") {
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
                Text(typos.map { "No place has the \($0.field) \u{201C}\($0.value)\u{201D} yet." }.joined(separator: "\n"))
            }
            .task {
                if let client = AccountModel.shared.client, let values = try? await client.geocodingDistinctValues() { existing = values }
            }
            .interactiveDismissDisabled(saving)
        }
    }

    private func save() async {
        saving = true
        failure = nil
        defer { saving = false }
        do {
            let result = try await model.writer().bulkEditGeocoding(ids: ids, edit)
            await model.changed()
            if let failed = result.failedCount, failed > 0 {
                failure =
                    "Changed \((result.successCount ?? 0).formatted()) of \((result.totalRequested ?? ids.count).formatted()); \(failed.formatted()) failed."
                return
            }
            onSaved()
            dismiss()
        } catch {
            AccountModel.shared.handle(error)
            failure = error.localizedDescription
        }
    }
}

/// Names already in use that contain the typed text: tap one to take it.
struct SuggestionButtons: View {
    @Binding var text: String
    let values: [String]

    var body: some View {
        let suggestions = DistinctValues.suggestions(text, in: values)
        if !suggestions.isEmpty {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    ForEach(suggestions, id: \.self) { value in
                        Button(value) { text = value }
                            .buttonStyle(.bordered)
                            .buttonBorderShape(.capsule)
                            .controlSize(.small)
                    }
                }
            }
        }
    }
}
