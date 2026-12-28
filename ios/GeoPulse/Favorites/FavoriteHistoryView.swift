import SwiftUI
import TrackerCore

// A favorite's history, like the web's "Periods for …" dialog: the versions of one place over time, each with its
// own details. Changing a period moves the date it shares with its neighbour (or leaves a gap); every change
// sends the history's revision, and GeoPulse rebuilds the affected part of the timeline in the background.

struct FavoriteHistoryView: View {
    let historyId: String
    let focus: Int64?
    let startDeleting: Bool
    @ObservedObject var model: TimelineModel
    /// The Favorites page's queue: in queue mode, changes wait there instead of being saved.
    @ObservedObject private var queue: FavoritesModel
    private let hasQueue: Bool
    @State private var history: FavoriteHistory?
    @State private var failure: String?
    @State private var editing: FavoritePlace?
    @State private var editingDates: FavoriteVersion?
    @State private var applyingAgain: FavoriteVersion?
    @State private var deleting: FavoriteVersion?
    @State private var deletingAll = false
    @State private var working = false
    @State private var error: String?
    @State private var openedDelete = false
    @Environment(\.timelineNavigation) private var navigation

    private var calendar: Calendar { model.calendar }

    init(historyId: String, focus: Int64?, startDeleting: Bool, model: TimelineModel, queue: FavoritesModel? = nil) {
        self.historyId = historyId
        self.focus = focus
        self.startDeleting = startDeleting
        self.model = model
        _queue = ObservedObject(wrappedValue: queue ?? FavoritesModel())
        hasQueue = queue != nil
    }

    /// Changes go to the queue.
    private var queueing: Bool { hasQueue && queue.queueMode }

    /// A waiting change of this place that moves dates: no other may join it.
    private var structuralPending: Bool { queueing && queue.queue.structuralItem(historyId: historyId) != nil }

    var body: some View {
        List {
            if let history {
                Section {
                    Text("Each period has its own name and details. Stays keep the details that applied when they happened.")
                        .font(.subheadline)
                        .foregroundStyle(Color(.secondaryLabel))
                        .listRowBackground(Color.clear)
                        .listRowInsets(EdgeInsets(top: 4, leading: 4, bottom: 4, trailing: 4))
                }
                if model.rebuild != nil {
                    Section { RebuildBanner(rebuild: model.rebuild).listRowInsets(EdgeInsets()) }
                }
                if queueing {
                    let waiting = queue.queue.items.filter { $0.historyId == historyId }
                    Section {
                        ForEach(waiting) { item in
                            QueueRow(item: item, queue: queue.queue, favorites: queue.favorites, calendar: calendar)
                                .swipeActions { Button("Remove", role: .destructive) { queue.queue.remove(item.id) } }
                        }
                        if waiting.isEmpty {
                            Text("Changes here wait in the queue until you save it on the Favorites page.")
                                .font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                        }
                    } header: {
                        Text("Waiting to Save")
                    } footer: {
                        if structuralPending {
                            Text("Only one date change per place can wait at a time. Save it or remove it to change other dates.")
                        }
                    }
                }
                Section {
                    ForEach(Array(history.rows.enumerated()), id: \.offset) { _, row in
                        switch row {
                        case let .version(version): versionRow(version, in: history)
                        case let .gap(from, until): GapRow(from: from, until: until, calendar: calendar)
                        }
                    }
                } header: {
                    Text(history.versions.count == 1 ? "1 Period" : "\(history.versions.count) Periods")
                } footer: {
                    Text("Tap a period to change it.")
                }
                Section {
                    Button(
                        history.versions.count == 1 ? "Delete Favorite" : "Delete Favorite and All Its Periods",
                        role: .destructive
                    ) { deletingAll = true }
                    .disabled(structuralPending)
                } footer: {
                    Text("Its stays get their address names again, and GeoPulse updates your timeline.")
                }
            } else if let failure {
                ContentUnavailableView {
                    Label("Couldn't load the periods", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(failure)
                } actions: {
                    Button("Try Again") { Task { await load() } }
                }
                .listRowBackground(Color.clear)
            } else {
                ProgressView().frame(maxWidth: .infinity).listRowBackground(Color.clear)
            }
        }
        .listStyle(.insetGrouped)
        .navigationTitle(history?.ordered.last?.name ?? "Periods")
        .navigationBarTitleDisplayMode(.inline)
        .disabled(working)
        .overlay { if working { ProgressView().controlSize(.large) } }
        .refreshable { await load() }
        .task {
            await load()
            // Deleting a favorite with other periods from the Timeline: its choices right away.
            if startDeleting, !openedDelete, let focus, let version = history?.versions.first(where: { $0.id == focus }) {
                openedDelete = true
                deleting = version
            }
            #if DEBUG
            // Screenshots: `-debugHistorySheet dates|again|edit` opens that sheet for the focused period.
            if let sheet = UserDefaults.standard.string(forKey: "debugHistorySheet"), let history,
                let version = history.versions.first(where: { $0.id == focus })
            {
                switch sheet {
                case "dates": editingDates = version
                case "again": applyingAgain = version
                case "edit": editing = version.favorite(historyId: history.id, revision: history.revision)
                case "deleteAll": perform(.deleteHistory(history))
                default: break
                }
            }
            #endif
        }
        .sheet(item: $editing) { favorite in
            EditFavoriteSheet(favorite: favorite, calendar: calendar) { name, city, country, scope in
                // The revision now: after "changed elsewhere" the history was loaded again.
                var current = favorite
                current.historyRevision = history?.revision ?? favorite.historyRevision
                let details = FavoriteDetails(name: name, city: city, country: country)
                if let change = FavoriteChange.details(details, of: current, scope: scope) { try await run(change) }
            }
        }
        .sheet(item: $editingDates) { version in
            if let history {
                FavoritePeriodSheet(version: version, history: history, calendar: calendar) { changes in
                    try await run(.periods(changes, historyId: history.id, revision: history.revision))
                }
            }
        }
        .sheet(item: $applyingAgain) { version in
            if let history {
                ApplyAgainSheet(version: version, history: history, calendar: calendar) { at in
                    try await run(.resume(version, at: at, historyId: history.id, revision: history.revision))
                }
            }
        }
        .confirmationDialog(
            deleteTitle, isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
            titleVisibility: .visible, presenting: deleting
        ) { version in
            deleteChoices(version)
        } message: { _ in
            Text(
                history?.versions.count == 1
                    ? "Its stays get their address names again, and GeoPulse updates your timeline."
                    : "Other periods stay as they are. Stays in this period are matched again using your other favorites or address names.")
        }
        .confirmationDialog(
            "Delete \"\(history?.ordered.last?.name ?? "this favorite")\"?", isPresented: $deletingAll,
            titleVisibility: .visible
        ) {
            Button(
                history?.versions.count == 1 ? "Delete Favorite" : "Delete All \(history?.versions.count ?? 0) Periods",
                role: .destructive
            ) {
                if let history { perform(.deleteHistory(history)) }
            }
        } message: {
            Text("Its stays get their address names again, and GeoPulse updates your timeline.")
        }
        .alert("Couldn't change the favorite", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(error ?? "")
        }
    }

    private func versionRow(_ version: FavoriteVersion, in history: FavoriteHistory) -> some View {
        Menu {
            Button("Edit Details…", systemImage: "pencil") {
                editing = version.favorite(historyId: history.id, revision: history.revision)
            }
            Button("Change Dates…", systemImage: "calendar") { editingDates = version }
                .disabled(structuralPending)
            if history.canApplyAgain(version) {
                Button("Apply Again From…", systemImage: "arrow.uturn.forward") { applyingAgain = version }
                    .disabled(structuralPending)
            }
            Button("Show Its Stays", systemImage: "clock.arrow.circlepath") {
                navigation.open(.place(PlaceRef(kind: .favorite, id: version.id)))
            }
            Divider()
            Button(
                history.versions.count == 1 ? "Delete…" : "Remove This Period…", systemImage: "trash",
                role: .destructive
            ) { deleting = version }
            .disabled(structuralPending)
        } label: {
            HistoryRowLabel(version: version, history: history, calendar: calendar, current: false, chevron: true)
        }
        .listRowBackground(version.id == focus ? Color.accentColor.opacity(0.14) : Color(.secondarySystemGroupedBackground))
        .swipeActions {
            if !structuralPending {
                Button("Remove", systemImage: "trash", role: .destructive) { deleting = version }
            }
        }
    }

    private var deleteTitle: String {
        guard let version = deleting else { return "" }
        if history?.versions.count == 1 { return "Delete \"\(version.name)\"?" }
        return "Remove \(version.name) (\(FavoriteHistoryText.period(version, calendar: calendar).lowercasedFirst))?"
    }

    @ViewBuilder
    private func deleteChoices(_ version: FavoriteVersion) -> some View {
        if let history, let previous = history.predecessor(of: version) {
            Button("Use \(previous.name) for These Dates Instead") {
                perform(.undo(version, historyId: history.id, revision: history.revision))
            }
        }
        Button(history?.versions.count == 1 ? "Delete Favorite" : "Remove Only This Period", role: .destructive) {
            if let history { perform(.delete(version.favorite(historyId: history.id, revision: history.revision))) }
        }
    }

    // MARK: Loading and changes

    private func load() async {
        guard let client = AccountModel.shared.client else {
            failure = APIError.signedOut.localizedDescription
            return
        }
        do {
            apply(try await client.favoriteHistory(id: historyId))
            failure = nil
        } catch {
            AccountModel.shared.handle(error)
            if history == nil { failure = error.localizedDescription }
        }
    }

    private func apply(_ updated: FavoriteHistory) {
        history = updated
        // Nothing left of the place: back to the Timeline (its pages are gone too).
        if updated.versions.isEmpty { navigation.close() }
    }

    /// A change from a sheet: the sheet shows the error and stays open. In queue mode it waits in the queue.
    private func run(_ change: FavoriteChange) async throws {
        do {
            if queueing {
                try await queue.perform(change)
                return
            }
            let result = try await model.changeFavorites { try await $0.apply(change) }
            if let updated = result.histories?.first(where: { $0.id == historyId }) { apply(updated) } else { await load() }
        } catch {
            // Changed elsewhere: show the current periods, so the next try sends their revision.
            if case .http(409, _, _) = error as? APIError { await load() }
            throw FavoriteHistoryText.Failure(error)
        }
    }

    /// A change from a dialog: errors in an alert.
    private func perform(_ change: FavoriteChange) {
        working = true
        Task {
            defer { working = false }
            do { try await run(change) } catch { self.error = error.localizedDescription }
        }
    }
}

// MARK: - Rows

/// "Bakery                    Current"
/// "From 10 Mar 2026"
/// "Replaced by Shop on 30 Mar 2026"
struct HistoryRowLabel: View {
    let version: FavoriteVersion
    let history: FavoriteHistory
    let calendar: Calendar
    /// The period the page shows.
    var current = false
    var chevron = false

    var body: some View {
        HStack(spacing: 10) {
            VStack(alignment: .leading, spacing: 3) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(version.name).font(.body.weight(.semibold)).foregroundStyle(Color(.label)).lineLimit(2)
                    Spacer(minLength: 4)
                    Tag(text: FavoriteHistoryText.statusName(version), tint: FavoriteHistoryText.tint(version))
                }
                Text(FavoriteHistoryText.period(version, calendar: calendar))
                    .font(.subheadline)
                    .foregroundStyle(Color(.secondaryLabel))
                if let successor = history.successor(of: version) {
                    // The date is in the period above: only who takes over.
                    HStack(spacing: 4) {
                        Image(systemName: "arrow.turn.down.right")
                        Text("Then \(successor.name)")
                    }
                    .font(.caption)
                    .foregroundStyle(Color(.secondaryLabel))
                }
                if current {
                    Text("Shown on this page").font(.caption.weight(.medium)).foregroundStyle(Color.accentColor)
                }
            }
            // A menu's label centers its text otherwise.
            .multilineTextAlignment(.leading)
            .frame(maxWidth: .infinity, alignment: .leading)
            if chevron {
                Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(Color(.tertiaryLabel))
            }
        }
        .padding(.vertical, 6)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}

/// No version applies between two periods.
struct GapRow: View {
    let from: Date
    let until: Date
    let calendar: Calendar

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Image(systemName: "pause.circle")
            Text("No saved name applies from \(Formatting.bound(from, in: calendar)) until \(Formatting.bound(until, in: calendar)).")
        }
        .font(.footnote)
        .foregroundStyle(Color(.secondaryLabel))
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.vertical, 6)
    }
}

// MARK: - Changing dates

/// When one period starts and stops applying, and what that does to its neighbours.
struct FavoritePeriodSheet: View {
    let version: FavoriteVersion
    let history: FavoriteHistory
    let calendar: Calendar
    var onSave: ([FavoriteHistoryRules.PeriodPlan.Change]) async throws -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var noStart: Bool
    @State private var start: Date
    @State private var noEnd: Bool
    @State private var end: Date
    @State private var movePrevious = true
    @State private var moveNext = true
    @State private var saving = false
    @State private var error: String?

    init(
        version: FavoriteVersion, history: FavoriteHistory, calendar: Calendar,
        onSave: @escaping ([FavoriteHistoryRules.PeriodPlan.Change]) async throws -> Void
    ) {
        self.version = version
        self.history = history
        self.calendar = calendar
        self.onSave = onSave
        let today = calendar.startOfDay(for: Date())
        _noStart = State(initialValue: version.validFrom == nil)
        _start = State(
            initialValue: version.validFrom
                ?? version.validUntil.map { calendar.date(byAdding: .day, value: -1, to: calendar.startOfDay(for: $0)) ?? $0 } ?? today)
        _noEnd = State(initialValue: version.validUntil == nil)
        _end = State(
            initialValue: version.validUntil
                ?? calendar.date(byAdding: .day, value: 1, to: calendar.startOfDay(for: max(version.validFrom ?? today, today))) ?? today)
    }

    private var plan: FavoriteHistoryRules.PeriodPlan {
        FavoriteHistoryRules.planPeriod(
            of: version, in: history, from: noStart ? nil : start, until: noEnd ? nil : end,
            movePrevious: movePrevious, moveNext: moveNext)
    }

    var body: some View {
        let plan = plan
        NavigationStack {
            Form {
                Section {
                    Toggle("No Start", isOn: $noStart)
                    if !noStart { DatePicker("Starts", selection: $start) }
                    if let previous = plan.previous, shrinksStart {
                        Picker("Before It", selection: $movePrevious) {
                            Text("Move \(previous.name)’s End Too").tag(true)
                            Text("Leave a Gap").tag(false)
                        }
                        .pickerStyle(.inline)
                        .labelsHidden()
                    }
                } header: {
                    Text("Starts")
                } footer: {
                    if let problem = plan.startProblem {
                        Text(FavoriteHistoryText.problem(problem)).foregroundStyle(.red)
                    } else if let previous = plan.previous, !noStart, !shrinksStart || movePrevious {
                        Text("Takes over from \(previous.name).")
                    }
                }
                Section {
                    Toggle("No End", isOn: $noEnd)
                    if !noEnd { DatePicker("Stops Applying", selection: $end) }
                    if let next = plan.next, shrinksEnd {
                        Picker("After It", selection: $moveNext) {
                            Text("Move \(next.name)’s Start Too").tag(true)
                            Text("Leave a Gap").tag(false)
                        }
                        .pickerStyle(.inline)
                        .labelsHidden()
                    }
                } header: {
                    Text("Stops Applying")
                } footer: {
                    if let problem = plan.endProblem {
                        Text(FavoriteHistoryText.problem(problem)).foregroundStyle(.red)
                    } else if !noEnd {
                        Text(
                            "Stays from this moment on get another name"
                                + (plan.next.map { !shrinksEnd || moveNext ? ": \($0.name) takes over." : "." } ?? "."))
                    }
                }
                if !plan.changes.isEmpty {
                    Section {
                        ForEach(plan.changes, id: \.after.id) { change in
                            VStack(alignment: .leading, spacing: 3) {
                                Text(change.after.name).font(.subheadline.weight(.semibold))
                                Text(FavoriteHistoryText.period(change.before, calendar: calendar))
                                    .strikethrough()
                                    .foregroundStyle(Color(.secondaryLabel))
                                Text(FavoriteHistoryText.period(change.after, calendar: calendar))
                            }
                            .font(.subheadline)
                        }
                    } header: {
                        Text("What Changes")
                    } footer: {
                        Text(FavoriteHistoryText.rebuild(FavoriteHistoryRules.rebuild(for: plan.changes), calendar: calendar))
                    }
                }
            }
            .environment(\.timeZone, calendar.timeZone)
            .environment(\.locale, Formatting.locale)
            .navigationTitle(version.name)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() }.disabled(saving) }
                ToolbarItem(placement: .confirmationAction) {
                    if saving {
                        ProgressView()
                    } else {
                        Button("Save") { save(plan.changes) }.disabled(!plan.isValid)
                    }
                }
            }
            .disabled(saving)
            .interactiveDismissDisabled(saving || !plan.changes.isEmpty)
            .alert("Couldn't change the dates", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {
                Button("OK", role: .cancel) {}
            } message: {
                Text(error ?? "")
            }
        }
    }

    /// The start moves later while a previous period shares it: move that one's end too, or leave a gap.
    private var shrinksStart: Bool {
        guard !noStart, let old = version.validFrom else { return false }
        return start > old && !FavoriteHistoryRules.same(start, old)
    }

    private var shrinksEnd: Bool {
        guard !noEnd, let old = version.validUntil else { return false }
        return end < old && !FavoriteHistoryRules.same(end, old)
    }

    private func save(_ changes: [FavoriteHistoryRules.PeriodPlan.Change]) {
        saving = true
        Task {
            defer { saving = false }
            do {
                try await onSave(changes)
                dismiss()
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}

/// An ended period applies again from a date on, until the next period starts.
struct ApplyAgainSheet: View {
    let version: FavoriteVersion
    let calendar: Calendar
    var onSave: (Date) async throws -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var at: Date
    @State private var saving = false
    @State private var error: String?
    /// The next period after the end, if any: the copy applies until then.
    private let next: FavoriteVersion?

    init(version: FavoriteVersion, history: FavoriteHistory, calendar: Calendar, onSave: @escaping (Date) async throws -> Void) {
        self.version = version
        self.calendar = calendar
        self.onSave = onSave
        let end = version.validUntil ?? Date()
        next = history.ordered.first { other in other.id != version.id && other.validFrom.map { $0 >= end } == true }
        _at = State(initialValue: end)
    }

    /// Only free time: from the end until just before the next period starts.
    private var range: ClosedRange<Date> {
        let lower = version.validUntil ?? .distantPast
        guard let start = next?.validFrom else { return lower...Date.distantFuture }
        return lower...max(lower, start.addingTimeInterval(-60))
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    DatePicker("From", selection: $at, in: range)
                } footer: {
                    Text(
                        "\(version.name) applies again from then "
                            + (next.map { "until \($0.name) starts on \(Formatting.bound($0.validFrom ?? Date(), in: calendar))." }
                                ?? "with no end.")
                            + " GeoPulse updates your timeline from that date.")
                }
            }
            .environment(\.timeZone, calendar.timeZone)
            .environment(\.locale, Formatting.locale)
            .navigationTitle("Apply Again")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() }.disabled(saving) }
                ToolbarItem(placement: .confirmationAction) {
                    if saving { ProgressView() } else { Button("Save") { save() } }
                }
            }
            .disabled(saving)
            .alert("Couldn't apply it again", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {
                Button("OK", role: .cancel) {}
            } message: {
                Text(error ?? "")
            }
        }
        .presentationDetents([.medium])
    }

    private func save() {
        saving = true
        Task {
            defer { saving = false }
            do {
                try await onSave(at)
                dismiss()
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}

// MARK: - Words

/// The web's wording for periods and their status.
enum FavoriteHistoryText {
    static func period(_ version: FavoriteVersion, calendar: Calendar) -> String {
        period(from: version.validFrom, until: version.validUntil, calendar: calendar)
    }

    static func period(_ favorite: FavoritePlace, calendar: Calendar) -> String {
        period(from: favorite.validFrom, until: favorite.validUntil, calendar: calendar)
    }

    static func period(from: Date?, until: Date?, calendar: Calendar) -> String {
        switch (from, until) {
        case (nil, nil): return "No date limits"
        case let (from?, nil): return "From \(Formatting.bound(from, in: calendar))"
        case let (nil, until?): return "Stops applying \(Formatting.bound(until, in: calendar))"
        case let (from?, until?):
            return "\(Formatting.bound(from, in: calendar)) – stops applying \(Formatting.bound(until, in: calendar))"
        }
    }

    /// "Since 16 Mar 2026", "Replaced by Bakery on 10 Mar 2026", "Starts on 1 Apr 2026"…
    static func status(_ version: FavoriteVersion, in history: FavoriteHistory, calendar: Calendar, now: Date = Date()) -> String? {
        if let from = version.validFrom, now < from { return "Starts on \(Formatting.bound(from, in: calendar))" }
        guard let until = version.validUntil else {
            return version.validFrom.map { "Since \(Formatting.bound($0, in: calendar))" }
        }
        let date = Formatting.bound(until, in: calendar)
        let past = until <= now
        if let successor = history.successor(of: version) {
            return past ? "Replaced by \(successor.name) on \(date)" : "Will be replaced by \(successor.name) on \(date)"
        }
        return past ? "Ended on \(date)" : "Ends on \(date)"
    }

    static func statusName(_ version: FavoriteVersion) -> String {
        switch FavoriteHistoryRules.status(of: version) {
        case .active: return "Current"
        case .scheduled: return "Scheduled"
        case .past: return "Past"
        }
    }

    static func tint(_ version: FavoriteVersion) -> Color {
        switch FavoriteHistoryRules.status(of: version) {
        case .active: return .green
        case .scheduled: return .blue
        case .past: return Color(.secondaryLabel)
        }
    }

    static func problem(_ problem: FavoriteHistoryRules.PeriodProblem) -> String {
        switch problem {
        case .order: return "The start must be before the end."
        case let .sharedClear(name): return "\(name) shares this date. Change or remove \(name) first."
        case let .emptyNeighbor(name): return "\(name) would have no time left; remove it instead."
        case let .overlap(name): return "\(name) applies then. Change or remove \(name) first."
        }
    }

    static func rebuild(_ rebuild: FavoriteHistoryRules.Rebuild, calendar: Calendar) -> String {
        switch rebuild {
        case .nothing: return ""
        case .all: return "GeoPulse updates your whole timeline in the background."
        case let .from(date): return "GeoPulse updates your timeline from \(Formatting.bound(date, in: calendar)) in the background."
        }
    }

    /// A refused change in words.
    struct Failure: LocalizedError {
        let errorDescription: String?

        init(_ error: Error) {
            var code: String?
            if case let .http(_, value, _) = error as? APIError { code = value }
            switch code {
            case "FAVORITE_HISTORY_CHANGED":
                errorDescription = "This place was changed elsewhere. Its periods are loaded again; check them and try again."
            case "FAVORITE_PERIOD_CONFLICT", "FAVORITE_PERIOD_INVALID":
                errorDescription = "These dates overlap another period of this place, or another period applies then."
            default:
                errorDescription = error.localizedDescription
            }
        }
    }
}
