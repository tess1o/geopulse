import CoreLocation
import SwiftUI
import TrackerCore

// The web's Geofences page (GeofencesPage.vue), native: rules that watch a rectangle for you or friends who share
// their live location, the enter and leave events they record, and the notification templates that word and deliver
// them. Rules, Events and Templates are the web's three tabs.

/// What the page shows, shared by its sections and editors.
@MainActor
final class GeofencesModel: ObservableObject {
    @Published var rules: [GeofenceRule] = []
    @Published var templates: [GeofenceTemplate] = []
    @Published var capabilities = GeofenceDeliveryCapabilities()
    @Published var friends: [Friend] = []
    @Published var loaded = false
    @Published var failure: String?

    @Published var events: [GeofenceEvent] = []
    @Published var eventsTotal = 0
    @Published var eventsLoaded = false
    @Published var eventsFailure: String?
    @Published var unreadCount = 0
    @Published var filter = GeofenceEventFilter()
    @Published private(set) var loadingEvents = false
    private var nextPage = 0
    private var hasMore = false
    /// Bumped by every reload, so a page that arrives after a newer reload is dropped.
    private var eventsGeneration = 0

    private var account: AccountModel { AccountModel.shared }

    var meId: String? { (account.profile?.userId ?? AppConfig.accountUserId)?.lowercased() }
    var meName: String? { account.profile?.fullName?.nonEmpty ?? account.profile?.email }
    var canLoadMoreEvents: Bool { hasMore && !loadingEvents && eventsFailure == nil }

    func subjectOptions(keeping rule: GeofenceRule?) -> [GeofenceSubjectOption] {
        GeofenceSubjectOption.options(meId: meId, meName: meName, friends: friends, keeping: rule)
    }

    /// Rules, templates, delivery options and friends; the events load with their section.
    func load() async {
        // Who "me" is, for whom a rule watches and the template previews.
        if account.profile == nil { await account.loadProfile() }
        guard let identity = account.identity, let client = account.client else { return }
        do {
            async let rules = client.geofenceRules()
            async let templates = client.geofenceTemplates()
            async let capabilities = client.geofenceDeliveryCapabilities()
            async let unread = client.geofenceUnreadCount()
            // Only for choosing whom a rule watches: the page works without them.
            async let friends = try? client.friends()
            let loaded = try await (rules, templates, capabilities, unread, friends)
            guard identity == account.identity, !Task.isCancelled else { return }
            (self.rules, self.templates, self.capabilities, unreadCount) = (loaded.0, loaded.1, loaded.2, loaded.3)
            self.friends = loaded.4 ?? self.friends
            self.loaded = true
            failure = nil
        } catch {
            guard identity == account.identity, !Task.isCancelled else { return }
            account.handle(error)
            failure = error.localizedDescription
        }
    }

    // MARK: Rules

    func save(_ draft: GeofenceRuleDraft, editing rule: GeofenceRule?) async throws {
        guard let identity = account.identity, let client = account.client else { throw APIError.signedOut }
        do {
            let saved: GeofenceRule
            if let rule {
                saved = try await client.updateGeofenceRule(id: rule.id, draft)
            } else {
                saved = try await client.createGeofenceRule(draft)
            }
            guard identity == account.identity else { return }
            if let index = rules.firstIndex(where: { $0.id == saved.id }) { rules[index] = saved } else { rules.append(saved) }
        } catch {
            account.handle(error)
            throw error
        }
    }

    func setStatus(_ rule: GeofenceRule, _ status: GeofenceRuleStatus) async throws {
        guard let identity = account.identity, let client = account.client else { throw APIError.signedOut }
        do {
            let saved = try await client.setGeofenceRule(rule, status: status)
            guard identity == account.identity else { return }
            if let index = rules.firstIndex(where: { $0.id == saved.id }) { rules[index] = saved }
        } catch {
            account.handle(error)
            throw error
        }
    }

    func delete(_ rule: GeofenceRule) async throws {
        guard let identity = account.identity, let client = account.client else { throw APIError.signedOut }
        do {
            try await client.deleteGeofenceRule(id: rule.id)
            guard identity == account.identity else { return }
            rules.removeAll { $0.id == rule.id }
        } catch {
            account.handle(error)
            throw error
        }
    }

    // MARK: Templates

    func save(_ draft: GeofenceTemplateDraft, editing template: GeofenceTemplate?) async throws {
        guard let identity = account.identity, let client = account.client else { throw APIError.signedOut }
        do {
            if let template {
                _ = try await client.updateGeofenceTemplate(id: template.id, draft, capabilities: capabilities)
            } else {
                _ = try await client.createGeofenceTemplate(draft, capabilities: capabilities)
            }
            // Making one the default unsets the old default on the server: reload them all.
            let templates = try await client.geofenceTemplates()
            guard identity == account.identity else { return }
            self.templates = templates
        } catch {
            account.handle(error)
            throw error
        }
    }

    func delete(_ template: GeofenceTemplate) async throws {
        guard let identity = account.identity, let client = account.client else { throw APIError.signedOut }
        do {
            try await client.deleteGeofenceTemplate(id: template.id)
            // Rules that used it fall back to the default: their template ids are cleared.
            let rules = try await client.geofenceRules()
            guard identity == account.identity else { return }
            templates.removeAll { $0.id == template.id }
            self.rules = rules
        } catch {
            account.handle(error)
            throw error
        }
    }

    func rulesUsing(_ template: GeofenceTemplate) -> [GeofenceRule] {
        rules.filter { $0.enterTemplateId == template.id || $0.leaveTemplateId == template.id }
    }

    // MARK: Events

    /// The first page again, for a new filter, a pull to refresh, or a change elsewhere.
    func reloadEvents() async {
        eventsGeneration += 1
        nextPage = 0
        hasMore = false
        eventsFailure = nil
        loadingEvents = false
        await loadEvents()
    }

    func loadMoreEvents() async {
        guard canLoadMoreEvents else { return }
        await loadEvents()
    }

    private func loadEvents() async {
        guard !loadingEvents, let identity = account.identity, let client = account.client else { return }
        let generation = eventsGeneration
        let page = nextPage
        loadingEvents = true
        defer { if generation == eventsGeneration { loadingEvents = false } }
        do {
            async let result = client.geofenceEvents(filter, page: page)
            async let unread = client.geofenceUnreadCount()
            let (events, count) = try await (result, unread)
            guard identity == account.identity, generation == eventsGeneration else { return }
            // Events can arrive while scrolling, shifting the pages: an event already listed isn't listed twice.
            let known = Set(self.events.map(\.id))
            self.events = page == 0 ? events.items : self.events + events.items.filter { !known.contains($0.id) }
            eventsTotal = events.totalElements
            unreadCount = count
            hasMore = events.hasMore
            nextPage = page + 1
            eventsLoaded = true
            eventsFailure = nil
        } catch {
            guard identity == account.identity, generation == eventsGeneration, !(error is CancellationError) else { return }
            account.handle(error)
            eventsFailure = error.localizedDescription
        }
    }

    func markSeen(_ event: GeofenceEvent) async throws {
        guard !event.seen, let identity = account.identity, let client = account.client else { return }
        do {
            let updated = try await client.markGeofenceEventSeen(id: event.id)
            guard identity == account.identity else { return }
            replace(updated)
            unreadCount = max(0, unreadCount - 1)
        } catch {
            account.handle(error)
            throw error
        }
    }

    func markAllSeen() async throws {
        guard let identity = account.identity, let client = account.client else { return }
        do {
            _ = try await client.markAllGeofenceEventsSeen()
            guard identity == account.identity else { return }
            unreadCount = 0
            // With "Unread only" every listed event goes.
            await reloadEvents()
        } catch {
            account.handle(error)
            throw error
        }
    }

    private func replace(_ event: GeofenceEvent) {
        guard let index = events.firstIndex(where: { $0.id == event.id }) else { return }
        if filter.unreadOnly && event.seen {
            events.remove(at: index)
            eventsTotal = max(0, eventsTotal - 1)
        } else {
            events[index] = event
        }
    }
}

struct GeofencesView: View {
    enum Section: String, CaseIterable, Identifiable {
        case rules, events, templates
        var id: String { rawValue }
    }

    @EnvironmentObject private var account: AccountModel
    @StateObject private var model = GeofencesModel()
    @State private var section = Section.rules
    @State private var ruleEditor: RuleTarget?
    @State private var templateEditor: TemplateTarget?
    @State private var openEvent: Int64?
    @State private var deletingRule: GeofenceRule?
    @State private var deletingTemplate: GeofenceTemplate?
    @State private var failure: String?
    #if DEBUG
    @State private var debugShown = false
    #endif

    struct RuleTarget: Identifiable {
        let id = UUID()
        var rule: GeofenceRule?
    }

    struct TemplateTarget: Identifiable {
        let id = UUID()
        var template: GeofenceTemplate?
    }

    var body: some View {
        LoadingState(failure: model.failure, loaded: model.loaded, retry: model.load) {
            VStack(spacing: 0) {
                Picker("Section", selection: $section) {
                    Text("Rules").tag(Section.rules)
                    Text(model.unreadCount > 0 ? "Events (\(model.unreadCount.formatted()))" : "Events").tag(Section.events)
                    Text("Templates").tag(Section.templates)
                }
                .pickerStyle(.segmented)
                .padding(.horizontal)
                .padding(.bottom, 8)
                switch section {
                case .rules: rulesList
                case .events: eventsList
                case .templates: templatesList
                }
            }
            .background(Color(.systemGroupedBackground))
        }
        .navigationTitle("Geofences")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar { toolbar }
        .task(id: account.identity) {
            await model.load()
            #if DEBUG
            debugOpen()
            #endif
        }
        .task(id: section) {
            if section == .events && !model.eventsLoaded { await model.reloadEvents() }
        }
        .onChange(of: model.filter) { _, _ in Task { await model.reloadEvents() } }
        .sheet(item: $ruleEditor) { target in
            GeofenceRuleEditor(rule: target.rule, model: model)
        }
        .sheet(item: $templateEditor) { target in
            GeofenceTemplateEditor(template: target.template, model: model)
        }
        .navigationDestination(item: $openEvent) { id in
            GeofenceEventDetail(eventId: id, model: model)
        }
        .confirmationDialog(
            deletingRule.map { "Delete \u{201C}\($0.name)\u{201D}?" } ?? "",
            isPresented: Binding(
                get: { deletingRule != nil }, set: { if !$0 { deletingRule = nil } }), titleVisibility: .visible,
            presenting: deletingRule
        ) { rule in
            Button("Delete Rule", role: .destructive) { run { try await model.delete(rule) } }
        } message: { _ in
            Text("It stops watching the area. Its events stay in the list.")
        }
        .confirmationDialog(
            deletingTemplate.map { "Delete \u{201C}\($0.name)\u{201D}?" } ?? "",
            isPresented: Binding(
                get: { deletingTemplate != nil }, set: { if !$0 { deletingTemplate = nil } }), titleVisibility: .visible,
            presenting: deletingTemplate
        ) { template in
            Button("Delete Template", role: .destructive) { run { try await model.delete(template) } }
        } message: { template in
            let users = model.rulesUsing(template).count
            Text(
                users == 0
                    ? "No rule uses it."
                    : "\(users == 1 ? "1 rule uses" : "\(users) rules use") it; \(users == 1 ? "it" : "they") will use the default template instead."
            )
        }
        .saveFailure($failure, title: "Couldn't Change Geofences")
    }

    // MARK: Toolbar

    @ToolbarContentBuilder
    private var toolbar: some ToolbarContent {
        ToolbarItemGroup(placement: .primaryAction) {
            switch section {
            case .rules:
                Button("New Rule", systemImage: "plus") { ruleEditor = RuleTarget() }
                    .disabled(!model.loaded)
            case .templates:
                Button("New Template", systemImage: "plus") { templateEditor = TemplateTarget() }
                    .disabled(!model.loaded)
            case .events:
                eventFilterMenu
                Menu("More", systemImage: "ellipsis.circle") {
                    Button("Mark All as Seen", systemImage: "checkmark.circle") { run { try await model.markAllSeen() } }
                        .disabled(model.unreadCount == 0)
                    Button("Refresh", systemImage: "arrow.clockwise") { Task { await model.reloadEvents() } }
                }
            }
        }
    }

    // MARK: Rules

    /// A refresh that failed after the page had loaded.
    @ViewBuilder
    private var refreshFailure: some View {
        if let failure = model.failure {
            SwiftUI.Section {
                FieldProblem(text: failure)
                Button("Try Again") { Task { await model.load() } }
            }
        }
    }

    private var rulesList: some View {
        List {
            refreshFailure
            if !model.rules.isEmpty {
                SwiftUI.Section {
                    GeofenceRulesMap(rules: model.rules, selectedId: nil, height: 240) { id in
                        ruleEditor = RuleTarget(rule: model.rules.first { $0.id == id })
                    }
                    .listRowInsets(EdgeInsets())
                } footer: {
                    Text("Tap an area to edit its rule.")
                }
            }
            if model.rules.isEmpty {
                ContentUnavailableView {
                    Label("No Geofences", systemImage: "square.dashed")
                } description: {
                    Text(
                        "A rule watches an area for you or friends who share their live location with you, and records when they enter or leave it."
                    )
                } actions: {
                    Button("New Rule") { ruleEditor = RuleTarget() }.buttonStyle(.borderedProminent)
                }
                .listRowBackground(Color.clear)
            } else {
                SwiftUI.Section("Rules") {
                    ForEach(model.rules.sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }) { rule in
                        Button {
                            ruleEditor = RuleTarget(rule: rule)
                        } label: {
                            GeofenceRuleRow(rule: rule, templates: model.templates)
                        }
                        .buttonStyle(.plain)
                        .swipeActions(edge: .trailing, allowsFullSwipe: false) {
                            Button("Delete", systemImage: "trash", role: .destructive) { deletingRule = rule }
                            pauseButton(rule).tint(rule.isActive ? .orange : .green)
                        }
                        .contextMenu {
                            Button("Edit…", systemImage: "pencil") { ruleEditor = RuleTarget(rule: rule) }
                            pauseButton(rule)
                            Divider()
                            Button("Delete…", systemImage: "trash", role: .destructive) { deletingRule = rule }
                        }
                    }
                }
            }
        }
        .listStyle(.insetGrouped)
        .refreshable { await model.load() }
    }

    private func pauseButton(_ rule: GeofenceRule) -> some View {
        Button(rule.isActive ? "Pause" : "Resume", systemImage: rule.isActive ? "pause.circle" : "play.circle") {
            run { try await model.setStatus(rule, rule.isActive ? .paused : .active) }
        }
    }

    // MARK: Events

    private var eventsList: some View {
        List {
            if model.filter.isFiltered {
                SwiftUI.Section {
                    HStack {
                        Label(filterSummary, systemImage: "line.3.horizontal.decrease.circle.fill")
                            .font(.subheadline)
                        Spacer()
                        Button("Clear") { model.filter = GeofenceEventFilter() }.font(.subheadline)
                    }
                }
            }
            if let failure = model.eventsFailure {
                SwiftUI.Section {
                    FieldProblem(text: failure)
                    Button("Try Again") { Task { await model.reloadEvents() } }
                }
            }
            if !model.eventsLoaded && model.eventsFailure == nil {
                ProgressView().frame(maxWidth: .infinity).listRowBackground(Color.clear)
            } else if model.events.isEmpty && model.eventsFailure == nil {
                ContentUnavailableView(
                    model.filter.isFiltered ? "No Matching Events" : "No Events Yet", systemImage: "bell",
                    description: Text(
                        model.filter.isFiltered
                            ? "No event matches these filters."
                            : "Events appear here when someone a rule watches enters or leaves its area.")
                )
                .listRowBackground(Color.clear)
            } else if !model.events.isEmpty {
                SwiftUI.Section {
                    ForEach(model.events) { event in
                        Button {
                            openEvent = event.id
                        } label: {
                            GeofenceEventRow(event: event)
                        }
                        .buttonStyle(.plain)
                        .swipeActions(edge: .trailing) {
                            if !event.seen {
                                Button("Mark as Seen", systemImage: "checkmark.circle") { run { try await model.markSeen(event) } }
                                    .tint(.blue)
                            }
                        }
                        .contextMenu {
                            if !event.seen {
                                Button("Mark as Seen", systemImage: "checkmark.circle") { run { try await model.markSeen(event) } }
                            }
                        }
                    }
                    if model.canLoadMoreEvents || model.loadingEvents {
                        // Keyed by the count: after each page the row asks for the next one.
                        ProgressView().frame(maxWidth: .infinity)
                            .task(id: model.events.count) { await model.loadMoreEvents() }
                    }
                } footer: {
                    Text(model.eventsTotal == 1 ? "1 event" : "\(model.eventsTotal.formatted()) events")
                }
            }
        }
        .listStyle(.insetGrouped)
        .refreshable { await model.reloadEvents() }
    }

    private var eventFilterMenu: some View {
        Menu {
            Toggle("Unread Only", isOn: $model.filter.unreadOnly)
            Picker("Period", selection: $model.filter.period) {
                ForEach(GeofenceEventFilter.Period.allCases, id: \.self) { Text($0.title).tag($0) }
            }
            Picker("Event", selection: $model.filter.eventType) {
                Text("Enter and Leave").tag(nil as GeofenceEventType?)
                Text("Enter").tag(Optional(GeofenceEventType.enter))
                Text("Leave").tag(Optional(GeofenceEventType.leave))
            }
            Picker("Person", selection: $model.filter.subjectId) {
                Text("Everyone").tag(nil as String?)
                ForEach(model.subjectOptions(keeping: nil)) { option in
                    Text(option.isMe ? "\(option.name) (Me)" : option.name).tag(Optional(option.id))
                }
            }
            Picker("Order", selection: $model.filter.newestFirst) {
                Text("Newest First").tag(true)
                Text("Oldest First").tag(false)
            }
            if model.filter.isFiltered {
                Button("Clear Filters", systemImage: "xmark.circle") { model.filter = GeofenceEventFilter() }
            }
        } label: {
            Label(
                "Filter",
                systemImage: model.filter.isFiltered
                    ? "line.3.horizontal.decrease.circle.fill" : "line.3.horizontal.decrease.circle")
        }
    }

    private var filterSummary: String {
        let filter = model.filter
        let person = filter.subjectId.flatMap { id in model.subjectOptions(keeping: nil).first { $0.id == id }?.name }
        return [
            filter.unreadOnly ? "Unread" : nil, filter.period == .all ? nil : filter.period.title,
            filter.eventType.map { $0 == .enter ? "Enter" : "Leave" }, person
        ]
        .compactMap { $0 }.joined(separator: " · ")
    }

    // MARK: Templates

    private var templatesList: some View {
        List {
            refreshFailure
            if model.templates.isEmpty {
                ContentUnavailableView {
                    Label("No Templates", systemImage: "envelope")
                } description: {
                    Text(
                        "Without a template, events are only listed here. A template words the notification and sends it to the GeoPulse inbox, through Apprise, or both."
                    )
                } actions: {
                    Button("New Template") { templateEditor = TemplateTarget() }.buttonStyle(.borderedProminent)
                }
                .listRowBackground(Color.clear)
            } else {
                SwiftUI.Section {
                    ForEach(model.templates) { template in
                        Button {
                            templateEditor = TemplateTarget(template: template)
                        } label: {
                            GeofenceTemplateRow(template: template, appriseEnabled: model.capabilities.appriseEnabled)
                        }
                        .buttonStyle(.plain)
                        .swipeActions(edge: .trailing, allowsFullSwipe: false) {
                            Button("Delete", systemImage: "trash", role: .destructive) { deletingTemplate = template }
                        }
                        .contextMenu {
                            Button("Edit…", systemImage: "pencil") { templateEditor = TemplateTarget(template: template) }
                            Button("Delete…", systemImage: "trash", role: .destructive) { deletingTemplate = template }
                        }
                    }
                } footer: {
                    Text("A rule uses the template chosen for the event, or else the default for enter or leave.")
                }
            }
            if !model.capabilities.appriseEnabled {
                SwiftUI.Section {
                } footer: {
                    Text("Apprise isn't turned on on this server, so notifications only go to the GeoPulse inbox.")
                }
            }
        }
        .listStyle(.insetGrouped)
        .refreshable { await model.load() }
    }

    // MARK: Actions

    private func run(_ action: @escaping () async throws -> Void) {
        Task {
            do { try await action() } catch is CancellationError {} catch { failure = error.localizedDescription }
        }
    }

    #if DEBUG
    /// Screenshots: `-debugGeofences events|templates|rule|newRule|area|template|event`.
    private func debugOpen() {
        guard !debugShown else { return }
        debugShown = true
        switch UserDefaults.standard.string(forKey: "debugGeofences") {
        case "events": section = .events
        case "templates": section = .templates
        case "rule", "area": ruleEditor = RuleTarget(rule: model.rules.first)
        case "newRule": ruleEditor = RuleTarget()
        case "template": templateEditor = TemplateTarget(template: model.templates.first)
        case "event":
            section = .events
            Task {
                await model.reloadEvents()
                openEvent = model.events.first?.id
            }
        default: break
        }
    }
    #endif
}

// MARK: - Rows

struct GeofenceRuleRow: View {
    let rule: GeofenceRule
    let templates: [GeofenceTemplate]

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            Image(systemName: rule.isActive ? "square.dashed" : "pause")
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(.white)
                .frame(width: 30, height: 30)
                .background(
                    Color(
                        rule.isActive
                            ? GeoPulseMapView.Coordinator.geofenceColor
                            : GeoPulseMapView.Coordinator.geofencePausedColor),
                    in: RoundedRectangle(cornerRadius: 7, style: .continuous))
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(rule.name).foregroundStyle(Color(.label)).lineLimit(1)
                    if !rule.isActive { Tag(text: "Paused", tint: .gray) }
                }
                Text(rule.subjectsSummary).font(.subheadline).foregroundStyle(Color(.secondaryLabel)).lineLimit(2)
                Text(details).font(.footnote).foregroundStyle(Color(.tertiaryLabel)).lineLimit(2)
            }
            Spacer(minLength: 0)
        }
        .padding(.vertical, 2)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }

    private var details: String {
        var parts = [rule.eventsSummary.nonEmpty ?? "No events"]
        parts.append(rule.cooldownSeconds > 0 ? "Cooldown \(GeofenceText.cooldown(rule.cooldownSeconds))" : "No cooldown")
        for type in GeofenceEventType.allCases where type == .enter ? rule.monitorEnter : rule.monitorLeave {
            parts.append(
                "\(type == .enter ? "Enter" : "Leave"): \(GeofenceTemplateChoice.title(rule.templateId(for: type), for: type, in: templates))"
            )
        }
        return parts.joined(separator: " · ")
    }
}

struct GeofenceEventRow: View {
    let event: GeofenceEvent

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            GeofenceEventIcon(type: event.eventType)
            VStack(alignment: .leading, spacing: 3) {
                Text(event.headline)
                    .font(.body.weight(event.seen ? .regular : .semibold))
                    .foregroundStyle(Color(.label))
                    .lineLimit(2)
                Text(Formatting.dayAndTime(event.occurredAt, in: Formatting.calendar))
                    .font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                if let message = event.message?.nonEmpty {
                    Text(message).font(.footnote).foregroundStyle(Color(.tertiaryLabel)).lineLimit(2)
                }
                if let status = event.deliveryStatus, status == .failed || status == .pending {
                    Tag(text: GeofenceText.delivery(status), tint: status == .failed ? .red : .blue)
                }
            }
            Spacer(minLength: 0)
            if !event.seen {
                Circle().fill(Color.accentColor).frame(width: 10, height: 10).padding(.top, 6)
                    .accessibilityLabel("Unread")
            }
        }
        .padding(.vertical, 2)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}

struct GeofenceEventIcon: View {
    let type: GeofenceEventType

    var body: some View {
        Image(systemName: type == .enter ? "arrow.down.right" : "arrow.up.left")
            .font(.subheadline.weight(.bold))
            .foregroundStyle(.white)
            .frame(width: 30, height: 30)
            .background(type == .enter ? Color.green : Color.orange, in: Circle())
            .accessibilityLabel(type == .enter ? "Entered" : "Left")
    }
}

struct GeofenceTemplateRow: View {
    let template: GeofenceTemplate
    let appriseEnabled: Bool

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            Image(systemName: "envelope.fill")
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(.white)
                .frame(width: 30, height: 30)
                .background(template.enabled ? Color.indigo : Color.gray, in: RoundedRectangle(cornerRadius: 7, style: .continuous))
            VStack(alignment: .leading, spacing: 4) {
                Text(template.name).foregroundStyle(Color(.label)).lineLimit(1)
                Text(channels).font(.subheadline).foregroundStyle(Color(.secondaryLabel)).lineLimit(1)
                let tags = [template.defaultForEnter ? "Default for Enter" : nil, template.defaultForLeave ? "Default for Leave" : nil]
                    .compactMap { $0 }
                if !tags.isEmpty || !template.enabled {
                    HStack(spacing: 6) {
                        ForEach(tags, id: \.self) { Tag(text: $0, tint: .indigo) }
                        if !template.enabled { Tag(text: "Disabled", tint: .gray) }
                    }
                }
            }
            Spacer(minLength: 0)
        }
        .padding(.vertical, 2)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }

    private var channels: String {
        let external = template.hasExternalRoute ? template.routeSummary : nil
        return [template.sendInApp ? "Inbox" : nil, external].compactMap { $0 }.joined(separator: " + ").nonEmpty ?? "Nowhere"
    }
}

// MARK: - Map

/// Every rule's rectangle on a map.
struct GeofenceRulesMap: View {
    let rules: [GeofenceRule]
    var selectedId: Int64?
    /// The rule being edited, drawn from its draft instead.
    var editing: (id: Int64?, bounds: GeofenceBounds?)?
    var point: CLLocationCoordinate2D?
    let height: CGFloat
    var onSelect: (Int64) -> Void = { _ in }
    @ObservedObject private var account = AccountModel.shared

    var body: some View {
        GeoPulseMapView(
            style: MapStyle(profile: account.profile, server: AppConfig.serverURL), content: content,
            layers: MapLayers(path: false, stays: false), onSelectGeofence: onSelect
        )
        .frame(height: height)
    }

    private var content: MapContent {
        var content = MapContent()
        var fences = rules.filter { editing == nil || $0.id != editing?.id }.compactMap { rule in
            rule.bounds.map {
                GeofenceText.mapFence(
                    id: rule.id, $0, active: rule.isActive && editing == nil,
                    selected: rule.id == selectedId)
            }
        }
        if let editing, let bounds = editing.bounds {
            fences.append(GeofenceText.mapFence(id: editing.id ?? 0, bounds, active: true, selected: true))
        }
        content.geofences = fences
        if let point { content.dots = [MapContent.Dot(coordinate: point, kind: .used)] }
        // The rule being edited (or the selected one and the point), else all of them.
        let focused = fences.filter(\.selected)
        content.focus = (focused.isEmpty ? fences : focused).flatMap(GeofenceText.corners) + (point.map { [$0] } ?? [])
        content.focusCloseUp = 16
        content.refitWhenPanelMoves = false
        content.focusId = GeofenceText.focusId(content.focus)
        return content
    }
}

enum GeofenceText {
    static func cooldown(_ seconds: Int) -> String {
        let formatter = DateComponentsFormatter()
        formatter.allowedUnits = [.day, .hour, .minute, .second]
        formatter.maximumUnitCount = 2
        formatter.unitsStyle = .abbreviated
        return formatter.string(from: TimeInterval(seconds)) ?? "\(seconds)s"
    }

    static func delivery(_ status: GeofenceDeliveryStatus) -> String {
        switch status {
        case .pending: "Sending"
        case .sent: "Sent"
        case .failed: "Not Delivered"
        case .skipped: "Not Sent"
        }
    }

    /// "About 320 × 210 m", or km.
    static func size(_ bounds: GeofenceBounds) -> String {
        let size = bounds.size
        let width = Formatting.shortDistance(size.width)
        let height = Formatting.shortDistance(size.height)
        return "About \(width) × \(height)"
    }

    static func mapFence(id: Int64, _ bounds: GeofenceBounds, active: Bool, selected: Bool) -> MapContent.Geofence {
        MapContent.Geofence(
            id: id, south: bounds.south, west: bounds.west, north: bounds.north, east: bounds.east,
            active: active, selected: selected)
    }

    static func corners(_ fence: MapContent.Geofence) -> [CLLocationCoordinate2D] {
        [
            CLLocationCoordinate2D(latitude: fence.north, longitude: fence.west),
            CLLocationCoordinate2D(latitude: fence.south, longitude: fence.east)
        ]
    }

    /// The same framing keeps the same id, so the map only moves when what it frames changes.
    static func focusId(_ coordinates: [CLLocationCoordinate2D]) -> UUID {
        var hasher = Hasher()
        for coordinate in coordinates {
            hasher.combine(coordinate.latitude)
            hasher.combine(coordinate.longitude)
        }
        let value = UInt64(bitPattern: Int64(hasher.finalize()))
        var bytes = [UInt8](repeating: 0, count: 16)
        for index in 0..<8 { bytes[index] = UInt8((value >> (UInt64(index) * 8)) & 0xFF) }
        return UUID(
            uuid: (
                bytes[0], bytes[1], bytes[2], bytes[3], bytes[4], bytes[5], bytes[6], bytes[7],
                bytes[8], bytes[9], bytes[10], bytes[11], bytes[12], bytes[13], bytes[14], bytes[15]
            ))
    }
}
