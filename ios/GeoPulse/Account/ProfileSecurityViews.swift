import AuthenticationServices
import SwiftUI
import TrackerCore

// The profile's Security section, like the web's SecurityTab.vue: the password, the single sign-on accounts linked
// to the user (OidcManagement.vue) and personal API tokens (ApiTokensManagement.vue).

struct SecuritySettingsView: View {
    @EnvironmentObject private var account: AccountModel
    @Environment(\.webAuthenticationSession) private var webAuthenticationSession
    @State private var providers: [OIDCProvider] = []
    @State private var linked: [OIDCConnection] = []
    @State private var tokens: [APIToken]?
    @State private var loaded = false
    @State private var unlinking: OIDCConnection?
    @State private var busy = false
    @State private var failure: String?

    private var hasPassword: Bool { account.profile?.hasPassword != false }

    var body: some View {
        List {
            Section {
                NavigationLink {
                    PasswordSettingsView()
                } label: {
                    LibraryRow(hasPassword ? "Change Password" : "Set Password", icon: "key.fill", tint: .gray)
                }
            } footer: {
                Text(
                    hasPassword
                        ? "Changing the password signs out your other devices and browsers; this iPhone stays signed in."
                        : "Add a password as another way to sign in.")
            }
            if !providers.isEmpty || !linked.isEmpty {
                Section {
                    ForEach(linked) { connection in
                        HStack(spacing: 12) {
                            ProviderIcon(icon: connection.providerIcon)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(connection.title)
                                if let who = connection.account {
                                    Text(who).font(.footnote).foregroundStyle(Color(.secondaryLabel))
                                }
                            }
                            Spacer()
                            Button("Unlink", role: .destructive) { unlinking = connection }
                                .buttonStyle(.borderless)
                                .disabled(busy || !SignInMethods.canUnlink(hasPassword: hasPassword, linkedCount: linked.count))
                        }
                    }
                    ForEach(SignInMethods.linkable(providers, linked: linked)) { provider in
                        Button {
                            Task { await link(provider) }
                        } label: {
                            HStack(spacing: 12) {
                                ProviderIcon(icon: provider.icon)
                                Text("Link \(provider.title)")
                                Spacer()
                                Image(systemName: "arrow.up.forward.square").foregroundStyle(Color(.tertiaryLabel))
                            }
                        }
                        .disabled(busy)
                    }
                } header: {
                    Text("Sign-In Accounts")
                } footer: {
                    if !hasPassword && linked.count == 1 {
                        Text("You have no password. Add a password or another account before unlinking your only one.")
                    } else {
                        Text("Sign in to GeoPulse with these accounts too. Linking opens the provider's sign-in page.")
                    }
                }
            }
            Section {
                NavigationLink {
                    APITokensView()
                } label: {
                    LibraryRow(
                        "API Tokens", icon: "key.horizontal.fill", tint: .teal,
                        subtitle: tokens.map { Self.activeText($0.filter(\.isActive).count) })
                }
            } footer: {
                Text("Tokens let scripts, Home Assistant and AI clients use GeoPulse without your password.")
            }
            Section {
                NavigationLink {
                    DeleteAccountView()
                } label: {
                    Text("Delete Account").foregroundStyle(.red)
                }
                .disabled(account.profile == nil || account.profile?.demoMode == true)
            }
        }
        .listStyle(.insetGrouped)
        .navigationTitle("Security")
        .navigationBarTitleDisplayMode(.inline)
        .task { await load() }
        .refreshable { await load() }
        .confirmationDialog(
            unlinking.map { "Unlink your \($0.title) account?" } ?? "",
            isPresented: Binding(
                get: { unlinking != nil }, set: { if !$0 { unlinking = nil } }), titleVisibility: .visible
        ) {
            Button("Unlink", role: .destructive) {
                if let connection = unlinking { Task { await unlink(connection) } }
            }
        } message: {
            Text("You won't be able to sign in with it until you link it again.")
        }
        .saveFailure($failure, title: "Something Went Wrong")
    }

    static func activeText(_ count: Int) -> String {
        count == 0 ? "None active" : count == 1 ? "1 active" : "\(count) active"
    }

    private func load() async {
        guard let client = account.client else { return }
        async let providers = try? client.oidcProviders()
        async let linked = try? client.oidcConnections()
        async let tokens = try? client.apiTokens()
        let loaded = await (providers, linked, tokens)
        self.providers = loaded.0 ?? []
        self.linked = loaded.1 ?? []
        self.tokens = loaded.2
        self.loaded = true
    }

    private func unlink(_ connection: OIDCConnection) async {
        guard let client = account.client else { return }
        busy = true
        defer { busy = false }
        do {
            try await client.unlinkOIDC(provider: connection.providerName)
            await load()
        } catch {
            account.handle(error)
            failure = error.localizedDescription
        }
    }

    /// The provider sends the browser back to the web UI, which links the account and then opens `/app/mobile`:
    /// that page signs the browser out and returns to the app with a one-time code the app doesn't need.
    private func link(_ provider: OIDCProvider) async {
        guard let client = account.client else { return }
        busy = true
        defer { busy = false }
        do {
            let url = try await client.startOIDCLink(provider: provider.name, redirectPath: "/app/mobile")
            _ = try await webAuthenticationSession.authenticate(
                using: url, callbackURLScheme: AppConfig.signInCallbackScheme,
                preferredBrowserSession: .ephemeral)
        } catch let error as ASWebAuthenticationSessionError where error.code == .canceledLogin {
            // Closed by the user: it may have linked before they closed it, so look again.
        } catch {
            account.handle(error)
            failure = error.localizedDescription
        }
        await load()
    }
}

/// A provider's icon when it is an image URL, else a generic key.
private struct ProviderIcon: View {
    let icon: String?

    var body: some View {
        Group {
            if let url = SignInMethods.iconURL(icon) {
                AsyncImage(url: url) { phase in
                    switch phase {
                    case let .success(image): image.resizable().scaledToFit()
                    case .failure: fallback
                    default: ProgressView().controlSize(.small)
                    }
                }
            } else {
                fallback
            }
        }
        .frame(width: 28, height: 28)
    }

    private var fallback: some View {
        Image(systemName: "person.badge.key.fill").foregroundStyle(Color(.secondaryLabel))
    }
}

// MARK: - Password

struct PasswordSettingsView: View {
    @EnvironmentObject private var account: AccountModel
    @Environment(\.dismiss) private var dismiss
    @State private var change = PasswordChange(hasPassword: true)
    @State private var started = false
    @State private var showProblems = false
    @State private var saving = false
    @State private var failure: String?
    @State private var done = false
    @FocusState private var focus: PasswordChange.Field?

    var body: some View {
        let problems = change.problems
        Form {
            if change.hasPassword {
                Section {
                    SecureField("Current Password", text: $change.current)
                        .textContentType(.password)
                        .focused($focus, equals: .current)
                        .submitLabel(.next)
                        .onSubmit { focus = .new }
                } footer: {
                    if showProblems { FieldProblem(text: problems[.current]) }
                }
            }
            Section {
                SecureField("New Password", text: $change.new)
                    .textContentType(.newPassword)
                    .focused($focus, equals: .new)
                    .submitLabel(.next)
                    .onSubmit { focus = .confirmation }
                SecureField("Confirm New Password", text: $change.confirmation)
                    .textContentType(.newPassword)
                    .focused($focus, equals: .confirmation)
                    .submitLabel(.done)
                    .onSubmit { if problems.isEmpty { Task { await save() } } else { showProblems = true } }
            } footer: {
                VStack(alignment: .leading, spacing: 4) {
                    if showProblems || !change.confirmation.isEmpty {
                        FieldProblem(text: problems[.new] ?? (change.confirmation.isEmpty ? nil : problems[.confirmation]))
                    }
                    Text("Use at least six characters.")
                }
            }
        }
        .navigationTitle(change.hasPassword ? "Change Password" : "Set Password")
        .navigationBarTitleDisplayMode(.inline)
        .onAppear {
            guard !started else { return }
            started = true
            change = PasswordChange(hasPassword: account.profile?.hasPassword != false)
            focus = change.hasPassword ? .current : .new
        }
        .settingsSaving(changed: !change.isEmpty, valid: problems.isEmpty, saving: saving) { Task { await save() } }
        .saveFailure($failure)
        .alert(change.hasPassword ? "Password Changed" : "Password Set", isPresented: $done) {
            Button("OK") { dismiss() }
        } message: {
            Text(
                change.hasPassword
                    ? "Your other devices and browsers were signed out." : "You can now sign in with your email and this password.")
        }
    }

    private func save() async {
        guard change.problems.isEmpty else {
            showProblems = true
            return
        }
        guard let client = account.client else { return }
        saving = true
        defer { saving = false }
        do {
            try await client.changePassword(change)
            await account.loadProfile()
            let hadPassword = change.hasPassword
            change = PasswordChange(hasPassword: hadPassword)
            done = true
        } catch {
            account.handle(error)
            failure = PasswordChange.message(for: error)
        }
    }
}

// MARK: - Delete account

struct DeleteAccountView: View {
    @EnvironmentObject private var account: AccountModel
    @State private var deletion = AccountDeletion(hasPassword: true, email: "")
    @State private var started = false
    @State private var confirming = false
    @State private var deleting = false
    @State private var failure: String?
    @FocusState private var focused: Bool

    var body: some View {
        Form {
            Section {
                Text(
                    "This deletes your location history, timeline, trips, favorites, shares and settings from the server, "
                        + "and signs you out everywhere. It can't be undone.")
                Text("Recording stops, and the points stored on this iPhone are removed.")
            } footer: {
                Text("To keep your data, export it first: Library → Export & Import.")
            }
            Section {
                if deletion.hasPassword {
                    SecureField("Password", text: $deletion.confirmation)
                        .textContentType(.password)
                        .focused($focused)
                } else {
                    TextField("Email", text: $deletion.confirmation)
                        .keyboardType(.emailAddress)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .focused($focused)
                }
            } footer: {
                Text(deletion.hasPassword ? "Enter your password to confirm." : "Type \(deletion.email) to confirm.")
            }
            Section {
                Button(role: .destructive) {
                    focused = false
                    confirming = true
                } label: {
                    HStack {
                        Spacer()
                        if deleting { ProgressView() } else { Text("Delete My Account") }
                        Spacer()
                    }
                }
                .disabled(!deletion.isConfirmed || deleting)
            }
        }
        .navigationTitle("Delete Account")
        .navigationBarTitleDisplayMode(.inline)
        .navigationBarBackButtonHidden(deleting)
        .onAppear {
            guard !started else { return }
            started = true
            deletion = AccountDeletion(
                hasPassword: account.profile?.hasPassword != false, email: account.profile?.email ?? "")
        }
        .confirmationDialog("Delete your GeoPulse account?", isPresented: $confirming, titleVisibility: .visible) {
            Button("Delete My Account", role: .destructive) { Task { await delete() } }
        } message: {
            Text("Everything in it is deleted for good.")
        }
        .saveFailure($failure, title: "Couldn't Delete the Account")
    }

    private func delete() async {
        deleting = true
        defer { deleting = false }
        do {
            // Signed out afterwards: the Library goes back to its sign-in prompt by itself.
            try await account.deleteAccount(deletion)
        } catch {
            failure = AccountDeletion.message(for: error)
        }
    }
}

// MARK: - API tokens

struct APITokensView: View {
    @EnvironmentObject private var account: AccountModel
    @EnvironmentObject private var router: AppRouter
    @State private var tokens: [APIToken]?
    @State private var failure: String?
    @State private var thisPhone: String?
    @State private var editing: TokenSheet?
    @State private var revoking: APIToken?
    @State private var created: CreatedAPIToken?
    @State private var createdAccess: TokenAccess?
    @State private var actionFailure: String?

    enum TokenSheet: Identifiable {
        case new
        case edit(APIToken)
        var id: String {
            switch self {
            case .new: return "new"
            case let .edit(token): return token.id
            }
        }
    }

    var body: some View {
        LoadingState(failure: failure, loaded: tokens != nil, retry: load) {
            List {
                let sorted = APIToken.sorted(tokens ?? [])
                if sorted.isEmpty {
                    ContentUnavailableView(
                        "No API Tokens", systemImage: "key.horizontal",
                        description: Text("Create a token for a script, Home Assistant or an AI client."))
                }
                ForEach(sorted) { token in
                    row(token)
                        .swipeActions {
                            if token.isActive {
                                Button("Revoke", role: .destructive) { revoking = token }
                            }
                        }
                        .contextMenu {
                            if token.isActive {
                                Button("Edit", systemImage: "pencil") { editing = .edit(token) }
                                Button("Revoke", systemImage: "xmark.circle", role: .destructive) { revoking = token }
                            }
                        }
                }
            }
            .listStyle(.insetGrouped)
            .refreshable { await load() }
        }
        .navigationTitle("API Tokens")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("New Token", systemImage: "plus") { editing = .new }
                    .disabled(tokens == nil || account.profile?.demoMode == true)
            }
        }
        .task {
            await load()
            #if DEBUG
            if ProfileDebug.wants("newToken") { editing = .new }
            #endif
        }
        .sheet(item: $editing) { sheet in
            switch sheet {
            case .new:
                TokenEditor(draft: TokenDraft()) { draft in
                    guard let client = account.client else { return }
                    let result = try await client.createAPIToken(draft)
                    createdAccess = draft.access
                    created = result
                    await load()
                }
            case let .edit(token):
                TokenEditor(draft: TokenDraft(editing: token)) { draft in
                    guard let client = account.client else { return }
                    try await client.updateAPIToken(id: token.id, draft)
                    await load()
                }
            }
        }
        .sheet(item: Binding(get: { created.map { CreatedBox(value: $0) } }, set: { if $0 == nil { created = nil } })) { box in
            CreatedTokenSheet(created: box.value, access: createdAccess) { path in
                created = nil
                router.openWeb(path)
            }
        }
        .confirmationDialog(
            revoking.map { "Revoke “\($0.name ?? "token")”?" } ?? "",
            isPresented: Binding(
                get: { revoking != nil }, set: { if !$0 { revoking = nil } }), titleVisibility: .visible
        ) {
            Button("Revoke", role: .destructive) {
                if let token = revoking { Task { await revoke(token) } }
            }
        } message: {
            if revoking?.id == thisPhone {
                Text(
                    "This is the token this iPhone uploads your locations with. Tracking keeps recording, but nothing is uploaded until you sign in again."
                )
            } else {
                Text("Anything using this token stops working at once.")
            }
        }
        .saveFailure($actionFailure, title: "Couldn't Revoke")
    }

    private struct CreatedBox: Identifiable {
        let value: CreatedAPIToken
        var id: String { value.token }
    }

    private func row(_ token: APIToken) -> some View {
        Button {
            if token.isActive { editing = .edit(token) }
        } label: {
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 6) {
                    Text(token.name ?? "Unnamed").font(.body.weight(.medium)).foregroundStyle(Color(.label))
                    if token.id == thisPhone {
                        Text("This iPhone").font(.caption2.weight(.semibold)).foregroundStyle(.white)
                            .padding(.horizontal, 6).padding(.vertical, 2)
                            .background(Color.accentColor, in: Capsule())
                    }
                    Spacer()
                    Text(token.statusText).font(.footnote.weight(.medium))
                        .foregroundStyle(token.isActive ? Color.green : token.status == "EXPIRED" ? Color.orange : Color.red)
                }
                Text(token.accessText).font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                Text(details(token)).font(.footnote).foregroundStyle(Color(.tertiaryLabel))
            }
            .padding(.vertical, 2)
        }
        .disabled(!token.isActive)
    }

    private func details(_ token: APIToken) -> String {
        var parts: [String] = []
        if let preview = token.preview { parts.append("\(preview)…") }
        if let expires = token.expiresAt {
            parts.append(
                (expires < Date() ? "Expired " : "Expires ")
                    + Formatting.preferences.day(expires, in: Formatting.calendar.timeZone, year: true, weekday: false))
        } else if token.isActive {
            parts.append("Never expires")
        }
        if let used = token.lastUsedAt {
            parts.append("Used " + used.formatted(.relative(presentation: .named)))
        } else {
            parts.append("Never used")
        }
        return parts.joined(separator: " · ")
    }

    private func load() async {
        guard let client = account.client else { return }
        do {
            tokens = try await client.apiTokens()
            failure = nil
        } catch {
            account.handle(error)
            if tokens == nil { failure = error.localizedDescription }
        }
        if thisPhone == nil, let token = AppConfig.token {
            thisPhone = await client.tokenInfo(ingestToken: token, deviceId: AppConfig.deviceId)?.id
        }
    }

    private func revoke(_ token: APIToken) async {
        guard let client = account.client else { return }
        do {
            try await client.revokeAPIToken(id: token.id)
            await load()
        } catch {
            account.handle(error)
            actionFailure = error.localizedDescription
        }
    }
}

/// Creating a token (name, expiry, access) or renaming one and changing its expiry.
struct TokenEditor: View {
    @State var draft: TokenDraft
    let save: (TokenDraft) async throws -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var saving = false
    @State private var failure: String?

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("Name", text: $draft.name, prompt: Text("Automation token"))
                } footer: {
                    if draft.name.trimmingCharacters(in: .whitespaces).count > 120 { FieldProblem(text: draft.problem) }
                }
                Section {
                    Toggle("Expires", isOn: $draft.expires.animation())
                    if draft.expires {
                        DatePicker("Expires On", selection: $draft.expiresAt, in: Date()..., displayedComponents: .date)
                            .environment(\.locale, Formatting.locale)
                            .environment(\.timeZone, Formatting.calendar.timeZone)
                    }
                } footer: {
                    Text(draft.expires ? "The token stops working at the start of that day." : "The token works until you revoke it.")
                }
                if draft.editing {
                    Section {
                        LabeledContent(
                            "Access",
                            value: draft.access == .custom
                                ? TokenAccess.custom.scopes(custom: draft.customScopes).map(TokenAccess.scopeTitle).joined(separator: ", ")
                                : draft.access.title)
                    } footer: {
                        Text("Access can't be changed later. To change it, create a new token and revoke this one.")
                    }
                } else {
                    Section {
                        ForEach(TokenAccess.allCases) { access in
                            Button {
                                withAnimation { draft.access = access }
                            } label: {
                                HStack {
                                    VStack(alignment: .leading, spacing: 2) {
                                        Text(access.title).foregroundStyle(Color(.label))
                                        Text(access.summary).font(.footnote).foregroundStyle(Color(.secondaryLabel))
                                    }
                                    Spacer()
                                    if draft.access == access {
                                        Image(systemName: "checkmark").foregroundStyle(Color.accentColor).fontWeight(.semibold)
                                    }
                                }
                            }
                            .accessibilityAddTraits(draft.access == access ? .isSelected : [])
                        }
                    } header: {
                        Text("Access")
                    } footer: {
                        Text("Access can't be changed once the token exists.")
                    }
                    if draft.access == .custom {
                        Section("Permissions") {
                            ForEach(TokenAccess.scopes, id: \.self) { scope in
                                Toggle(
                                    isOn: Binding(
                                        get: { draft.customScopes.contains(scope) },
                                        set: { draft.customScopes = TokenAccess.toggle(scope, on: $0, in: draft.customScopes) })
                                ) {
                                    VStack(alignment: .leading, spacing: 2) {
                                        Text(TokenAccess.scopeTitle(scope))
                                        Text(TokenAccess.scopeSummary(scope)).font(.footnote).foregroundStyle(Color(.secondaryLabel))
                                    }
                                }
                            }
                        }
                    }
                }
            }
            .navigationTitle(draft.editing ? "Edit Token" : "New Token")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() }.disabled(saving) }
                ToolbarItem(placement: .confirmationAction) {
                    if saving {
                        ProgressView()
                    } else {
                        Button(draft.editing ? "Save" : "Create") { Task { await submit() } }
                            .bold()
                            .disabled(draft.problem != nil)
                    }
                }
            }
            .interactiveDismissDisabled(saving)
            .saveFailure($failure)
        }
    }

    private func submit() async {
        saving = true
        defer { saving = false }
        do {
            try await save(draft)
            dismiss()
        } catch {
            failure = error.localizedDescription
        }
    }
}

/// The new token's secret, shown once.
struct CreatedTokenSheet: View {
    let created: CreatedAPIToken
    let access: TokenAccess?
    /// Opens a web UI page (Home Assistant's location source).
    var openWeb: (String) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var copied = false

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Text(created.token)
                        .font(.body.monospaced())
                        .textSelection(.enabled)
                    Button(copied ? "Copied" : "Copy Token", systemImage: copied ? "checkmark" : "doc.on.doc") {
                        UIPasteboard.general.string = created.token
                        copied = true
                    }
                } footer: {
                    Text("Copy the token now and store it somewhere safe. GeoPulse won't show it again.")
                }
                if access == .homeAssistant {
                    Section {
                        Button {
                            var path = "/app/location-sources?add=home-assistant"
                            if let id = created.apiToken?.id { path += "&apiTokenId=\(id)" }
                            openWeb(path)
                        } label: {
                            LibraryRow("Add Home Assistant Source", icon: "house.fill", tint: .teal, web: true)
                        }
                        .buttonStyle(.plain)
                    } footer: {
                        Text(
                            "Next, add a Home Assistant location source for this token, so its locations show up in GeoPulse. Copy the token first."
                        )
                    }
                }
            }
            .navigationTitle(created.apiToken?.name ?? "Token Created")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() }.bold() }
            }
            .interactiveDismissDisabled()
        }
    }
}
