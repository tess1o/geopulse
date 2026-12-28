import SwiftUI
import TrackerCore

// Settings (Library's first row, or the search): everything that is configured, in one place. The account and
// connected apps are the web's UserProfilePage.vue; changes to the name, units, clock, timezone and map settings
// reload the profile so the whole app follows at once.

/// The pages opened from Settings.
enum ProfilePage: String, Hashable, Identifiable, CaseIterable {
    case general, security, timelineMap, appearance, notifications, ai, immich, memos, mcp
    /// Pages under Security.
    case password, tokens
    var id: String { rawValue }
}

struct SettingsView: View {
    @EnvironmentObject private var account: AccountModel
    @EnvironmentObject private var router: AppRouter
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
                header
            } footer: {
                if account.profile?.demoMode == true { Text("This is the demo account: changes can't be saved.") }
            }
            Section("Account") {
                NavigationLink {
                    GeneralSettingsView()
                } label: {
                    LibraryRow("General", icon: "person.fill", tint: .gray, subtitle: "Name, photo, timezone, formats, units")
                }
                NavigationLink {
                    SecuritySettingsView()
                } label: {
                    LibraryRow("Security", icon: "lock.fill", tint: .blue, subtitle: "Password, sign-in, API tokens")
                }
                NavigationLink {
                    NotificationSettingsView()
                } label: {
                    LibraryRow("Notifications", icon: "bell.badge.fill", tint: .red, subtitle: "GPS health, Rewind, release highlights")
                }
            }
            Section("Tracking & Timeline") {
                NavigationLink(value: TimelineRoute.trackingSettings) {
                    LibraryRow("Tracking Settings", icon: "location.fill", tint: .green, subtitle: "How this iPhone records and uploads")
                }
                NavigationLink(value: TimelineRoute.timelinePreferences) {
                    LibraryRow(
                        "Timeline Processing", icon: "slider.horizontal.3", tint: .orange,
                        subtitle: "Stays, trips, movement types, gaps")
                }
                web("Location Sources", icon: "antenna.radiowaves.left.and.right", tint: .teal, path: "/app/location-sources")
            }
            Section("Map") {
                NavigationLink {
                    TimelineMapSettingsView()
                } label: {
                    LibraryRow("Map & Paths", icon: "map.fill", tint: .green, subtitle: "Map style, road matching, path detail")
                }
                NavigationLink {
                    AppearanceSettingsView()
                } label: {
                    LibraryRow("Map Colors", icon: "paintpalette.fill", tint: .pink, subtitle: "Colors, line width, outline")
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
            Section {
                web("GeoPulse Web", icon: "globe", tint: .blue, path: nil)
            } footer: {
                Text("Pages marked with an arrow open the GeoPulse web UI.")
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
        .navigationTitle("Settings")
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
        .accessibilityElement(children: .combine)
    }

    /// A page of the web UI, opened full screen (its home page without a path).
    private func web(_ title: String, icon: String, tint: Color, path: String?) -> some View {
        Button {
            router.openWeb(path)
        } label: {
            LibraryRow(title, icon: icon, tint: tint, web: true)
        }
        .buttonStyle(.plain)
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
