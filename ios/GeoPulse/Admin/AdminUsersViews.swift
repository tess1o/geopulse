import SwiftUI
import TrackerCore

/// Manage Users (AdminUsersPage.vue): search, the users newest first with their status or deletion progress, and
/// swipe to disable, enable or delete. Your own account can't be disabled or deleted.
struct AdminUsersView: View {
    @EnvironmentObject private var account: AccountModel
    @State private var users: [AdminUser] = []
    @State private var loaded = false
    @State private var page = 0
    @State private var hasMore = false
    @State private var total = 0
    @State private var search = ""
    @State private var loading = false
    @State private var loadFailure: String?
    @State private var actionFailure: String?
    @State private var deleting: AdminUser?
    @State private var busy: String?

    var body: some View {
        LoadingState(failure: loadFailure, loaded: loaded, retry: { await load(reset: true) }) {
            List {
                if account.adminReadOnly { AdminReadOnlyNote() }
                if let loadFailure {
                    Section { FieldProblem(text: loadFailure) }
                }
                Section {
                    if users.isEmpty {
                        Text("No users found.").foregroundStyle(.secondary)
                    }
                    ForEach(users) { user in
                        NavigationLink(value: TimelineRoute.admin(.user(id: user.id, email: user.email))) {
                            AdminUserRow(user: user, busy: busy == user.id)
                        }
                        .swipeActions(allowsFullSwipe: false) { swipeActions(user) }
                        .contextMenu { if user.deletion?.isFailed == true { retryButton(user) } }
                        .onAppear { if user.id == users.last?.id, hasMore { Task { await load(reset: false) } } }
                    }
                    if loading && loaded && !users.isEmpty {
                        HStack {
                            Spacer()
                            ProgressView()
                            Spacer()
                        }
                    }
                } footer: {
                    if total > 0 { Text(total == 1 ? "1 user" : "\(total.formatted()) users") }
                }
            }
            .listStyle(.insetGrouped)
            .refreshable { await load(reset: true) }
        }
        .navigationTitle("Users")
        .searchable(text: $search, prompt: "Search users")
        .task(id: search) {
            // Typing waits a moment before it searches.
            if loaded { try? await Task.sleep(for: .milliseconds(350)) }
            guard !Task.isCancelled else { return }
            await load(reset: true)
        }
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                NavigationLink(value: TimelineRoute.admin(.invitations)) { Label("User Invitations", systemImage: "paperplane") }
            }
        }
        .alert(
            "Delete User?", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
            presenting: deleting
        ) { user in
            Button("Delete", role: .destructive) { Task { await delete(user) } }
            Button("Cancel", role: .cancel) {}
        } message: { user in
            Text(
                "\(user.email) is signed out at once. All their data, including GPS points, timeline, and settings, is then deleted permanently."
            )
        }
        .saveFailure($actionFailure, title: "Couldn't Change User")
    }

    @ViewBuilder private func swipeActions(_ user: AdminUser) -> some View {
        if canChange(user) {
            Button("Delete", systemImage: "trash", role: .destructive) { deleting = user }
            Button(user.active ? "Disable" : "Enable", systemImage: user.active ? "nosign" : "checkmark.circle") {
                Task { await setActive(user, !user.active) }
            }
            .tint(user.active ? .orange : .green)
        } else if user.deletion?.isFailed == true, !account.adminReadOnly {
            retryButton(user)
        }
    }

    private func retryButton(_ user: AdminUser) -> some View {
        Button("Retry Deletion", systemImage: "arrow.clockwise") { Task { await retry(user) } }
            .tint(.blue)
            .disabled(account.adminReadOnly)
    }

    private func canChange(_ user: AdminUser) -> Bool {
        !account.adminReadOnly && user.deletion == nil && user.id != account.profile?.userId && busy == nil
    }

    private func load(reset: Bool) async {
        guard !loading || reset, let identity = account.identity, let client = account.client else { return }
        await account.loadProfileIfNeeded()
        loading = true
        defer { loading = false }
        let next = reset ? 0 : page + 1
        do {
            let result = try await client.adminUsers(search: search, page: next)
            guard identity == account.identity, !Task.isCancelled else { return }
            users = reset ? result.items : users + result.items.filter { item in !users.contains { $0.id == item.id } }
            page = result.page
            hasMore = result.hasMore
            total = result.totalElements
            loaded = true
            loadFailure = nil
        } catch {
            guard identity == account.identity, !Task.isCancelled else { return }
            account.handle(error)
            loadFailure = error.localizedDescription
        }
    }

    private func replace(_ user: AdminUser) {
        if let index = users.firstIndex(where: { $0.id == user.id }) { users[index] = user }
    }

    private func setActive(_ user: AdminUser, _ active: Bool) async {
        guard let client = account.client else { return }
        busy = user.id
        defer { busy = nil }
        do {
            try await client.setUserActive(id: user.id, active: active)
            var changed = user
            changed.active = active
            replace(changed)
        } catch {
            account.handle(error)
            actionFailure = error.localizedDescription
        }
    }

    private func delete(_ user: AdminUser) async {
        guard let client = account.client else { return }
        busy = user.id
        defer { busy = nil }
        do {
            var changed = user
            changed.deletion = try await client.deleteUser(id: user.id)
            replace(changed)
            await follow(changed)
        } catch {
            account.handle(error)
            actionFailure = error.localizedDescription
        }
    }

    private func retry(_ user: AdminUser) async {
        guard let client = account.client else { return }
        busy = user.id
        defer { busy = nil }
        do {
            var changed = user
            changed.deletion = try await client.retryUserDeletion(id: user.id)
            replace(changed)
            await follow(changed)
        } catch {
            account.handle(error)
            actionFailure = error.localizedDescription
        }
    }

    /// Follows a deletion while the page is open; a finished one leaves the list.
    private func follow(_ user: AdminUser) async {
        guard let client = account.client, let deletion = user.deletion else { return }
        let last = await UserDeletionFollower(client: client, userId: user.id).follow(deletion) { next in
            await MainActor.run {
                var current = user
                current.deletion = next
                if !next.isDone { replace(current) }
            }
        }
        if last?.isDone == true {
            users.removeAll { $0.id == user.id }
            total = max(0, total - 1)
        }
    }
}

private struct AdminUserRow: View {
    let user: AdminUser
    let busy: Bool

    var body: some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 3) {
                Text(user.email).lineLimit(1)
                Text(subtitle).font(.footnote).foregroundStyle(.secondary).lineLimit(2)
            }
            Spacer(minLength: 4)
            if busy { ProgressView() }
            VStack(alignment: .trailing, spacing: 4) {
                if user.isAdmin { AdminBadge(text: "Admin", severity: .warning) }
                if let deletion = user.deletion {
                    AdminBadge(text: deletion.isFailed ? "Failed" : "Deleting", severity: deletion.isFailed ? .problem : .info)
                } else if !user.active {
                    AdminBadge(text: "Disabled", severity: .problem)
                }
            }
        }
        .accessibilityElement(children: .combine)
    }

    private var subtitle: String {
        if let deletion = user.deletion {
            return [deletion.title, deletion.progress].compactMap { $0 }.joined(separator: " · ")
        }
        var parts: [String] = []
        if let name = user.fullName, !name.isEmpty { parts.append(name) }
        parts.append("\((user.gpsPointsCount ?? 0).formatted()) points")
        return parts.joined(separator: " · ")
    }
}

/// A user's page (AdminUserDetailsPage.vue): who they are, their activity, role, password reset, their API tokens,
/// and disabling or deleting the account.
struct AdminUserDetailView: View {
    let userId: String
    let email: String
    @EnvironmentObject private var account: AccountModel
    @Environment(\.dismiss) private var dismiss
    @State private var user: AdminUser?
    @State private var tokens: [APIToken]?
    @State private var tokensFailure: String?
    @State private var loadFailure: String?
    @State private var actionFailure: String?
    @State private var working = false
    @State private var confirming: Confirmation?
    @State private var temporaryPassword: String?
    @State private var revoking: APIToken?

    private enum Confirmation: Identifiable {
        case role, password, status, delete
        var id: Self { self }
    }

    var body: some View {
        LoadingState(failure: loadFailure, loaded: user != nil, retry: load) {
            if let user { content(user) }
        }
        .navigationTitle(user?.fullName.flatMap { $0.isEmpty ? nil : $0 } ?? email)
        .navigationBarTitleDisplayMode(.inline)
        .task(id: account.identity) { await load() }
        .confirmationDialog(
            confirmTitle, isPresented: Binding(get: { confirming != nil }, set: { if !$0 { confirming = nil } }),
            titleVisibility: .visible, presenting: confirming
        ) { confirmation in
            confirmButtons(confirmation)
        } message: { confirmation in
            Text(confirmMessage(confirmation))
        }
        .alert(
            "Temporary Password", isPresented: Binding(get: { temporaryPassword != nil }, set: { if !$0 { temporaryPassword = nil } }),
            presenting: temporaryPassword
        ) { password in
            Button("Copy Password") { UIPasteboard.general.string = password }
            Button("Close", role: .cancel) {}
        } message: { password in
            Text("Temporary password for \(user?.email ?? email):\n\n\(password)\n\nShare this password with the user securely.")
        }
        .alert(
            "Revoke API Token?", isPresented: Binding(get: { revoking != nil }, set: { if !$0 { revoking = nil } }),
            presenting: revoking
        ) { token in
            Button("Revoke", role: .destructive) { Task { await revoke(token) } }
            Button("Cancel", role: .cancel) {}
        } message: { token in
            Text("Revoke \(token.name ?? "this token") for \(user?.email ?? email)? Automation using this token will stop immediately.")
        }
        .saveFailure($actionFailure, title: "Couldn't Change User")
    }

    private var isSelf: Bool { userId == account.profile?.userId }
    private var canChange: Bool { !account.adminReadOnly && user?.deletion == nil && !working }

    @ViewBuilder private func content(_ user: AdminUser) -> some View {
        List {
            if account.adminReadOnly { AdminReadOnlyNote() }
            Section {
                HStack(spacing: 14) {
                    ProfileAvatar(path: user.avatar, size: 52)
                    VStack(alignment: .leading, spacing: 4) {
                        Text(user.fullName.flatMap { $0.isEmpty ? nil : $0 } ?? "No name").font(.headline)
                        Text(user.email).font(.subheadline).foregroundStyle(.secondary)
                        HStack(spacing: 6) {
                            AdminBadge(text: user.isAdmin ? "Admin" : "User", severity: user.isAdmin ? .warning : .info)
                            if let deletion = user.deletion {
                                AdminBadge(text: deletion.title, severity: deletion.isFailed ? .problem : .info)
                            } else {
                                AdminBadge(text: user.active ? "Active" : "Disabled", severity: user.active ? .ok : .problem)
                            }
                        }
                    }
                }
                .padding(.vertical, 4)
            }
            if let deletion = user.deletion {
                Section("Deletion") {
                    LabeledContent("Status", value: deletion.title)
                    if let progress = deletion.progress { Text(progress).foregroundStyle(.secondary) }
                    if let error = deletion.lastError { FieldProblem(text: error) }
                    if deletion.isFailed && !account.adminReadOnly {
                        Button("Retry Deletion", systemImage: "arrow.clockwise") { Task { await retryDeletion() } }
                            .disabled(working)
                    }
                }
            }
            Section("User Information") {
                LabeledContent("Authentication", value: user.hasPassword == false ? "OIDC only" : "Password")
                LabeledContent("Email Verified", value: user.emailVerified == true ? "Yes" : "No")
                LabeledContent("Timezone", value: user.timezone ?? "—")
                if let providers = user.linkedOidcProviders, !providers.isEmpty {
                    LabeledContent("Linked OIDC Providers", value: providers.joined(separator: ", "))
                }
            }
            Section("Activity & Statistics") {
                LabeledContent("GPS Points", value: user.deletion == nil ? (user.gpsPointsCount ?? 0).formatted() : "—")
                LabeledContent("Last GPS Point", value: user.lastGpsPointAt.map { AdminFormat.dateTime($0) } ?? "Never")
                LabeledContent("Account Created", value: AdminFormat.dateTime(user.createdAt))
                LabeledContent("Last Updated", value: AdminFormat.dateTime(user.updatedAt))
            }
            Section {
                Button(
                    user.isAdmin ? "Demote to User" : "Promote to Admin",
                    systemImage: user.isAdmin ? "person.fill.badge.minus" : "person.fill.badge.plus"
                ) { confirming = .role }
                .disabled(!canChange || isSelf)
                Button("Reset Password", systemImage: "key") { confirming = .password }
                    .disabled(!canChange)
                Button(
                    user.active ? "Disable User" : "Enable User",
                    systemImage: user.active ? "nosign" : "checkmark.circle"
                ) { confirming = .status }
                .disabled(!canChange || isSelf)
                Button("Delete User", systemImage: "trash", role: .destructive) { confirming = .delete }
                    .disabled(!canChange || isSelf)
            } header: {
                Text("Administrative Actions")
            } footer: {
                if isSelf { Text("You cannot change the role of, disable, or delete your own account.") }
            }
            tokensSection
        }
        .listStyle(.insetGrouped)
        .refreshable { await load() }
    }

    @ViewBuilder private var tokensSection: some View {
        Section("API Tokens") {
            if let tokensFailure {
                FieldProblem(text: tokensFailure)
            } else if let tokens {
                if tokens.isEmpty { Text("No API tokens found.").foregroundStyle(.secondary) }
                ForEach(APIToken.sorted(tokens)) { token in
                    VStack(alignment: .leading, spacing: 3) {
                        HStack {
                            Text(token.name ?? token.preview ?? "Token")
                            Spacer()
                            AdminBadge(text: token.statusText, severity: token.isActive ? .ok : .neutral)
                        }
                        Text(tokenDetail(token)).font(.footnote).foregroundStyle(.secondary)
                    }
                    .swipeActions(allowsFullSwipe: false) {
                        if token.isActive && !account.adminReadOnly {
                            Button("Revoke", systemImage: "xmark.circle", role: .destructive) { revoking = token }
                        }
                    }
                }
            } else {
                ProgressView()
            }
        }
    }

    private func tokenDetail(_ token: APIToken) -> String {
        var parts = [token.accessText]
        parts.append(token.expiresAt.map { "Expires \(AdminFormat.day($0))" } ?? "Never expires")
        parts.append(token.lastUsedAt.map { "Used \(AdminFormat.dateTime($0))" } ?? "Never used")
        return parts.joined(separator: " · ")
    }

    private var confirmTitle: String {
        switch confirming {
        case .role: return user?.isAdmin == true ? "Demote to User?" : "Promote to Admin?"
        case .password: return "Reset Password?"
        case .status: return user?.active == true ? "Disable User?" : "Enable User?"
        case .delete: return "Delete User?"
        case nil: return ""
        }
    }

    private func confirmMessage(_ confirmation: Confirmation) -> String {
        let email = user?.email ?? email
        switch confirmation {
        case .role:
            return user?.isAdmin == true
                ? "\(email) will lose access to the administration pages."
                : "\(email) will be able to manage users, settings and backups."
        case .password: return "A temporary password replaces \(email)'s current one. You'll see it once to share with them."
        case .status:
            return user?.active == true
                ? "\(email) won't be able to sign in until you enable the account again."
                : "\(email) will be able to sign in again."
        case .delete:
            return
                "\(email) is signed out at once. All their data, including GPS points, timeline, and settings, is then deleted permanently."
        }
    }

    @ViewBuilder private func confirmButtons(_ confirmation: Confirmation) -> some View {
        switch confirmation {
        case .role:
            Button(user?.isAdmin == true ? "Demote to User" : "Promote to Admin") { Task { await changeRole() } }
        case .password:
            Button("Reset Password", role: .destructive) { Task { await resetPassword() } }
        case .status:
            Button(user?.active == true ? "Disable User" : "Enable User", role: user?.active == true ? .destructive : nil) {
                Task { await toggleActive() }
            }
        case .delete:
            Button("Delete User", role: .destructive) { Task { await deleteUser() } }
        }
        Button("Cancel", role: .cancel) {}
    }

    private func load() async {
        guard let identity = account.identity, let client = account.client else { return }
        await account.loadProfileIfNeeded()
        do {
            let loaded = try await client.adminUser(id: userId)
            guard identity == account.identity else { return }
            user = loaded
            loadFailure = nil
        } catch {
            guard identity == account.identity, !Task.isCancelled else { return }
            account.handle(error)
            loadFailure = error.localizedDescription
            return
        }
        do {
            let page = try await client.userAPITokens(userId: userId)
            guard identity == account.identity else { return }
            tokens = page.items
            tokensFailure = nil
        } catch {
            guard identity == account.identity, !Task.isCancelled else { return }
            tokensFailure = error.localizedDescription
        }
        await followDeletion()
    }

    private func run(_ action: (GeoPulseClient) async throws -> Void) async {
        guard let client = account.client else { return }
        working = true
        defer { working = false }
        do {
            try await action(client)
        } catch {
            account.handle(error)
            actionFailure = error.localizedDescription
        }
    }

    private func changeRole() async {
        guard let current = user else { return }
        let role = current.isAdmin ? "USER" : "ADMIN"
        await run { client in
            try await client.setUserRole(id: userId, role: role)
            user?.role = role
        }
    }

    private func resetPassword() async {
        await run { client in temporaryPassword = try await client.resetUserPassword(id: userId) }
    }

    private func toggleActive() async {
        guard let current = user else { return }
        await run { client in
            try await client.setUserActive(id: userId, active: !current.active)
            user?.active = !current.active
        }
    }

    private func deleteUser() async {
        await run { client in user?.deletion = try await client.deleteUser(id: userId) }
        await followDeletion()
    }

    private func retryDeletion() async {
        await run { client in user?.deletion = try await client.retryUserDeletion(id: userId) }
        await followDeletion()
    }

    /// While the deletion runs, its progress; when it's done, back to the list.
    private func followDeletion() async {
        guard let client = account.client, let deletion = user?.deletion else { return }
        let last = await UserDeletionFollower(client: client, userId: userId).follow(deletion) { next in
            await MainActor.run { user?.deletion = next }
        }
        if last?.isDone == true { dismiss() }
    }

    private func revoke(_ token: APIToken) async {
        await run { client in
            try await client.adminRevokeAPIToken(id: token.id)
            if let index = tokens?.firstIndex(where: { $0.id == token.id }) {
                tokens?[index].status = "REVOKED"
                tokens?[index].revokedAt = .now
            }
        }
    }
}
