import SwiftUI
import TrackerCore

// The profile's Notifications section and its connected apps, like the web's NotificationsPreferencesTab.vue and
// ConnectedAppsTab.vue (AIAssistantTab, ImmichTab, MemosTab, McpTab). Stored keys never come back from the server: a
// key field stays empty and says a key is stored; leaving it empty keeps that key.

// MARK: - Notifications

struct NotificationSettingsView: View {
    @EnvironmentObject private var account: AccountModel
    @State private var original: NotificationSettings?
    @State private var form: NotificationSettings?
    @State private var loadFailure: String?
    @State private var saving = false
    @State private var failure: String?

    var body: some View {
        LoadingState(failure: loadFailure, loaded: form != nil, retry: load) {
            if let original, let form = Binding($form) {
                content(form, original: original)
            }
        }
        .navigationTitle("Notifications")
        .navigationBarTitleDisplayMode(.inline)
        .task { if form == nil { await load() } }
    }

    private func load() async {
        guard let client = account.client else { return }
        do {
            let settings = try await client.notificationSettings()
            original = settings
            form = settings
            loadFailure = nil
        } catch {
            account.handle(error)
            loadFailure = error.localizedDescription
        }
    }

    private func content(_ form: Binding<NotificationSettings>, original: NotificationSettings) -> some View {
        let value = form.wrappedValue
        return Form {
            Section {
                Toggle("Alert When GPS Stops", isOn: form.gpsHealthEnabled.animation())
                if value.gpsHealthEnabled {
                    Picker("After", selection: form.gpsSilenceMinutes) {
                        ForEach(NotificationSettings.silenceChoices(including: value.gpsSilenceMinutes), id: \.self) {
                            Text(NotificationSettings.silenceText($0)).tag($0)
                        }
                    }
                }
            } header: {
                Text("GPS Health")
            } footer: {
                Text("An alert when every active live GPS source has sent nothing for this long.")
            }
            if value.gpsHealthEnabled {
                ChannelSection(title: "GPS Health Delivery", channel: form.gpsHealth)
            }
            Section {
                Toggle("Rewind Is Ready", isOn: form.rewindEnabled.animation())
            } header: {
                Text("Monthly Rewind")
            } footer: {
                Text("A reminder on the first day of each month, when the month before is ready to explore.")
            }
            if value.rewindEnabled {
                ChannelSection(title: "Rewind Delivery", channel: form.rewind)
            }
            Section {
                Toggle("Release Highlights", isOn: form.whatsNewEnabled)
            } header: {
                Text("Product Updates")
            } footer: {
                Text("What's New, shown once in the web UI after GeoPulse is upgraded. It is never sent anywhere else.")
            }
        }
        .scrollDismissesKeyboard(.interactively)
        .settingsSaving(changed: value != original, saving: saving) { Task { await save() } }
        .saveFailure($failure)
    }

    private func save() async {
        guard let client = account.client, let form else { return }
        saving = true
        defer { saving = false }
        do {
            let saved = try await client.updateNotificationSettings(form)
            original = saved
            self.form = saved
        } catch {
            account.handle(error)
            failure = error.localizedDescription
        }
    }
}

/// Where one kind of alert goes: the GeoPulse inbox, and Apprise.
private struct ChannelSection: View {
    let title: String
    @Binding var channel: NotificationSettings.Channel

    var body: some View {
        Section {
            Toggle("Show in Inbox", isOn: $channel.inAppEnabled)
            Toggle("Send Through Apprise", isOn: $channel.appriseEnabled.animation())
            if channel.appriseEnabled {
                Picker("Address By", selection: $channel.routingMode.animation()) {
                    Text("URLs").tag("URLS")
                    Text("Config Key").tag("KEY_TAG")
                }
                .pickerStyle(.segmented)
                if channel.routingMode == "KEY_TAG" {
                    TextField("Configuration Key", text: $channel.appriseConfigKey)
                        .textInputAutocapitalization(.never).autocorrectionDisabled()
                    TextField("Tag (Optional)", text: $channel.appriseTag)
                        .textInputAutocapitalization(.never).autocorrectionDisabled()
                } else {
                    TextField(
                        "Destination URLs", text: $channel.destination, prompt: Text(verbatim: "tgram://TOKEN/CHAT_ID"), axis: .vertical
                    )
                    .textInputAutocapitalization(.never).autocorrectionDisabled()
                    .keyboardType(.URL)
                    .lineLimit(1...4)
                }
            }
        } header: {
            Text(title)
        } footer: {
            if channel.appriseEnabled {
                Text(
                    channel.routingMode == "KEY_TAG"
                        ? "The name of an Apprise configuration stored on the server, and a tag to pick its destinations."
                        : "One or more Apprise destination URLs, separated by spaces or commas.")
            }
        }
    }
}

// MARK: - Connection test

/// "Test Connection" and what it said.
private struct ConnectionTestRow: View {
    let enabled: Bool
    let test: () async throws -> ConnectionTestResult
    @State private var testing = false
    @State private var result: ConnectionTestResult?
    @State private var failure: String?

    var body: some View {
        Button {
            Task { await run() }
        } label: {
            HStack {
                Text("Test Connection")
                Spacer()
                if testing { ProgressView() }
            }
        }
        .disabled(!enabled || testing)
        if let result {
            Label {
                VStack(alignment: .leading, spacing: 2) {
                    Text(result.message)
                    if let detail = result.detail { Text(detail).font(.footnote).foregroundStyle(Color(.secondaryLabel)) }
                }
            } icon: {
                Image(systemName: result.succeeded ? "checkmark.circle.fill" : "xmark.octagon.fill")
                    .foregroundStyle(result.succeeded ? .green : .red)
            }
        } else if let failure {
            Label(failure, systemImage: "xmark.octagon.fill").foregroundStyle(.red)
        }
    }

    private func run() async {
        testing = true
        defer { testing = false }
        result = nil
        failure = nil
        do { result = try await test() } catch { failure = error.localizedDescription }
    }
}

/// A key field that keeps the stored key while empty.
private struct KeyField: View {
    let title: String
    let stored: Bool
    @Binding var key: String

    var body: some View {
        SecureField(title, text: $key, prompt: Text(stored ? "Stored — enter a new key to replace" : "API Key"))
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled()
            .textContentType(.password)
    }
}

// MARK: - Immich

struct ImmichSettingsView: View {
    @EnvironmentObject private var account: AccountModel
    @State private var original: ImmichForm?
    @State private var form: ImmichForm?
    @State private var loadFailure: String?
    @State private var saving = false
    @State private var failure: String?
    @State private var showProblems = false

    var body: some View {
        LoadingState(failure: loadFailure, loaded: form != nil, retry: load) {
            if let original, let form = Binding($form) {
                content(form, original: original)
            }
        }
        .navigationTitle("Immich")
        .navigationBarTitleDisplayMode(.inline)
        .task { if form == nil { await load() } }
    }

    private func load() async {
        guard let client = account.client else { return }
        do {
            let loaded = ImmichForm(try await client.immichSettings())
            original = loaded
            form = loaded
            loadFailure = nil
        } catch {
            account.handle(error)
            loadFailure = error.localizedDescription
        }
    }

    private func content(_ form: Binding<ImmichForm>, original: ImmichForm) -> some View {
        let value = form.wrappedValue
        let problems = value.problems
        return Form {
            Section {
                Toggle("Immich Photos", isOn: form.enabled)
            } footer: {
                Text("Photos from your Immich server on the Timeline, the place pages, trips and Rewind.")
            }
            Section {
                URLField(title: "Server URL", prompt: "https://photos.example.com", text: form.serverUrl)
                KeyField(title: "API Key", stored: value.keyStored, key: form.apiKey)
                ConnectionTestRow(enabled: value.canTest) {
                    guard let client = account.client else { throw APIError.signedOut }
                    return try await client.testImmich(form.wrappedValue)
                }
            } header: {
                Text("Connection")
            } footer: {
                if showProblems || value.enabled, let problem = problems[.serverUrl] ?? problems[.apiKey] {
                    FieldProblem(text: problem)
                } else {
                    Text("The full address of your Immich server, and an API key from its account settings.")
                }
            }
        }
        .scrollDismissesKeyboard(.interactively)
        .settingsSaving(changed: value != original, valid: problems.isEmpty, saving: saving) { Task { await save() } }
        .saveFailure($failure)
    }

    private func save() async {
        guard let client = account.client, let form else { return }
        guard form.problems.isEmpty else {
            showProblems = true
            return
        }
        saving = true
        defer { saving = false }
        do {
            try await client.updateImmich(form)
            await load()
            await TimelineModel.shared.load(force: true)
        } catch {
            account.handle(error)
            failure = error.localizedDescription
        }
    }
}

// MARK: - Memos

struct MemosSettingsView: View {
    @EnvironmentObject private var account: AccountModel
    @State private var original: MemosForm?
    @State private var form: MemosForm?
    @State private var loadFailure: String?
    @State private var saving = false
    @State private var failure: String?

    var body: some View {
        LoadingState(failure: loadFailure, loaded: form != nil, retry: load) {
            if let original, let form = Binding($form) {
                content(form, original: original)
            }
        }
        .navigationTitle("Memos")
        .navigationBarTitleDisplayMode(.inline)
        .task { if form == nil { await load() } }
    }

    private func load() async {
        guard let client = account.client else { return }
        do {
            let loaded = MemosForm(try await client.memosConfig())
            original = loaded
            form = loaded
            loadFailure = nil
        } catch {
            account.handle(error)
            loadFailure = error.localizedDescription
        }
    }

    private func content(_ form: Binding<MemosForm>, original: MemosForm) -> some View {
        let value = form.wrappedValue
        let problems = value.problems
        return Form {
            Section {
                Toggle("Memos Notes", isOn: form.enabled)
            } footer: {
                Text("Timestamped notes from your Memos server on the Timeline, next to GeoPulse's own notes.")
            }
            Section {
                URLField(title: "Server URL", prompt: "https://memos.example.com", text: form.serverUrl)
                KeyField(title: "API Key", stored: value.keyStored, key: form.apiKey)
                ConnectionTestRow(enabled: value.canTest) {
                    guard let client = account.client else { throw APIError.signedOut }
                    return try await client.testMemos(form.wrappedValue)
                }
            } header: {
                Text("Connection")
            } footer: {
                if let problem = problems[.serverUrl] ?? problems[.apiKey] {
                    FieldProblem(text: problem)
                } else {
                    Text("The full address of your Memos server, and an access token from its settings.")
                }
            }
            Section {
                Picker("Save New Notes To", selection: form.defaultSaveDestination) {
                    ForEach(MemosForm.destinations) { Text($0.label).tag($0.value) }
                }
                Picker("Memos Visibility", selection: form.defaultVisibility) {
                    ForEach(MemosForm.visibilities) { Text($0.label).tag($0.value) }
                }
            } header: {
                Text("New Notes")
            } footer: {
                Text("Where a note you add on the Timeline is saved by default, and who can see it in Memos.")
            }
            Section {
                Toggle("Search Cache", isOn: form.searchCacheEnabled)
                NavigationLink {
                    TagListEditor(
                        title: "Include Tags", tags: form.includeTags,
                        footer: "Only notes with at least one of these tags appear. None: all notes.")
                } label: {
                    LabeledContent("Include Tags", value: tagSummary(value.includeTags, none: "All Notes"))
                }
                NavigationLink {
                    TagListEditor(title: "Exclude Tags", tags: form.excludeTags, footer: "Notes with any of these tags are hidden.")
                } label: {
                    LabeledContent("Exclude Tags", value: tagSummary(value.excludeTags, none: "None"))
                }
            } header: {
                Text("Filtering")
            } footer: {
                Text("The cache reuses recent searches so notes load faster.")
            }
        }
        .scrollDismissesKeyboard(.interactively)
        .settingsSaving(changed: value != original, valid: problems.isEmpty, saving: saving) { Task { await save() } }
        .saveFailure($failure)
    }

    private func tagSummary(_ tags: [String], none: String) -> String {
        tags.isEmpty ? none : tags.map { "#\($0)" }.joined(separator: " ")
    }

    private func save() async {
        guard let client = account.client, let form else { return }
        saving = true
        defer { saving = false }
        do {
            try await client.updateMemos(form)
            await load()
            await TimelineModel.shared.load(force: true)
        } catch {
            account.handle(error)
            failure = error.localizedDescription
        }
    }
}

/// A list of tags: add one by typing, remove by swiping.
private struct TagListEditor: View {
    let title: String
    @Binding var tags: [String]
    let footer: String
    @State private var newTag = ""
    @FocusState private var focused: Bool

    var body: some View {
        List {
            Section {
                ForEach(tags, id: \.self) { tag in Text("#\(tag)") }
                    .onDelete { tags.remove(atOffsets: $0) }
                HStack {
                    TextField("Add a Tag", text: $newTag)
                        .textInputAutocapitalization(.never).autocorrectionDisabled()
                        .focused($focused)
                        .submitLabel(.done)
                        .onSubmit(add)
                    Button("Add", action: add).disabled(MemosForm.tags([newTag]).isEmpty)
                }
            } footer: {
                Text(footer)
            }
        }
        .listStyle(.insetGrouped)
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar { if !tags.isEmpty { EditButton() } }
    }

    private func add() {
        tags = MemosForm.tags(tags + [newTag])
        newTag = ""
        focused = true
    }
}

// MARK: - AI Assistant

struct AISettingsView: View {
    @EnvironmentObject private var account: AccountModel
    @State private var original: AIForm?
    @State private var form: AIForm?
    @State private var models: [String] = []
    @State private var testing = false
    @State private var testResult: Result<Int, Error>?
    @State private var loadFailure: String?
    @State private var saving = false
    @State private var failure: String?

    var body: some View {
        LoadingState(failure: loadFailure, loaded: form != nil, retry: load) {
            if let original, let form = Binding($form) {
                content(form, original: original)
            }
        }
        .navigationTitle("AI Assistant")
        .navigationBarTitleDisplayMode(.inline)
        .task { if form == nil { await load() } }
    }

    private func load() async {
        guard let client = account.client else { return }
        do {
            let settings = try await client.aiSettings()
            let message = (settings.customSystemMessage ?? "").isEmpty ? try? await client.defaultAISystemMessage() : nil
            let loaded = AIForm(settings, defaultSystemMessage: message)
            original = loaded
            form = loaded
            loadFailure = nil
        } catch {
            account.handle(error)
            loadFailure = error.localizedDescription
        }
    }

    private func content(_ form: Binding<AIForm>, original: AIForm) -> some View {
        let value = form.wrappedValue
        return Form {
            Section {
                Toggle("AI Assistant", isOn: form.enabled)
            } footer: {
                if value.modelMissing {
                    FieldProblem(text: "Choose a model to turn the assistant on. Test Connection lists the models your provider offers.")
                } else {
                    Text("AI chat about your timeline in the web UI, with an OpenAI or OpenAI-compatible service such as Ollama.")
                }
            }
            Section {
                URLField(title: "API Base URL", prompt: AIForm.defaultURL, text: form.apiUrl)
                Toggle("API Key Required", isOn: form.apiKeyRequired.animation())
                if value.apiKeyRequired {
                    KeyField(title: "API Key", stored: value.keyStored, key: form.apiKey)
                }
                HStack {
                    TextField("Model", text: form.model, prompt: Text("Model name"))
                        .textInputAutocapitalization(.never).autocorrectionDisabled()
                    if !models.isEmpty {
                        Menu {
                            ForEach(models, id: \.self) { model in
                                Button(model) { form.wrappedValue.model = model }
                            }
                        } label: {
                            Image(systemName: "chevron.up.chevron.down")
                        }
                        .accessibilityLabel("Choose a Model")
                    }
                }
                Picker("Reasoning Effort", selection: form.reasoningEffort) {
                    Text("Provider Default").tag("")
                    ForEach(AIForm.reasoningEfforts, id: \.self) { Text($0.capitalized).tag($0) }
                    if !value.reasoningEffort.isEmpty && !AIForm.reasoningEfforts.contains(value.reasoningEffort) {
                        Text(value.reasoningEffort).tag(value.reasoningEffort)
                    }
                }
                Button {
                    Task { await test() }
                } label: {
                    HStack {
                        Text("Test Connection")
                        Spacer()
                        if testing { ProgressView() }
                    }
                }
                .disabled(testing || value.apiUrl.trimmingCharacters(in: .whitespaces).isEmpty)
                switch testResult {
                case let .success(count):
                    Label(
                        count == 0
                            ? "Connected, but the provider lists no models."
                            : "Connected: \(count) models. Pick one from the menu by Model.",
                        systemImage: "checkmark.circle.fill"
                    )
                    .foregroundStyle(.green)
                case let .failure(error):
                    Label("Connection failed: \(error.localizedDescription)", systemImage: "xmark.octagon.fill")
                        .foregroundStyle(.red)
                case nil:
                    EmptyView()
                }
            } header: {
                Text("Provider")
            } footer: {
                Text(
                    "Turn the key off only for a server that takes requests without one. OpenAI reasoning models such as gpt-6-luna need the reasoning effort “none” to look up your data."
                )
            }
            Section {
                TextEditor(text: form.systemMessage)
                    .font(.footnote.monospaced())
                    .frame(minHeight: 220)
            } header: {
                Text("System Message")
            } footer: {
                Text("The instruction sent with every conversation. Clear it to use the server's default again.")
            }
        }
        .scrollDismissesKeyboard(.interactively)
        .onChange(of: value.apiUrl) { _, _ in
            models = []
            testResult = nil
        }
        .settingsSaving(changed: value.differs(from: original), valid: !value.modelMissing, saving: saving) { Task { await save() } }
        .saveFailure($failure)
    }

    private func test() async {
        guard let client = account.client, let form else { return }
        testing = true
        defer { testing = false }
        do {
            models = try await client.testAI(form).sorted()
            testResult = .success(models.count)
        } catch {
            models = []
            testResult = .failure(error)
        }
    }

    private func save() async {
        guard let client = account.client, let form else { return }
        saving = true
        defer { saving = false }
        do {
            try await client.updateAI(form)
            await load()
        } catch {
            account.handle(error)
            failure = error.localizedDescription
        }
    }
}

// MARK: - MCP

struct MCPSettingsView: View {
    @EnvironmentObject private var account: AccountModel
    @State private var client = MCPSetup.Client.claudeDesktop
    @State private var token: String?
    @State private var creating = false
    @State private var failure: String?
    @State private var copied: String?

    private var serverURL: String { AppConfig.serverURL.flatMap(MCPSetup.serverURL(for:))?.absoluteString ?? "" }

    var body: some View {
        Form {
            Section {
                copyRow(title: "Server URL", value: serverURL)
            } header: {
                Text("Connection")
            } footer: {
                Text(
                    "GeoPulse runs an MCP server, so AI clients can answer questions about your location history. It is always on, and its tools only read."
                )
            }
            Section {
                if let token {
                    copyRow(title: "API Token", value: token)
                } else {
                    Button {
                        Task { await createToken() }
                    } label: {
                        HStack {
                            Text("Create Read-Only Token for \(client.title)")
                            Spacer()
                            if creating { ProgressView() }
                        }
                    }
                    .disabled(creating || account.profile?.demoMode == true)
                }
                NavigationLink("Manage Tokens") { APITokensView() }
            } header: {
                Text("API Token")
            } footer: {
                Text(
                    token == nil
                        ? "Clients sign in with a read-only API token. Create one per client, so you can revoke them one at a time."
                        : "Copy this token now. GeoPulse won't show it again; it is also filled into the setup below.")
            }
            Section {
                Picker("Client", selection: $client) {
                    ForEach(MCPSetup.Client.allCases) { Text($0.title).tag($0) }
                }
                let snippet = MCPSetup.snippet(client, serverURL: serverURL, token: token)
                Text(snippet)
                    .font(.caption.monospaced())
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Button(copied == "snippet" ? "Copied" : "Copy", systemImage: copied == "snippet" ? "checkmark" : "doc.on.doc") {
                    UIPasteboard.general.string = snippet
                    copied = "snippet"
                }
            } header: {
                Text("Client Setup")
            } footer: {
                Text(
                    client.hint
                        + (token == nil ? " Replace \(MCPSetup.tokenPlaceholder) with your token, or create one above to fill it in." : ""))
            }
            Section {
                ForEach(MCPSetup.toolAreas, id: \.title) { area in
                    Label {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(area.title)
                            Text("“\(area.example)”").font(.footnote).foregroundStyle(Color(.secondaryLabel))
                        }
                    } icon: {
                        Image(systemName: area.symbol).foregroundStyle(Color.accentColor)
                    }
                }
                Link(destination: MCPSetup.docsURL) {
                    HStack {
                        Text("MCP Documentation")
                        Spacer()
                        Image(systemName: "arrow.up.forward.square").foregroundStyle(Color(.tertiaryLabel))
                    }
                }
            } header: {
                Text("What Your AI Client Can Read")
            } footer: {
                Text(
                    "Photo search needs Immich, weather needs weather on the server, and friends' data follows what they share with you. The tools can't change anything."
                )
            }
        }
        .navigationTitle("MCP")
        .navigationBarTitleDisplayMode(.inline)
        .saveFailure($failure, title: "Couldn't Create the Token")
    }

    private func copyRow(title: String, value: String) -> some View {
        HStack {
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.footnote).foregroundStyle(Color(.secondaryLabel))
                Text(value).font(.callout.monospaced()).textSelection(.enabled).lineLimit(2)
            }
            Spacer()
            Button(copied == title ? "Copied" : "Copy", systemImage: copied == title ? "checkmark" : "doc.on.doc") {
                UIPasteboard.general.string = value
                copied = title
            }
            .labelStyle(.iconOnly)
            .buttonStyle(.borderless)
        }
    }

    private func createToken() async {
        guard let api = account.client else { return }
        creating = true
        defer { creating = false }
        var draft = TokenDraft()
        draft.name = MCPSetup.tokenName(client)
        draft.access = .readOnly
        do {
            token = try await api.createAPIToken(draft).token
        } catch {
            account.handle(error)
            failure = error.localizedDescription
        }
    }
}
