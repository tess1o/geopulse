import AuthenticationServices
import SwiftUI
import TrackerCore

/// Connecting the app to GeoPulse, natively: the server, then email and password or a single sign-on provider, with
/// Create Account and "Use an API token instead" (tracking only) as pages of it. The first screen when the app has no
/// connection; a sheet everywhere else (Sign In, Change Server).
struct SignInFlow: View {
    /// A sheet: it has Cancel and closes after signing in.
    var presented = true
    /// Opens with the server field ready to change (Tracking → Change Server).
    var changingServer = false
    @Environment(\.dismiss) private var dismiss
    @ObservedObject private var router = AppRouter.shared

    var body: some View {
        NavigationStack {
            SignInView(changingServer: changingServer, finished: { if presented { dismiss() } })
                .toolbar {
                    if presented {
                        ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                    } else {
                        ToolbarItem(placement: .primaryAction) {
                            NavigationLink("Open Shared Link") { SharedLinkEntryView() }
                        }
                    }
                }
        }
        .onChange(of: router.connections) { if presented { dismiss() } }
    }
}

/// What a server offers, loaded once its address is entered.
struct SignInServer: Equatable {
    var url: URL
    var options: SignInOptions
    var providers: [OIDCProvider]
}

/// The sign-in page: the server at the top (a row once it answered, a field while it is being entered), then what
/// that server offers.
private struct SignInView: View {
    let changingServer: Bool
    let finished: () -> Void

    @EnvironmentObject private var account: AccountModel
    @State private var serverText: String
    /// The server field shows; otherwise its row (or "Connecting…" while a known server loads).
    @State private var editingServer: Bool
    @State private var server: SignInServer?
    @State private var loadingServer = false
    @State private var email = AppConfig.accountEmail ?? ""
    @State private var password = ""
    @State private var signingIn = false
    @State private var adminShown = false
    @State private var message: String?
    @State private var page: Page?
    @FocusState private var focus: Field?

    init(changingServer: Bool, finished: @escaping () -> Void) {
        self.changingServer = changingServer
        self.finished = finished
        let known = AppConfig.serverURL?.absoluteString ?? ""
        _serverText = State(initialValue: known)
        _editingServer = State(initialValue: changingServer || known.isEmpty)
    }

    private enum Field { case server, email, password }
    enum Page: Hashable { case register, token, scan }

    private var typedServer: URL? { AppConfig.normalizedServerURL(serverText) }
    private var canSignIn: Bool {
        !email.trimmingCharacters(in: .whitespaces).isEmpty && !password.isEmpty && !signingIn
    }

    var body: some View {
        Form {
            if editingServer {
                Section {
                    PageRow("Scan QR Code", systemImage: "qrcode.viewfinder") { page = .scan }
                } footer: {
                    Text("In GeoPulse on your computer: Location Sources → Connect iPhone. Nothing to type here.")
                }
                serverEntry
            } else if let server {
                serverRow(server)
                signInSections(server)
            } else {
                Section("GeoPulse Server") {
                    HStack {
                        Text("Connecting to \(typedServer.map(Self.label) ?? serverText)…").foregroundStyle(.secondary)
                        Spacer()
                        ProgressView()
                    }
                }
            }
            if let message {
                Section {
                    Label(message, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.orange)
                }
            }
            Section {
                PageRow("Use an API token instead") { page = .token }
                    .disabled(typedServer == nil)
            } footer: {
                Text(
                    "Only tracking: the phone uploads with a token you create in GeoPulse, and nothing else of your account "
                        + "shows here until you sign in.")
            }
        }
        .navigationTitle("Sign In")
        .navigationBarTitleDisplayMode(.large)
        .disabled(signingIn)
        .navigationDestination(item: $page) { page in
            switch page {
            case .register:
                if let server {
                    RegisterView(server: server, finished: finished) { createdEmail, error in
                        // The account exists but its first sign-in failed: sign in with it here.
                        email = createdEmail
                        password = ""
                        message =
                            "Your account was created, but signing in with it failed (\(SignInMessages.text(for: error))). "
                            + "Sign in with it here."
                        self.page = nil
                        focus = .password
                    }
                }
            case .token:
                if let url = typedServer { TokenSetupView(server: url, finished: finished) }
            case .scan:
                ScanCodeView { link in
                    self.page = nil
                    ConnectPresenter.open(link)
                }
            }
        }
        .task {
            guard !editingServer, server == nil else {
                focus = .server
                return
            }
            await loadServer()
        }
    }

    // MARK: Server

    private var serverEntry: some View {
        Section {
            TextField("geopulse.example.com", text: $serverText)
                .keyboardType(.URL)
                .textContentType(.URL)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .submitLabel(.continue)
                .focused($focus, equals: .server)
                .onSubmit { Task { await loadServer() } }
            Button {
                Task { await loadServer() }
            } label: {
                HStack {
                    Text("Continue")
                    if loadingServer {
                        Spacer()
                        ProgressView()
                    }
                }
            }
            .disabled(typedServer == nil || loadingServer)
        } header: {
            Text("GeoPulse Server")
        } footer: {
            Text("The address you open GeoPulse at, with any path prefix (https://example.com/geopulse).")
        }
    }

    private func serverRow(_ server: SignInServer) -> some View {
        Section {
            HStack {
                Image(systemName: "server.rack").foregroundStyle(.secondary)
                Text(Self.label(server.url)).lineLimit(1).truncationMode(.middle)
                Spacer()
                Button("Change") {
                    editingServer = true
                    message = nil
                    focus = .server
                }
                .buttonStyle(.borderless)
            }
        } header: {
            Text("GeoPulse Server")
        }
    }

    private func loadServer() async {
        guard let url = typedServer, !loadingServer else { return }
        loadingServer = true
        message = nil
        defer { loadingServer = false }
        do {
            server = try await account.signInOptions(server: url)
            serverText = url.absoluteString
            editingServer = false
            if server?.options.passwordLoginEnabled == true {
                focus = email.isEmpty ? .email : .password
            }
        } catch {
            server = nil
            editingServer = true
            message = SignInMessages.text(for: error)
        }
    }

    // MARK: Signing in

    @ViewBuilder
    private func signInSections(_ server: SignInServer) -> some View {
        let options = server.options
        if options.passwordLoginEnabled {
            Section { passwordFields }
        }
        if options.showsProviders, !server.providers.isEmpty {
            Section {
                ProviderButtons(
                    server: server.url, providers: server.providers, verb: "Continue",
                    busy: $signingIn, message: $message, finished: finished)
            } header: {
                Text(options.passwordLoginEnabled ? "Or" : "Sign in with")
            }
        }
        if !options.passwordLoginEnabled, options.adminLoginBypassEnabled {
            Section {
                DisclosureGroup("Administrator sign-in", isExpanded: $adminShown) {
                    passwordFields
                }
            } footer: {
                Text("Password sign-in is turned off on this server, except for administrators.")
            }
        }
        if !options.showsPasswordForm, options.showsProviders, server.providers.isEmpty {
            Section {
                Text("This server only signs in with single sign-on, but lists no providers. Ask its administrator.")
                    .foregroundStyle(.secondary)
            }
        }
        if options.allowsRegistration {
            Section {
                PageRow("Create Account", systemImage: "person.badge.plus") { page = .register }
            } footer: {
                Text("New to this GeoPulse server?")
            }
        }
        if options.showsProviders, !server.providers.isEmpty {
            Section {
                DisclosureGroup("Advanced") {
                    TextField(
                        "Sign-in callback scheme",
                        text: Binding(
                            get: { AppConfig.signInCallbackScheme },
                            set: { AppConfig.signInCallbackScheme = $0.trimmingCharacters(in: .whitespaces).lowercased() })
                    )
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    Text(
                        "Single sign-on returns to the app with the scheme of the server's GEOPULSE_AUTH_MOBILE_DEEPLINK_URL. "
                            + "Default: app"
                    )
                    .font(.footnote).foregroundStyle(.secondary)
                }
            }
        }
    }

    @ViewBuilder
    private var passwordFields: some View {
        TextField("Email", text: $email)
            .keyboardType(.emailAddress)
            .textContentType(.username)
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled()
            .submitLabel(.next)
            .focused($focus, equals: .email)
            .onSubmit { focus = .password }
        SecureField("Password", text: $password)
            .textContentType(.password)
            .submitLabel(.go)
            .focused($focus, equals: .password)
            .onSubmit { Task { await signIn() } }
        Button {
            Task { await signIn() }
        } label: {
            HStack {
                Text("Sign In").fontWeight(.semibold)
                if signingIn {
                    Spacer()
                    ProgressView()
                }
            }
        }
        .disabled(!canSignIn)
    }

    private func signIn() async {
        guard let server, canSignIn else { return }
        signingIn = true
        message = nil
        defer { signingIn = false }
        do {
            try await account.signIn(server: server.url, email: email.trimmingCharacters(in: .whitespaces), password: password)
            password = ""
            finished()
        } catch {
            message = SignInMessages.text(for: error)
            focus = .password
        }
    }

    /// "geo.example.com/gp" for `https://geo.example.com/gp`; the scheme only when it isn't https.
    static func label(_ url: URL) -> String {
        let text = url.absoluteString
        return text.hasPrefix("https://") ? String(text.dropFirst("https://".count)) : text
    }
}

/// "Continue with Google": the provider's page in a private browser session, then GeoPulse hands the app a one-time code.
private struct ProviderButtons: View {
    let server: URL
    let providers: [OIDCProvider]
    /// "Continue" or "Sign up".
    let verb: String
    @Binding var busy: Bool
    @Binding var message: String?
    let finished: () -> Void

    @EnvironmentObject private var account: AccountModel
    @Environment(\.webAuthenticationSession) private var webAuthenticationSession
    @State private var running: String?

    var body: some View {
        ForEach(providers) { provider in
            Button {
                Task { await signIn(provider) }
            } label: {
                HStack {
                    Label("\(verb) with \(provider.title)", systemImage: "person.badge.key")
                    if running == provider.name {
                        Spacer()
                        ProgressView()
                    }
                }
            }
            .disabled(busy)
        }
    }

    private func signIn(_ provider: OIDCProvider) async {
        busy = true
        running = provider.name
        message = nil
        defer {
            busy = false
            running = nil
        }
        do {
            // Ephemeral: GeoPulse's hand-over page signs its browser session out after creating the code, which in a
            // shared session would also sign the user out of GeoPulse in Safari.
            try await account.signIn(server: server, provider: provider.name) { page, scheme in
                try await webAuthenticationSession.authenticate(
                    using: page, callbackURLScheme: scheme,
                    preferredBrowserSession: .ephemeral)
            }
            finished()
        } catch let error as ASWebAuthenticationSessionError where error.code == .canceledLogin {
            // Closed by the user.
        } catch {
            message = SignInMessages.text(for: error)
        }
    }
}

/// Create Account: the web's registration form (email, name, password twice), then signing in with it. Servers that
/// create accounts on a first single sign-on show their providers too.
private struct RegisterView: View {
    let server: SignInServer
    let finished: () -> Void
    /// The account was created, but signing in with it failed: its email and why.
    let createdButNotSignedIn: (String, Error) -> Void

    @EnvironmentObject private var account: AccountModel
    @State private var form = RegistrationForm()
    @State private var attempted = false
    @State private var busy = false
    @State private var message: String?
    @FocusState private var focus: RegistrationForm.Field?

    private var options: SignInOptions { server.options }
    private var showsProviders: Bool {
        options.oidcLoginEnabled && options.oidcRegistrationEnabled && !server.providers.isEmpty
    }

    var body: some View {
        Form {
            if options.passwordRegistrationEnabled {
                Section {
                    field(.email) {
                        TextField("Email", text: $form.email)
                            .keyboardType(.emailAddress)
                            .textContentType(.username)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                    }
                    field(.fullName) {
                        TextField("Full Name", text: $form.fullName)
                            .textContentType(.name)
                            .textInputAutocapitalization(.words)
                    }
                } footer: {
                    Text("Your timezone (\(TimeZone.current.identifier)) is set from this iPhone; change it later in Settings → General.")
                }
                Section {
                    field(.password) {
                        SecureField("Password", text: $form.password).textContentType(.newPassword)
                    }
                    field(.confirmPassword) {
                        SecureField("Confirm Password", text: $form.confirmPassword).textContentType(.newPassword)
                    }
                } footer: {
                    Text("At least \(RegistrationForm.minimumPasswordLength) characters.")
                }
                Section {
                    Button {
                        Task { await register() }
                    } label: {
                        HStack {
                            Text("Create Account").fontWeight(.semibold)
                            if busy {
                                Spacer()
                                ProgressView()
                            }
                        }
                    }
                    .disabled(busy)
                }
            } else {
                Section {
                    Text("This server creates accounts only through single sign-on.").foregroundStyle(.secondary)
                }
            }
            if let message {
                Section {
                    Label(message, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.orange)
                }
            }
            if showsProviders {
                Section {
                    ProviderButtons(
                        server: server.url, providers: server.providers, verb: "Sign up",
                        busy: $busy, message: $message, finished: finished)
                } header: {
                    Text(options.passwordRegistrationEnabled ? "Or" : "Sign up with")
                } footer: {
                    Text("Your first sign-in with a provider creates your GeoPulse account.")
                }
            }
        }
        .navigationTitle("Create Account")
        .navigationBarTitleDisplayMode(.inline)
        .onAppear { if options.passwordRegistrationEnabled { focus = .email } }
    }

    /// A field with its problem under it once Create Account was tapped; Return moves to the next field.
    private func field<Content: View>(_ which: RegistrationForm.Field, @ViewBuilder _ content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            content()
                .focused($focus, equals: which)
                .submitLabel(which == .confirmPassword ? .done : .next)
                .onSubmit {
                    switch which {
                    case .email: focus = .fullName
                    case .fullName: focus = .password
                    case .password: focus = .confirmPassword
                    case .confirmPassword: Task { await register() }
                    }
                }
            if attempted, let problem = form.problems[which] {
                Text(problem).font(.footnote).foregroundStyle(.red)
            }
        }
    }

    private func register() async {
        attempted = true
        message = nil
        let problems = form.problems
        guard problems.isEmpty else {
            focus = [.email, .fullName, .password, .confirmPassword].first { problems[$0] != nil }
            return
        }
        busy = true
        defer { busy = false }
        do {
            switch try await account.register(server: server.url, form: form) {
            case .signedIn:
                finished()
            case .createdSignInFailed(let error):
                createdButNotSignedIn(form.trimmedEmail, error)
            }
        } catch {
            message = SignInMessages.text(for: error)
        }
    }
}

/// Tracking only: a pasted API token with the "Send locations" permission, tested before it is saved.
private struct TokenSetupView: View {
    let server: URL
    let finished: () -> Void

    @EnvironmentObject private var tracker: TrackerController
    @EnvironmentObject private var account: AccountModel
    @State private var token = ""
    @State private var busy = false
    @State private var result: IngestProbe.Result?

    var body: some View {
        Form {
            Section {
                LabeledContent("Server", value: SignInView.label(server))
                SecureField("API token", text: $token)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
            } footer: {
                Text(
                    "In GeoPulse: Profile → Security → API tokens → Create Token. Access: Custom, tick only "
                        + "\"Send locations\", leave Expiration empty.")
            }
            Section {
                Button {
                    Task { await testAndSave() }
                } label: {
                    HStack {
                        Text("Test and Save").fontWeight(.semibold)
                        if busy {
                            Spacer()
                            ProgressView()
                        }
                    }
                }
                .disabled(busy || token.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            } footer: {
                Text("The test only passes when GeoPulse itself answers: a proxy's login page or a redirect is an error.")
            }
            if let result {
                Section {
                    Label(result.message, systemImage: result.ok ? "checkmark.circle.fill" : "exclamationmark.triangle.fill")
                        .foregroundStyle(result.ok ? .green : .orange)
                }
            }
        }
        .navigationTitle("API Token")
        .navigationBarTitleDisplayMode(.inline)
    }

    private func testAndSave() async {
        busy = true
        defer { busy = false }
        let trimmed = token.trimmingCharacters(in: .whitespacesAndNewlines)
        let outcome = await TrackerController.testConnection(serverURL: server, token: trimmed)
        result = outcome
        guard outcome.ok else { return }
        // A session of the previous server must not stay attached to the new one.
        if AppConfig.serverURL != server { await account.serverChanged() }
        if tracker.updateConnection(serverURL: server, token: trimmed) {
            AppConfig.tokenOwnerId = nil
            finished()
        } else {
            result = IngestProbe.Result(ok: false, message: "The server accepted the token, but the Keychain refused to store it.")
        }
    }
}

/// A row that opens a page of the sign-in flow, like a NavigationLink, but driven by state (so the flow can go back).
private struct PageRow: View {
    let title: String
    var systemImage: String?
    let action: () -> Void

    init(_ title: String, systemImage: String? = nil, action: @escaping () -> Void) {
        self.title = title
        self.systemImage = systemImage
        self.action = action
    }

    var body: some View {
        Button(action: action) {
            HStack {
                if let systemImage { Label(title, systemImage: systemImage) } else { Text(title) }
                Spacer()
                Image(systemName: "chevron.right")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Color(.tertiaryLabel))
            }
            .contentShape(Rectangle())
        }
    }
}
