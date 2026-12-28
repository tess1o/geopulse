import SwiftUI
import TrackerCore

// MARK: - Audit logs

/// Audit Logs (AdminAuditLogsPage.vue): administrative actions, newest first, filtered by action, target, dates and
/// admin email. Tap an entry for its details.
struct AdminAuditLogsView: View {
    @EnvironmentObject private var account: AccountModel
    @State private var entries: [AuditLogEntry] = []
    @State private var loaded = false
    @State private var page = 0
    @State private var hasMore = false
    @State private var total = 0
    @State private var filter = AuditLogFilter()
    @State private var loading = false
    @State private var loadFailure: String?
    @State private var showingFilters = false

    var body: some View {
        LoadingState(failure: loadFailure, loaded: loaded, retry: { await load(reset: true) }) {
            List {
                if !filter.isEmpty {
                    Section {
                        Button("Clear Filters", systemImage: "line.3.horizontal.decrease.circle.fill") { filter = AuditLogFilter() }
                    }
                }
                let shown = entries.filter(filter.matches)
                Section {
                    if shown.isEmpty { Text("No audit logs found.").foregroundStyle(.secondary) }
                    ForEach(shown) { entry in
                        NavigationLink {
                            AuditLogDetailView(entry: entry)
                        } label: {
                            AuditLogRow(entry: entry)
                        }
                        .onAppear { if entry.id == entries.last?.id, hasMore { Task { await load(reset: false) } } }
                    }
                    if loading && !entries.isEmpty {
                        HStack {
                            Spacer()
                            ProgressView()
                            Spacer()
                        }
                    }
                } footer: {
                    if total > 0 { Text(total == 1 ? "1 entry" : "\(total.formatted()) entries") }
                }
            }
            .listStyle(.insetGrouped)
            .refreshable { await load(reset: true) }
        }
        .navigationTitle("Audit Logs")
        .task(id: ServerFilter(filter)) { await load(reset: true) }
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button(
                    "Filters",
                    systemImage: filter.isEmpty
                        ? "line.3.horizontal.decrease.circle"
                        : "line.3.horizontal.decrease.circle.fill"
                ) { showingFilters = true }
            }
        }
        .sheet(isPresented: $showingFilters) { AuditLogFilterSheet(filter: $filter) }
    }

    /// The parts the server filters (the email is matched here).
    private struct ServerFilter: Equatable {
        var actionType: String?, targetType: String?, from: Date?, to: Date?
        init(_ filter: AuditLogFilter) {
            actionType = filter.actionType
            targetType = filter.targetType
            from = filter.from
            to = filter.to
        }
    }

    private func load(reset: Bool) async {
        guard !loading || reset, let identity = account.identity, let client = account.client else { return }
        await account.loadProfileIfNeeded()
        loading = true
        defer { loading = false }
        do {
            let result = try await client.auditLogs(filter, page: reset ? 0 : page + 1, calendar: Formatting.calendar)
            guard identity == account.identity, !Task.isCancelled else { return }
            entries = reset ? result.items : entries + result.items.filter { item in !entries.contains { $0.id == item.id } }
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
}

private struct AuditLogRow: View {
    let entry: AuditLogEntry

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(alignment: .firstTextBaseline) {
                Text(entry.actionTitle)
                Spacer()
                Text(AdminFormat.dateTime(entry.timestamp)).font(.caption).foregroundStyle(.secondary)
            }
            Text([entry.adminEmail, entry.targetType.map(adminEnumTitle), entry.targetId].compactMap { $0 }.joined(separator: " · "))
                .font(.footnote).foregroundStyle(.secondary).lineLimit(2)
        }
    }
}

private struct AuditLogDetailView: View {
    let entry: AuditLogEntry

    var body: some View {
        List {
            Section {
                LabeledContent("Action", value: entry.actionTitle)
                LabeledContent("Timestamp", value: AdminFormat.dateTime(entry.timestamp))
                LabeledContent("Admin", value: entry.adminEmail ?? "—")
                if let id = entry.adminUserId { LabeledContent("Admin User ID", value: id).font(.footnote) }
                LabeledContent("Target Type", value: entry.targetType.map(adminEnumTitle) ?? "—")
                if let target = entry.targetId { LabeledContent("Target ID", value: target) }
                if let ip = entry.ipAddress { LabeledContent("IP Address", value: ip) }
            }
            Section("Details") {
                let details = entry.details ?? [:]
                if details.isEmpty { Text("No additional details available").foregroundStyle(.secondary) }
                ForEach(details.keys.sorted(), id: \.self) { key in
                    VStack(alignment: .leading, spacing: 2) {
                        Text(key).font(.footnote).foregroundStyle(.secondary)
                        Text(details[key]?.description ?? "—").font(.callout.monospaced()).textSelection(.enabled)
                    }
                }
            }
        }
        .listStyle(.insetGrouped)
        .navigationTitle("Audit Entry")
        .navigationBarTitleDisplayMode(.inline)
    }
}

private struct AuditLogFilterSheet: View {
    @Binding var filter: AuditLogFilter
    @Environment(\.dismiss) private var dismiss
    @State private var draft = AuditLogFilter()

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Picker("Action Type", selection: $draft.actionType) {
                        Text("All Actions").tag(String?.none)
                        ForEach(AuditLogFilter.actionTypes, id: \.self) { Text(adminEnumTitle($0)).tag(String?.some($0)) }
                    }
                    Picker("Target Type", selection: $draft.targetType) {
                        Text("All Targets").tag(String?.none)
                        ForEach(AuditLogFilter.targetTypes, id: \.self) { Text(adminEnumTitle($0)).tag(String?.some($0)) }
                    }
                }
                Section("Date Range") {
                    optionalDate("From", date: $draft.from)
                    optionalDate("To", date: $draft.to)
                }
                Section("Admin Email") {
                    TextField("Filter by admin email", text: $draft.adminEmail)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .keyboardType(.emailAddress)
                }
            }
            .environment(\.locale, Formatting.locale)
            .environment(\.timeZone, Formatting.calendar.timeZone)
            .navigationTitle("Filters")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Clear") { draft = AuditLogFilter() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Apply") {
                        filter = draft
                        dismiss()
                    }
                }
            }
            .onAppear { draft = filter }
        }
    }

    private func optionalDate(_ title: String, date: Binding<Date?>) -> some View {
        HStack {
            Toggle(
                title,
                isOn: Binding(
                    get: { date.wrappedValue != nil },
                    set: { date.wrappedValue = $0 ? Formatting.calendar.startOfDay(for: .now) : nil }))
            if let value = date.wrappedValue {
                DatePicker(title, selection: Binding(get: { value }, set: { date.wrappedValue = $0 }), displayedComponents: .date)
                    .labelsHidden()
            }
        }
    }
}

// MARK: - Timeline regeneration campaigns

/// Timeline Regeneration (AdminTimelineRegenerationCampaignsPage.vue): forced rebuilds of every affected user's
/// timeline from a date, with their progress. Create one after a preview of how many users it affects.
struct AdminCampaignsView: View {
    @EnvironmentObject private var account: AccountModel
    @State private var campaigns: [RegenerationCampaign]?
    @State private var loadFailure: String?
    @State private var actionFailure: String?
    @State private var creating = false

    var body: some View {
        LoadingState(failure: loadFailure, loaded: campaigns != nil, retry: load) {
            List {
                if account.adminReadOnly { AdminReadOnlyNote() }
                Section {
                    if campaigns?.isEmpty == true {
                        Text("No timeline regeneration campaigns found.").foregroundStyle(.secondary)
                    }
                    ForEach(campaigns ?? []) { campaign in
                        NavigationLink {
                            CampaignDetailView(campaignId: campaign.id, title: campaign.campaignKey)
                        } label: {
                            CampaignRow(campaign: campaign)
                        }
                        .swipeActions(allowsFullSwipe: false) {
                            if campaign.failedUsers > 0 && !account.adminReadOnly {
                                Button("Retry Failed", systemImage: "arrow.clockwise") { Task { await retry(campaign) } }
                                    .tint(.blue)
                            }
                        }
                    }
                } footer: {
                    Text("A campaign rebuilds the timeline of every user with GPS data at or after its date. Users see its reason.")
                }
            }
            .listStyle(.insetGrouped)
            .refreshable { await load() }
        }
        .navigationTitle("Timeline Regeneration")
        .task(id: account.identity) {
            await load()
            // Follow active campaigns while the page is open.
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(5))
                if campaigns?.contains(where: { $0.status == "ACTIVE" }) == true { await load() }
            }
        }
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("Create Campaign", systemImage: "plus") { creating = true }
                    .disabled(account.adminReadOnly || campaigns == nil)
            }
        }
        .sheet(isPresented: $creating) {
            CreateCampaignSheet { await load() }
        }
        .saveFailure($actionFailure, title: "Couldn't Retry")
    }

    private func load() async {
        guard let identity = account.identity, let client = account.client else { return }
        await account.loadProfileIfNeeded()
        do {
            let loaded = try await client.regenerationCampaigns()
            guard identity == account.identity else { return }
            campaigns = loaded.sorted { ($0.createdAt ?? .distantPast) > ($1.createdAt ?? .distantPast) }
            loadFailure = nil
        } catch {
            guard identity == account.identity, !Task.isCancelled else { return }
            account.handle(error)
            if campaigns == nil { loadFailure = error.localizedDescription }
        }
    }

    private func retry(_ campaign: RegenerationCampaign) async {
        guard let client = account.client else { return }
        do {
            _ = try await client.retryRegenerationCampaign(id: campaign.id)
            await load()
        } catch {
            account.handle(error)
            actionFailure = error.localizedDescription
        }
    }
}

private func campaignSeverity(_ status: String) -> AdminSeverity {
    switch status {
    case "ACTIVE": return .info
    case "COMPLETED": return .ok
    default: return .neutral
    }
}

private struct CampaignRow: View {
    let campaign: RegenerationCampaign

    var body: some View {
        VStack(alignment: .leading, spacing: 5) {
            HStack {
                Text(campaign.campaignKey).lineLimit(1)
                Spacer()
                AdminBadge(text: adminEnumTitle(campaign.status), severity: campaignSeverity(campaign.status))
            }
            ProgressView(value: campaign.fraction)
                .tint(campaign.failedUsers > 0 ? .orange : .accentColor)
            Text(summary).font(.footnote).foregroundStyle(.secondary)
        }
        .padding(.vertical, 2)
    }

    private var summary: String {
        var parts = ["\(campaign.processed) / \(campaign.totalUsers) processed"]
        if campaign.failedUsers > 0 { parts.append("\(campaign.failedUsers) failed") }
        parts.append("From \(AdminFormat.day(campaign.affectedFrom))")
        if let source = campaign.source { parts.append(adminEnumTitle(source)) }
        return parts.joined(separator: " · ")
    }
}

private struct CampaignDetailView: View {
    let campaignId: String
    let title: String
    @EnvironmentObject private var account: AccountModel
    @State private var details: RegenerationCampaignDetails?
    @State private var loadFailure: String?
    @State private var actionFailure: String?
    @State private var retrying = false

    var body: some View {
        LoadingState(failure: loadFailure, loaded: details != nil, retry: load) {
            if let details { content(details) }
        }
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
        .task(id: account.identity) {
            await load()
            while !Task.isCancelled, details?.campaign.status == "ACTIVE" {
                try? await Task.sleep(for: .seconds(5))
                await load()
            }
        }
        .saveFailure($actionFailure, title: "Couldn't Retry")
    }

    private func content(_ details: RegenerationCampaignDetails) -> some View {
        let campaign = details.campaign
        let users = (details.inProgressUsers ?? []) + (details.failedUsers ?? [])
        return List {
            Section {
                LabeledContent("Status") { AdminBadge(text: adminEnumTitle(campaign.status), severity: campaignSeverity(campaign.status)) }
                LabeledContent("Source", value: campaign.source.map(adminEnumTitle) ?? "—")
                LabeledContent("Affected From", value: AdminFormat.dateTime(campaign.affectedFrom))
                LabeledContent("Created", value: AdminFormat.dateTime(campaign.createdAt))
                LabeledContent("Updated", value: AdminFormat.dateTime(campaign.updatedAt))
                if let completed = campaign.completedAt { LabeledContent("Done", value: AdminFormat.dateTime(completed)) }
            }
            if let reason = campaign.reason, !reason.isEmpty {
                Section("Reason") { Text(reason) }
            }
            Section("Affected Users") {
                ProgressView(value: campaign.fraction)
                LabeledContent("Total", value: campaign.totalUsers.formatted())
                LabeledContent("Pending", value: campaign.pendingUsers.formatted())
                LabeledContent("Running", value: campaign.runningUsers.formatted())
                LabeledContent("Completed", value: campaign.completedUsers.formatted())
                LabeledContent("Failed", value: campaign.failedUsers.formatted())
                LabeledContent("Skipped", value: campaign.skippedUsers.formatted())
            }
            Section {
                if users.isEmpty { Text("No users are running, waiting to retry or failed.").foregroundStyle(.secondary) }
                ForEach(users) { user in
                    VStack(alignment: .leading, spacing: 3) {
                        HStack {
                            Text(user.email ?? user.fullName ?? "User").lineLimit(1)
                            Spacer()
                            AdminBadge(text: adminEnumTitle(user.status), severity: user.status == "FAILED" ? .problem : .info)
                        }
                        Text(
                            ["\(user.attempts ?? 0) attempts", user.nextAttemptAt.map { "Next \(AdminFormat.dateTime($0))" }]
                                .compactMap { $0 }.joined(separator: " · ")
                        )
                        .font(.footnote).foregroundStyle(.secondary)
                        if let error = user.lastError { Text(error).font(.footnote).foregroundStyle(.red).lineLimit(4) }
                    }
                }
                if campaign.failedUsers > 0 && !account.adminReadOnly {
                    Button("Retry Failed Users", systemImage: "arrow.clockwise") { Task { await retry() } }
                        .disabled(retrying)
                }
            } header: {
                Text("Running, Retrying and Failed Users")
            }
        }
        .listStyle(.insetGrouped)
        .refreshable { await load() }
    }

    private func load() async {
        guard let identity = account.identity, let client = account.client else { return }
        await account.loadProfileIfNeeded()
        do {
            let loaded = try await client.regenerationCampaign(id: campaignId)
            guard identity == account.identity else { return }
            details = loaded
            loadFailure = nil
        } catch {
            guard identity == account.identity, !Task.isCancelled else { return }
            account.handle(error)
            if details == nil { loadFailure = error.localizedDescription }
        }
    }

    private func retry() async {
        guard let client = account.client else { return }
        retrying = true
        defer { retrying = false }
        do {
            _ = try await client.retryRegenerationCampaign(id: campaignId)
            await load()
        } catch {
            account.handle(error)
            actionFailure = error.localizedDescription
        }
    }
}

private struct CreateCampaignSheet: View {
    let created: () async -> Void
    @EnvironmentObject private var account: AccountModel
    @Environment(\.dismiss) private var dismiss
    @State private var draft = RegenerationCampaignDraft()
    @State private var preview: RegenerationPreview?
    @State private var previewedDate: Date?
    @State private var previewing = false
    @State private var saving = false
    @State private var confirming = false
    @State private var failure: String?

    private var previewMatches: Bool { preview != nil && previewedDate == draft.affectedFrom }

    var body: some View {
        NavigationStack {
            Form {
                Section("Campaign Key") {
                    TextField("july-12-timeline-repair", text: $draft.campaignKey)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                }
                Section {
                    DatePicker(
                        "Regenerate From", selection: $draft.affectedFrom, in: ...Date.now,
                        displayedComponents: [.date, .hourAndMinute])
                    Button {
                        Task { await runPreview() }
                    } label: {
                        HStack {
                            Text("Run Preview")
                            Spacer()
                            if previewing {
                                ProgressView()
                            } else if previewMatches, let preview {
                                Text(preview.affectedUsers == 1 ? "1 user" : "\(preview.affectedUsers.formatted()) users")
                                    .foregroundStyle(.secondary)
                            }
                        }
                    }
                    .disabled(previewing)
                } footer: {
                    Text(
                        previewMatches
                            ? "These users have GPS data at or after the selected time."
                            : "Preview required: it counts users with GPS data at or after the selected time.")
                }
                Section {
                    TextField("Explain why timelines must be regenerated", text: $draft.reason, axis: .vertical)
                        .lineLimit(3...8)
                } header: {
                    Text("Reason")
                } footer: {
                    Text("Users will see this message.")
                }
                if let failure { Section { FieldProblem(text: failure) } }
            }
            .environment(\.locale, Formatting.locale)
            .environment(\.timeZone, Formatting.calendar.timeZone)
            .disabled(saving)
            .navigationTitle("Create Campaign")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    if saving {
                        ProgressView()
                    } else {
                        Button("Review") { confirming = true }
                            .disabled(draft.problem != nil || !previewMatches)
                    }
                }
            }
            .confirmationDialog("Confirm Timeline Regeneration", isPresented: $confirming, titleVisibility: .visible) {
                Button("Create Campaign", role: .destructive) { Task { await create() } }
                Button("Cancel", role: .cancel) {}
            } message: {
                Text(
                    "The timelines of \(preview?.affectedUsers ?? 0) users are rebuilt from \(AdminFormat.dateTime(draft.affectedFrom)). "
                        + "Users see the reason you gave.")
            }
        }
        .interactiveDismissDisabled(saving)
    }

    private func runPreview() async {
        guard let client = account.client else { return }
        previewing = true
        defer { previewing = false }
        let date = draft.affectedFrom
        do {
            preview = try await client.previewRegenerationCampaign(affectedFrom: date)
            previewedDate = date
            failure = nil
        } catch {
            account.handle(error)
            failure = error.localizedDescription
        }
    }

    private func create() async {
        guard let client = account.client else { return }
        saving = true
        defer { saving = false }
        do {
            _ = try await client.createRegenerationCampaign(draft)
            await created()
            dismiss()
        } catch {
            account.handle(error)
            failure = error.localizedDescription
        }
    }
}

// MARK: - Backups

/// Backups & Restore (AdminFullBackupSection.vue): the backup password, a backup now, the schedule and health alerts,
/// the backups in the server's folder, and restoring one. Downloading and uploading backup files and the settings
/// export are on the web.
struct AdminBackupsView: View {
    @EnvironmentObject private var account: AccountModel
    @EnvironmentObject private var router: AppRouter
    @State private var config: AdminBackupConfig?
    @State private var saved: AdminBackupConfig?
    @State private var files: [AdminBackupFile] = []
    @State private var status: AdminBackupStatus?
    @State private var loadFailure: String?
    @State private var actionFailure: String?
    @State private var settingPassword = false
    @State private var runningNow = false
    @State private var savingConfig = false
    @State private var deleting: AdminBackupFile?
    @State private var restoring: AdminBackupFile?
    @State private var restoreStarted = false

    var body: some View {
        LoadingState(failure: loadFailure, loaded: config != nil, retry: load) {
            if let config { content(config) }
        }
        .navigationTitle("Backups & Restore")
        .task(id: account.identity) {
            await load()
            // Progress of a running backup or restore.
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(status?.isRunning == true || runningNow ? 2 : 15))
                await loadStatus()
            }
        }
        .sheet(isPresented: $settingPassword) {
            BackupPasswordSheet(configured: config?.passwordConfigured == true) { password in
                guard let client = account.client else { throw APIError.signedOut }
                let updated = try await client.setBackupPassword(password)
                config?.passwordConfigured = updated.passwordConfigured
                saved?.passwordConfigured = updated.passwordConfigured
            }
        }
        .sheet(item: $restoring) { file in
            RestoreBackupSheet(file: file) { password in
                guard let client = account.client else { throw APIError.signedOut }
                try await client.restoreBackupFile(file.fileName, password: password)
                restoreStarted = true
                await loadStatus()
            }
        }
        .alert(
            "Delete Backup?", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
            presenting: deleting
        ) { file in
            Button("Delete", role: .destructive) { Task { await delete(file) } }
            Button("Cancel", role: .cancel) {}
        } message: { file in
            Text("\(file.fileName) is deleted from the server's backup folder.")
        }
        .saveFailure($actionFailure, title: "Couldn't Complete")
    }

    private var busy: Bool { status?.isRunning == true || runningNow }

    @ViewBuilder private func content(_ current: AdminBackupConfig) -> some View {
        Form {
            Section {
                Label(
                    current.passwordConfigured ? "A backup password is set" : "No backup password is set",
                    systemImage: current.passwordConfigured ? "lock.fill" : "lock.open"
                )
                .foregroundStyle(current.passwordConfigured ? Color(.label) : .orange)
                Button(current.passwordConfigured ? "Change Password" : "Set Password", systemImage: "key") { settingPassword = true }
                    .disabled(busy)
            } header: {
                Text("Backup Password")
            } footer: {
                Text("Full backups are encrypted with this password. You need it to restore. Changing it affects new backups only.")
            }

            statusSection

            Section {
                Button {
                    Task { await runNow() }
                } label: {
                    HStack {
                        Label("Back Up Now", systemImage: "externaldrive.badge.plus")
                        Spacer()
                        if runningNow { ProgressView() }
                    }
                }
                .disabled(busy || !current.passwordConfigured)
            } footer: {
                Text(
                    current.passwordConfigured
                        ? "Writes a full encrypted backup to the server's backup folder."
                        : "Set a backup password first.")
            }

            scheduleSections

            Section {
                if files.isEmpty { Text("No backups in the backup folder yet.").foregroundStyle(.secondary) }
                ForEach(files.sorted { ($0.lastModifiedAt ?? .distantPast) > ($1.lastModifiedAt ?? .distantPast) }) { file in
                    VStack(alignment: .leading, spacing: 3) {
                        Text(file.fileName).font(.callout).lineLimit(2)
                        Text("\(AdminFormat.bytes(file.sizeBytes)) · \(AdminFormat.dateTime(file.lastModifiedAt))")
                            .font(.footnote).foregroundStyle(.secondary)
                    }
                    .swipeActions(allowsFullSwipe: false) {
                        Button("Delete", systemImage: "trash", role: .destructive) { deleting = file }
                        Button("Restore", systemImage: "clock.arrow.circlepath") { restoring = file }
                            .tint(.orange)
                    }
                    .contextMenu {
                        Button("Restore…", systemImage: "clock.arrow.circlepath") { restoring = file }
                        Button("Delete", systemImage: "trash", role: .destructive) { deleting = file }
                    }
                    .disabled(busy)
                }
            } header: {
                Text("Backups on the Server")
            } footer: {
                Text("Swipe a backup to restore or delete it. Restoring replaces all data newer than the backup and signs everyone out.")
            }

            Section {
                Button {
                    router.openWeb("/app/admin/backups")
                } label: {
                    LibraryRow("Download, Upload & Settings Export", icon: "arrow.up.arrow.down", tint: .gray, web: true)
                }
                .buttonStyle(.plain)
            }
        }
        .refreshable { await load() }
    }

    @ViewBuilder private var statusSection: some View {
        if let status {
            if status.isRunning || restoreStarted {
                Section(status.restoreRunning == true || restoreStarted ? "Restore in Progress" : "Backup in Progress") {
                    if let percent = status.progressPercent {
                        ProgressView(value: Double(min(max(percent, 0), 100)), total: 100)
                    } else {
                        ProgressView()
                    }
                    Text(
                        restoreStarted && status.restoreRunning != true
                            ? "Restoration is being prepared in the background. GeoPulse stays available, but data newer than this backup is replaced when it activates, and everyone is signed out."
                            : status.progressText
                    )
                    .font(.footnote).foregroundStyle(.secondary)
                    if let file = status.fileName { Text(file).font(.footnote) }
                    if let bytes = status.bytesWritten, bytes > 0 {
                        Text("\(AdminFormat.bytes(bytes)) written").font(.footnote).foregroundStyle(.secondary)
                    }
                }
            } else if status.preparationFailed {
                Section("Restore Preparation Failed") {
                    FieldProblem(text: status.error ?? status.message?.fallback ?? "The restore could not be prepared.")
                    Text("The original database is still active.").font(.footnote).foregroundStyle(.secondary)
                }
            } else if let result = status.lastResult {
                Section {
                    Label(result.text, systemImage: result.failed ? "exclamationmark.circle.fill" : "checkmark.circle.fill")
                        .foregroundStyle(result.failed ? .red : .green)
                        .font(.footnote)
                }
            }
            if status.activationRetryable {
                Section("Restore Waiting") {
                    FieldProblem(text: status.error ?? "Activating the restored data failed. Retry it or discard the prepared restore.")
                    Button("Retry Activation", systemImage: "arrow.clockwise") { Task { await restoreAction(retry: true) } }
                    Button("Discard Prepared Restore", systemImage: "trash", role: .destructive) {
                        Task { await restoreAction(retry: false) }
                    }
                }
            }
        }
    }

    @ViewBuilder private var scheduleSections: some View {
        if let binding = Binding($config) {
            Section {
                Toggle("Scheduled Backups", isOn: binding.scheduledEnabled)
                LabeledContent("Schedule (cron)") {
                    TextField("0 0 3 * * ?", text: binding.scheduledCron)
                        .multilineTextAlignment(.trailing)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                }
                LabeledContent("Folder") {
                    TextField("/backups", text: binding.localPath)
                        .multilineTextAlignment(.trailing)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                }
                Stepper("Keep \(binding.wrappedValue.retentionCount) Backups", value: binding.retentionCount, in: 1...365)
                Stepper(
                    "Timeout \(binding.wrappedValue.operationTimeoutMinutes) min", value: binding.operationTimeoutMinutes,
                    in: 1...1440, step: 5)
            } header: {
                Text("Schedule & Storage")
            } footer: {
                Text("Quartz cron: seconds, minutes, hours, day, month, weekday. Scheduled backups need a backup password.")
            }
            Section {
                Stepper(
                    binding.wrappedValue.healthMaxAgeDays == 0
                        ? "Don't Warn"
                        : "Warn After \(binding.wrappedValue.healthMaxAgeDays) Days", value: binding.healthMaxAgeDays, in: 0...365)
                Toggle("Send External Alert", isOn: binding.healthAppriseEnabled)
                    .disabled(binding.wrappedValue.healthMaxAgeDays == 0)
                if binding.wrappedValue.healthAppriseEnabled {
                    Picker("Apprise Routing", selection: binding.healthAppriseRoutingMode) {
                        Text("Destination URLs").tag("URLS")
                        Text("Config Key & Tag").tag("KEY_TAG")
                    }
                    if binding.wrappedValue.healthAppriseRoutingMode == "KEY_TAG" {
                        TextField("Config key", text: binding.healthAppriseConfigKey)
                            .textInputAutocapitalization(.never).autocorrectionDisabled()
                        TextField("Tag (optional)", text: binding.healthAppriseTag)
                            .textInputAutocapitalization(.never).autocorrectionDisabled()
                    } else {
                        TextField("Destination URLs", text: binding.healthAppriseDestination, axis: .vertical)
                            .textInputAutocapitalization(.never).autocorrectionDisabled()
                    }
                }
            } header: {
                Text("Health Alerts")
            } footer: {
                Text("The overview warns when the latest backup is older than this.")
            }
            if config != saved {
                Section {
                    if let problem = config?.problem { FieldProblem(text: problem) }
                    Button {
                        Task { await saveConfig() }
                    } label: {
                        HStack {
                            Text("Save Backup Settings")
                            Spacer()
                            if savingConfig { ProgressView() }
                        }
                    }
                    .disabled(savingConfig || config?.problem != nil)
                    Button("Discard Changes", role: .destructive) { config = saved }
                        .disabled(savingConfig)
                }
            }
        }
    }

    private func load() async {
        guard let identity = account.identity, let client = account.client else { return }
        await account.loadProfileIfNeeded()
        do {
            async let loadedConfig = client.backupConfig()
            async let loadedFiles = client.backupFiles()
            let (newConfig, newFiles) = try await (loadedConfig, loadedFiles)
            guard identity == account.identity else { return }
            if config == saved { config = newConfig }
            saved = newConfig
            files = newFiles
            loadFailure = nil
        } catch {
            guard identity == account.identity, !Task.isCancelled else { return }
            account.handle(error)
            if config == nil { loadFailure = error.localizedDescription }
        }
        await loadStatus()
    }

    private func loadStatus() async {
        guard let client = account.client, let next = try? await client.backupStatus() else { return }
        let wasRunning = status?.isRunning == true
        status = next
        if restoreStarted, next.restoreRunning != true, next.state != "PREPARING" { restoreStarted = false }
        if wasRunning && !next.isRunning, let newFiles = try? await client.backupFiles() { files = newFiles }
    }

    private func runNow() async {
        guard let client = account.client else { return }
        runningNow = true
        defer { runningNow = false }
        do {
            let created = try await client.runBackupNow()
            if !files.contains(where: { $0.fileName == created.fileName }) { files.append(created) }
            await load()
        } catch let error as APIError {
            if case .transport = error {
                // A large backup outlasts the request; it goes on on the server and its status shows it.
                await loadStatus()
                return
            }
            account.handle(error)
            actionFailure = error.localizedDescription
        } catch {
            actionFailure = error.localizedDescription
        }
    }

    private func saveConfig() async {
        guard let client = account.client, let current = config else { return }
        savingConfig = true
        defer { savingConfig = false }
        do {
            let updated = try await client.updateBackupConfig(current)
            config = updated
            saved = updated
        } catch {
            account.handle(error)
            actionFailure = error.localizedDescription
        }
    }

    private func delete(_ file: AdminBackupFile) async {
        guard let client = account.client else { return }
        do {
            try await client.deleteBackupFile(file.fileName)
            files.removeAll { $0.fileName == file.fileName }
        } catch {
            account.handle(error)
            actionFailure = error.localizedDescription
        }
    }

    private func restoreAction(retry: Bool) async {
        guard let client = account.client else { return }
        do {
            if retry { try await client.retryPreparedRestore() } else { try await client.discardPreparedRestore() }
            await loadStatus()
        } catch {
            account.handle(error)
            actionFailure = error.localizedDescription
        }
    }
}

private struct BackupPasswordSheet: View {
    let configured: Bool
    let save: (String) async throws -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var password = ""
    @State private var confirmation = ""
    @State private var saving = false
    @State private var failure: String?

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    SecureField("New password", text: $password).textContentType(.newPassword)
                    SecureField("Confirm password", text: $confirmation).textContentType(.newPassword)
                } footer: {
                    Text("At least 12 characters. Keep it safe: a backup can't be restored without it.")
                }
                if let problem = failure ?? (password.isEmpty ? nil : BackupPassword.problem(password, confirmation: confirmation)) {
                    Section { FieldProblem(text: problem) }
                }
            }
            .disabled(saving)
            .navigationTitle(configured ? "Change Password" : "Set Password")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    if saving {
                        ProgressView()
                    } else {
                        Button("Save") { Task { await submit() } }
                            .disabled(BackupPassword.problem(password, confirmation: confirmation) != nil)
                    }
                }
            }
        }
        .interactiveDismissDisabled(saving)
    }

    private func submit() async {
        saving = true
        defer { saving = false }
        do {
            try await save(password)
            dismiss()
        } catch {
            failure = error.localizedDescription
        }
    }
}

private struct RestoreBackupSheet: View {
    let file: AdminBackupFile
    let restore: (String) async throws -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var password = ""
    @State private var understood = false
    @State private var saving = false
    @State private var failure: String?

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    LabeledContent("Backup", value: file.fileName)
                    LabeledContent("Size", value: AdminFormat.bytes(file.sizeBytes))
                    LabeledContent("Created", value: AdminFormat.dateTime(file.lastModifiedAt))
                }
                Section {
                    SecureField("Backup password", text: $password)
                } footer: {
                    Text("The password the backup was made with.")
                }
                Section {
                    Toggle("Replace all data with this backup", isOn: $understood)
                } footer: {
                    Text(
                        "GeoPulse prepares the restore in the background and stays available. When it activates, every change newer than this backup is lost, the backend restarts, and everyone, including you, is signed out."
                    )
                }
                if let failure { Section { FieldProblem(text: failure) } }
            }
            .disabled(saving)
            .navigationTitle("Restore Backup")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    if saving {
                        ProgressView()
                    } else {
                        Button("Restore", role: .destructive) { Task { await submit() } }
                            .disabled(!understood || password.isEmpty || password.count > 1024)
                    }
                }
            }
        }
        .interactiveDismissDisabled(saving)
    }

    private func submit() async {
        saving = true
        defer { saving = false }
        do {
            try await restore(password)
            dismiss()
        } catch {
            failure = error.localizedDescription
        }
    }
}
