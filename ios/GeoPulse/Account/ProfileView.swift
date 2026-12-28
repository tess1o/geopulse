import PhotosUI
import SwiftUI
import TrackerCore

// The profile page, like the web's UserProfilePage.vue on a phone: its sections (General, Security, Timeline & Map,
// Appearance, Notifications and the connected apps) as rows of a grouped list, each opening its own page with Save.
// Changes to the name, units, clock, timezone and map settings reload the profile so the whole app follows at once.

/// The pages of the profile.
enum ProfilePage: String, Hashable, Identifiable, CaseIterable {
    case general, security, timelineMap, appearance, notifications, ai, immich, memos, mcp
    /// Pages under Security.
    case password, tokens
    var id: String { rawValue }
}

#if DEBUG
/// Screenshots: `-debugProfileSheet avatar|timezone|newToken` opens that sheet or page once.
@MainActor enum ProfileDebug {
    private static var used = Set<String>()
    static func wants(_ sheet: String) -> Bool {
        guard UserDefaults.standard.string(forKey: "debugProfileSheet") == sheet, !used.contains(sheet) else { return false }
        used.insert(sheet)
        return true
    }
}
#endif

struct ProfileView: View {
    @EnvironmentObject private var account: AccountModel
    @State private var immich: ImmichSettings?
    @State private var memos: MemosConfig?
    @State private var ai: AISettings?
    @State private var loadedApps = false
    @State private var confirmingSignOut = false
    #if DEBUG
    @State private var debugPage: ProfilePage?
    @State private var debugShown = false
    #endif

    var body: some View {
        List {
            Section {
                NavigationLink {
                    GeneralSettingsView()
                } label: {
                    header
                }
            } footer: {
                if account.profile?.demoMode == true { Text("This is the demo account: changes can't be saved.") }
            }
            Section("Personal") {
                NavigationLink {
                    GeneralSettingsView()
                } label: {
                    LibraryRow("General", icon: "person.fill", tint: .gray, subtitle: "Name, timezone, formats, units")
                }
                NavigationLink {
                    SecuritySettingsView()
                } label: {
                    LibraryRow("Security", icon: "lock.fill", tint: .blue, subtitle: "Password, sign-in accounts, API tokens")
                }
            }
            Section("Experience") {
                NavigationLink {
                    TimelineMapSettingsView()
                } label: {
                    LibraryRow("Timeline & Map", icon: "map.fill", tint: .green, subtitle: "Map style, road matching, paths")
                }
                NavigationLink {
                    AppearanceSettingsView()
                } label: {
                    LibraryRow("Appearance", icon: "paintpalette.fill", tint: .pink, subtitle: "Map colors and lines, color vision")
                }
                NavigationLink {
                    NotificationSettingsView()
                } label: {
                    LibraryRow("Notifications", icon: "bell.badge.fill", tint: .red, subtitle: "GPS health, Rewind, release highlights")
                }
            }
            Section("Connected Apps") {
                NavigationLink {
                    AISettingsView()
                } label: {
                    LibraryRow(
                        "AI Assistant", icon: "sparkles", tint: .purple,
                        subtitle: status(ai.map { $0.enabled == true }, on: "On", off: "Off"))
                }
                NavigationLink {
                    ImmichSettingsView()
                } label: {
                    LibraryRow(
                        "Immich", icon: "photo.on.rectangle.angled", tint: .orange,
                        subtitle: status(loadedApps ? immich?.enabled == true : nil, on: "Connected", off: "Not set up"))
                }
                NavigationLink {
                    MemosSettingsView()
                } label: {
                    LibraryRow(
                        "Memos", icon: "note.text", tint: .yellow,
                        subtitle: status(loadedApps ? memos?.enabled == true : nil, on: "Connected", off: "Not set up"))
                }
                NavigationLink {
                    MCPSettingsView()
                } label: {
                    LibraryRow(
                        "MCP", icon: "point.3.filled.connected.trianglepath.dotted", tint: .indigo,
                        subtitle: "Use your history from AI clients")
                }
            }
            // Like the Settings app's account page: Sign Out at the bottom.
            Section {
                Button(role: .destructive) {
                    confirmingSignOut = true
                } label: {
                    Text("Sign Out").frame(maxWidth: .infinity)
                }
            } footer: {
                Text(
                    "This iPhone keeps recording and uploading with its own token after you sign out. "
                        + "To stop, turn Recording off in Library → Tracking.")
            }
        }
        .listStyle(.insetGrouped)
        .confirmationDialog("Sign out of GeoPulse?", isPresented: $confirmingSignOut, titleVisibility: .visible) {
            Button("Sign Out", role: .destructive) { Task { await account.signOut() } }
        } message: {
            Text("Tracking goes on: this iPhone keeps uploading your location with its own token.")
        }
        .navigationTitle("Profile")
        .task(id: account.identity) { await loadApps() }
        #if DEBUG
        .navigationDestination(item: $debugPage) { page in
            switch page {
            case .general: GeneralSettingsView()
            case .security: SecuritySettingsView()
            case .timelineMap: TimelineMapSettingsView()
            case .appearance: AppearanceSettingsView()
            case .notifications: NotificationSettingsView()
            case .ai: AISettingsView()
            case .immich: ImmichSettingsView()
            case .memos: MemosSettingsView()
            case .mcp: MCPSettingsView()
            case .password: PasswordSettingsView()
            case .tokens: APITokensView()
            }
        }
        .onAppear {
            // Screenshots: `-debugProfilePage general|security|timelineMap|…`.
            guard !debugShown else { return }
            debugShown = true
            debugPage = UserDefaults.standard.string(forKey: "debugProfilePage").flatMap(ProfilePage.init(rawValue:))
        }
        #endif
    }

    private var header: some View {
        HStack(spacing: 14) {
            ProfileAvatar(path: account.profile?.avatar, size: 60)
            VStack(alignment: .leading, spacing: 3) {
                Text(account.profile?.fullName.flatMap { $0.isEmpty ? nil : $0 } ?? "Add Your Name")
                    .font(.title3.weight(.semibold))
                    .foregroundStyle(account.profile?.fullName?.isEmpty == false ? Color(.label) : Color(.secondaryLabel))
                if let email = account.profile?.email {
                    Text(email).font(.subheadline).foregroundStyle(Color(.secondaryLabel)).lineLimit(1)
                }
                if let host = AppConfig.serverURL?.host() {
                    Text(host).font(.footnote).foregroundStyle(Color(.tertiaryLabel)).lineLimit(1)
                }
            }
        }
        .padding(.vertical, 4)
    }

    private func status(_ on: Bool?, on onText: String, off offText: String) -> String? {
        on.map { $0 ? onText : offText }
    }

    private func loadApps() async {
        guard let client = account.client else { return }
        // Fresh, like the web page: another device or the web UI may have changed it.
        await account.loadProfile()
        async let immich = try? client.immichSettings()
        async let memos = try? client.memosConfig()
        async let ai = try? client.aiSettings()
        let loaded = await (immich, memos, ai)
        self.immich = loaded.0 ?? nil
        self.memos = loaded.1 ?? nil
        self.ai = loaded.2
        loadedApps = true
    }
}

// MARK: - Saving

/// A settings page with its own Save: the button is on while something changed, and leaving with unsaved changes
/// asks first (the back button becomes Cancel, so a swipe can't drop them either).
struct SettingsSaving: ViewModifier {
    let changed: Bool
    let valid: Bool
    let saving: Bool
    let save: () -> Void
    @EnvironmentObject private var account: AccountModel
    @Environment(\.dismiss) private var dismiss
    @State private var confirmingDiscard = false

    func body(content: Content) -> some View {
        content
            .navigationBarBackButtonHidden(changed || saving)
            .toolbar {
                if changed {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("Cancel") { confirmingDiscard = true }.disabled(saving)
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    if saving {
                        ProgressView()
                    } else {
                        Button("Save", action: save).bold()
                            .disabled(!changed || !valid || account.profile?.demoMode == true)
                    }
                }
            }
            .confirmationDialog("Discard your changes?", isPresented: $confirmingDiscard, titleVisibility: .visible) {
                Button("Discard Changes", role: .destructive) { dismiss() }
                Button("Keep Editing", role: .cancel) {}
            }
    }
}

extension View {
    func settingsSaving(changed: Bool, valid: Bool = true, saving: Bool, save: @escaping () -> Void) -> some View {
        modifier(SettingsSaving(changed: changed, valid: valid, saving: saving, save: save))
    }

    /// "Couldn't Save" with the reason.
    func saveFailure(_ message: Binding<String?>, title: String = "Couldn't Save") -> some View {
        alert(title, isPresented: Binding(get: { message.wrappedValue != nil }, set: { if !$0 { message.wrappedValue = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(message.wrappedValue ?? "")
        }
    }
}

/// A problem with a field, under it in red.
struct FieldProblem: View {
    let text: String?
    var body: some View {
        if let text {
            Label(text, systemImage: "exclamationmark.circle.fill")
                .font(.footnote)
                .foregroundStyle(.red)
        }
    }
}

// MARK: - Avatar

/// The user's avatar: a built-in one from the app (the same images the server ships), an uploaded one through the
/// session, a picked photo before it is saved, or a placeholder.
struct ProfileAvatar: View {
    let path: String?
    var size: CGFloat = 40
    /// A photo picked but not saved yet (JPEG).
    var preview: Data?
    @EnvironmentObject private var account: AccountModel
    @State private var uploaded: UIImage?

    var body: some View {
        Group {
            if let preview, let image = UIImage(data: preview) {
                Image(uiImage: image).resizable().scaledToFill()
            } else if let number = Avatar.builtInNumber(path), let image = UIImage(named: "avatar\(number)") {
                Image(uiImage: image).resizable().scaledToFill()
            } else if Avatar.isUploaded(path), let uploaded {
                Image(uiImage: uploaded).resizable().scaledToFill()
            } else {
                Image(systemName: "person.crop.circle.fill")
                    .resizable()
                    .symbolRenderingMode(.hierarchical)
                    .foregroundStyle(Color(.systemGray))
            }
        }
        .frame(width: size, height: size)
        .clipShape(Circle())
        .accessibilityHidden(true)
        .task(id: path) {
            guard let path, Avatar.isUploaded(path), let client = account.client,
                let data = try? await client.avatarImage(path: path)
            else { return }
            uploaded = UIImage(data: data)
        }
    }
}

/// What the avatar picker chose.
enum AvatarChoice: Equatable {
    case builtIn(String)
    /// A photo from the library, prepared for upload (96 px JPEG).
    case photo(Data)
    case none
}

/// The 20 built-in avatars and a photo from the library.
struct AvatarPicker: View {
    let current: String
    let currentPhoto: Data?
    var onChoose: (AvatarChoice) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var item: PhotosPickerItem?
    @State private var preparing = false
    @State private var failure: String?

    private let columns = [GridItem(.adaptive(minimum: 64), spacing: 14)]

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 18) {
                    PhotosPicker(selection: $item, matching: .images) {
                        Label(preparing ? "Preparing Photo…" : "Choose Photo", systemImage: "photo.on.rectangle")
                            .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.large)
                    .disabled(preparing)
                    Text("A photo is cropped to a square and made smaller before it is uploaded.")
                        .font(.footnote).foregroundStyle(Color(.secondaryLabel))
                    FieldProblem(text: failure)
                    LazyVGrid(columns: columns, spacing: 14) {
                        ForEach(Avatar.builtIn, id: \.self) { path in
                            Button {
                                onChoose(.builtIn(path))
                                dismiss()
                            } label: {
                                ProfileAvatar(path: path, size: 64)
                                    .overlay {
                                        Circle().strokeBorder(Color.accentColor, lineWidth: path == current && currentPhoto == nil ? 3 : 0)
                                    }
                                    .padding(3)
                            }
                            .buttonStyle(.plain)
                            .accessibilityLabel("Avatar \(Avatar.builtInNumber(path) ?? 0)")
                            .accessibilityAddTraits(path == current && currentPhoto == nil ? .isSelected : [])
                        }
                    }
                }
                .padding()
            }
            .navigationTitle("Profile Image")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
            }
            .onChange(of: item) { _, item in
                guard let item else { return }
                Task { await prepare(item) }
            }
        }
    }

    private func prepare(_ item: PhotosPickerItem) async {
        preparing = true
        defer { preparing = false }
        do {
            guard let data = try await item.loadTransferable(type: Data.self) else { throw Avatar.Failure.unreadable }
            let jpeg = try await Task.detached { try Avatar.prepare(data) }.value
            onChoose(.photo(jpeg))
            dismiss()
        } catch {
            failure = error.localizedDescription
        }
    }
}

// MARK: - Timezone

/// Every timezone, searchable by city, region or offset; the current one first.
struct TimeZonePicker: View {
    @Binding var selection: String
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""
    private let all = TimeZoneChoice.all()

    var body: some View {
        List {
            if query.isEmpty, let current = all.first(where: { $0.id == selection }) {
                Section("Current") { row(current) }
                if let device = all.first(where: { $0.id == TimeZone.current.identifier }), device.id != selection {
                    Section("This iPhone") { row(device) }
                }
            }
            Section(query.isEmpty ? "All Timezones" : "Results") {
                ForEach(TimeZoneChoice.matching(query, in: all)) { row($0) }
            }
        }
        .listStyle(.insetGrouped)
        .navigationTitle("Timezone")
        .navigationBarTitleDisplayMode(.inline)
        .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always), prompt: "City, region or GMT+2")
    }

    private func row(_ choice: TimeZoneChoice) -> some View {
        Button {
            selection = choice.id
            dismiss()
        } label: {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text(choice.city).foregroundStyle(Color(.label))
                    Text(choice.id.replacingOccurrences(of: "_", with: " ")).font(.footnote).foregroundStyle(Color(.secondaryLabel))
                }
                Spacer()
                Text(choice.offset).font(.subheadline.monospacedDigit()).foregroundStyle(Color(.secondaryLabel))
                if choice.id == selection {
                    Image(systemName: "checkmark").foregroundStyle(Color.accentColor).fontWeight(.semibold)
                }
            }
        }
        .accessibilityAddTraits(choice.id == selection ? .isSelected : [])
    }
}

// MARK: - General

struct GeneralSettingsView: View {
    @EnvironmentObject private var account: AccountModel
    @State private var original: GeneralSettings?
    @State private var form: GeneralSettings?
    @State private var photo: Data?
    @State private var locationTime: LocationTimeStatus?
    @State private var choosingAvatar = false
    @State private var choosingTimezone = false
    @State private var saving = false
    @State private var failure: String?
    @FocusState private var nameFocused: Bool

    var body: some View {
        Group {
            if let original, let form = Binding($form) {
                content(form, original: original)
            } else {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .navigationTitle("General")
        .navigationBarTitleDisplayMode(.inline)
        .task {
            if form == nil, let profile = account.profile { reset(profile) }
            if account.profile == nil {
                await account.loadProfile()
                if let profile = account.profile { reset(profile) }
            }
            locationTime = try? await account.client?.locationTimeStatus()
            #if DEBUG
            if ProfileDebug.wants("avatar") { choosingAvatar = true }
            if ProfileDebug.wants("timezone") { choosingTimezone = true }
            #endif
        }
    }

    private func reset(_ profile: UserProfile) {
        original = GeneralSettings(profile: profile)
        form = original
        photo = nil
    }

    private func content(_ form: Binding<GeneralSettings>, original: GeneralSettings) -> some View {
        let problems = form.wrappedValue.problems(comparedTo: original)
        let changed = form.wrappedValue.differs(from: original) || photo != nil
        return Form {
            Section {
                VStack(spacing: 10) {
                    ProfileAvatar(path: form.wrappedValue.avatar, size: 96, preview: photo)
                    Button("Edit Image") { choosingAvatar = true }
                        .font(.subheadline.weight(.medium))
                }
                .frame(maxWidth: .infinity)
                .listRowBackground(Color.clear)
            }
            Section {
                LabeledContent("Name") {
                    TextField("Full Name", text: form.fullName)
                        .multilineTextAlignment(.trailing)
                        .textContentType(.name)
                        .focused($nameFocused)
                        .submitLabel(.done)
                }
                if let email = account.profile?.email {
                    LabeledContent("Email", value: email)
                }
            } footer: {
                if let problem = problems[.fullName] {
                    FieldProblem(text: problem)
                } else {
                    Text("Shown on your account and to your friends; your image also marks you on their maps.")
                }
            }
            Section {
                Button {
                    choosingTimezone = true
                } label: {
                    HStack {
                        LabeledContent("Timezone", value: form.wrappedValue.timezone.replacingOccurrences(of: "_", with: " "))
                            .foregroundStyle(Color(.label))
                        Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(Color(.tertiaryLabel))
                    }
                }
                Picker("Date Format", selection: form.dateFormat) {
                    ForEach(GeneralSettings.dateFormats) { option in
                        Text(GeneralSettings.dateExample(option.value)).tag(option.value)
                    }
                }
                Picker("Time Format", selection: form.timeFormat) {
                    Text("24-hour (13:45)").tag("24h")
                    Text("12-hour (1:45 PM)").tag("12h")
                }
                if locationTime?.enabled == true || original.timeDisplayMode == "location" {
                    Picker("Times Shown In", selection: form.timeDisplayMode) {
                        ForEach(GeneralSettings.timeDisplayModes) { Text($0.label).tag($0.value) }
                    }
                }
                Picker("Distance", selection: form.distanceUnit) {
                    Text("Kilometers").tag("KILOMETERS")
                    Text("Miles").tag("MILES")
                }
                Picker("Temperature", selection: form.temperatureUnit) {
                    Text("Celsius (°C)").tag("CELSIUS")
                    Text("Fahrenheit (°F)").tag("FAHRENHEIT")
                }
            } header: {
                Text("Regional")
            } footer: {
                regionalFooter(form.wrappedValue)
            }
            Section {
                Picker("Language", selection: form.language) {
                    ForEach(GeneralSettings.languages) { Text($0.label).tag($0.value) }
                }
                Picker("Home Page", selection: form.homePage) {
                    Text("GeoPulse Default").tag("")
                    ForEach(GeneralSettings.homePages, id: \.path) { Text($0.label).tag($0.path) }
                    Text("Custom Path…").tag(GeneralSettings.customHomePage)
                }
                if form.wrappedValue.homePage == GeneralSettings.customHomePage {
                    TextField("/app/your-page", text: form.customPath)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .keyboardType(.URL)
                }
            } header: {
                Text("GeoPulse Web")
            } footer: {
                if let problem = problems[.customPath] {
                    FieldProblem(text: problem)
                } else {
                    Text("The web UI's language and the page it opens after sign-in. The app itself is in English for now.")
                }
            }
        }
        .scrollDismissesKeyboard(.interactively)
        .navigationDestination(isPresented: $choosingTimezone) { TimeZonePicker(selection: form.timezone) }
        .sheet(isPresented: $choosingAvatar) {
            AvatarPicker(current: form.wrappedValue.avatar, currentPhoto: photo) { choice in
                switch choice {
                case let .builtIn(path):
                    photo = nil
                    form.wrappedValue.avatar = path
                case let .photo(jpeg): photo = jpeg
                case .none: break
                }
            }
        }
        .settingsSaving(changed: changed, valid: problems.isEmpty, saving: saving) { Task { await save() } }
        .saveFailure($failure)
    }

    @ViewBuilder
    private func regionalFooter(_ form: GeneralSettings) -> some View {
        if form.timeDisplayMode == "location" && locationTime?.available == false {
            Text("Local time is unavailable because this server has no city data loaded. Times are shown in your profile timezone.")
        } else if form.timeDisplayMode == "location" {
            Text(
                "Days are still grouped by your profile timezone. A place's local time comes from the nearest city, so times near borders may be approximate."
            )
        } else {
            Text("The timezone is used for days, statistics and digests. These apply in the app and on the web.")
        }
    }

    private func save() async {
        guard let client = account.client, let original, let form else { return }
        nameFocused = false
        saving = true
        defer { saving = false }
        do {
            let uploadedPath = try await photo.asyncMap { try await client.uploadAvatar(jpeg: $0) }
            _ = try await client.updateProfile(try form.request(original: original, avatarPath: uploadedPath))
            await account.loadProfile()
            if form.changesDisplay(from: original) { await TimelineModel.shared.load(force: true) }
            if let profile = account.profile { reset(profile) }
        } catch {
            account.handle(error)
            failure = error.localizedDescription
        }
    }
}

extension Optional {
    func asyncMap<T>(_ transform: (Wrapped) async throws -> T) async rethrows -> T? {
        guard let value = self else { return nil }
        return try await transform(value)
    }
}
