import CoreLocation
import MapLibre
import SwiftUI
import TrackerCore

// The Geofences page's editors: a rule (whom it watches, its rectangle, its events and templates), the rectangle on a
// full-screen map, a notification template, and one event.

// MARK: - Rule

struct GeofenceRuleEditor: View {
    let rule: GeofenceRule?
    @ObservedObject var model: GeofencesModel
    @Environment(\.dismiss) private var dismiss
    @State private var draft: GeofenceRuleDraft
    private let original: GeofenceRuleDraft
    @State private var showProblems = false
    @State private var saving = false
    @State private var saveError: String?
    @State private var editingArea = false
    @State private var confirmingDelete = false
    @State private var confirmingDiscard = false

    init(rule: GeofenceRule?, model: GeofencesModel) {
        self.rule = rule
        self.model = model
        let draft = rule.map(GeofenceRuleDraft.init(editing:)) ?? GeofenceRuleDraft(meId: model.meId)
        _draft = State(initialValue: draft)
        original = draft
    }

    var body: some View {
        NavigationStack {
            Form {
                let problems = showProblems ? draft.problems : [:]
                Section {
                    TextField("Name", text: $draft.name, prompt: Text("Home, Office, School…"))
                    FieldProblem(text: problems[.name])
                    Toggle("Active", isOn: Binding(get: { draft.status == .active }, set: { draft.status = $0 ? .active : .paused }))
                } footer: {
                    if draft.status == .paused { Text("A paused rule records no events until you turn it back on.") }
                }

                subjectsSection(problem: problems[.subjects])
                areaSection(problem: problems[.area])
                eventSection(.enter, problem: problems[.events])
                eventSection(.leave, problem: nil)

                Section {
                    LabeledContent("Cooldown") {
                        HStack(spacing: 4) {
                            TextField("Seconds", text: $draft.cooldown)
                                .keyboardType(.numberPad)
                                .multilineTextAlignment(.trailing)
                            Text("s").foregroundStyle(Color(.secondaryLabel))
                        }
                    }
                    FieldProblem(text: problems[.cooldown])
                } footer: {
                    let seconds = Int(draft.cooldown) ?? 0
                    Text(
                        seconds > 0
                            ? "Waits at least \(GeofenceText.cooldown(seconds)) between two events of this rule, so a walk along the edge doesn't send a burst."
                            : "Every enter and leave is recorded, however close together.")
                }

                if rule != nil {
                    Section {
                        Button("Delete Rule", role: .destructive) { confirmingDelete = true }
                    }
                }
            }
            .disabled(saving)
            .navigationTitle(rule == nil ? "New Rule" : "Edit Rule")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { if draft == original { dismiss() } else { confirmingDiscard = true } }
                        .disabled(saving)
                }
                ToolbarItem(placement: .confirmationAction) {
                    if saving {
                        ProgressView().accessibilityLabel("Saving")
                    } else {
                        Button(rule == nil ? "Create" : "Save") { Task { await save() } }.bold()
                    }
                }
            }
            .navigationDestination(isPresented: $editingArea) {
                GeofenceAreaEditorPage(
                    initial: draft.bounds, others: model.rules.filter { $0.id != rule?.id },
                    around: around
                ) { draft.bounds = $0 }
            }
            .confirmationDialog("Discard Your Changes?", isPresented: $confirmingDiscard, titleVisibility: .visible) {
                Button("Discard Changes", role: .destructive) { dismiss() }
                Button("Keep Editing", role: .cancel) {}
            }
            .confirmationDialog(
                "Delete \u{201C}\(rule?.name ?? "")\u{201D}?", isPresented: $confirmingDelete,
                titleVisibility: .visible
            ) {
                Button("Delete Rule", role: .destructive) { Task { await delete() } }
            } message: {
                Text("It stops watching the area. Its events stay in the list.")
            }
            .saveFailure($saveError, title: rule == nil ? "Couldn't Create the Rule" : "Couldn't Save the Rule")
        }
        .interactiveDismissDisabled(saving || draft != original)
        #if DEBUG
        .task {
            if UserDefaults.standard.string(forKey: "debugGeofences") == "area" {
                try? await Task.sleep(for: .seconds(1))
                editingArea = true
            }
        }
        #endif
    }

    private func subjectsSection(problem: String?) -> some View {
        Section {
            ForEach(model.subjectOptions(keeping: rule)) { option in
                let selected = draft.subjectIds.contains(option.id)
                Button {
                    draft.toggle(subject: option.id)
                } label: {
                    HStack {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(option.isMe ? "\(option.name) (Me)" : option.name).foregroundStyle(Color(.label))
                            if option.unavailable {
                                Text("No longer shares their live location with you")
                                    .font(.footnote).foregroundStyle(Color(.secondaryLabel))
                            }
                        }
                        Spacer()
                        if selected { Image(systemName: "checkmark").foregroundStyle(Color.accentColor).fontWeight(.semibold) }
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(selected ? .isSelected : [])
            }
            FieldProblem(text: problem)
        } header: {
            Text("Watch")
        } footer: {
            Text("Friends appear here while they share their live location with you.")
        }
    }

    private func areaSection(problem: String?) -> some View {
        Section {
            if let bounds = draft.bounds {
                GeofenceRulesMap(rules: model.rules, editing: (rule?.id, bounds), height: 200)
                    .allowsHitTesting(false)
                    .listRowInsets(EdgeInsets())
                    .accessibilityHidden(true)
                LabeledContent("Size", value: GeofenceText.size(bounds))
            }
            Button(
                draft.bounds == nil ? "Draw the Area…" : "Change the Area…",
                systemImage: draft.bounds == nil ? "square.dashed" : "pencil.and.outline"
            ) { editingArea = true }
            FieldProblem(text: problem)
        } header: {
            Text("Area")
        } footer: {
            Text("A rectangle on the map. Points inside it count as being in the area.")
        }
    }

    private func eventSection(_ type: GeofenceEventType, problem: String?) -> some View {
        let enter = type == .enter
        let on = enter ? $draft.monitorEnter : $draft.monitorLeave
        let template = enter ? $draft.enterTemplateId : $draft.leaveTemplateId
        return Section {
            Toggle(enter ? "Record Entering" : "Record Leaving", isOn: on)
            if on.wrappedValue {
                Picker("Notification", selection: template) {
                    Text(GeofenceTemplateChoice.automaticTitle(for: type, in: model.templates)).tag(nil as Int64?)
                    ForEach(model.templates) { item in
                        Text(item.enabled ? item.name : "\(item.name) (disabled)").tag(Optional(item.id))
                    }
                    if let id = template.wrappedValue, !model.templates.contains(where: { $0.id == id }) {
                        Text("Unknown template").tag(Optional(id))
                    }
                }
            }
            FieldProblem(text: problem)
        } header: {
            Text(enter ? "When Someone Enters" : "When Someone Leaves")
        } footer: {
            if on.wrappedValue { Text(templateFooter(template.wrappedValue, type)) }
        }
    }

    private func templateFooter(_ id: Int64?, _ type: GeofenceEventType) -> String {
        guard let resolved = GeofenceTemplateChoice.resolved(id, for: type, in: model.templates) else {
            return "No template: the event is only listed under Events."
        }
        var places = [
            resolved.sendInApp ? "the GeoPulse inbox" : nil,
            model.capabilities.appriseEnabled && resolved.hasExternalRoute ? "Apprise" : nil
        ].compactMap { $0 }
        if places.isEmpty { places = ["nowhere but the Events list"] }
        let fallback = id != nil && resolved.id != id ? "The chosen template is disabled, so the default is used. " : ""
        return fallback + "\u{201C}\(resolved.name)\u{201D} sends it to \(places.joined(separator: " and "))."
    }

    /// Where a new area starts: the phone's last point, else the middle of the other rules.
    private var around: CLLocationCoordinate2D? {
        if let fix = TrackerController.shared.lastStored?.fix {
            return CLLocationCoordinate2D(latitude: fix.latitude, longitude: fix.longitude)
        }
        return model.rules.compactMap(\.bounds).first.map {
            CLLocationCoordinate2D(latitude: $0.center.latitude, longitude: $0.center.longitude)
        }
    }

    private func save() async {
        showProblems = true
        if let problem = draft.problem {
            saveError = problem
            return
        }
        saving = true
        defer { saving = false }
        do {
            try await model.save(draft, editing: rule)
            dismiss()
        } catch {
            saveError = error.localizedDescription
        }
    }

    private func delete() async {
        guard let rule else { return }
        saving = true
        defer { saving = false }
        do {
            try await model.delete(rule)
            dismiss()
        } catch {
            saveError = error.localizedDescription
        }
    }
}

// MARK: - Area

/// The rule's rectangle on a full-screen map, with the other rules in gray.
struct GeofenceAreaEditorPage: View {
    let initial: GeofenceBounds?
    let others: [GeofenceRule]
    let around: CLLocationCoordinate2D?
    let onUse: (GeofenceBounds) -> Void
    @Environment(\.dismiss) private var dismiss
    @ObservedObject private var account = AccountModel.shared
    @State private var proxy = MapProxy()

    var body: some View {
        ZStack {
            GeoPulseMapView(
                style: MapStyle(profile: account.profile, server: AppConfig.serverURL), content: content,
                layers: MapLayers(path: false, stays: false), proxy: proxy
            )
            .ignoresSafeArea(edges: .bottom)
            GeofenceRectangleOverlay(proxy: proxy, initial: initial, around: around) { bounds in
                onUse(bounds)
                dismiss()
            } onCancel: {
                dismiss()
            }
        }
        .navigationTitle(initial == nil ? "Draw the Area" : "Change the Area")
        .navigationBarTitleDisplayMode(.inline)
        .navigationBarBackButtonHidden()
    }

    /// No focus: the overlay moves the camera.
    private var content: MapContent {
        var content = MapContent()
        content.geofences = others.compactMap { rule in
            rule.bounds.map { GeofenceText.mapFence(id: rule.id, $0, active: false, selected: false) }
        }
        return content
    }
}

/// A rectangle over the map: drag a corner to resize it (the opposite corner stays), drag the middle to move it. The
/// map still pans and zooms under it, and is kept north up so the rectangle's edges follow latitude and longitude.
struct GeofenceRectangleOverlay: View {
    let proxy: MapProxy
    var initial: GeofenceBounds?
    var around: CLLocationCoordinate2D?
    var onUse: (GeofenceBounds) -> Void
    var onCancel: () -> Void

    @StateObject private var camera = MapCameraTicker()
    @State private var bounds: GeofenceBounds?
    @State private var history: [GeofenceBounds] = []
    @State private var drag: Drag?
    @State private var started = false

    private struct Drag {
        enum Kind: Equatable {
            case corner(Int)
            case whole
        }
        var kind: Kind
        /// The corners on screen and the rectangle when the finger went down.
        var start: [CGPoint]
        var startBounds: GeofenceBounds
        var moved = false
    }

    private static let space = "geofenceEditor"
    private static let color = Color(GeoPulseMapView.Coordinator.geofenceColor)
    private static let topSpace: CGFloat = 70
    private static let bottomSpace: CGFloat = 170
    /// Smaller than this, a GPS point's error alone decides whether someone is inside.
    private static let minimumSide = 10.0

    var body: some View {
        GeometryReader { geometry in
            let origin = geometry.frame(in: .global).origin
            // Read so the handles move with the map.
            let _ = camera.tick
            let points =
                bounds.map {
                    $0.corners.map { screen(CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude), origin: origin) }
                } ?? []
            let problem = bounds.flatMap(Self.problem)
            ZStack {
                if points.count == 4 {
                    outline(points, problem: problem)
                    handles(points, origin: origin)
                }
                VStack {
                    hint(problem: problem)
                    Spacer()
                    controls(size: geometry.size, origin: origin, problem: problem)
                        .padding(.bottom, max(16, geometry.size.height * 0.04))
                }
                .padding(.horizontal)
            }
            .coordinateSpace(name: Self.space)
            .task { await start(size: geometry.size, origin: origin) }
            .onDisappear { proxy.onCameraChange = nil }
        }
    }

    private static func problem(_ bounds: GeofenceBounds) -> String? {
        let size = bounds.size
        return min(size.width, size.height) < minimumSide ? "Make the area at least \(Int(minimumSide)) m across." : nil
    }

    // MARK: Drawing

    private func outline(_ points: [CGPoint], problem: String?) -> some View {
        let rectangle = Path { path in
            path.addLines(points)
            path.closeSubpath()
        }
        let color = problem == nil ? Self.color : .red
        return ZStack {
            rectangle.fill(color.opacity(0.2))
            rectangle.stroke(color, style: StrokeStyle(lineWidth: 3, lineJoin: .round))
        }
        .allowsHitTesting(false)
    }

    @ViewBuilder
    private func handles(_ points: [CGPoint], origin: CGPoint) -> some View {
        let names = ["north-west", "north-east", "south-east", "south-west"]
        ForEach(0..<4, id: \.self) { index in
            GeofenceCornerHandle()
                .gesture(dragGesture(.corner(index), origin: origin))
                .position(points[index])
                .accessibilityLabel("The \(names[index]) corner")
        }
        let xs = points.map(\.x)
        let ys = points.map(\.y)
        if let minX = xs.min(), let maxX = xs.max(), let minY = ys.min(), let maxY = ys.max(),
            maxX - minX >= 110, maxY - minY >= 110
        {
            GeofenceMoveHandle()
                .gesture(dragGesture(.whole, origin: origin))
                .position(x: (minX + maxX) / 2, y: (minY + maxY) / 2)
                .accessibilityLabel("Move the whole area")
        }
    }

    private func dragGesture(_ kind: Drag.Kind, origin: CGPoint) -> some Gesture {
        DragGesture(minimumDistance: 0, coordinateSpace: .named(Self.space))
            .onChanged { value in
                guard let bounds else { return }
                var current =
                    drag
                    ?? Drag(
                        kind: kind,
                        start: bounds.corners.map {
                            screen(CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude), origin: origin)
                        }, startBounds: bounds)
                let moved = value.translation
                if !current.moved {
                    // Below a few points it is still a tap.
                    guard hypot(moved.width, moved.height) > 4 else {
                        drag = current
                        return
                    }
                    current.moved = true
                    history.append(bounds)
                }
                drag = current
                func shifted(_ index: Int) -> CLLocationCoordinate2D? {
                    let start = current.start[index]
                    return coordinate(CGPoint(x: start.x + moved.width, y: start.y + moved.height), origin: origin)
                }
                switch current.kind {
                case let .corner(index):
                    let opposite = current.startBounds.corners[(index + 2) % 4]
                    if let corner = shifted(index) {
                        self.bounds = GeofenceBounds((corner.latitude, corner.longitude), opposite)
                    }
                case .whole:
                    if let a = shifted(0), let b = shifted(2) {
                        self.bounds = GeofenceBounds((a.latitude, a.longitude), (b.latitude, b.longitude))
                    }
                }
            }
            .onEnded { _ in drag = nil }
    }

    // MARK: Hint and controls

    private func hint(problem: String?) -> some View {
        MapEditorHint(text: problem ?? "Drag the corners to fit the area, or the middle to move it.", isProblem: problem != nil)
    }

    private func controls(size: CGSize, origin: CGPoint, problem: String?) -> some View {
        MapEditorControls(
            useTitle: "Use Area", canUse: bounds != nil && problem == nil, onCancel: onCancel,
            onUse: { if let bounds { onUse(bounds) } }
        ) {
            if let bounds {
                Text(GeofenceText.size(bounds)).font(.footnote).foregroundStyle(Color(.secondaryLabel))
            }
        } tools: {
            ActionButton(title: "Undo", icon: "arrow.uturn.backward") {
                if let previous = history.popLast() { bounds = previous }
            }
            .disabled(history.isEmpty)
            ActionButton(title: "Reset", icon: "rectangle.dashed") {
                if let bounds { history.append(bounds) }
                bounds = square(size: size, origin: origin)
            }
            .accessibilityLabel("Start again with a square in the middle of the map")
        }
    }

    // MARK: The map

    /// Waits for the map (it exists once SwiftUI has laid it out) and its style (loading one can move the camera
    /// back to the style's own view), then frames the rectangle. A style that takes long doesn't hold it up.
    private func start(size: CGSize, origin: CGPoint) async {
        for attempt in 0..<100 where !started {
            if let map = proxy.map, map.bounds.width > 0, proxy.isStyleLoaded || attempt >= 50 {
                begin(map, size: size, origin: origin)
                return
            }
            try? await Task.sleep(for: .milliseconds(100))
        }
    }

    private func begin(_ map: MLNMapView, size: CGSize, origin: CGPoint) {
        started = true
        proxy.onCameraChange = { [weak camera] in camera?.tick &+= 1 }
        map.setDirection(0, animated: false)
        let editor = geometry(size: size, origin: origin)
        if let initial {
            editor.frame(initial.corners.map { CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude) }, on: map)
            bounds = initial
            return
        }
        // Street level around the phone's last point, so the first square is about a block.
        if let around { editor.center(around, zoom: 16, on: map) }
        bounds = square(size: size, origin: origin)
    }

    /// A square in the middle of what the map shows (north up, so two opposite corners make it).
    private func square(size: CGSize, origin: CGPoint) -> GeofenceBounds? {
        let corners = geometry(size: size, origin: origin).startSquare()
        guard corners.count == 4 else { return nil }
        return GeofenceBounds((corners[0].latitude, corners[0].longitude), (corners[2].latitude, corners[2].longitude))
    }

    private func geometry(size: CGSize, origin: CGPoint) -> MapEditorGeometry {
        MapEditorGeometry(proxy: proxy, origin: origin, size: size, topSpace: Self.topSpace, bottomSpace: Self.bottomSpace)
    }

    private func screen(_ coordinate: CLLocationCoordinate2D, origin: CGPoint) -> CGPoint {
        MapEditorGeometry(proxy: proxy, origin: origin).screen(coordinate)
    }

    private func coordinate(_ point: CGPoint, origin: CGPoint) -> CLLocationCoordinate2D? {
        MapEditorGeometry(proxy: proxy, origin: origin).coordinate(point)
    }
}

private struct GeofenceCornerHandle: View {
    var body: some View {
        Circle()
            .fill(.white)
            .overlay(Circle().stroke(Color(GeoPulseMapView.Coordinator.geofenceColor), lineWidth: 3))
            .frame(width: 22, height: 22)
            .shadow(color: .black.opacity(0.35), radius: 2, y: 1)
            .frame(width: 44, height: 44)
            .contentShape(Circle())
    }
}

private struct GeofenceMoveHandle: View {
    var body: some View {
        Image(systemName: "arrow.up.and.down.and.arrow.left.and.right")
            .font(.system(size: 13, weight: .semibold))
            .foregroundStyle(Color(GeoPulseMapView.Coordinator.geofenceColor))
            .frame(width: 32, height: 32)
            .background(.regularMaterial, in: Circle())
            .shadow(color: .black.opacity(0.25), radius: 2, y: 1)
            .frame(width: 44, height: 44)
            .contentShape(Circle())
    }
}

// MARK: - Template

struct GeofenceTemplateEditor: View {
    let template: GeofenceTemplate?
    @ObservedObject var model: GeofencesModel
    @Environment(\.dismiss) private var dismiss
    @State private var draft: GeofenceTemplateDraft
    private let original: GeofenceTemplateDraft
    @State private var showProblems = false
    @State private var saving = false
    @State private var saveError: String?
    @State private var testing = false
    @State private var testResult: (success: Bool, text: String)?
    @State private var confirmingDelete = false
    @State private var confirmingDiscard = false
    @FocusState private var focus: Field?

    private enum Field { case title, body }

    /// The web's sample moment, shown in the user's format.
    private static let sampleDate = Date(timeIntervalSince1970: 1_774_310_687)

    init(template: GeofenceTemplate?, model: GeofencesModel) {
        self.template = template
        self.model = model
        let draft = GeofenceTemplateDraft(editing: template, appriseEnabled: model.capabilities.appriseEnabled)
        _draft = State(initialValue: draft)
        original = draft
    }

    private var apprise: GeofenceDeliveryCapabilities { model.capabilities }
    private var subject: String { model.meName ?? "John Doe" }
    private var timestamp: String { Formatting.dayAndTime(Self.sampleDate, in: Formatting.calendar) }

    var body: some View {
        NavigationStack {
            Form {
                let problems = showProblems ? draft.problems(appriseEnabled: apprise.appriseEnabled) : [:]
                Section {
                    TextField("Name", text: $draft.name, prompt: Text("Family alerts"))
                    FieldProblem(text: problems[.name])
                    Toggle("Enabled", isOn: $draft.enabled)
                } footer: {
                    if !draft.enabled { Text("Rules don't use a disabled template: they fall back to the default.") }
                }

                messageSection(problems)
                previewSection
                deliverySection(problems)
                defaultsSection

                if template != nil {
                    Section {
                        Button("Delete Template", role: .destructive) { confirmingDelete = true }
                    }
                }
            }
            .disabled(saving)
            .navigationTitle(template == nil ? "New Template" : "Edit Template")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { if draft == original { dismiss() } else { confirmingDiscard = true } }
                        .disabled(saving)
                }
                ToolbarItem(placement: .confirmationAction) {
                    if saving {
                        ProgressView().accessibilityLabel("Saving")
                    } else {
                        Button(template == nil ? "Create" : "Save") { Task { await save() } }.bold()
                    }
                }
            }
            .confirmationDialog("Discard Your Changes?", isPresented: $confirmingDiscard, titleVisibility: .visible) {
                Button("Discard Changes", role: .destructive) { dismiss() }
                Button("Keep Editing", role: .cancel) {}
            }
            .confirmationDialog(
                "Delete \u{201C}\(template?.name ?? "")\u{201D}?", isPresented: $confirmingDelete,
                titleVisibility: .visible
            ) {
                Button("Delete Template", role: .destructive) { Task { await delete() } }
            } message: {
                let users = template.map { model.rulesUsing($0).count } ?? 0
                Text(
                    users == 0
                        ? "No rule uses it."
                        : "\(users == 1 ? "1 rule uses" : "\(users) rules use") it; \(users == 1 ? "it" : "they") will use the default template instead."
                )
            }
            .saveFailure($saveError, title: template == nil ? "Couldn't Create the Template" : "Couldn't Save the Template")
        }
        .interactiveDismissDisabled(saving || draft != original)
    }

    private func messageSection(_ problems: [GeofenceTemplateDraft.Field: String]) -> some View {
        Section {
            TextField("Title", text: $draft.titleTemplate, prompt: Text("{{subjectName}} {{eventVerb}} {{geofenceName}}"))
                .focused($focus, equals: .title)
                .textInputAutocapitalization(.sentences)
            FieldProblem(text: problems[.title])
            TextField("Message", text: $draft.bodyTemplate, prompt: Text("Message"), axis: .vertical)
                .lineLimit(3...8)
                .focused($focus, equals: .body)
            FieldProblem(text: problems[.body])
            Menu {
                ForEach(GeofenceTemplateDraft.macros) { macro in
                    Button {
                        insert(macro)
                    } label: {
                        Text(macro.token)
                        Text("\(macro.meaning) · \(macro.example)")
                    }
                }
            } label: {
                Label("Insert Placeholder", systemImage: "curlybraces")
            }
        } header: {
            Text("Message")
        } footer: {
            Text("Placeholders are filled in for each event. Leave the title or message blank for GeoPulse's own wording.")
        }
    }

    private var previewSection: some View {
        Section("Preview") {
            ForEach(GeofenceEventType.allCases, id: \.self) { type in
                let sample = draft.preview(type, subject: subject, timestamp: timestamp)
                HStack(alignment: .top, spacing: 12) {
                    GeofenceEventIcon(type: type)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(sample.title).font(.subheadline.weight(.semibold))
                        Text(sample.body).font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                    }
                }
                .padding(.vertical, 2)
                .accessibilityElement(children: .combine)
            }
        }
    }

    private func deliverySection(_ problems: [GeofenceTemplateDraft.Field: String]) -> some View {
        Section {
            Toggle("GeoPulse Inbox", isOn: $draft.sendInApp)
            if apprise.appriseEnabled {
                Toggle("Apprise", isOn: $draft.sendExternal)
                if draft.sendExternal {
                    Picker("Send To", selection: $draft.routing) {
                        Text("URLs").tag(GeofenceRouting.urls)
                        Text("Config Key").tag(GeofenceRouting.keyTag)
                    }
                    .pickerStyle(.segmented)
                    if draft.routing == .urls {
                        TextField(
                            "Destination URLs", text: $draft.destination,
                            prompt: Text("tgram://TOKEN/CHAT_ID\ndiscord://WEBHOOK"), axis: .vertical
                        )
                        .lineLimit(2...6)
                        .font(.callout.monospaced())
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        FieldProblem(text: problems[.destination])
                    } else {
                        TextField("Config Key", text: $draft.configKey, prompt: Text("my-apprise-config"))
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                        FieldProblem(text: problems[.configKey])
                        TextField("Tag (Optional)", text: $draft.tag, prompt: Text("Tag (optional)"))
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                        FieldProblem(text: problems[.tag])
                    }
                    Button {
                        Task { await test() }
                    } label: {
                        HStack {
                            Label("Send a Test Notification", systemImage: "paperplane")
                            if testing {
                                Spacer()
                                ProgressView()
                            }
                        }
                    }
                    .disabled(testing)
                    if let testResult {
                        Label(testResult.text, systemImage: testResult.success ? "checkmark.circle.fill" : "xmark.octagon.fill")
                            .font(.footnote)
                            .foregroundStyle(testResult.success ? .green : .red)
                    }
                }
            }
            FieldProblem(text: problems[.channels])
        } header: {
            Text("Delivery")
        } footer: {
            if !apprise.appriseEnabled {
                Text("Apprise (Telegram, Discord, email and more) isn't turned on on this server.")
            } else if !apprise.appriseConfigured {
                Text("Apprise is turned on but your administrator hasn't finished setting it up.")
            } else if draft.sendExternal && draft.routing == .urls {
                Text("One Apprise URL per line.")
            } else if draft.sendExternal {
                Text("A configuration stored in Apprise, and optionally a tag in it.")
            } else {
                Text("Apprise sends to Telegram, Discord, email and other services.")
            }
        }
        .onChange(of: draft.destination) { _, _ in testResult = nil }
        .onChange(of: draft.configKey) { _, _ in testResult = nil }
        .onChange(of: draft.routing) { _, _ in testResult = nil }
    }

    private var defaultsSection: some View {
        Section {
            Toggle("Default for Entering", isOn: $draft.defaultForEnter)
            Toggle("Default for Leaving", isOn: $draft.defaultForLeave)
        } header: {
            Text("Default")
        } footer: {
            Text(defaultsFooter)
        }
    }

    private var defaultsFooter: String {
        var lines = ["Rules without their own template use the default."]
        for type in GeofenceEventType.allCases where type == .enter ? draft.defaultForEnter : draft.defaultForLeave {
            if let current = model.templates.first(where: { $0.isDefault(for: type) }), current.id != template?.id {
                lines.append("Replaces \u{201C}\(current.name)\u{201D} as the default for \(type == .enter ? "entering" : "leaving").")
            }
        }
        return lines.joined(separator: " ")
    }

    private func insert(_ macro: GeofenceMacro) {
        if focus == .title {
            draft.titleTemplate = Self.appending(macro.token, to: draft.titleTemplate)
        } else {
            draft.bodyTemplate = Self.appending(macro.token, to: draft.bodyTemplate)
        }
    }

    private static func appending(_ token: String, to text: String) -> String {
        text.isEmpty || text.hasSuffix(" ") || text.hasSuffix("\n") ? text + token : text + " " + token
    }

    private func test() async {
        if let problem = draft.testProblem {
            testResult = (false, problem)
            return
        }
        guard let identity = AccountModel.shared.identity, let client = AccountModel.shared.client else { return }
        testing = true
        defer { testing = false }
        do {
            let result = try await client.testGeofenceTemplate(draft, subject: subject, timestamp: timestamp)
            guard identity == AccountModel.shared.identity else { return }
            let status = result.statusCode.map { " (HTTP \($0))" } ?? ""
            testResult = (
                result.success,
                (result.detail ?? (result.success ? "The test notification was sent." : "Apprise didn't accept it.")) + status
            )
        } catch {
            AccountModel.shared.handle(error)
            testResult = (false, error.localizedDescription)
        }
    }

    private func save() async {
        showProblems = true
        if let problem = draft.problem(appriseEnabled: apprise.appriseEnabled) {
            saveError = problem
            return
        }
        saving = true
        defer { saving = false }
        do {
            try await model.save(draft, editing: template)
            dismiss()
        } catch {
            saveError = error.localizedDescription
        }
    }

    private func delete() async {
        guard let template else { return }
        saving = true
        defer { saving = false }
        do {
            try await model.delete(template)
            dismiss()
        } catch {
            saveError = error.localizedDescription
        }
    }
}

// MARK: - Event

struct GeofenceEventDetail: View {
    @ObservedObject var model: GeofencesModel
    @State private var event: GeofenceEvent?
    @State private var marking = false
    @State private var failure: String?

    init(eventId: Int64, model: GeofencesModel) {
        self.model = model
        _event = State(initialValue: model.events.first { $0.id == eventId })
    }

    var body: some View {
        Group {
            if let event {
                content(event)
            } else {
                ContentUnavailableView("Event Not Found", systemImage: "bell.slash")
            }
        }
        .navigationTitle(event.map { $0.eventType == .enter ? "Entered" : "Left" } ?? "Event")
        .navigationBarTitleDisplayMode(.inline)
        .saveFailure($failure, title: "Couldn't Mark the Event")
    }

    private func content(_ event: GeofenceEvent) -> some View {
        let rule = event.ruleId.flatMap { id in model.rules.first { $0.id == id } }
        let point = event.pointLat.flatMap { lat in event.pointLon.map { CLLocationCoordinate2D(latitude: lat, longitude: $0) } }
        let calendar = Formatting.calendar
        return List {
            if rule?.bounds != nil || point != nil {
                Section {
                    GeofenceRulesMap(rules: rule.map { [$0] } ?? [], selectedId: rule?.id, point: point, height: 220)
                        .listRowInsets(EdgeInsets())
                        .accessibilityHidden(true)
                }
            }
            Section {
                HStack(spacing: 12) {
                    GeofenceEventIcon(type: event.eventType)
                    Text(event.headline).font(.headline)
                }
                .padding(.vertical, 2)
                LabeledContent("When", value: Formatting.dayAndTime(event.occurredAt, in: calendar))
                LabeledContent("Person", value: event.subjectDisplayName ?? "Unknown")
                LabeledContent("Rule") {
                    Text(rule == nil && event.ruleId != nil ? "\(event.ruleName ?? "Rule") (deleted)" : event.ruleName ?? "—")
                }
            }
            Section("Notification") {
                if let title = event.title?.nonEmpty { LabeledContent("Title") { Text(title).multilineTextAlignment(.trailing) } }
                if let message = event.message?.nonEmpty {
                    VStack(alignment: .leading, spacing: 4) {
                        Text("Message").font(.footnote).foregroundStyle(Color(.secondaryLabel))
                        Text(message).textSelection(.enabled)
                    }
                }
                if let status = event.deliveryStatus {
                    LabeledContent("Delivery", value: GeofenceText.delivery(status))
                }
                if let attempts = event.deliveryAttempts, attempts > 0 {
                    LabeledContent("Attempts", value: attempts.formatted())
                }
                if let delivered = event.deliveredAt, event.deliveryStatus == .sent {
                    LabeledContent("Delivered", value: Formatting.dayAndTime(delivered, in: calendar))
                }
                if let detail = event.lastDeliveryError?.nonEmpty {
                    // A skipped delivery says why (no external route); only a failed one is an error.
                    if event.deliveryStatus == .failed {
                        FieldProblem(text: detail)
                    } else {
                        Text(detail).font(.footnote).foregroundStyle(Color(.secondaryLabel))
                    }
                }
            }
            if let point {
                Section("Point") {
                    let text = String(format: "%.6f, %.6f", point.latitude, point.longitude)
                    LabeledContent("Coordinates") { Text(text).textSelection(.enabled).monospacedDigit() }
                    Button("Open in Maps", systemImage: "map") { openInMaps(point, name: event.headline) }
                    Button("Copy Coordinates", systemImage: "doc.on.doc") { UIPasteboard.general.string = text }
                }
            }
            Section {
                if event.seen {
                    LabeledContent("Seen", value: event.seenAt.map { Formatting.dayAndTime($0, in: calendar) } ?? "Yes")
                } else {
                    Button {
                        Task { await markSeen(event) }
                    } label: {
                        HStack {
                            Label("Mark as Seen", systemImage: "checkmark.circle")
                            if marking {
                                Spacer()
                                ProgressView()
                            }
                        }
                    }
                    .disabled(marking)
                }
            }
        }
        .listStyle(.insetGrouped)
    }

    private func markSeen(_ event: GeofenceEvent) async {
        marking = true
        defer { marking = false }
        do {
            try await model.markSeen(event)
            var seen = event
            seen.seen = true
            seen.seenAt = .now
            self.event = model.events.first { $0.id == event.id } ?? seen
        } catch {
            failure = error.localizedDescription
        }
    }

    private func openInMaps(_ point: CLLocationCoordinate2D, name: String) {
        var components = URLComponents(string: "maps://")!
        components.queryItems = [
            URLQueryItem(name: "q", value: name),
            URLQueryItem(name: "ll", value: "\(point.latitude),\(point.longitude)")
        ]
        if let url = components.url { UIApplication.shared.open(url) }
    }
}
