import SwiftUI
import TrackerCore

// MARK: - Invitations

/// User Invitations (AdminInvitationsPage.vue): one-time registration links, filtered by status. Create one with an
/// expiration date and share it; revoke a pending one.
struct AdminInvitationsView: View {
    @EnvironmentObject private var account: AccountModel
    @State private var invitations: [AdminInvitation] = []
    @State private var loaded = false
    @State private var page = 0
    @State private var hasMore = false
    @State private var status: InvitationStatus?
    @State private var baseURL: String?
    @State private var loading = false
    @State private var loadFailure: String?
    @State private var actionFailure: String?
    @State private var creating = false
    @State private var created: CreatedInvitation?
    @State private var revoking: AdminInvitation?

    var body: some View {
        LoadingState(failure: loadFailure, loaded: loaded, retry: { await load(reset: true) }) {
            List {
                if account.adminReadOnly { AdminReadOnlyNote() }
                Section {
                    Picker("Status", selection: $status) {
                        Text("All Statuses").tag(InvitationStatus?.none)
                        ForEach(InvitationStatus.allCases, id: \.self) { status in
                            Text(status.title).tag(InvitationStatus?.some(status))
                        }
                    }
                }
                Section {
                    if invitations.isEmpty { Text("No invitations found.").foregroundStyle(.secondary) }
                    ForEach(invitations) { invitation in
                        row(invitation)
                            .onAppear { if invitation.id == invitations.last?.id, hasMore { Task { await load(reset: false) } } }
                    }
                }
            }
            .listStyle(.insetGrouped)
            .refreshable { await load(reset: true) }
        }
        .navigationTitle("Invitations")
        .task(id: status) { await load(reset: true) }
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("Create Invitation", systemImage: "plus") { creating = true }
                    .disabled(account.adminReadOnly || !loaded)
            }
        }
        .sheet(isPresented: $creating) {
            CreateInvitationSheet { expiresAt in
                guard let client = account.client else { throw APIError.signedOut }
                let invitation = try await client.createInvitation(expiresAt: expiresAt)
                created = invitation
                await load(reset: true)
            }
        }
        .sheet(item: Binding(get: { created.map(IdentifiedInvitation.init) }, set: { if $0 == nil { created = nil } })) { item in
            InvitationLinkSheet(invitation: item.invitation, link: link(token: item.invitation.token, base: item.invitation.baseUrl))
        }
        .alert(
            "Revoke Invitation?", isPresented: Binding(get: { revoking != nil }, set: { if !$0 { revoking = nil } }),
            presenting: revoking
        ) { invitation in
            Button("Revoke", role: .destructive) { Task { await revoke(invitation) } }
            Button("Cancel", role: .cancel) {}
        } message: { _ in
            Text("The invitation link will no longer be usable.")
        }
        .saveFailure($actionFailure, title: "Couldn't Change Invitation")
    }

    private struct IdentifiedInvitation: Identifiable {
        let invitation: CreatedInvitation
        var id: String { invitation.id }
    }

    private func link(token: String, base: String?) -> URL? {
        guard let server = account.client?.serverURL else { return nil }
        return AdminInvitation.link(token: token, baseURL: base ?? baseURL, server: server)
    }

    private func row(_ invitation: AdminInvitation) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text(invitation.token.prefix(12) + "…").font(.body.monospaced()).lineLimit(1)
                Spacer()
                AdminBadge(text: adminEnumTitle(invitation.status), severity: severity(invitation.status))
            }
            Text(detail(invitation)).font(.footnote).foregroundStyle(.secondary)
        }
        .contextMenu {
            if invitation.isPending, let url = link(token: invitation.token, base: nil) {
                CopyValueButton("Copy Link", value: url.absoluteString)
                ShareLink(item: url)
            }
        }
        .swipeActions(allowsFullSwipe: false) {
            if invitation.isPending && !account.adminReadOnly {
                Button("Revoke", systemImage: "xmark.circle", role: .destructive) { revoking = invitation }
            }
            if invitation.isPending, let url = link(token: invitation.token, base: nil) {
                Button("Copy Link", systemImage: "doc.on.doc") { UIPasteboard.general.string = url.absoluteString }
                    .tint(.blue)
            }
        }
    }

    private func detail(_ invitation: AdminInvitation) -> String {
        var parts: [String] = []
        if let creator = invitation.createdBy?.email { parts.append("By \(creator)") }
        parts.append("Created \(AdminFormat.day(invitation.createdAt))")
        switch invitation.status {
        case "USED":
            parts.append("Used by \(invitation.usedBy?.email ?? "a deleted user")")
        case "REVOKED":
            parts.append("Revoked \(AdminFormat.day(invitation.revokedAt))")
        default:
            parts.append("Expires \(AdminFormat.dateTime(invitation.expiresAt))")
        }
        return parts.joined(separator: " · ")
    }

    private func severity(_ status: String) -> AdminSeverity {
        switch status {
        case "PENDING": return .info
        case "USED": return .ok
        case "EXPIRED": return .neutral
        default: return .problem
        }
    }

    private func load(reset: Bool) async {
        guard !loading || reset, let identity = account.identity, let client = account.client else { return }
        await account.loadProfileIfNeeded()
        loading = true
        defer { loading = false }
        do {
            if baseURL == nil { baseURL = try? await client.invitationBaseURL() }
            let result = try await client.invitations(status: status, page: reset ? 0 : page + 1)
            guard identity == account.identity, !Task.isCancelled else { return }
            invitations = reset ? result.items : invitations + result.items
            page = result.page
            hasMore = result.hasMore
            loaded = true
            loadFailure = nil
        } catch {
            guard identity == account.identity, !Task.isCancelled else { return }
            account.handle(error)
            loadFailure = error.localizedDescription
        }
    }

    private func revoke(_ invitation: AdminInvitation) async {
        guard let client = account.client else { return }
        do {
            try await client.revokeInvitation(id: invitation.id)
            await load(reset: true)
        } catch {
            account.handle(error)
            actionFailure = error.localizedDescription
        }
    }
}

private struct CreateInvitationSheet: View {
    let create: (Date?) async throws -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var expires = true
    @State private var expiresAt = Calendar.current.date(byAdding: .day, value: 7, to: .now) ?? .now
    @State private var saving = false
    @State private var failure: String?

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Toggle("Choose Expiration", isOn: $expires)
                    if expires {
                        DatePicker("Expires", selection: $expiresAt, in: Date.now..., displayedComponents: [.date, .hourAndMinute])
                    }
                } footer: {
                    Text(
                        expires
                            ? "The link can be used once, until this date."
                            : "The link can be used once, until the server's default expiration.")
                }
                if let failure { Section { FieldProblem(text: failure) } }
            }
            .environment(\.locale, Formatting.locale)
            .environment(\.timeZone, Formatting.calendar.timeZone)
            .disabled(saving)
            .navigationTitle("Create Invitation")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    if saving { ProgressView() } else { Button("Create") { Task { await save() } } }
                }
            }
        }
        .presentationDetents([.medium])
    }

    private func save() async {
        saving = true
        defer { saving = false }
        do {
            try await create(expires ? expiresAt : nil)
            dismiss()
        } catch {
            failure = error.localizedDescription
        }
    }
}

private struct InvitationLinkSheet: View {
    let invitation: CreatedInvitation
    let link: URL?
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    if let link {
                        Text(link.absoluteString).font(.callout.monospaced()).textSelection(.enabled)
                        CopyValueButton("Copy Link", value: link.absoluteString)
                        ShareLink(item: link) { Label("Share Link", systemImage: "square.and.arrow.up") }
                    }
                } header: {
                    Text("Share this link with the user you want to invite")
                } footer: {
                    Text(
                        "This link can only be used once"
                            + (invitation.expiresAt.map { " and expires \(AdminFormat.dateTime($0))." } ?? "."))
                }
            }
            .navigationTitle("Invitation Created")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
        }
        .presentationDetents([.medium])
    }
}

// MARK: - OIDC providers

/// OIDC Providers (AdminOidcProvidersPage.vue): the single sign-on providers from the database and the environment.
/// Add or edit one, turn it on or off, test its discovery, and delete it (one also in the environment reverts to that).
struct AdminOidcProvidersView: View {
    @EnvironmentObject private var account: AccountModel
    @State private var providers: [AdminOidcProvider]?
    @State private var loadFailure: String?
    @State private var actionFailure: String?
    @State private var editing: Editor?
    @State private var deleting: AdminOidcProvider?
    @State private var testing: String?
    @State private var testResult: (name: String, result: OidcProviderTest)?

    private struct Editor: Identifiable {
        var provider: AdminOidcProvider?
        var id: String { provider?.name ?? "new" }
    }

    var body: some View {
        LoadingState(failure: loadFailure, loaded: providers != nil, retry: load) {
            List {
                if account.adminReadOnly { AdminReadOnlyNote() }
                Section {
                    if providers?.isEmpty == true { Text("No OIDC providers configured.").foregroundStyle(.secondary) }
                    ForEach(providers ?? []) { provider in
                        Button {
                            editing = Editor(provider: provider)
                        } label: {
                            row(provider)
                        }
                        .buttonStyle(.plain)
                        .disabled(account.adminReadOnly)
                        .swipeActions(allowsFullSwipe: false) { swipeActions(provider) }
                        .contextMenu { menu(provider) }
                    }
                } footer: {
                    Text(
                        "Environment providers come from the server's environment variables. Editing one saves a database copy that takes precedence."
                    )
                }
            }
            .listStyle(.insetGrouped)
            .refreshable { await load() }
        }
        .navigationTitle("OIDC Providers")
        .task(id: account.identity) { await load() }
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("Add Provider", systemImage: "plus") { editing = Editor() }
                    .disabled(account.adminReadOnly || providers == nil)
            }
        }
        .sheet(item: $editing) { editor in
            OidcProviderEditor(provider: editor.provider) { draft in
                guard let client = account.client else { throw APIError.signedOut }
                if let provider = editor.provider {
                    _ = try await client.updateOidcProvider(name: provider.name, draft)
                } else {
                    _ = try await client.createOidcProvider(draft)
                }
                await load()
            }
        }
        .alert(
            deleting?.revertsToEnvironment == true ? "Revert to Environment?" : "Delete Provider?",
            isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }), presenting: deleting
        ) { provider in
            Button(provider.revertsToEnvironment ? "Revert" : "Delete", role: .destructive) { Task { await delete(provider) } }
            Button("Cancel", role: .cancel) {}
        } message: { provider in
            Text(
                provider.revertsToEnvironment
                    ? "The custom configuration of \(provider.displayName ?? provider.name) is removed and the environment's applies again."
                    : "\(provider.displayName ?? provider.name) is a custom provider. Deletion is permanent.")
        }
        .alert(
            testResult?.result.success == true ? "Connection Successful" : "Connection Failed",
            isPresented: Binding(get: { testResult != nil }, set: { if !$0 { testResult = nil } }), presenting: testResult
        ) { _ in
            Button("OK", role: .cancel) {}
        } message: { test in
            Text(testText(test.result))
        }
        .saveFailure($actionFailure, title: "Couldn't Change Provider")
    }

    private func row(_ provider: AdminOidcProvider) -> some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 3) {
                Text(provider.displayName ?? provider.name).foregroundStyle(Color(.label))
                Text([provider.name, provider.clientId].compactMap { $0 }.joined(separator: " · "))
                    .font(.footnote).foregroundStyle(.secondary).lineLimit(1)
                HStack(spacing: 6) {
                    AdminBadge(text: provider.source == "ENVIRONMENT" ? "Environment" : "Custom", severity: .neutral)
                    AdminBadge(
                        text: provider.metadataValid == true ? "Cached" : "Not Cached",
                        severity: provider.metadataValid == true ? .ok : .neutral)
                }
            }
            Spacer()
            if testing == provider.name { ProgressView() }
            AdminBadge(text: provider.enabled ? "Enabled" : "Disabled", severity: provider.enabled ? .ok : .neutral)
        }
        .contentShape(Rectangle())
    }

    @ViewBuilder private func swipeActions(_ provider: AdminOidcProvider) -> some View {
        if !account.adminReadOnly {
            if !provider.isEnvironmentOnly {
                Button(provider.revertsToEnvironment ? "Revert" : "Delete", systemImage: "trash", role: .destructive) {
                    deleting = provider
                }
            }
            Button(provider.enabled ? "Disable" : "Enable", systemImage: provider.enabled ? "pause.circle" : "play.circle") {
                Task { await toggle(provider) }
            }
            .tint(provider.enabled ? .orange : .green)
        }
    }

    @ViewBuilder private func menu(_ provider: AdminOidcProvider) -> some View {
        if !account.adminReadOnly {
            Button("Test Connection", systemImage: "bolt.horizontal") { Task { await test(provider) } }
            Button("Edit", systemImage: "pencil") { editing = Editor(provider: provider) }
            Button(provider.enabled ? "Disable" : "Enable", systemImage: provider.enabled ? "pause.circle" : "play.circle") {
                Task { await toggle(provider) }
            }
            if !provider.isEnvironmentOnly {
                Button(provider.revertsToEnvironment ? "Revert to Environment" : "Delete", systemImage: "trash", role: .destructive) {
                    deleting = provider
                }
            }
        }
    }

    private func testText(_ test: OidcProviderTest) -> String {
        if test.success {
            return [
                ("Authorization", test.authorizationEndpoint), ("Token", test.tokenEndpoint), ("UserInfo", test.userinfoEndpoint),
                ("JWKS", test.jwksUri), ("Issuer", test.issuer)
            ]
            .compactMap { label, value in value.map { "\(label): \($0)" } }
            .joined(separator: "\n")
        }
        return [test.detail, test.errorType.map { "Type: \($0)" }, test.errorDetails].compactMap { $0 }.joined(separator: "\n")
    }

    private func load() async {
        guard let identity = account.identity, let client = account.client else { return }
        await account.loadProfileIfNeeded()
        do {
            let loaded = try await client.adminOidcProviders()
            guard identity == account.identity else { return }
            providers = loaded.sorted {
                ($0.displayName ?? $0.name).localizedCaseInsensitiveCompare($1.displayName ?? $1.name) == .orderedAscending
            }
            loadFailure = nil
        } catch {
            guard identity == account.identity, !Task.isCancelled else { return }
            account.handle(error)
            loadFailure = error.localizedDescription
        }
    }

    private func toggle(_ provider: AdminOidcProvider) async {
        guard let client = account.client else { return }
        do {
            let updated = try await client.setOidcProviderEnabled(provider, enabled: !provider.enabled)
            if let index = providers?.firstIndex(where: { $0.name == provider.name }) { providers?[index] = updated }
        } catch {
            account.handle(error)
            actionFailure = error.localizedDescription
        }
    }

    private func delete(_ provider: AdminOidcProvider) async {
        guard let client = account.client else { return }
        do {
            try await client.deleteOidcProvider(name: provider.name)
            await load()
        } catch {
            account.handle(error)
            actionFailure = error.localizedDescription
        }
    }

    private func test(_ provider: AdminOidcProvider) async {
        guard let client = account.client else { return }
        testing = provider.name
        defer { testing = nil }
        do {
            testResult = (provider.name, try await client.testOidcProvider(name: provider.name))
            await load()
        } catch {
            account.handle(error)
            actionFailure = error.localizedDescription
        }
    }
}

private struct OidcProviderEditor: View {
    let provider: AdminOidcProvider?
    let save: (OidcProviderDraft) async throws -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var draft: OidcProviderDraft
    @State private var saving = false
    @State private var failure: String?

    init(provider: AdminOidcProvider?, save: @escaping (OidcProviderDraft) async throws -> Void) {
        self.provider = provider
        self.save = save
        _draft = State(initialValue: OidcProviderDraft(editing: provider))
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    if provider == nil {
                        TextField("Provider name (e.g. keycloak)", text: $draft.name)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                    } else {
                        LabeledContent("Provider Name", value: draft.name)
                    }
                    TextField("Display name (e.g. Keycloak)", text: $draft.displayName)
                    Toggle("Enabled", isOn: $draft.enabled)
                } footer: {
                    Text(
                        provider == nil
                            ? "The name is lowercase letters, digits and hyphens. The display name is shown on the sign-in page." : "")
                }
                Section("OAuth Client") {
                    TextField("Client ID", text: $draft.clientId)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                    SecureField(draft.hadSecret ? "Client secret (leave empty to keep)" : "Client secret", text: $draft.clientSecret)
                    TextField("https://provider.com/.well-known/openid-configuration", text: $draft.discoveryUrl, axis: .vertical)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                    TextField("Scopes", text: $draft.scopes)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                }
                Section {
                    TextField("Icon (pi pi-google or https://…/icon.svg)", text: $draft.icon)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                } footer: {
                    Text("A CSS class, a URL, or a local path (/icons/…), as the web sign-in page shows it.")
                }
                if let problem = failure ?? (draft == OidcProviderDraft(editing: provider) ? nil : draft.problem) {
                    Section { FieldProblem(text: problem) }
                }
            }
            .disabled(saving)
            .navigationTitle(provider == nil ? "Add Provider" : "Edit Provider")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    if saving {
                        ProgressView()
                    } else {
                        Button(provider == nil ? "Create" : "Save") { Task { await submit() } }
                            .disabled(draft.problem != nil)
                    }
                }
            }
        }
        .interactiveDismissDisabled(saving)
    }

    private func submit() async {
        saving = true
        defer { saving = false }
        failure = nil
        do {
            try await save(draft)
            dismiss()
        } catch {
            failure = error.localizedDescription
        }
    }
}
