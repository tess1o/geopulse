import SwiftUI
import TrackerCore

/// Administration and the pages under it (`TimelineRoute.admin`, so they open in every tab's stack).
enum AdminRoute: Hashable {
    case overview
    case users
    case user(id: String, email: String)
    case invitations, oidcProviders, auditLogs, campaigns, backups
    case settings
    case settingsSection(AdminSettingsSection)
}

#if DEBUG
extension AdminRoute {
    /// A route from a screenshot launch argument.
    static func debug(_ name: String) -> AdminRoute? {
        if name.hasPrefix("user:") { return .user(id: String(name.dropFirst(5)), email: "") }
        switch name {
        case "users": return .users
        case "invitations": return .invitations
        case "oidc": return .oidcProviders
        case "audit": return .auditLogs
        case "campaigns": return .campaigns
        case "backups": return .backups
        case "settings": return .settings
        default: return AdminSettingsSection(rawValue: name).map(AdminRoute.settingsSection)
        }
    }
}
#endif

/// The page of an admin route.
struct AdminRouteDestination: View {
    let route: AdminRoute

    var body: some View {
        switch route {
        case .overview: AdminView()
        case .users: AdminUsersView()
        case .user(let id, let email): AdminUserDetailView(userId: id, email: email)
        case .invitations: AdminInvitationsView()
        case .oidcProviders: AdminOidcProvidersView()
        case .auditLogs: AdminAuditLogsView()
        case .campaigns: AdminCampaignsView()
        case .backups: AdminBackupsView()
        case .settings: AdminSettingsView()
        case .settingsSection(let section): AdminSettingsSectionView(section: section)
        }
    }
}

/// Library → Administration: what needs attention, the admin pages (System Settings first), then the instance's
/// health and usage like the web's admin overview. A demo admin sees everything but can't change anything (the server refuses it too).
struct AdminView: View {
    @EnvironmentObject private var account: AccountModel
    @State private var dashboard: AdminDashboard?
    @State private var loadFailure: String?
    @State private var loading = false

    var body: some View {
        List {
            if account.adminReadOnly { AdminReadOnlyNote() }
            attentionSection
            // The pages first, the most used on top; the instance's details follow.
            Section {
                NavigationLink(value: TimelineRoute.admin(.settings)) {
                    LibraryRow(
                        "System Settings", icon: "gearshape.2.fill", tint: .gray,
                        subtitle: "Authentication, geocoding, weather, imports…")
                }
            }
            Section("People & Access") {
                NavigationLink(value: TimelineRoute.admin(.users)) { LibraryRow("Manage Users", icon: "person.2.fill", tint: .blue) }
                NavigationLink(value: TimelineRoute.admin(.invitations)) {
                    LibraryRow("User Invitations", icon: "paperplane.fill", tint: .green)
                }
                NavigationLink(value: TimelineRoute.admin(.oidcProviders)) {
                    LibraryRow("OIDC Providers", icon: "person.badge.key.fill", tint: .orange, subtitle: "Single sign-on")
                }
                // The web keeps the audit log from the demo admin.
                if !account.adminReadOnly {
                    NavigationLink(value: TimelineRoute.admin(.auditLogs)) {
                        LibraryRow("Audit Logs", icon: "list.bullet.clipboard.fill", tint: .gray)
                    }
                }
            }
            Section("Operations") {
                if !account.adminReadOnly {
                    NavigationLink(value: TimelineRoute.admin(.backups)) {
                        LibraryRow("Backups & Restore", icon: "externaldrive.fill", tint: .indigo)
                    }
                }
                NavigationLink(value: TimelineRoute.admin(.campaigns)) {
                    LibraryRow(
                        "Timeline Regeneration", icon: "arrow.triangle.2.circlepath", tint: .purple,
                        subtitle: "Rebuild timelines from a date")
                }
            }
            healthSection
            if let dashboard {
                Section("Instance Usage") {
                    LabeledContent("Total Users", value: dashboard.totalUsers.formatted())
                    LabeledContent("Active Users (24h)", value: dashboard.activeUsers24h.formatted())
                    LabeledContent("Total GPS Points", value: dashboard.totalGpsPoints.formatted())
                    LabeledContent("GPS Activity (24h)", value: dashboard.gpsActivity24h.formatted())
                    if let jobs = dashboard.health?.timeline {
                        LabeledContent(
                            "Timeline Jobs",
                            value: "\((jobs.queuedJobs ?? 0).formatted()) queued, "
                                + "\((jobs.runningJobs ?? 0).formatted()) running, \((jobs.failedJobs ?? 0).formatted()) failed")
                    }
                }
                if let weather = dashboard.weatherStatus, weather.enabled == true { weatherSection(weather, dashboard: dashboard) }
            }
        }
        .listStyle(.insetGrouped)
        .navigationTitle("Administration")
        .refreshable { await load() }
        .task(id: account.identity) { await load() }
    }

    /// What needs attention, above everything else (nothing when all is fine).
    @ViewBuilder private var attentionSection: some View {
        if let dashboard, dashboard.health != nil {
            let warnings = dashboard.warnings()
            if !warnings.isEmpty {
                Section {
                    ForEach(warnings, id: \.self) { warning in
                        Label(warning, systemImage: "exclamationmark.triangle.fill")
                            .foregroundStyle(Color(.label))
                            .symbolRenderingMode(.multicolor)
                    }
                } header: {
                    Text(warnings.count == 1 ? "1 Item Needs Attention" : "\(warnings.count) Items Need Attention")
                }
            }
        }
    }

    @ViewBuilder private var healthSection: some View {
        if let dashboard, dashboard.health != nil {
            Section {
                ForEach(dashboard.healthCards(format: Self.dateTime)) { card in
                    NavigationLink(value: TimelineRoute.admin(Self.route(card.kind, readOnly: account.adminReadOnly))) {
                        HealthCardRow(card: card)
                    }
                }
            } header: {
                Text("Instance Health")
            } footer: {
                if dashboard.warnings().isEmpty { Text("No configuration issues detected.") }
            }
        } else if let loadFailure {
            Section("Instance Health") {
                FieldProblem(text: loadFailure)
                Button("Try Again") { Task { await load() } }
            }
        } else if dashboard != nil {
            Section("Instance Health") {
                Text("Health details are temporarily unavailable. Pull to refresh to try again.")
                    .foregroundStyle(.secondary)
            }
        } else {
            Section("Instance Health") {
                HStack {
                    Spacer()
                    ProgressView()
                    Spacer()
                }
            }
        }
    }

    private func weatherSection(_ weather: AdminDashboard.WeatherStatus, dashboard: AdminDashboard) -> some View {
        Section("Weather Integration") {
            LabeledContent("Status", value: dashboard.weatherStatusText)
            if let provider = weather.provider { LabeledContent("Provider", value: adminEnumTitle(provider)) }
            if let limit = weather.dailyRequestLimit, limit > 0 {
                LabeledContent("Daily Quota", value: "\((weather.requestsUsedToday ?? 0).formatted()) / \(limit.formatted())")
            }
            LabeledContent("Pending Targets", value: (weather.targetsByStatus?["PENDING"] ?? 0).formatted())
            LabeledContent(
                "Historical Ranges",
                value: (weather.reconciliation?.pendingUserRanges ?? 0) > 0
                    ? "\((weather.reconciliation?.pendingUserRanges ?? 0).formatted()) waiting" : "Clear")
            if let health = weather.providerHealth {
                if let until = health.circuitOpenUntil, until > .now {
                    LabeledContent("Paused Until", value: Self.dateTime(until))
                } else if let probe = health.nextProbeAt, probe > .now {
                    LabeledContent("Next Probe", value: Self.dateTime(probe))
                } else if let success = health.lastSuccessAt {
                    LabeledContent("Last Success", value: Self.dateTime(success))
                }
            }
        }
    }

    /// Where a health card leads: the page to fix it on.
    private static func route(_ kind: AdminHealthCard.Kind, readOnly: Bool) -> AdminRoute {
        switch kind {
        case .backups: return readOnly ? .settings : .backups
        case .ingestion: return .users
        case .geocoding: return .settingsSection(.geocoding)
        case .weather: return .settingsSection(.weather)
        case .mapMatching: return .settingsSection(.mapMatching)
        case .security: return .settingsSection(.authentication)
        }
    }

    @MainActor static func dateTime(_ date: Date) -> String {
        Formatting.dayAndTime(date, in: Formatting.calendar)
    }

    private func load() async {
        guard !loading, let identity = account.identity, let client = account.client else { return }
        await account.loadProfileIfNeeded()
        loading = true
        defer { loading = false }
        do {
            let result = try await client.adminDashboard()
            guard identity == account.identity else { return }
            dashboard = result
            loadFailure = nil
        } catch {
            guard identity == account.identity, !Task.isCancelled else { return }
            account.handle(error)
            loadFailure = error.localizedDescription
        }
    }
}

private struct HealthCardRow: View {
    let card: AdminHealthCard

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Label(title, systemImage: icon)
                    .foregroundStyle(Color(.label))
                Spacer()
                AdminBadge(text: card.status, severity: card.severity)
            }
            if let detail = card.detail {
                Text(detail).font(.footnote).foregroundStyle(.secondary)
            }
            ForEach(card.providers, id: \.name) { provider in
                HStack(alignment: .firstTextBaseline) {
                    Text(provider.name + (provider.role.map { " · \($0)" } ?? ""))
                        .font(.footnote.weight(.medium))
                    Spacer()
                    AdminBadge(text: provider.status, severity: provider.severity)
                }
                Text(provider.detail).font(.caption).foregroundStyle(.secondary)
            }
        }
        .padding(.vertical, 2)
    }

    private var title: String {
        switch card.kind {
        case .backups: return "Backups"
        case .ingestion: return "GPS Ingestion"
        case .geocoding: return "Reverse Geocoding"
        case .weather: return "Weather"
        case .mapMatching: return "Map Matching"
        case .security: return "Security"
        }
    }

    private var icon: String {
        switch card.kind {
        case .backups: return "externaldrive"
        case .ingestion: return "location"
        case .geocoding: return "mappin.and.ellipse"
        case .weather: return "cloud.sun"
        case .mapMatching: return "point.topleft.down.to.point.bottomright.curvepath"
        case .security: return "lock.shield"
        }
    }
}

/// A small colored status capsule ("READY", "Disabled").
struct AdminBadge: View {
    let text: String
    let severity: AdminSeverity

    var body: some View {
        Text(text)
            .font(.caption2.weight(.semibold))
            .textCase(.uppercase)
            .padding(.horizontal, 7)
            .padding(.vertical, 3)
            .foregroundStyle(color)
            .background(color.opacity(0.14), in: Capsule())
    }

    private var color: Color {
        switch severity {
        case .ok: return .green
        case .info: return .blue
        case .warning: return .orange
        case .problem: return .red
        case .neutral: return .gray
        }
    }
}

/// The demo admin's note at the top of each admin page.
struct AdminReadOnlyNote: View {
    var body: some View {
        Section {
            Label(
                "Demo mode: administration pages are read-only for this account. Create, update, and delete actions are disabled.",
                systemImage: "eye"
            )
            .font(.footnote)
            .foregroundStyle(.secondary)
        }
    }
}

extension AccountModel {
    /// The admin pages can be seen but not changed (the demo admin). Unknown until the profile loads; the server
    /// refuses a demo admin's changes either way.
    var adminReadOnly: Bool { profile?.adminIsReadOnly ?? false }

    /// The admin pages need the role (the profile loads lazily, by the first screen that needs it).
    func loadProfileIfNeeded() async {
        if profile == nil { await loadProfile() }
    }
}

/// Copies a value and says so for a moment.
struct CopyValueButton: View {
    let title: String
    let value: String
    @State private var copied = false

    init(_ title: String = "Copy", value: String) {
        self.title = title
        self.value = value
    }

    var body: some View {
        Button {
            UIPasteboard.general.string = value
            copied = true
            Task {
                try? await Task.sleep(for: .seconds(1.5))
                copied = false
            }
        } label: {
            Label(copied ? "Copied" : title, systemImage: copied ? "checkmark" : "doc.on.doc")
        }
    }
}

enum AdminFormat {
    static func bytes(_ count: Int64) -> String {
        ByteCountFormatter.string(fromByteCount: count, countStyle: .file)
    }

    @MainActor static func dateTime(_ date: Date?) -> String {
        date.map { Formatting.dayAndTime($0, in: Formatting.calendar) } ?? "—"
    }

    @MainActor static func day(_ date: Date?) -> String {
        date.map { Formatting.day($0, in: Formatting.calendar) } ?? "—"
    }
}
