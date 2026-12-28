import SwiftUI
import TrackerCore

// A page of the timeline preferences (Stays, Trips, Movement Types, Data Gaps): its sections from
// `TimelinePreferencesPage`, a switch per section where the web has one, a slider (or a stepper for a few values)
// per number with its value tappable to type it, the web's warnings under each movement type, and Save.

struct TimelinePreferencesPageView: View {
    let page: TimelinePreferencesPage
    @ObservedObject var model: TimelinePreferencesModel
    /// A setting opened from the search: scrolled to.
    var focus: TimelineSetting?
    @EnvironmentObject private var account: AccountModel
    @ObservedObject private var timeline = TimelineModel.shared
    @State private var original: TimelinePreferences?
    @State private var form: TimelinePreferences?
    @State private var saving = false
    @State private var failure: String?
    @State private var confirmation: TimelinePreferencesConfirmation?
    @State private var startingBoat: TimelinePreferencesConfirmation?
    /// The number being typed, and the text.
    @State private var typing: TimelineSetting?
    @State private var typed = ""
    #if DEBUG
    @State private var debugShown = false
    #endif

    var body: some View {
        Group {
            if let original, let form = Binding($form) {
                content(form, original: original)
            } else {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .navigationTitle(page.title)
        .navigationBarTitleDisplayMode(.inline)
        .task {
            if model.saved == nil { await model.load() }
            if form == nil { reset() }
        }
        .onChange(of: model.saved) { _, _ in
            // Saved elsewhere (the boat setup finished, another page): follow unless this page has changes.
            if form == original { reset() }
        }
    }

    private func reset() {
        original = model.saved
        form = model.saved
        #if DEBUG
        debugEdit()
        #endif
    }

    private func content(_ form: Binding<TimelinePreferences>, original: TimelinePreferences) -> some View {
        let value = form.wrappedValue
        let problems = value.problems(comparedTo: original)
        let changed = !value.changes(from: original).isEmpty
        let blocked = page == .movementTypes && value.hasClassificationErrors
        return ScrollViewReader { proxy in
            Form {
                if let rebuild = model.rebuild {
                    Section { RebuildBanner(rebuild: rebuild).listRowInsets(EdgeInsets()) }
                }
                if page == .movementTypes { orderSection }
                ForEach(Array(page.sections.enumerated()), id: \.element.id) { index, section in
                    sectionView(section, form: form, problems: problems, last: index == page.sections.count - 1)
                }
            }
            .onAppear {
                guard let focus else { return }
                // A section's switch, or a setting under a switch that is off: the switch (its row has the section's id).
                let section = page.sections.first { $0.allSettings.contains(focus) }
                let isSwitch = section.map { $0.allSettings.first == focus && $0.toggle != nil } ?? false
                let target = value.isShown(focus) && !isSwitch ? focus.rawValue : section?.id ?? focus.rawValue
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.3) { withAnimation { proxy.scrollTo(target, anchor: .center) } }
            }
        }
        .scrollDismissesKeyboard(.interactively)
        .settingsSaving(changed: changed, valid: problems.isEmpty && !blocked, saving: saving) { Task { await askToSave() } }
        .saveFailure($failure)
        .alert(
            confirmation?.title ?? "", isPresented: Binding(get: { confirmation != nil }, set: { if !$0 { confirmation = nil } }),
            presenting: confirmation
        ) { question in
            Button(question.action) { Task { await save() } }
            Button("Cancel", role: .cancel) {}
        } message: { question in
            Text(question.message)
        }
        .alert(
            startingBoat?.title ?? "", isPresented: Binding(get: { startingBoat != nil }, set: { if !$0 { startingBoat = nil } }),
            presenting: startingBoat
        ) { question in
            Button(question.action) { Task { await startBoat() } }
            Button("Cancel", role: .cancel) {}
        } message: { question in
            Text(question.message)
        }
        .alert(
            typing?.title ?? "", isPresented: Binding(get: { typing != nil }, set: { if !$0 { typing = nil } }),
            presenting: typing
        ) { setting in
            TextField(setting.numberSpec?.unit.entryName ?? "", text: $typed)
                .keyboardType(.decimalPad)
            Button("Done") { applyTyped(setting, form: form) }
            Button("Cancel", role: .cancel) {}
        } message: { setting in
            if let spec = setting.numberSpec {
                Text(entryHint(setting, spec))
            }
        }
    }

    // MARK: Sections

    /// Movement Types: the order trips are checked in.
    private var orderSection: some View {
        Section {
            let order = ["FLIGHT", "BOAT", "TRAIN", "BICYCLE", "RUNNING", "CAR", "WALK"]
            VStack(alignment: .leading, spacing: 8) {
                Text("Each trip gets the first type that matches, checked in this order:")
                    .font(.subheadline)
                order.enumerated().reduce(Text("")) { text, item in
                    let label = item.element == "CAR" ? "Motor vehicle" : Formatting.movementLabel(item.element)
                    // A no-break space keeps each icon with its name.
                    let step = Text("\(Image(systemName: Formatting.movementIcon(item.element)))\u{00A0}\(label)")
                    return item.offset == 0 ? step : text + Text("  →  ").foregroundStyle(Color(.tertiaryLabel)) + step
                }
                .font(.subheadline.weight(.medium))
                    + Text("  →  Unknown").foregroundStyle(Color(.secondaryLabel))
            }
            .padding(.vertical, 4)
        } footer: {
            Text(
                "So flights over water stay flights, and speeds several types share go to Bike before Run and motor vehicles. Saving here only updates the movement types of your trips; the timeline isn't rebuilt."
            )
        }
    }

    private func sectionView(
        _ section: TimelinePreferencesSection, form: Binding<TimelinePreferences>,
        problems: [TimelineSetting: String], last: Bool
    ) -> some View {
        let value = form.wrappedValue
        let on = switchOn(section, value)
        let warnings = section.movement.map { movement in value.classificationWarnings.filter { $0.movement == movement } } ?? []
        return Section {
            if let toggle = section.toggle {
                switchRow(toggle, form: form).id(section.id)
            }
            if on {
                if section.movement == .boat, let boat = model.boat {
                    // Start or retry by hand once boat detection is saved on; turning it on starts the setup itself.
                    BoatSetupRow(
                        status: boat, model: model,
                        start: original?.flag(.boatEnabled) == true
                            ? { startingBoat = BoatSetupStatus.startConfirmation(boat) } : nil)
                }
                ForEach(section.settings.filter(value.isShown), id: \.self) { setting in
                    row(setting, form: form, problem: problems[setting]).id(setting.rawValue)
                }
            }
        } header: {
            Text(section.title)
        } footer: {
            VStack(alignment: .leading, spacing: 6) {
                ForEach(warnings, id: \.self) { warning in
                    Label(warning.message, systemImage: warning.severity == .error ? "xmark.octagon.fill" : "exclamationmark.triangle.fill")
                        .foregroundStyle(warning.severity == .error ? Color.red : Color.orange)
                }
                if warnings.contains(where: { $0.severity == .error }) {
                    Text("Fix this to save.")
                }
                if last && page != .movementTypes {
                    Text("Saving rebuilds your whole timeline with these settings.")
                }
            }
        }
    }

    private func switchOn(_ section: TimelinePreferencesSection, _ value: TimelinePreferences) -> Bool {
        switch section.toggle {
        case nil: return true
        case .motorVehicle: return value.motorVehicleEnabled
        case let .setting(setting): return value.flag(setting) == true
        }
    }

    @ViewBuilder
    private func switchRow(_ toggle: TimelinePreferencesSection.Toggle, form: Binding<TimelinePreferences>) -> some View {
        switch toggle {
        case .motorVehicle:
            Toggle(
                isOn: Binding(
                    get: { form.wrappedValue.motorVehicleEnabled },
                    set: { on in withAnimation { form.wrappedValue.motorVehicleEnabled = on } })
            ) {
                titled("Detect Motor Vehicles", "Car-like trips by their speeds, labelled car, motorcycle or public transport.")
            }
        case let .setting(setting):
            flagRow(setting, form: form, animated: true)
        }
    }

    // MARK: Rows

    @ViewBuilder
    private func row(_ setting: TimelineSetting, form: Binding<TimelinePreferences>, problem: String?) -> some View {
        switch setting.kind {
        case .flag:
            flagRow(setting, form: form, animated: setting == .flightAltitudeDetectionEnabled || setting.page == .movementTypes)
        case let .choice(choices):
            let offered = setting == .preferredMotorizedType ? form.wrappedValue.preferredMotorizedChoices : choices
            VStack(alignment: .leading, spacing: 4) {
                Picker(
                    setting.title,
                    selection: Binding(
                        get: { form.wrappedValue.text(setting) ?? offered.first?.value ?? "" },
                        set: { form.wrappedValue.set(setting, text: $0) })
                ) {
                    ForEach(offered) { Text($0.label).tag($0.value) }
                }
                caption(setting.detail)
            }
        case let .number(spec):
            numberRow(setting, spec: spec, form: form, problem: problem)
        }
    }

    private func flagRow(_ setting: TimelineSetting, form: Binding<TimelinePreferences>, animated: Bool) -> some View {
        Toggle(
            isOn: Binding(
                get: { form.wrappedValue.flag(setting) == true },
                set: { on in
                    if animated {
                        withAnimation { form.wrappedValue.set(setting, flag: on) }
                    } else {
                        form.wrappedValue.set(setting, flag: on)
                    }
                })
        ) {
            titled(setting.title, setting.detail)
        }
    }

    private func numberRow(
        _ setting: TimelineSetting, spec: TimelineSetting.NumberSpec, form: Binding<TimelinePreferences>,
        problem: String?
    ) -> some View {
        let value = form.wrappedValue.number(setting) ?? spec.slider.lowerBound
        // A stepper for a few whole points or hours; a slider (its value tappable to type one) for the rest.
        let stepper = (spec.unit == .points || spec.unit == .hours) && (spec.slider.upperBound - spec.slider.lowerBound) / spec.step <= 12
        let binding = Binding<Double>(
            get: { min(max(form.wrappedValue.number(setting) ?? spec.slider.lowerBound, spec.slider.lowerBound), spec.slider.upperBound) },
            set: { form.wrappedValue.set(setting, number: $0) })
        return VStack(alignment: .leading, spacing: 6) {
            HStack {
                Text(setting.title)
                Spacer(minLength: 8)
                if stepper {
                    Text(setting.format(value)).monospacedDigit().foregroundStyle(Color(.secondaryLabel))
                    Stepper(setting.title, value: binding, in: spec.slider, step: spec.step).labelsHidden()
                } else {
                    Button {
                        typed = setting.entry(value)
                        typing = setting
                    } label: {
                        Text(setting.format(value)).monospacedDigit()
                    }
                    .buttonStyle(.borderless)
                    .accessibilityHint("Type a value")
                }
            }
            if !stepper {
                Slider(value: binding, in: spec.slider, step: spec.step) {
                    Text(setting.title)
                } minimumValueLabel: {
                    Text(setting.format(spec.slider.lowerBound)).font(.caption2).foregroundStyle(Color(.secondaryLabel))
                } maximumValueLabel: {
                    Text(setting.format(spec.slider.upperBound)).font(.caption2).foregroundStyle(Color(.secondaryLabel))
                }
                .accessibilityValue(setting.format(value))
            }
            caption(setting.detail)
            FieldProblem(text: problem)
        }
        .padding(.vertical, 2)
    }

    private func titled(_ title: String, _ detail: String) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(title)
            caption(detail)
        }
    }

    private func caption(_ text: String) -> some View {
        Text(text).font(.footnote).foregroundStyle(Color(.secondaryLabel)).fixedSize(horizontal: false, vertical: true)
    }

    // MARK: Typing a value

    private func entryHint(_ setting: TimelineSetting, _ spec: TimelineSetting.NumberSpec) -> String {
        let low = setting.entry(spec.allowed.lowerBound)
        let high = setting.entry(spec.allowed.upperBound)
        let unit = spec.unit.entryName
        return unit.isEmpty ? "From \(low) to \(high)." : unit == "%" ? "From \(low) to \(high)%." : "In \(unit), from \(low) to \(high)."
    }

    /// The typed value, kept within what the web's input accepts (it clamps the same way).
    private func applyTyped(_ setting: TimelineSetting, form: Binding<TimelinePreferences>) {
        guard let spec = setting.numberSpec, let number = setting.parse(typed) else { return }
        form.wrappedValue.set(setting, number: min(max(number, spec.allowed.lowerBound), spec.allowed.upperBound))
    }

    // MARK: Saving

    private func askToSave() async {
        guard let form else { return }
        saving = true
        let question = await model.confirmation(for: form)
        saving = false
        if let question { confirmation = question } else { await save() }
    }

    private func save() async {
        guard let form else { return }
        saving = true
        defer { saving = false }
        do {
            try await model.save(form)
            reset()
        } catch {
            account.handle(error)
            failure = error.localizedDescription
        }
    }

    private func startBoat() async {
        do {
            try await model.startBoatSetup()
        } catch {
            account.handle(error)
            failure = error.localizedDescription
        }
    }

    #if DEBUG
    /// Screenshots: `-debugTimelinePreferencesSheet warnings|confirm|type|boat|autosave` changes the page once.
    private func debugEdit() {
        guard !debugShown, var draft = form else { return }
        debugShown = true
        switch UserDefaults.standard.string(forKey: "debugTimelinePreferencesSheet") {
        case "warnings":
            draft.set(.walkingMaxAvgSpeed, number: 9)
            draft.set(.flightEnabled, flag: true)
            draft.set(.flightMinMaxSpeed, number: 250)
        case "boat":
            draft.set(.boatEnabled, flag: true)
        case "confirm":
            if page == .movementTypes {
                draft.set(.bicycleEnabled, flag: true)
            } else if page == .stays {
                draft.set(.staypointRadiusMeters, number: 60)
            }
            form = draft
            Task { await askToSave() }
            return
        case "autosave":
            // Saves one change without asking (restore it afterwards): a movement speed here, the radius on Stays.
            if page == .movementTypes {
                draft.set(.walkingMaxAvgSpeed, number: (draft.number(.walkingMaxAvgSpeed) ?? 6) + 0.5)
            } else if page == .stays {
                draft.set(.staypointRadiusMeters, number: (draft.number(.staypointRadiusMeters) ?? 50) + 10)
            }
            form = draft
            Task { await save() }
            return
        case "type":
            if let setting = page.sections.flatMap(\.settings).first(where: { $0.numberSpec != nil && draft.isShown($0) }) {
                typed = setting.entry(draft.number(setting) ?? 0)
                typing = setting
            }
            return
        default:
            return
        }
        form = draft
    }
    #endif
}

/// The boat setup: what it is doing, its progress, and Start or Retry when it waits for the user.
struct BoatSetupRow: View {
    let status: BoatSetupStatus
    @ObservedObject var model: TimelinePreferencesModel
    var start: (() -> Void)?

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Label(status.title, systemImage: icon).foregroundStyle(color).font(.subheadline.weight(.semibold))
            Text(status.phaseText).font(.footnote).foregroundStyle(Color(.secondaryLabel))
            if status.isRunning {
                ProgressView(value: Double(status.progressPercentage ?? 0), total: 100)
                HStack {
                    Text(status.downloadText ?? pointsText ?? "")
                    Spacer()
                    Text("\(status.progressPercentage ?? 0)%").monospacedDigit()
                }
                .font(.caption).foregroundStyle(Color(.secondaryLabel))
            } else if !status.isReady, let pointsText {
                Text(pointsText).font(.caption).foregroundStyle(Color(.secondaryLabel))
            }
            if let error = status.errorText {
                Text(error).font(.footnote).foregroundStyle(.red)
            }
            HStack(spacing: 16) {
                if status.needsAction, let start {
                    Button(status.hasFailed ? "Retry Setup" : "Start Setup", action: start).buttonStyle(.borderless)
                }
                if status.hasFailed, let docs = status.docsUrl.flatMap(URL.init(string:)) {
                    Link("Offline Setup", destination: docs).buttonStyle(.borderless)
                }
            }
            .font(.subheadline)
        }
        .padding(.vertical, 2)
    }

    private var pointsText: String? {
        guard let total = status.totalGpsPoints, total > 0 else { return nil }
        return "GPS points checked: \((status.processedGpsPoints ?? 0).formatted()) / \(total.formatted())"
    }

    private var icon: String {
        status.isReady
            ? "checkmark.circle.fill"
            : status.hasFailed
                ? "xmark.octagon.fill"
                : status.isRunning ? "arrow.triangle.2.circlepath" : "exclamationmark.triangle.fill"
    }

    private var color: Color {
        status.isReady ? .green : status.hasFailed ? .red : status.isRunning ? .blue : .orange
    }
}

/// An exported file's changes before applying them, like the web's import preview.
struct TimelinePreferencesImportView: View {
    let changes: [ImportChange]
    let saved: TimelinePreferences
    @ObservedObject var model: TimelinePreferencesModel
    @EnvironmentObject private var account: AccountModel
    @Environment(\.dismiss) private var dismiss
    @State private var applying = false
    @State private var failure: String?

    private var draft: TimelinePreferences {
        var draft = saved
        draft.apply(changes)
        return draft
    }

    var body: some View {
        NavigationStack {
            List {
                Section {
                    Label(impact, systemImage: draft.effect(from: saved) == .classification ? "info.circle" : "exclamationmark.triangle")
                        .font(.subheadline)
                }
                Section(changes.count == 1 ? "1 Change" : "\(changes.count) Changes") {
                    ForEach(changes) { change in
                        VStack(alignment: .leading, spacing: 3) {
                            Text(change.setting.name)
                            HStack(spacing: 6) {
                                Text(TimelinePreferences.display(change.setting, change.current))
                                    .foregroundStyle(Color(.secondaryLabel))
                                Image(systemName: "arrow.right").font(.caption).foregroundStyle(Color(.tertiaryLabel))
                                Text(TimelinePreferences.display(change.setting, change.imported))
                            }
                            .font(.footnote)
                            .monospacedDigit()
                        }
                    }
                }
            }
            .navigationTitle("Import Settings")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() }.disabled(applying) }
                ToolbarItem(placement: .confirmationAction) {
                    if applying {
                        ProgressView()
                    } else {
                        Button("Apply") { Task { await apply() } }.bold().disabled(account.profile?.demoMode == true)
                    }
                }
            }
            .saveFailure($failure)
            .interactiveDismissDisabled(applying)
        }
    }

    private var impact: String {
        switch draft.effect(from: saved) {
        case .classification: return "These settings only update the movement types of your trips."
        case .boatSetup: return "This turns boat detection on: its setup runs first, then your trips get their movement types again."
        case .rebuild, .none: return "These settings change how stays and trips are found: applying them rebuilds your whole timeline."
        }
    }

    private func apply() async {
        applying = true
        defer { applying = false }
        do {
            try await model.save(draft)
            dismiss()
        } catch {
            account.handle(error)
            failure = error.localizedDescription
        }
    }
}
