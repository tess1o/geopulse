import SwiftUI
import TrackerCore

/// The Library tab: this iPhone's tracking, your GeoPulse data and account, as a grouped list like the Settings
/// app. The sections follow the web's navigation (Data, Organize & Share, Account, Administration); pages the app
/// doesn't have natively yet open the GeoPulse web UI at that page (marked with ↗).
struct LibraryView: View {
    @EnvironmentObject private var tracker: TrackerController
    @EnvironmentObject private var account: AccountModel
    @EnvironmentObject private var router: AppRouter
    /// Library pages and the place pages Addresses opens.
    @State private var path = NavigationPath()
    @State private var signingIn = false
    #if DEBUG
    @State private var debugShown = false
    #endif

    /// The app's own pages here.
    enum Page: Hashable {
        case tracking, settings, log, gpsPoints, addresses, profile, favorites, timelinePreferences, sharedLinks, openSharedLink, geofences
        case exportImport
        case admin
    }

    var body: some View {
        NavigationStack(path: $path) {
            List {
                Section("This iPhone") {
                    NavigationLink(value: Page.tracking) {
                        TimelineView(.periodic(from: .now, by: 15)) { context in trackingRow(now: context.date) }
                    }
                    SendCurrentLocationButton()
                    NavigationLink(value: Page.settings) { LibraryRow("Tracking Settings", icon: "gearshape.fill", tint: .gray) }
                    NavigationLink(value: Page.log) { LibraryRow("Log", icon: "list.bullet.rectangle.fill", tint: .gray) }
                }
                Section("Your Data") {
                    NavigationLink(value: Page.favorites) {
                        LibraryRow(
                            "Favorites", icon: "star.fill", tint: Color(GeoPulseMapView.Coordinator.favoriteColor),
                            subtitle: "Places and areas that name your stays")
                    }
                    NavigationLink(value: Page.addresses) {
                        LibraryRow("Addresses", icon: "mappin.and.ellipse", tint: .orange, subtitle: "Names from reverse geocoding")
                    }
                    NavigationLink(value: Page.gpsPoints) {
                        LibraryRow(
                            "GPS Points", icon: "point.3.connected.trianglepath.dotted", tint: .blue, subtitle: "Stored on your server")
                    }
                    web("Timeline Labels", icon: "tag.fill", tint: .purple, path: "/app/timeline-labels")
                    web("Location Sources", icon: "antenna.radiowaves.left.and.right", tint: .teal, path: "/app/location-sources")
                    NavigationLink(value: Page.exportImport) {
                        LibraryRow(
                            "Export & Import", icon: "square.and.arrow.up.on.square.fill", tint: .indigo,
                            subtitle: "Back up your data or bring in other trackers'")
                    }
                }
                .disabled(!account.isSignedIn)
                Section("Organize & Share") {
                    Group {
                        NavigationLink(value: Page.geofences) {
                            LibraryRow(
                                "Geofences", icon: "square.dashed", tint: .pink, subtitle: "Know when someone enters or leaves an area")
                        }
                        NavigationLink(value: Page.sharedLinks) { LibraryRow("Shared Links", icon: "link", tint: .green) }
                    }
                    .disabled(!account.isSignedIn)
                    NavigationLink(value: Page.openSharedLink) {
                        LibraryRow("Open Shared Link", icon: "link.badge.plus", tint: .green)
                    }
                }
                Section {
                    if account.isSignedIn {
                        NavigationLink(value: Page.profile) { profileRow }
                        NavigationLink(value: Page.timelinePreferences) {
                            LibraryRow(
                                "Timeline Preferences", icon: "slider.horizontal.3", tint: .gray,
                                subtitle: "How stays, trips and movement types are found")
                        }
                    } else {
                        Button {
                            signingIn = true
                        } label: {
                            signInRow
                        }
                        .buttonStyle(.plain)
                    }
                    Button {
                        router.openWeb()
                    } label: {
                        LibraryRow("GeoPulse Web", icon: "globe", tint: .blue, web: true)
                    }
                    .buttonStyle(.plain)
                } header: {
                    Text("Account")
                } footer: {
                    if let server = AppConfig.serverURL?.host() { Text(server) }
                }
                if account.isSignedIn, account.profile?.showsAdmin == true {
                    Section("Administration") {
                        NavigationLink(value: Page.admin) {
                            LibraryRow(
                                "Administration", icon: "shield.fill", tint: .gray,
                                subtitle: "Users, health, backups and system settings")
                        }
                    }
                }
            }
            .listStyle(.insetGrouped)
            .navigationTitle("Library")
            .navigationDestination(for: Page.self) { page in
                switch page {
                case .tracking: TrackingStatusView()
                case .settings: SettingsView()
                case .log: LogView()
                case .gpsPoints: GpsDataView()
                case .addresses: GeocodingView()
                case .profile: ProfileView()
                case .favorites: FavoritesView()
                case .timelinePreferences: TimelinePreferencesView()
                case .sharedLinks: SharedLinksView()
                case .openSharedLink: SharedLinkEntryView()
                case .geofences: GeofencesView()
                case .exportImport: DataExportImportView()
                case .admin: AdminView()
                }
            }
            .navigationDestination(for: TimelineRoute.self) { route in
                TimelineRouteDestination(route: route, model: TimelineModel.shared)
            }
            .sheet(isPresented: $signingIn) { SignInFlow() }
            #if DEBUG
            .onAppear {
                // Screenshots: `-debugStatusPage tracking|settings|log|gps|geocoding|profile|favorites|timelinePreferences|sharedLinks|openSharedLink|geofences|exportImport|importData|admin` (with
                // `-debugProfilePage` or `-debugTimelinePreferencesPage` for one of its pages).
                guard !debugShown else { return }
                debugShown = true
                switch UserDefaults.standard.string(forKey: "debugStatusPage") {
                case "tracking": path.append(Page.tracking)
                case "settings": path.append(Page.settings)
                case "log": path.append(Page.log)
                case "gps": path.append(Page.gpsPoints)
                case "geocoding": path.append(Page.addresses)
                case "profile": path.append(Page.profile)
                case "favorites": path.append(Page.favorites)
                case "timelinePreferences": path.append(Page.timelinePreferences)
                case "sharedLinks": path.append(Page.sharedLinks)
                case "openSharedLink": path.append(Page.openSharedLink)
                case "geofences": path.append(Page.geofences)
                case "exportImport", "importData": path.append(Page.exportImport)
                case "admin":
                    path.append(Page.admin)
                    // `-debugAdminPage users|user:<id>|invitations|oidc|audit|campaigns|backups|settings|<settings section>`.
                    if let route = UserDefaults.standard.string(forKey: "debugAdminPage").flatMap(AdminRoute.debug) {
                        path.append(route)
                    }
                default: break
                }
            }
            #endif
        }
        .environment(
            \.timelineNavigation,
            TimelineNavigation(
                open: { path.append($0) },
                showStay: { id, start in AppRouter.shared.showOnTimeline(.stay(id, start)) },
                close: { path = NavigationPath() })
        )
        .onChange(of: account.identity) { _, _ in path = NavigationPath() }
    }

    /// The signed-in account like the Settings app's: avatar, name, email.
    private var profileRow: some View {
        HStack(spacing: 12) {
            ProfileAvatar(path: account.profile?.avatar, size: 44)
            VStack(alignment: .leading, spacing: 2) {
                Text(account.profile?.fullName.flatMap { $0.isEmpty ? nil : $0 } ?? "Profile & Preferences")
                    .foregroundStyle(Color(.label))
                Text(account.profile?.email ?? "Name, formats, security, connected apps")
                    .font(.footnote).foregroundStyle(Color(.secondaryLabel)).lineLimit(1)
            }
        }
        .padding(.vertical, 2)
        .accessibilityElement(children: .combine)
        .accessibilityHint("Profile and preferences")
    }

    /// Signed out: like the Settings app's "Sign in to your iPhone".
    private var signInRow: some View {
        HStack(spacing: 12) {
            Image(systemName: "person.crop.circle.fill")
                .font(.system(size: 44))
                .foregroundStyle(Color(.systemGray3))
                .frame(width: 44, height: 44)
            VStack(alignment: .leading, spacing: 2) {
                Text("Sign In").foregroundStyle(Color.accentColor)
                Text("Your timeline, places, friends and settings")
                    .font(.footnote).foregroundStyle(Color(.secondaryLabel)).lineLimit(1)
            }
            Spacer(minLength: 4)
        }
        .padding(.vertical, 2)
        .contentShape(Rectangle())
    }

    /// "Recording · last point 2m ago", the points waiting, and a warning when something needs a look.
    private func trackingRow(now: Date) -> some View {
        let waiting = tracker.pendingCount
        var detail: String
        if !tracker.isRecording {
            detail = "Not recording"
        } else {
            detail = "Recording · \(tracker.phase.label)"
            if let point = tracker.lastStored {
                let seconds = max(0, now.timeIntervalSince(point.fix.timestamp))
                detail += seconds < 60 ? " · just now" : " · \(Self.age(seconds)) ago"
            }
        }
        if waiting > 0 { detail += waiting == 1 ? " · 1 waiting" : " · \(waiting.formatted()) waiting" }
        return LibraryRow(
            "Tracking", icon: "location.fill", tint: tracker.isRecording ? .green : .gray, subtitle: detail,
            warning: tracker.needsAttention)
    }

    private static func age(_ seconds: TimeInterval) -> String {
        let formatter = DateComponentsFormatter()
        formatter.allowedUnits = seconds >= 3600 ? [.day, .hour, .minute] : [.minute]
        formatter.maximumUnitCount = 2
        formatter.unitsStyle = .abbreviated
        return formatter.string(from: seconds) ?? ""
    }

    /// A page of the web UI, opened full screen at its path.
    private func web(_ title: String, icon: String, tint: Color, path: String) -> some View {
        Button {
            router.openWeb(path)
        } label: {
            LibraryRow(title, icon: icon, tint: tint, web: true)
        }
        .buttonStyle(.plain)
    }
}

/// A Settings-style row: an icon in a colored square, the title, an optional line under it.
struct LibraryRow: View {
    let title: String
    let icon: String
    let tint: Color
    var subtitle: String?
    /// Opens the web UI: an arrow out instead of the list's chevron.
    var web = false
    var warning = false
    @Environment(\.isEnabled) private var isEnabled

    init(_ title: String, icon: String, tint: Color, subtitle: String? = nil, web: Bool = false, warning: Bool = false) {
        self.title = title
        self.icon = icon
        self.tint = tint
        self.subtitle = subtitle
        self.web = web
        self.warning = warning
    }

    var body: some View {
        HStack(spacing: 12) {
            Image(systemName: icon)
                .font(.footnote.weight(.semibold))
                .foregroundStyle(.white)
                .frame(width: 29, height: 29)
                .background(tint.opacity(isEnabled ? 1 : 0.4), in: RoundedRectangle(cornerRadius: 7, style: .continuous))
            VStack(alignment: .leading, spacing: 2) {
                Text(title).foregroundStyle(isEnabled ? Color(.label) : Color(.tertiaryLabel))
                if let subtitle {
                    Text(subtitle).font(.footnote).foregroundStyle(Color(.secondaryLabel)).lineLimit(1)
                }
            }
            Spacer(minLength: 4)
            if warning {
                Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.orange)
                    .accessibilityLabel("Needs attention")
            }
            if web {
                Image(systemName: "arrow.up.forward.square")
                    .font(.footnote.weight(.semibold)).foregroundStyle(Color(.tertiaryLabel))
                    .accessibilityLabel("Opens the web UI")
            }
        }
        .contentShape(Rectangle())
    }
}

extension TrackerController {
    /// Something on the Tracking page wants a look: a permission tracking needs, an upload error, or points from an
    /// old connection or that the server refused.
    var needsAttention: Bool {
        isRecording && (authorization != .authorizedAlways || !preciseLocation || uploadStatus.lastError != nil)
            || parkedCount > 0 || rejectedCount > 0
    }
}
