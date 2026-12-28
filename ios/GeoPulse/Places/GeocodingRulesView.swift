import SwiftUI
import TrackerCore

/// Normalization rules (Reverse Geocoding → Normalization Rules), like the web's section: each renames a country or a
/// city in the user's addresses. New addresses follow them by themselves; "Apply" changes the saved addresses and
/// favorites, as a background job.
struct NormalizationRulesView: View {
    @ObservedObject var model: GeocodingModel
    @State private var editing: RuleEdit?
    @State private var applying: RuleApply?
    @State private var deleting: NormalizationRule?
    @State private var failure: String?

    struct RuleEdit: Identifiable {
        let id = UUID()
        var rule: NormalizationRule?
    }

    struct RuleApply: Identifiable {
        let id = UUID()
        /// Nil: every rule.
        var rule: NormalizationRule?
    }

    var body: some View {
        List {
            if let rules = model.rules, !rules.isEmpty {
                Section {
                    ForEach(rules) { rule in
                        Button {
                            editing = RuleEdit(rule: rule)
                        } label: {
                            RuleRow(rule: rule)
                        }
                        .buttonStyle(.plain)
                        .swipeActions(edge: .trailing) {
                            Button("Delete", systemImage: "trash", role: .destructive) { deleting = rule }
                            Button("Apply", systemImage: "play") { applying = RuleApply(rule: rule) }.tint(.green)
                        }
                        .contextMenu {
                            Button("Edit…", systemImage: "pencil") { editing = RuleEdit(rule: rule) }
                            Button("Apply…", systemImage: "play") { applying = RuleApply(rule: rule) }
                            Button("Delete", systemImage: "trash", role: .destructive) { deleting = rule }
                        }
                    }
                } footer: {
                    Text(
                        "New addresses follow these rules by themselves. Apply them to change the addresses and favorites you already have."
                    )
                }
                Section {
                    Button("Apply All Rules…", systemImage: "play.fill") { applying = RuleApply() }
                }
            }
            if let failure = model.rulesFailure {
                Section {
                    Label(failure, systemImage: "exclamationmark.triangle").foregroundStyle(.orange)
                    Button("Try Again") { Task { await model.loadRules() } }
                }
            }
        }
        .listStyle(.insetGrouped)
        .overlay {
            if model.rules?.isEmpty == true {
                ContentUnavailableView {
                    Label("No Rules", systemImage: "character.book.closed")
                } description: {
                    Text("A rule renames a country or a city in every address, like \u{201C}Болгарія\u{201D} to \u{201C}Bulgaria\u{201D}.")
                } actions: {
                    Button("Add Rule") { editing = RuleEdit() }.buttonStyle(.borderedProminent)
                }
            } else if model.rules == nil && model.rulesFailure == nil {
                ProgressView()
            }
        }
        .navigationTitle("Normalization Rules")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button("Add Rule", systemImage: "plus") { editing = RuleEdit() }
            }
        }
        .refreshable { await model.loadRules() }
        .sheet(item: $editing) { edit in NormalizationRuleSheet(rule: edit.rule, model: model) }
        .sheet(item: $applying) { apply in ApplyRulesSheet(rule: apply.rule, model: model) }
        .confirmationDialog(
            deleting.map { "Delete \u{201C}\($0.source) → \($0.target)\u{201D}?" } ?? "",
            isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
            titleVisibility: .visible, presenting: deleting
        ) { rule in
            Button("Delete Rule", role: .destructive) {
                Task {
                    do {
                        try await model.writer().deleteNormalizationRule(id: rule.id)
                        await model.loadRules()
                    } catch {
                        AccountModel.shared.handle(error)
                        failure = error.localizedDescription
                    }
                }
            }
        } message: { _ in
            Text("Addresses it already changed keep their names.")
        }
        .alert("Couldn't delete the rule", isPresented: Binding(get: { failure != nil }, set: { if !$0 { failure = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(failure ?? "")
        }
        #if DEBUG
        .onAppear {
            switch UserDefaults.standard.string(forKey: "debugGeocodingRules") {
            case "add": editing = RuleEdit()
            case "apply": applying = RuleApply()
            default: break
            }
        }
        #endif
    }
}

private struct RuleRow: View {
    let rule: NormalizationRule

    var body: some View {
        HStack(spacing: 10) {
            Text(rule.ruleType == .country ? "Country" : "City")
                .font(.caption.weight(.semibold))
                .padding(.horizontal, 8).padding(.vertical, 3)
                .background((rule.ruleType == .country ? Color.blue : Color.purple).opacity(0.2), in: Capsule())
                .foregroundStyle(rule.ruleType == .country ? Color.blue : Color.purple)
            Text(rule.source).foregroundStyle(Color(.label))
            Image(systemName: "arrow.right").font(.footnote.weight(.semibold)).foregroundStyle(Color(.tertiaryLabel))
            Text(rule.target).font(.body.weight(.semibold)).foregroundStyle(Color(.label))
            Spacer(minLength: 0)
        }
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}

/// Adding or changing a rule: a country or a city, from one name to another, with the names already in use offered.
struct NormalizationRuleSheet: View {
    let rule: NormalizationRule?
    @ObservedObject var model: GeocodingModel
    @Environment(\.dismiss) private var dismiss
    @State private var draft = NormalizationRuleDraft()
    @State private var names = DistinctValues()
    @State private var started = false
    @State private var saving = false
    @State private var failure: String?

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Picker("Renames", selection: $draft.kind) {
                        Text("Country").tag(NormalizationRule.Kind.country)
                        Text("City").tag(NormalizationRule.Kind.city)
                    }
                    .pickerStyle(.segmented)
                }
                Section("From") {
                    TextField(draft.kind == .country ? "e.g. Болгарія" : "e.g. Sofia", text: $draft.from).autocorrectionDisabled()
                    SuggestionButtons(text: $draft.from, values: values)
                }
                Section {
                    TextField(draft.kind == .country ? "e.g. Bulgaria" : "e.g. Софія", text: $draft.to).autocorrectionDisabled()
                    SuggestionButtons(text: $draft.to, values: values)
                } header: {
                    Text("To")
                } footer: {
                    Text("New addresses with this name get the new one. Apply the rule to change the ones you have.")
                }
                if let failure {
                    Section { Label(failure, systemImage: "exclamationmark.triangle").foregroundStyle(.orange) }
                }
            }
            .navigationTitle(rule == nil ? "Add Rule" : "Edit Rule")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() }.disabled(saving) }
                ToolbarItem(placement: .confirmationAction) {
                    if saving {
                        ProgressView()
                    } else {
                        Button("Save") { Task { await save() } }.disabled(!draft.isValid)
                    }
                }
            }
            .onChange(of: draft.kind) {
                // A city rule has no countries and the other way round, like the web's form.
                guard started else { return }
                draft.from = ""
                draft.to = ""
            }
            .task {
                if let rule, !started { draft = NormalizationRuleDraft(rule) }
                started = true
                guard let client = AccountModel.shared.client else { return }
                async let geocoding = try? client.geocodingDistinctValues()
                async let favorites = try? client.favoriteDistinctValues()
                let (a, b) = await (geocoding, favorites)
                names = DistinctValues.merged(a ?? DistinctValues(), b ?? DistinctValues())
            }
            .interactiveDismissDisabled(saving)
        }
    }

    private var values: [String] { draft.kind == .country ? names.countries : names.cities }

    private func save() async {
        saving = true
        failure = nil
        defer { saving = false }
        do {
            _ = try await model.writer().saveNormalizationRule(id: rule?.id, draft)
            await model.loadRules()
            dismiss()
        } catch {
            AccountModel.shared.handle(error)
            failure = error.localizedDescription
        }
    }
}

/// Applying one rule or all of them to the saved addresses and/or favorites, followed to the end.
struct ApplyRulesSheet: View {
    let rule: NormalizationRule?
    @ObservedObject var model: GeocodingModel
    @Environment(\.dismiss) private var dismiss
    @State private var toGeocoding = true
    @State private var toFavorites = true
    @State private var jobId: String?
    @State private var finished = false
    @State private var starting = false
    @State private var failure: String?

    var body: some View {
        NavigationStack {
            Form {
                if let rule {
                    Section { RuleRow(rule: rule) }
                }
                Section {
                    Toggle("Saved Addresses", isOn: $toGeocoding)
                    Toggle("Favorites", isOn: $toFavorites)
                } header: {
                    Text("Apply To")
                } footer: {
                    Text("Every stay at a changed place shows the new name.")
                }
                .disabled(jobId != nil)
                if let jobId {
                    Section("Progress") {
                        GeocodingJobProgress(jobId: jobId, summary: summary) { _ in
                            finished = true
                            Task { await model.changed() }
                        }
                    }
                }
                if let failure {
                    Section { Label(failure, systemImage: "exclamationmark.triangle").foregroundStyle(.orange) }
                }
            }
            .navigationTitle(rule == nil ? "Apply All Rules" : "Apply Rule")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    if jobId == nil { Button("Cancel") { dismiss() } }
                }
                ToolbarItem(placement: .confirmationAction) {
                    if finished {
                        Button("Done") { dismiss() }
                    } else if jobId == nil {
                        if starting {
                            ProgressView()
                        } else {
                            Button("Apply") { Task { await start() } }.disabled(!toGeocoding && !toFavorites)
                        }
                    }
                }
            }
            .interactiveDismissDisabled(jobId != nil && !finished)
        }
    }

    private func summary(_ job: GeocodingJob) -> String {
        let metadata = job.metadata
        let addresses = metadata?.geocodingUpdated ?? 0
        let favorites = metadata?.favoritesUpdated ?? 0
        let failed = (metadata?.geocodingFailed ?? 0) + (metadata?.favoritesFailed ?? 0)
        var text =
            "Updated \(addresses == 1 ? "1 address" : "\(addresses.formatted()) addresses") and "
            + "\(favorites == 1 ? "1 favorite" : "\(favorites.formatted()) favorites")."
        if failed > 0 { text += " \(failed.formatted()) failed." }
        return text
    }

    private func start() async {
        starting = true
        failure = nil
        defer { starting = false }
        do {
            jobId = try await model.writer().applyNormalizationRules(id: rule?.id, toGeocoding: toGeocoding, toFavorites: toFavorites)
        } catch {
            AccountModel.shared.handle(error)
            failure = error.localizedDescription
        }
    }
}
