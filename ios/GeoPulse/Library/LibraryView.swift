import SwiftUI
import TrackerCore

/// The Library tab: Settings, this iPhone's tracking and what you own on GeoPulse, as a grouped list like the
/// Settings app. Everything that is configured is on the Settings page (`SettingsView`). Pages the app doesn't have
/// natively yet open the GeoPulse web UI at that page (marked with ↗). Signed out it keeps what works without an account.
struct LibraryView: View {
    @EnvironmentObject private var tracker: TrackerController
    @EnvironmentObject private var account: AccountModel
    @EnvironmentObject private var router: AppRouter
    @State private var path: [TimelineRoute] = []
    @State private var signingIn = false
    #if DEBUG
    @State private var debugShown = false
    #endif

    var body: some View {
        NavigationStack(path: $path) {
            List {
                Section {
                    if account.isSignedIn {
                        NavigationLink(value: TimelineRoute.settings) { settingsRow }
                    } else {
                        Button {
                            signingIn = true
                        } label: {
                            signInRow
                        }
                        .buttonStyle(.plain)
                    }
                }
                Section("This iPhone") {
                    NavigationLink(value: TimelineRoute.tracking) {
                        TimelineView(.periodic(from: .now, by: 15)) { context in trackingRow(now: context.date) }
                    }
                    SendCurrentLocationButton()
                }
                if account.isSignedIn { accountSections } else { signedOutSection }
            }
            .listStyle(.insetGrouped)
            .navigationTitle("Library")
            .navigationDestination(for: TimelineRoute.self) { route in
                TimelineRouteDestination(route: route, model: TimelineModel.shared)
            }
            .sheet(isPresented: $signingIn) { SignInFlow() }
            // The Settings row's name and Administration need it, also when no other tab has loaded it yet.
            .task(id: account.identity) { await account.loadProfileIfNeeded() }
            #if DEBUG
            .onAppear {
                // Screenshots: `-debugStatusPage settings|tracking|…` (`debugRoute`), with `-debugProfilePage` or
                // `-debugTimelinePreferencesPage` for one of its pages.
                guard !debugShown else { return }
                debugShown = true
                path = Self.debugPath
            }
            #endif
        }
        .environment(
            \.timelineNavigation,
            TimelineNavigation(
                open: { path.append($0) },
                showStay: { id, start in AppRouter.shared.showOnTimeline(.stay(id, start)) },
                close: { path = [] })
        )
        .onChange(of: account.identity) { _, _ in path = [] }
    }

    #if DEBUG
    private static var debugPath: [TimelineRoute] {
        switch UserDefaults.standard.string(forKey: "debugStatusPage") {
        case "settings", "profile": return [.settings]
        case "tracking": return [.tracking]
        case "trackingSettings": return [.tracking, .trackingSettings]
        case "log": return [.tracking, .log]
        case "gps": return [.gpsData]
        case "geocoding": return [.geocoding]
        case "favorites": return [.favorites]
        case "timelinePreferences": return [.settings, .timelinePreferences]
        case "sharedLinks": return [.sharedLinks]
        case "openSharedLink": return [.openSharedLink]
        case "geofences": return [.geofences]
        case "exportImport", "importData": return [.dataExportImport]
        case "admin":
            // `-debugAdminPage users|user:<id>|invitations|oidc|audit|campaigns|backups|settings|<settings section>`.
            let page = UserDefaults.standard.string(forKey: "debugAdminPage").flatMap(AdminRoute.debug)
            return [.admin(.overview)] + (page.map { [.admin($0)] } ?? [])
        default: return []
        }
    }
    #endif

    @ViewBuilder
    private var accountSections: some View {
        Section("Places & Labels") {
            NavigationLink(value: TimelineRoute.favorites) {
                LibraryRow(
                    "Favorites", icon: "star.fill", tint: Color(GeoPulseMapView.Coordinator.favoriteColor),
                    subtitle: "Places and areas that name your stays")
            }
            NavigationLink(value: TimelineRoute.geocoding) {
                LibraryRow("Addresses", icon: "mappin.and.ellipse", tint: .orange, subtitle: "Names from reverse geocoding")
            }
            web("Timeline Labels", icon: "tag.fill", tint: .purple, path: "/app/timeline-labels")
        }
        Section("Sharing & Alerts") {
            NavigationLink(value: TimelineRoute.sharedLinks) { LibraryRow("Shared Links", icon: "link", tint: .green) }
            NavigationLink(value: TimelineRoute.geofences) {
                LibraryRow("Geofences", icon: "square.dashed", tint: .pink, subtitle: "Alerts when someone enters or leaves")
            }
        }
        Section("Data") {
            NavigationLink(value: TimelineRoute.gpsData) {
                LibraryRow(
                    "GPS Points", icon: "point.3.connected.trianglepath.dotted", tint: .blue, subtitle: "Stored on your server")
            }
            NavigationLink(value: TimelineRoute.dataExportImport) {
                LibraryRow(
                    "Export & Import", icon: "square.and.arrow.up.on.square.fill", tint: .indigo,
                    subtitle: "Back up or bring in other trackers")
            }
        }
        if account.profile?.showsAdmin == true {
            Section {
                NavigationLink(value: TimelineRoute.admin(.overview)) {
                    LibraryRow(
                        "Administration", icon: "shield.fill", tint: .gray, subtitle: "Users, health, backups, system settings")
                }
            }
        }
    }

    /// Without a session (signed out, or only an API token for tracking).
    private var signedOutSection: some View {
        Section("Access") {
            NavigationLink(value: TimelineRoute.openSharedLink) {
                LibraryRow("Open Shared Link", icon: "link.badge.plus", tint: .green)
            }
            web("GeoPulse Web", icon: "globe", tint: .blue, path: nil)
        }
    }

    /// Settings with whose they are: the avatar, then the name and server.
    private var settingsRow: some View {
        let name = account.profile?.fullName.flatMap { $0.isEmpty ? nil : $0 } ?? account.profile?.email
        let detail = [name, AppConfig.serverURL?.host()].compactMap { $0 }.joined(separator: " · ")
        return HStack(spacing: 12) {
            ProfileAvatar(path: account.profile?.avatar, size: 44)
            VStack(alignment: .leading, spacing: 2) {
                Text("Settings").foregroundStyle(Color(.label))
                if !detail.isEmpty {
                    Text(detail).font(.footnote).foregroundStyle(Color(.secondaryLabel)).lineLimit(1)
                }
            }
        }
        .padding(.vertical, 2)
        .accessibilityElement(children: .combine)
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

    /// A page of the web UI, opened full screen (its home page without a path).
    private func web(_ title: String, icon: String, tint: Color, path: String?) -> some View {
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
