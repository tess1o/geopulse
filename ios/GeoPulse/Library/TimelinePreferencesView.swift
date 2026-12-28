import SwiftUI
import TrackerCore
import UniformTypeIdentifiers

// Timeline preferences, like the web's TimelinePreferencesPage.vue: how GeoPulse turns GPS points into stays, trips
// and data gaps. A grouped list of four pages (Stays, Trips, Movement Types, Data Gaps), each with its own Save, the
// running rebuild, Rebuild Timeline, Reset to Defaults, and the web's export and import of the settings. After a
// save the Timeline follows the rebuild GeoPulse starts (or reloads at once when only movement types changed).

/// The saved settings, the boat setup and the rebuild, shared by the page and its sub-pages.
@MainActor
final class TimelinePreferencesModel: ObservableObject {
    @Published private(set) var saved: TimelinePreferences?
    @Published private(set) var loadFailure: String?
    @Published private(set) var boat: BoatSetupStatus?
    /// The boat setup failed, or its status couldn't be read (an alert).
    @Published var boatFailure: String?
    /// A rebuild running on the server that the Timeline isn't following (started elsewhere, or before this page).
    @Published private(set) var runningJob: TimelineJob?
    private var boatJobId: String?
    private var boatPolling = false

    private var client: GeoPulseClient? { AccountModel.shared.client }

    func load() async {
        guard let client else { return }
        loadFailure = nil
        do {
            saved = try await client.timelinePreferences()
        } catch {
            AccountModel.shared.handle(error)
            if saved == nil { loadFailure = error.localizedDescription }
        }
        if let status = try? await client.boatSetup() {
            boat = status
            if status.isRunning { pollBoat() }
        }
    }

    /// Checks for a running rebuild every 10 seconds while the page is open (the web checks every 15).
    func watchJobs() async {
        while !Task.isCancelled {
            if let client {
                let job = (try? await client.currentTimelineJob()) ?? nil
                runningJob = job?.isFinished == false ? job : nil
            }
            try? await Task.sleep(for: .seconds(10))
        }
    }

    /// What the banner shows: the rebuild the Timeline follows, else one running on the server.
    var rebuild: TimelineModel.RebuildState? {
        if let state = TimelineModel.shared.rebuild { return state }
        return runningJob.map { TimelineModel.RebuildState(percent: $0.progressPercentage, step: $0.currentStep?.fallback) }
    }

    var isRebuilding: Bool { rebuild != nil && rebuild?.failed == nil }

    /// The question before saving `draft`; reads the boat setup first when it turns boat detection on.
    func confirmation(for draft: TimelinePreferences) async -> TimelinePreferencesConfirmation? {
        guard let saved else { return nil }
        if draft.enablesBoat(from: saved), let client, let status = try? await client.boatSetup() { boat = status }
        return draft.confirmation(from: saved, boat: boat)
    }

    /// Saves what changed, then follows what the server started.
    func save(_ draft: TimelinePreferences) async throws {
        guard let client, let saved else { return }
        let effect = draft.effect(from: saved)
        guard effect != .none else { return }
        let runningBefore = try? await client.currentTimelineJob()
        let answer = try await client.updateTimelinePreferences(try draft.request(from: saved))
        self.saved = (try? await client.timelinePreferences()) ?? draft
        follow(answer, effect: effect, runningBefore: runningBefore ?? nil)
    }

    /// Back to the server's defaults (a rebuild).
    func reset() async throws {
        guard let client else { return }
        let runningBefore = try? await client.currentTimelineJob()
        let answer = try await client.resetTimelinePreferences()
        saved = try? await client.timelinePreferences()
        follow(answer, effect: .rebuild, runningBefore: runningBefore ?? nil)
    }

    /// The whole timeline again with the current settings.
    func regenerate() async throws {
        guard let client else { return }
        let job = try await client.regenerateTimeline()
        runningJob = nil
        Task { await TimelineModel.shared.followMutation(TimelineMutation(jobId: job, queued: job == nil ? true : nil)) }
    }

    private func follow(_ answer: TimelinePreferencesUpdate, effect: TimelinePreferencesEffect, runningBefore: TimelineJob?) {
        runningJob = nil
        if let job = answer.jobId {
            // The server answers the job that was already running when there is one; this rebuild runs after it.
            let behind = runningBefore.map { !$0.isFinished && $0.jobId == job } ?? false
            Task { await TimelineModel.shared.followMutation(TimelineMutation(jobId: job, queued: behind ? true : nil)) }
        } else if answer.boatSetupJobId != nil || answer.boatSetupStatus != nil {
            boatJobId = answer.boatSetupJobId ?? boatJobId
            boat = answer.boatSetupStatus ?? boat
            pollBoat()
        } else {
            // Movement types: reclassified already. A rebuild without a job: it runs when the running one ends.
            Task { await TimelineModel.shared.followMutation(TimelineMutation(queued: effect == .rebuild ? true : nil)) }
        }
    }

    // MARK: Boat setup

    /// Starts the boat setup by hand (it is pending or failed).
    func startBoatSetup() async throws {
        guard let client else { return }
        let status = try await client.boatSetup()
        boat = status
        if status.isReady { return }
        let started = try await client.startBoatSetup()
        boatJobId = started.jobId ?? boatJobId
        boat = started.status ?? boat
        if boat?.isReady != true { pollBoat() }
    }

    /// Follows the boat setup every 2 seconds until it is ready (the trips are reclassified then) or fails.
    private func pollBoat() {
        guard !boatPolling else { return }
        boatPolling = true
        Task {
            defer { boatPolling = false }
            for _ in 0..<1800 {
                try? await Task.sleep(for: .seconds(2))
                guard let client else { return }
                do {
                    let status: BoatSetupStatus
                    if let job = boatJobId {
                        status = try await client.boatSetupJob(id: job)
                    } else {
                        status = try await client.boatSetup()
                    }
                    boat = status
                    if status.isReady {
                        saved = (try? await client.timelinePreferences()) ?? saved
                        await TimelineModel.shared.followMutation(TimelineMutation())
                        return
                    }
                    if status.hasFailed {
                        boatFailure = status.errorText
                        return
                    }
                } catch {
                    boatFailure = error.localizedDescription
                    return
                }
            }
        }
    }

    // MARK: Export and import

    /// The saved settings as the web's export file, in a temporary file to share.
    func exportFile() throws -> URL {
        guard let saved else { throw APIError.invalidResponse("not loaded") }
        let now = Date()
        let url = FileManager.default.temporaryDirectory.appendingPathComponent(TimelinePreferences.exportFileName(now))
        try saved.exportDocument(exportedAt: now).write(to: url, options: .atomic)
        return url
    }

    /// What a picked export file would change.
    func importChanges(from url: URL) throws -> [ImportChange] {
        guard let saved else { return [] }
        let access = url.startAccessingSecurityScopedResource()
        defer { if access { url.stopAccessingSecurityScopedResource() } }
        return saved.importChanges(try TimelinePreferences.imported(Data(contentsOf: url)))
    }
}

struct TimelinePreferencesView: View {
    @EnvironmentObject private var account: AccountModel
    @EnvironmentObject private var router: AppRouter
    @StateObject private var model = TimelinePreferencesModel()
    @ObservedObject private var timeline = TimelineModel.shared
    @State private var search = ""
    @State private var confirmingRebuild = false
    @State private var confirmingReset = false
    @State private var working = false
    @State private var failure: String?
    @State private var exportURL: URL?
    @State private var importing = false
    @State private var importPreview: ImportPreview?
    @State private var importNothing = false
    #if DEBUG
    @State private var debugPage: TimelinePreferencesPage?
    @State private var debugShown = false
    #endif

    /// The changes of a picked file, before applying them.
    struct ImportPreview: Identifiable {
        let id = UUID()
        var changes: [ImportChange]
    }

    private var readOnly: Bool { account.profile?.demoMode == true }

    var body: some View {
        LoadingState(failure: model.loadFailure, loaded: model.saved != nil, retry: { await model.load() }) {
            if let saved = model.saved { list(saved) }
        }
        .navigationTitle("Timeline Preferences")
        // Always shown, like the app's other searchable pages: the automatic placement shows the field while the page
        // loads, then folds it under the title once the list appears.
        .searchable(text: $search, placement: .navigationBarDrawer(displayMode: .always), prompt: "Search timeline settings")
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Menu {
                    Button {
                        export()
                    } label: {
                        Label("Export Settings…", systemImage: "square.and.arrow.up")
                    }
                    Button {
                        importing = true
                    } label: {
                        Label("Import Settings…", systemImage: "square.and.arrow.down")
                    }
                    .disabled(readOnly)
                    Divider()
                    Button {
                        router.openWeb("/app/timeline/jobs")
                    } label: {
                        Label("Timeline Jobs", systemImage: "clock.arrow.circlepath")
                    }
                } label: {
                    Image(systemName: "ellipsis.circle")
                }
                .disabled(model.saved == nil)
            }
        }
        .task { await model.load() }
        .task { await model.watchJobs() }
        .onChange(of: timeline.rebuild == nil) { _, done in
            // A rebuild this page followed is done: nothing else should still show as running.
            if done { Task { await model.load() } }
        }
        .fileImporter(isPresented: $importing, allowedContentTypes: [.json]) { result in
            do {
                let changes = try model.importChanges(from: try result.get())
                if changes.isEmpty { importNothing = true } else { importPreview = ImportPreview(changes: changes) }
            } catch {
                failure = error.localizedDescription
            }
        }
        .sheet(item: $importPreview) { preview in
            if let saved = model.saved {
                TimelinePreferencesImportView(changes: preview.changes, saved: saved, model: model)
            }
        }
        .shareSheet($exportURL)
        .alert("No Changes", isPresented: $importNothing) {
            Button("OK", role: .cancel) {}
        } message: {
            Text("The file has the settings you already use.")
        }
        .saveFailure($failure, title: "Couldn't Do That")
        .alert("Boat Setup Failed", isPresented: Binding(get: { model.boatFailure != nil }, set: { if !$0 { model.boatFailure = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(model.boatFailure ?? "")
        }
        #if DEBUG
        .navigationDestination(item: $debugPage) { page in
            // `-debugTimelinePreferencesFocus <setting>` scrolls to a setting, like a search result.
            let focus = UserDefaults.standard.string(forKey: "debugTimelinePreferencesFocus").flatMap(TimelineSetting.init(rawValue:))
            TimelinePreferencesPageView(page: page, model: model, focus: focus)
        }
        .onChange(of: model.saved != nil) { _, loaded in
            // Screenshots: `-debugTimelinePreferencesPage stays|trips|movementTypes|dataGaps`,
            // `-debugTimelinePreferencesSheet import|search|rebuild`.
            guard loaded, !debugShown else { return }
            debugShown = true
            debugPage = UserDefaults.standard.string(forKey: "debugTimelinePreferencesPage").flatMap(
                TimelinePreferencesPage.init(rawValue:))
            switch UserDefaults.standard.string(forKey: "debugTimelinePreferencesSheet") {
            case "import":
                if var sample = model.saved {
                    sample.set(.staypointRadiusMeters, number: 80)
                    sample.set(.bicycleEnabled, flag: true)
                    sample.set(.walkingMaxAvgSpeed, number: 6.5)
                    importPreview = ImportPreview(changes: model.saved?.importChanges(sample) ?? [])
                }
            case "search": search = "speed"
            case "rebuild": confirmingRebuild = true
            default: break
            }
        }
        #endif
    }

    private func list(_ saved: TimelinePreferences) -> some View {
        List {
            if !search.trimmingCharacters(in: .whitespaces).isEmpty {
                searchResults(saved)
            } else {
                if let rebuild = model.rebuild {
                    Section {
                        RebuildBanner(rebuild: rebuild).listRowInsets(EdgeInsets())
                    } footer: {
                        if let id = model.runningJob?.jobId, timeline.rebuild == nil {
                            Button("Job Details on GeoPulse Web") { router.openWeb("/app/timeline/jobs/\(id)") }
                                .font(.footnote)
                        }
                    }
                }
                Section {
                    ForEach(TimelinePreferencesPage.allCases) { page in
                        NavigationLink {
                            TimelinePreferencesPageView(page: page, model: model)
                        } label: {
                            pageRow(page, saved)
                        }
                    }
                } footer: {
                    Text("How GeoPulse turns your GPS points into stays, trips and data gaps. These settings are only for your account.")
                }
                if saved.flag(.boatEnabled) == true, let boat = model.boat, !boat.isReady {
                    Section("Boat Detection") { BoatSetupRow(status: boat, model: model) }
                }
                Section {
                    // The questions sit on their buttons: on iOS 26 a confirmation dialog points at the view it's on.
                    Button("Rebuild Timeline") { confirmingRebuild = true }
                        .disabled(readOnly || working || model.isRebuilding)
                        .confirmationDialog("Rebuild Your Timeline?", isPresented: $confirmingRebuild, titleVisibility: .visible) {
                            Button("Rebuild Timeline", role: .destructive) { run { try await model.regenerate() } }
                            Button("Cancel", role: .cancel) {}
                        } message: {
                            Text(
                                "Your timeline is deleted and built again from your GPS points with the current settings. Your own changes to it are kept. With a lot of data this takes several minutes."
                            )
                        }
                } footer: {
                    Text(
                        model.isRebuilding
                            ? "Your timeline is being rebuilt."
                            : "Builds your whole timeline again from your GPS points with these settings.")
                }
                Section {
                    Button("Reset to Defaults", role: .destructive) { confirmingReset = true }
                        .disabled(readOnly || working)
                        .confirmationDialog("Reset to Defaults?", isPresented: $confirmingReset, titleVisibility: .visible) {
                            Button("Reset", role: .destructive) { run { try await model.reset() } }
                            Button("Cancel", role: .cancel) {}
                        } message: {
                            Text("Every timeline setting goes back to the server's default, and your whole timeline is rebuilt.")
                        }
                } footer: {
                    if readOnly {
                        Text("This is the demo account: changes can't be saved.")
                    } else if let docs = URL(string: "https://geopulse.cc/docs/user-guide/core-features/timeline") {
                        Link("How timeline processing works", destination: docs).font(.footnote)
                    }
                }
            }
        }
        .listStyle(.insetGrouped)
        .refreshable { await model.load() }
    }

    private func pageRow(_ page: TimelinePreferencesPage, _ saved: TimelinePreferences) -> some View {
        switch page {
        case .stays:
            let merging = saved.flag(.isMergeEnabled) == true ? "merging on" : "merging off"
            return LibraryRow(
                "Stays", icon: "mappin.and.ellipse", tint: .orange,
                subtitle: "\(saved.display(.staypointRadiusMeters)) · \(saved.display(.staypointMinDurationMinutes)) · \(merging)")
        case .trips:
            return LibraryRow(
                "Trips", icon: "point.topleft.down.to.point.bottomright.curvepath.fill", tint: .blue,
                subtitle:
                    "\(saved.display(.tripDetectionAlgorithm)) · arrival after \(saved.display(.tripArrivalDetectionMinDurationSeconds))")
        case .movementTypes:
            return LibraryRow(
                "Movement Types", icon: "figure.walk", tint: .green,
                subtitle: saved.enabledMovementTypes.map(Formatting.movementLabel).joined(separator: ", "))
        case .dataGaps:
            let stays = saved.flag(.gapStayInferenceEnabled) == true
            let trips = saved.flag(.gapTripInferenceEnabled) == true
            let inferred =
                stays && trips ? "stays and trips inferred" : stays ? "stays inferred" : trips ? "trips inferred" : "nothing inferred"
            return LibraryRow(
                "Data Gaps", icon: "exclamationmark.circle.fill", tint: .gray,
                subtitle: "After \(saved.display(.dataGapThresholdSeconds)) · \(inferred)")
        }
    }

    @ViewBuilder
    private func searchResults(_ saved: TimelinePreferences) -> some View {
        let found = TimelinePreferencesSearch.settings(search)
        if found.isEmpty {
            ContentUnavailableView.search(text: search)
        } else {
            ForEach(found, id: \.self) { setting in
                NavigationLink {
                    TimelinePreferencesPageView(page: setting.page, model: model, focus: setting)
                } label: {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(setting.name)
                        Text("\(setting.page.title) · \(saved.display(setting))")
                            .font(.footnote).foregroundStyle(Color(.secondaryLabel))
                    }
                }
            }
        }
    }

    private func export() {
        do { exportURL = try model.exportFile() } catch { failure = error.localizedDescription }
    }

    private func run(_ action: @escaping () async throws -> Void) {
        working = true
        Task {
            defer { working = false }
            do {
                try await action()
            } catch {
                account.handle(error)
                failure = error.localizedDescription
            }
        }
    }
}
