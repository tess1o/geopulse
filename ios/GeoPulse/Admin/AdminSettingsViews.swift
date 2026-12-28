import SwiftUI
import TrackerCore

/// The settings of one category (or all of them), and saving or resetting one.
@MainActor
final class AdminSettingsModel: ObservableObject {
    @Published private(set) var settings: [AdminSetting] = []
    @Published private(set) var loaded = false
    @Published var loadFailure: String?
    @Published var failure: String?
    @Published private(set) var busy: Set<String> = []
    /// The admin's custom geocoding providers, offered as primary or fallback provider.
    @Published private(set) var customGeocoders: [String] = []
    /// nil: every category (the search).
    let category: String?

    init(category: String?) { self.category = category }

    func load(_ account: AccountModel) async {
        guard let identity = account.identity, let client = account.client else { return }
        await account.loadProfileIfNeeded()
        do {
            let loaded: [AdminSetting]
            if let category {
                loaded = try await client.adminSettings(category: category)
            } else {
                let all = try await client.adminSettings()
                loaded = AdminSettingsSection.allCases.map(\.category).reduce(into: [String]()) { if !$0.contains($1) { $0.append($1) } }
                    .flatMap { all[$0] ?? [] }
            }
            if category == "geocoding" { customGeocoders = (try? await client.customGeocodingProviders()) ?? [] }
            guard identity == account.identity else { return }
            settings = loaded
            self.loaded = true
            loadFailure = nil
        } catch {
            guard identity == account.identity, !Task.isCancelled else { return }
            account.handle(error)
            loadFailure = error.localizedDescription
        }
    }

    /// Saves one value; true when the server took it.
    @discardableResult
    func save(_ setting: AdminSetting, value: String, account: AccountModel) async -> Bool {
        guard let client = account.client else { return false }
        if let problem = setting.problem(with: value) {
            failure = problem
            return false
        }
        busy.insert(setting.key)
        defer { busy.remove(setting.key) }
        do {
            try await client.updateAdminSettings([(setting.key, value)])
            await reload(setting, account: account)
            return true
        } catch {
            account.handle(error)
            failure = error.localizedDescription
            return false
        }
    }

    func reset(_ setting: AdminSetting, account: AccountModel) async {
        guard let client = account.client else { return }
        busy.insert(setting.key)
        defer { busy.remove(setting.key) }
        do {
            _ = try await client.resetAdminSetting(key: setting.key)
            await reload(setting, account: account)
        } catch {
            account.handle(error)
            failure = error.localizedDescription
        }
    }

    /// Fresh values of the setting's category (secrets come back masked, `isDefault` changes).
    private func reload(_ setting: AdminSetting, account: AccountModel) async {
        guard let client = account.client, let category = setting.category ?? category,
            let fresh = try? await client.adminSettings(category: category)
        else { return }
        for item in fresh {
            if let index = settings.firstIndex(where: { $0.key == item.key }) { settings[index] = item }
        }
    }
}

/// System Settings (AdminSettingsPage.vue): its sections in the web's groups, and a search over every setting.
struct AdminSettingsView: View {
    @EnvironmentObject private var account: AccountModel
    @StateObject private var model = AdminSettingsModel(category: nil)
    @State private var search = ""
    @State private var editing: AdminSetting?

    var body: some View {
        List {
            if account.adminReadOnly { AdminReadOnlyNote() }
            if search.trimmingCharacters(in: .whitespaces).isEmpty {
                let groups = AdminSettingsSection.allCases.reduce(into: [String]()) { if !$0.contains($1.group) { $0.append($1.group) } }
                ForEach(groups, id: \.self) { group in
                    Section(group) {
                        ForEach(AdminSettingsSection.allCases.filter { $0.group == group }) { section in
                            NavigationLink(value: TimelineRoute.admin(.settingsSection(section))) {
                                LibraryRow(
                                    section.title, icon: section.icon, tint: section.tint,
                                    subtitle: model.loaded ? changedText(section) : nil)
                            }
                        }
                    }
                }
            } else if !model.loaded {
                if let failure = model.loadFailure { FieldProblem(text: failure) } else { ProgressView() }
            } else {
                let matches = model.settings.filter(matches)
                if matches.isEmpty {
                    ContentUnavailableView.search(text: search)
                }
                ForEach(AdminSettingsSection.allCases) { section in
                    let found = matches.filter { setting in section.settings([setting]).count == 1 && setting.category == section.category }
                    if !found.isEmpty {
                        Section(section.title) {
                            ForEach(found) { setting in
                                AdminSettingRow(
                                    setting: setting, kind: setting.kind(), readOnly: account.adminReadOnly,
                                    busy: model.busy.contains(setting.key), model: model
                                ) { editing = setting }
                            }
                        }
                    }
                }
            }
        }
        .listStyle(.insetGrouped)
        .navigationTitle("System Settings")
        .searchable(text: $search, prompt: "Search system settings")
        .task(id: account.identity) { await model.load(account) }
        .onAppear { if model.loaded { Task { await model.load(account) } } }
        .sheet(item: $editing) { setting in AdminSettingEditor(setting: setting, model: model) }
        .saveFailure($model.failure, title: "Couldn't Save Setting")
    }

    private func matches(_ setting: AdminSetting) -> Bool {
        let text = search.trimmingCharacters(in: .whitespaces)
        return setting.title.localizedCaseInsensitiveContains(text) || setting.key.localizedCaseInsensitiveContains(text)
            || (setting.help ?? "").localizedCaseInsensitiveContains(text)
    }

    private func changedText(_ section: AdminSettingsSection) -> String? {
        let changed = section.settings(model.settings.filter { $0.category == section.category }).filter { !$0.isDefault }.count
        return changed == 0 ? nil : changed == 1 ? "1 changed" : "\(changed) changed"
    }
}

extension AdminSettingsSection {
    var icon: String {
        switch self {
        case .authentication: return "lock.fill"
        case .notifications: return "bell.fill"
        case .gps: return "location.fill"
        case .importing: return "square.and.arrow.down.fill"
        case .exporting: return "square.and.arrow.up.fill"
        case .geocoding: return "mappin.and.ellipse"
        case .weather: return "cloud.sun.fill"
        case .mapMatching: return "point.topleft.down.to.point.bottomright.curvepath.fill"
        case .panoramax: return "camera.fill"
        case .poi: return "building.columns.fill"
        case .ai: return "sparkles"
        case .system: return "gearshape.fill"
        }
    }

    var tint: Color {
        switch self {
        case .authentication: return .blue
        case .notifications: return .red
        case .gps: return .green
        case .importing, .exporting: return .indigo
        case .geocoding: return .orange
        case .weather: return .cyan
        case .mapMatching: return .teal
        case .panoramax: return .pink
        case .poi: return .brown
        case .ai: return .purple
        case .system: return .gray
        }
    }
}

/// One settings section: its settings grouped like the web's cards, and its tools (connection test, rebuilds, …).
struct AdminSettingsSectionView: View {
    let section: AdminSettingsSection
    @EnvironmentObject private var account: AccountModel
    @EnvironmentObject private var router: AppRouter
    @StateObject private var model: AdminSettingsModel
    @State private var editing: AdminSetting?

    init(section: AdminSettingsSection) {
        self.section = section
        _model = StateObject(wrappedValue: AdminSettingsModel(category: section.category))
    }

    var body: some View {
        LoadingState(failure: model.loadFailure, loaded: model.loaded, retry: { await model.load(account) }) {
            List {
                if account.adminReadOnly { AdminReadOnlyNote() }
                if section == .geocoding || section == .weather {
                    Section {
                        Text(
                            "Provider settings are checked together: enabling a provider needs its key, and the primary provider must be enabled."
                        )
                        .font(.footnote).foregroundStyle(.secondary)
                    }
                }
                let settings = section.settings(model.settings)
                ForEach(Array(section.groups(settings).enumerated()), id: \.offset) { _, group in
                    Section {
                        ForEach(group.settings) { setting in
                            AdminSettingRow(
                                setting: setting, kind: setting.kind(customGeocoders: model.customGeocoders),
                                readOnly: account.adminReadOnly || setting.readOnly,
                                busy: model.busy.contains(setting.key), model: model
                            ) { editing = setting }
                        }
                    } header: {
                        if let title = group.title { Text(title) }
                    }
                }
                if settings.isEmpty {
                    Text("This server has no settings in this section.").foregroundStyle(.secondary)
                }
                AdminSettingsTools(section: section)
                if let web = webPage {
                    Section {
                        Button {
                            router.openWeb(web.path)
                        } label: {
                            LibraryRow(web.title, icon: "globe", tint: .blue, web: true)
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
            .listStyle(.insetGrouped)
            .refreshable { await model.load(account) }
        }
        .navigationTitle(section.title)
        .task(id: account.identity) { await model.load(account) }
        .sheet(item: $editing) { setting in AdminSettingEditor(setting: setting, model: model) }
        .saveFailure($model.failure, title: "Couldn't Save Setting")
    }

    /// What only the web has for this section.
    private var webPage: (title: String, path: String)? {
        switch section {
        case .geocoding: return ("Custom Geocoding Providers", "/app/admin/settings?tab=geocoding")
        case .notifications: return ("Send a Test Notification", "/app/admin/settings?tab=notifications")
        default: return nil
        }
    }
}

/// A setting in a list: a switch or a menu changes it at once; text, numbers and secrets open the editor.
struct AdminSettingRow: View {
    let setting: AdminSetting
    let kind: AdminSetting.Kind
    let readOnly: Bool
    let busy: Bool
    @ObservedObject var model: AdminSettingsModel
    let edit: () -> Void
    @EnvironmentObject private var account: AccountModel

    var body: some View {
        Group {
            switch kind {
            case .toggle:
                Toggle(
                    isOn: Binding(
                        get: { setting.isOn },
                        set: { on in Task { await model.save(setting, value: on ? "true" : "false", account: account) } })
                ) {
                    label
                }
                .disabled(readOnly || busy)
            case .choice(let choices):
                let options =
                    choices.contains { $0.value == setting.text } || setting.text.isEmpty
                    ? choices : choices + [AdminSetting.Choice(setting.text, setting.text)]
                HStack {
                    label
                    Spacer(minLength: 8)
                    Picker(
                        setting.title,
                        selection: Binding(
                            get: { setting.text },
                            set: { value in Task { await model.save(setting, value: value, account: account) } })
                    ) {
                        ForEach(options, id: \.self) { Text($0.title).tag($0.value) }
                    }
                    .labelsHidden()
                    .pickerStyle(.menu)
                    .fixedSize()
                    .disabled(readOnly || busy)
                }
            case .integer, .text, .secret:
                Button(action: edit) {
                    HStack {
                        label
                        Spacer(minLength: 8)
                        if busy {
                            ProgressView()
                        } else {
                            Text(displayValue).foregroundStyle(.secondary).lineLimit(1).truncationMode(.middle)
                        }
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
        .contextMenu {
            if !setting.isDefault && !readOnly {
                Button("Reset to Default", systemImage: "arrow.uturn.backward") {
                    Task { await model.reset(setting, account: account) }
                }
            }
            CopyValueButton("Copy Key", value: setting.key)
        }
    }

    private var label: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 6) {
                Text(setting.title).foregroundStyle(Color(.label))
                if !setting.isDefault {
                    Circle().fill(Color.accentColor).frame(width: 6, height: 6).accessibilityLabel("Changed from the default")
                }
            }
            if let help = setting.help {
                Text(help).font(.caption).foregroundStyle(.secondary).lineLimit(3)
            }
        }
    }

    private var displayValue: String {
        switch kind {
        case .secret: return setting.hasStoredSecret ? "Set" : "Not Set"
        default: return setting.text.isEmpty ? "—" : setting.text
        }
    }
}

/// Changing a text, number or secret setting.
struct AdminSettingEditor: View {
    let setting: AdminSetting
    @ObservedObject var model: AdminSettingsModel
    @EnvironmentObject private var account: AccountModel
    @Environment(\.dismiss) private var dismiss
    @State private var value: String
    @State private var saving = false

    init(setting: AdminSetting, model: AdminSettingsModel) {
        self.setting = setting
        self.model = model
        _value = State(initialValue: setting.kind() == .secret ? "" : setting.text)
    }

    private var isSecret: Bool { setting.kind() == .secret }
    private var readOnly: Bool { account.adminReadOnly || setting.readOnly }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    if isSecret {
                        SecureField(setting.hasStoredSecret ? "Enter a new value to replace it" : "Value", text: $value)
                    } else {
                        TextField(setting.title, text: $value, axis: setting.kind() == .integer ? .horizontal : .vertical)
                            .keyboardType(setting.kind() == .integer ? .numbersAndPunctuation : .default)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                    }
                } header: {
                    Text(setting.title)
                } footer: {
                    VStack(alignment: .leading, spacing: 6) {
                        if let help = setting.help { Text(help) }
                        if !isSecret, let defaultValue = setting.defaultValue {
                            Text("Default: \(defaultValue.isEmpty || defaultValue == "\"\"" ? "empty" : defaultValue)")
                        }
                        Text(setting.key).font(.caption.monospaced())
                    }
                }
                if let problem = value.isEmpty && isSecret ? nil : setting.problem(with: value) {
                    Section { FieldProblem(text: problem) }
                }
                if !setting.isDefault && !readOnly {
                    Section {
                        Button("Reset to Default", role: .destructive) {
                            Task {
                                saving = true
                                await model.reset(setting, account: account)
                                saving = false
                                dismiss()
                            }
                        }
                    }
                }
            }
            .disabled(saving || readOnly)
            .navigationTitle(isSecret ? "Secret" : "Edit Setting")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    if saving {
                        ProgressView()
                    } else {
                        Button("Save") { Task { await submit() } }
                            .disabled(readOnly || unchanged || setting.problem(with: value) != nil)
                    }
                }
            }
        }
        .presentationDetents([.medium, .large])
    }

    private var unchanged: Bool { isSecret ? value.isEmpty : value == setting.text }

    private func submit() async {
        saving = true
        defer { saving = false }
        let text = setting.kind() == .integer ? value.trimmingCharacters(in: .whitespaces) : value
        if await model.save(setting, value: text, account: account) { dismiss() }
    }
}

/// A section's tools besides its settings: connection tests, map matching rebuilds, weather and cache actions.
private struct AdminSettingsTools: View {
    let section: AdminSettingsSection
    @EnvironmentObject private var account: AccountModel
    @State private var testing = false
    @State private var testResult: AdminTestResult?
    @State private var mapMatching: MapMatchingStatus?
    @State private var weather: AdminDashboard.WeatherStatus?
    @State private var unusedCache: Int64?
    @State private var working = false
    @State private var message: String?
    @State private var failure: String?
    @State private var confirmingRebuild: String?
    @State private var confirmingPurge = false

    var body: some View {
        Group {
            if let test = section.connectionTest {
                Section {
                    Button {
                        Task { await runTest(test) }
                    } label: {
                        HStack {
                            Label(test.title, systemImage: "bolt.horizontal")
                            Spacer()
                            if testing { ProgressView() }
                        }
                    }
                    .disabled(testing || account.adminReadOnly)
                    if let testResult {
                        Label(
                            testResult.success ? "Connection successful" : "Connection failed",
                            systemImage: testResult.success ? "checkmark.circle.fill" : "xmark.octagon.fill"
                        )
                        .foregroundStyle(testResult.success ? .green : .red)
                        ForEach(testResult.lines, id: \.self) { line in
                            Text(line).font(.footnote).foregroundStyle(.secondary).textSelection(.enabled)
                        }
                    }
                } footer: {
                    Text("Tests the saved settings.")
                }
            }
            if section == .mapMatching { mapMatchingSection }
            if section == .weather { weatherSection }
            if section == .geocoding { cacheSection }
        }
        .task(id: account.identity) { await loadExtras() }
        .alert("Done", isPresented: Binding(get: { message != nil }, set: { if !$0 { message = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(message ?? "")
        }
        .saveFailure($failure, title: "Couldn't Complete")
        .confirmationDialog(
            confirmingRebuild == "ALL" ? "Re-match All Trips?" : "Retry Unsuccessful Trips?",
            isPresented: Binding(get: { confirmingRebuild != nil }, set: { if !$0 { confirmingRebuild = nil } }),
            titleVisibility: .visible, presenting: confirmingRebuild
        ) { mode in
            Button(mode == "ALL" ? "Re-match All" : "Retry Unsuccessful", role: mode == "ALL" ? .destructive : nil) {
                Task { await rebuild(mode) }
            }
            Button("Cancel", role: .cancel) {}
        } message: { mode in
            Text(
                mode == "ALL"
                    ? "Every user's trips are queued to be snapped to roads again. This sends many requests to Valhalla."
                    : "Trips whose matching failed or was rejected are queued again.")
        }
        .confirmationDialog("Purge Unused Cache?", isPresented: $confirmingPurge, titleVisibility: .visible) {
            Button("Purge", role: .destructive) { Task { await purge() } }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("Cached addresses no user's timeline uses are deleted. They are looked up again when needed.")
        }
    }

    @ViewBuilder private var mapMatchingSection: some View {
        Section {
            if let status = mapMatching {
                LabeledContent(
                    "Worker", value: status.worker?.running == true ? (status.worker?.phase.map(adminEnumTitle) ?? "Running") : "Idle")
                if let error = status.worker?.lastError { FieldProblem(text: error) }
                LabeledContent(
                    "Queue",
                    value: "\((status.queue?.queued ?? 0).formatted()) queued, \((status.queue?.processing ?? 0).formatted()) processing")
                if let backfill = status.backfill, backfill.enabled == true {
                    LabeledContent("Historical Backfill", value: "\((backfill.remainingTrips ?? 0).formatted()) trips remaining")
                }
            }
            Button("Retry Unsuccessful Trips", systemImage: "arrow.clockwise") { confirmingRebuild = "UNSUCCESSFUL" }
                .disabled(working || account.adminReadOnly)
            Button("Re-match All Trips", systemImage: "arrow.triangle.2.circlepath") { confirmingRebuild = "ALL" }
                .disabled(working || account.adminReadOnly)
        } header: {
            Text("Matching Status")
        }
    }

    @ViewBuilder private var weatherSection: some View {
        Section {
            if let weather {
                LabeledContent(
                    "Status",
                    value: weather.processing?.running == true
                        ? "Processing"
                        : weather.providerHealth?.status.map(adminEnumTitle) ?? (weather.enabled == true ? "Unknown" : "Disabled"))
                LabeledContent("Pending Targets", value: (weather.targetsByStatus?["PENDING"] ?? 0).formatted())
                if let limit = weather.dailyRequestLimit, limit > 0 {
                    LabeledContent("Requests Today", value: "\((weather.requestsUsedToday ?? 0).formatted()) / \(limit.formatted())")
                }
                if let reason = weather.fetchBlockedReason { LabeledContent("Fetching", value: adminEnumTitle(reason)) }
            }
            Button("Process Weather Now", systemImage: "play.circle") { Task { await processWeather() } }
                .disabled(working || account.adminReadOnly || weather?.enabled == false)
        } header: {
            Text("Weather Processing")
        }
    }

    @ViewBuilder private var cacheSection: some View {
        Section {
            LabeledContent("Unused Cached Addresses", value: unusedCache.map { $0.formatted() } ?? "—")
            Button("Purge Unused Cache", systemImage: "trash", role: .destructive) { confirmingPurge = true }
                .disabled(working || account.adminReadOnly || (unusedCache ?? 0) == 0)
        } header: {
            Text("Geocoding Cache")
        }
    }

    private func loadExtras() async {
        guard let client = account.client else { return }
        switch section {
        case .mapMatching: mapMatching = try? await client.mapMatchingStatus()
        case .weather: weather = try? await client.weatherStatus()
        case .geocoding: unusedCache = try? await client.unusedGeocodingCacheCount()
        default: break
        }
    }

    private func runTest(_ test: AdminConnectionTest) async {
        guard let client = account.client else { return }
        testing = true
        defer { testing = false }
        do {
            testResult = try await client.testConnection(test)
        } catch {
            account.handle(error)
            failure = error.localizedDescription
        }
    }

    private func perform(_ action: (GeoPulseClient) async throws -> String) async {
        guard let client = account.client else { return }
        working = true
        defer { working = false }
        do {
            message = try await action(client)
            await loadExtras()
        } catch {
            account.handle(error)
            failure = error.localizedDescription
        }
    }

    private func rebuild(_ mode: String) async {
        await perform { client in
            let result = try await client.rebuildMapMatching(mode: mode)
            return "\((result.affectedTargets ?? 0).formatted()) trips of \((result.queuedUsers ?? 0).formatted()) users were queued."
        }
    }

    private func processWeather() async {
        await perform { client in
            try await client.processWeatherNow()
            return "Weather processing started."
        }
    }

    private func purge() async {
        await perform { client in
            let count = try await client.purgeUnusedGeocodingCache()
            return "\(count.formatted()) cached addresses were deleted."
        }
    }
}
