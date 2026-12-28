import SwiftUI
import TrackerCore

struct SharedLinksView: View {
    @EnvironmentObject private var account: AccountModel
    @State private var list: SharedLinks?
    @State private var loading = false
    @State private var loadFailure: String?
    @State private var deleteFailure: String?
    @State private var deleting = false
    @State private var deletingLink: SharedLink?
    @State private var editor: Editor?
    @State private var needsRefresh = false

    private struct Editor: Identifiable {
        let type: SharedLinkType
        var link: SharedLink?
        var id: String { link?.id ?? type.rawValue }
    }

    var body: some View {
        List {
            // Needs nothing from this account: stays while the links load, fail to, or are at their limit.
            Section {
                NavigationLink(value: TimelineRoute.openSharedLink) {
                    LibraryRow("Open Shared Link", icon: "link.badge.plus", tint: .green, subtitle: "One that someone sent you")
                }
            }
            if let list {
                links(list)
            } else {
                Section {
                    LoadingState(failure: loadFailure, loaded: false, retry: load) { EmptyView() }
                        .frame(maxWidth: .infinity, minHeight: 160)
                }
                .listRowBackground(Color.clear)
            }
        }
        .listStyle(.insetGrouped)
        .refreshable { await load() }
        .disabled(deleting)
        .navigationTitle("Shared Links")
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Menu {
                    ForEach(SharedLinkType.allCases, id: \.self) { type in
                        Button(type.title, systemImage: type.icon) { editor = Editor(type: type) }
                            .disabled(!canCreate(type))
                    }
                } label: {
                    Label("New Shared Link", systemImage: "plus")
                }
                .disabled(!SharedLinkType.allCases.contains(where: canCreate))
            }
        }
        .task(id: account.identity) { await load() }
        .sheet(item: $editor, onDismiss: refreshAfterCreation) { editor in
            if let list, let server = account.client?.serverURL {
                SharedLinkEditor(type: editor.type, link: editor.link, list: list, server: server) { draft in
                    try await save(draft, editing: editor.link)
                }
            }
        }
        .alert(
            "Delete Shared Link?",
            isPresented: Binding(
                get: { deletingLink != nil }, set: { if !$0 { deletingLink = nil } }
            ), presenting: deletingLink
        ) { link in
            Button("Delete", role: .destructive) { Task { await delete(link) } }
            Button("Cancel", role: .cancel) {}
        } message: { link in
            Text("“\(link.name)” will stop working immediately.")
        }
        .saveFailure($deleteFailure, title: "Couldn't Delete Link")
    }

    @ViewBuilder
    private func links(_ list: SharedLinks) -> some View {
        if let loadFailure {
            Section {
                FieldProblem(text: loadFailure)
                Button("Try Again") { Task { await load() } }
            }
        }
        let now = Date.now
        let active = list.links.filter { $0.isActive(at: now) }
        let expired = list.links.filter { !$0.isActive(at: now) }
        if list.links.isEmpty {
            ContentUnavailableView(
                "No Shared Links", systemImage: "link",
                description: Text("Create a link to share your live location or a timeline range."))
        }
        if !active.isEmpty { linkSection("Active", links: active) }
        if !expired.isEmpty { linkSection("Expired", links: expired) }
        Section {
            ForEach(SharedLinkType.allCases, id: \.self) { type in
                LabeledContent(type.title, value: "\(list.activeCount(for: type, at: now)) of \(list.maxLinks)")
            }
        } header: {
            Text("Active Link Limits")
        }
    }

    private func linkSection(_ title: String, links: [SharedLink]) -> some View {
        Section(title) {
            ForEach(links) { link in
                Button {
                    editor = Editor(type: link.type, link: link)
                } label: {
                    LibraryRow(
                        link.name, icon: link.type.icon,
                        tint: link.type == .timeline ? .blue : .green, subtitle: link.type.title)
                }
                .swipeActions(allowsFullSwipe: false) {
                    Button("Delete", systemImage: "trash", role: .destructive) { deletingLink = link }
                }
                .accessibilityHint("View link details and settings")
            }
        }
        .disabled(loading)
    }

    private func canCreate(_ type: SharedLinkType) -> Bool {
        guard let list, !loading, !deleting, loadFailure == nil else { return false }
        return list.activeCount(for: type, at: .now) < list.maxLinks
    }

    private func load() async {
        guard !loading, !deleting, let identity = account.identity, let client = account.client else { return }
        loading = true
        defer { loading = false }
        do {
            let result = try await client.sharedLinks()
            guard identity == account.identity, !Task.isCancelled else { return }
            list = result
            loadFailure = nil
        } catch {
            guard identity == account.identity, !Task.isCancelled else { return }
            account.handle(error)
            loadFailure = error.localizedDescription
        }
    }

    private func save(_ draft: SharedLinkDraft, editing link: SharedLink?) async throws -> String? {
        guard let identity = account.identity, let client = account.client else { throw APIError.signedOut }
        if let link {
            let updated = try await client.updateSharedLink(id: link.id, draft)
            guard identity == account.identity else { throw CancellationError() }
            if let index = list?.links.firstIndex(where: { $0.id == updated.id }) {
                list?.links[index] = updated
            }
            return nil
        }
        let id = try await client.createSharedLink(draft)
        guard identity == account.identity else { throw CancellationError() }
        needsRefresh = true
        return id
    }

    private func refreshAfterCreation() {
        guard needsRefresh else { return }
        needsRefresh = false
        Task { await load() }
    }

    private func delete(_ link: SharedLink) async {
        guard !deleting, !loading, let identity = account.identity, let client = account.client else { return }
        deleting = true
        defer { deleting = false }
        do {
            try await client.deleteSharedLink(id: link.id)
            guard identity == account.identity else { return }
            list?.links.removeAll { $0.id == link.id }
        } catch {
            guard identity == account.identity else { return }
            account.handle(error)
            deleteFailure = error.localizedDescription
        }
    }
}

private struct SharedLinkEditor: View {
    @EnvironmentObject private var account: AccountModel
    @Environment(\.dismiss) private var dismiss
    @State private var draft: SharedLinkDraft
    @State private var saving = false
    @State private var saveError: String?
    @State private var createdId: String?
    @State private var preview: PublicSharedLink?
    @State private var copied = false
    @State private var albums: [ImmichAlbum]?
    @State private var albumFailure = false

    let link: SharedLink?
    let list: SharedLinks
    let server: URL
    let save: (SharedLinkDraft) async throws -> String?

    init(
        type: SharedLinkType, link: SharedLink?, list: SharedLinks, server: URL,
        save: @escaping (SharedLinkDraft) async throws -> String?
    ) {
        _draft = State(initialValue: SharedLinkDraft(type: type, editing: link, calendar: Formatting.calendar))
        self.link = link
        self.list = list
        self.server = server
        self.save = save
    }

    var body: some View {
        NavigationStack {
            Form {
                if let createdId {
                    Section {
                        Label(draft.name.trimmingCharacters(in: .whitespacesAndNewlines), systemImage: "checkmark.circle")
                    }
                    publicLinks(createdId)
                } else {
                    if let link {
                        if link.isActive(at: .now) { publicLinks(link.id) }
                        Section {
                            LabeledContent("Status", value: link.isActive(at: .now) ? "Active" : "Expired")
                            if let timelineStatus = link.timelineStatus {
                                LabeledContent("Timeline Status", value: timelineStatus.capitalized)
                            }
                            LabeledContent("Views", value: (link.viewCount ?? 0).formatted())
                        }
                    }
                    fields
                }
            }
            .environment(\.calendar, Formatting.calendar)
            .environment(\.timeZone, Formatting.calendar.timeZone)
            .environment(\.locale, Formatting.locale)
            .disabled(saving)
            .navigationTitle(createdId != nil ? "Link Created" : link == nil ? "New \(draft.type.title) Link" : "Edit Shared Link")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if createdId == nil {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("Cancel") { dismiss() }.disabled(saving)
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    if saving {
                        ProgressView().accessibilityLabel("Saving")
                    } else if createdId != nil {
                        Button("Done") { dismiss() }
                    } else {
                        Button(link == nil ? "Create" : "Save") { Task { await submit() } }
                    }
                }
            }
            .saveFailure($saveError, title: link == nil ? "Couldn't Create Link" : "Couldn't Save Link")
            .navigationDestination(item: $preview) { SharedLinkViewer(link: $0) }
        }
        .interactiveDismissDisabled(saving)
        .task(id: draft.showPhotos) {
            if draft.showPhotos && draft.type == .timeline { await loadAlbums() }
        }
    }

    private var fields: some View {
        Group {
            Section {
                TextField("Name", text: $draft.name)
                if draft.canDisableExpiration { Toggle("Expires", isOn: $draft.expires) }
                if draft.expires {
                    DatePicker("Expiration", selection: $draft.expiresAt)
                }
            } footer: {
                if link == nil { Text("Anyone with the link can view the data you choose to share unless you set a password.") }
            }

            if draft.type == .timeline {
                Section("Timeline") {
                    DatePicker("Start", selection: $draft.startDate)
                    DatePicker("End", selection: $draft.endDate)
                    Toggle("Show Current Location During Range", isOn: $draft.showCurrentLocation)
                    Toggle("Include Notes", isOn: $draft.showNotes)
                    Toggle("Include Immich Photos", isOn: $draft.showPhotos)
                    if draft.showPhotos { albumPicker }
                }
            } else {
                Section("Live Location") {
                    Toggle("Show Location History", isOn: $draft.showHistory)
                    if draft.showHistory {
                        LabeledContent("History Hours") {
                            TextField("Hours", text: $draft.historyHours)
                                .keyboardType(.numberPad)
                                .multilineTextAlignment(.trailing)
                        }
                    }
                }
            }

            Section {
                Toggle("Require Password", isOn: $draft.hasPassword)
                if draft.hasPassword {
                    SecureField("Password", text: $draft.password)
                }
            } footer: {
                if link?.hasPassword == true {
                    Text(
                        draft.hasPassword
                            ? "Enter the existing password or choose a new one to save." : "Saving will remove password protection.")
                }
            }
            Section {
                Picker("Map Type", selection: $draft.mapRenderMode) {
                    Text("Vector").tag("VECTOR")
                    Text("Raster").tag("RASTER")
                }
                urlField("Custom Tile URL", text: $draft.customMapTileUrl)
                urlField("Custom Vector Style URL", text: $draft.customMapStyleUrl)
            } header: {
                Text("Map")
            } footer: {
                Text("Custom URLs are visible to anyone who can open the link. Leave them blank to use the default map.")
            }
        }
    }

    private var albumPicker: some View {
        Group {
            Picker("Immich Album", selection: $draft.immichAlbumId) {
                Text("All Albums").tag(nil as String?)
                if let selected = draft.immichAlbumId, albums?.contains(where: { $0.id == selected }) != true {
                    Text("Previously Selected Album").tag(Optional(selected))
                }
                ForEach(albums ?? []) { album in
                    Text(album.albumName).tag(Optional(album.id))
                }
            }
            if albumFailure {
                Button("Retry Loading Albums") { Task { await loadAlbums() } }
            } else if albums == nil {
                ProgressView("Loading Albums")
            } else if albums?.isEmpty == true {
                Text("No albums found. Connect Immich in Settings to share photos.").font(.footnote)
            }
        }
    }

    private func urlField(_ title: String, text: Binding<String>) -> some View {
        TextField(title, text: text)
            .keyboardType(.URL)
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled()
    }

    private func publicLinks(_ id: String) -> some View {
        Section {
            ForEach(SharedLinkVariant.allCases, id: \.self) { variant in
                if let url = list.publicURL(id: id, type: draft.type, variant: variant, server: server) {
                    Menu(variant.title, systemImage: variant.icon) {
                        if let target = PublicSharedLink(url) {
                            Button("Open Link", systemImage: "arrow.up.right") { preview = target }
                        }
                        Button("Copy Link", systemImage: "doc.on.doc") {
                            UIPasteboard.general.url = url
                            copied = true
                            UIAccessibility.post(notification: .announcement, argument: "Link copied")
                        }
                        ShareLink(item: url)
                    }
                }
            }
        } header: {
            Text("Public Links")
        } footer: {
            if copied { Text("Link copied.") }
        }
    }

    private func loadAlbums() async {
        guard albums == nil, let identity = account.identity, let client = account.client else { return }
        albumFailure = false
        do {
            let result = try await client.immichAlbums()
            guard identity == account.identity, !Task.isCancelled else { return }
            albums = result.sorted { $0.albumName.localizedStandardCompare($1.albumName) == .orderedAscending }
        } catch {
            guard identity == account.identity, !Task.isCancelled else { return }
            account.handle(error)
            albumFailure = true
        }
    }

    private func submit() async {
        guard !saving else { return }
        if let problem = draft.problem() {
            saveError = problem
            return
        }
        let identity = account.identity
        saving = true
        defer { saving = false }
        do {
            if let id = try await save(draft) {
                createdId = id
                draft.password = ""
            } else {
                dismiss()
            }
        } catch {
            guard identity == account.identity else { return }
            account.handle(error)
            saveError = error.localizedDescription
        }
    }
}

private extension SharedLinkType {
    var title: String { self == .timeline ? "Timeline" : "Live Location" }
    var icon: String { self == .timeline ? "calendar" : "location.fill" }
}

private extension SharedLinkVariant {
    var title: String {
        switch self {
        case .full: "Share Link"
        case .map: "Map Only"
        case .timeline: "Timeline Only"
        }
    }

    var icon: String {
        switch self {
        case .full: "link"
        case .map: "map"
        case .timeline: "list.bullet"
        }
    }
}
