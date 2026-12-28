import SwiftUI
import TrackerCore

// The profile's Timeline & Map and Appearance sections, like the web's TimelineDisplayTab.vue and AppearanceTab.vue.
// Both edit the timeline display preferences; each saves only its own half (the server merges), then the profile
// and the Timeline load again so the maps follow at once.

/// Saves one half of the display preferences and makes the app follow.
@MainActor
private func saveDisplay(_ body: Data, account: AccountModel) async throws {
    guard let client = account.client else { return }
    _ = try await client.updateTimelineDisplay(body)
    await account.loadProfile()
    await TimelineModel.shared.load(force: true)
}

// MARK: - Timeline & Map

struct TimelineMapSettingsView: View {
    @EnvironmentObject private var account: AccountModel
    @State private var original: TimelineDisplayForm?
    @State private var form: TimelineDisplayForm?
    @State private var saving = false
    @State private var failure: String?

    var body: some View {
        Group {
            if let original, let form = Binding($form) {
                content(form, original: original)
            } else {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .navigationTitle("Timeline & Map")
        .navigationBarTitleDisplayMode(.inline)
        .task {
            if account.profile == nil { await account.loadProfile() }
            if form == nil, let profile = account.profile { reset(profile) }
        }
    }

    private func reset(_ profile: UserProfile) {
        original = TimelineDisplayForm(profile.timelineDisplay)
        form = original
    }

    private func content(_ form: Binding<TimelineDisplayForm>, original: TimelineDisplayForm) -> some View {
        let value = form.wrappedValue
        let problems = value.problems
        return Form {
            Section {
                Picker("Map", selection: form.mapRenderMode.animation()) {
                    Text("Vector").tag("VECTOR")
                    Text("Raster").tag("RASTER")
                }
                .pickerStyle(.segmented)
                .listRowSeparator(.hidden)
                if value.mapRenderMode == "VECTOR" {
                    URLField(title: "Custom Style URL", prompt: "https://…/style.json", text: form.customMapStyleUrl)
                    Toggle("3D Buildings", isOn: form.enable3dBuildingsByDefault)
                } else {
                    URLField(title: "Custom Tile URL", prompt: "https://…/{z}/{x}/{y}.png", text: form.customMapTileUrl)
                }
            } header: {
                Text("Map Style")
            } footer: {
                if let problem = problems[value.mapRenderMode == "VECTOR" ? .styleUrl : .tileUrl] {
                    FieldProblem(text: problem)
                } else if value.mapRenderMode == "VECTOR" {
                    Text(
                        "Leave empty for OpenFreeMap. 3D buildings show from street level on MapTiler styles with building heights. Switching to Raster keeps this URL."
                    )
                } else {
                    Text("A tile URL with {z}, {x} and {y}. Leave empty for OpenStreetMap. Switching to Vector keeps this URL.")
                }
            }
            Section {
                Toggle("Road Matching", isOn: form.mapMatchingEnabled.animation())
                    .disabled(!value.mapMatchingAvailable)
                if value.mapMatchingAvailable && value.mapMatchingEnabled {
                    ForEach(TimelineDisplayForm.matchableMovementTypes, id: \.self) { type in
                        let raw = value.mapMatchingExcludedMovementTypes.contains(type)
                        Button {
                            var types = Set(form.wrappedValue.mapMatchingExcludedMovementTypes)
                            if raw { types.remove(type) } else { types.insert(type) }
                            form.wrappedValue.mapMatchingExcludedMovementTypes = TimelineDisplayForm.matchableMovementTypes.filter(
                                types.contains)
                        } label: {
                            HStack {
                                Text(Formatting.movementLabel(type)).foregroundStyle(Color(.label))
                                Spacer()
                                Text(raw ? "Recorded GPS" : "Roads")
                                    .foregroundStyle(raw ? Color(.secondaryLabel) : Color.accentColor)
                            }
                        }
                        .accessibilityValue(raw ? "Recorded GPS" : "Roads")
                    }
                }
            } header: {
                Text("Road Matching")
            } footer: {
                if !value.mapMatchingAvailable {
                    Text("Unavailable until an administrator sets up a Valhalla service.")
                } else if value.mapMatchingEnabled {
                    Text(
                        "Trips are drawn along the roads. Tap a movement type to keep its recorded GPS path instead. Your data and timeline don't change."
                    )
                } else {
                    Text("Draw trips along the roads they took. Your data and timeline don't change.")
                }
            }
            Section {
                Toggle("Simplify Paths", isOn: form.pathSimplificationEnabled.animation())
                if value.pathSimplificationEnabled {
                    VStack(alignment: .leading, spacing: 6) {
                        LabeledContent("Tolerance", value: "\(Int(value.pathSimplificationTolerance)) m")
                        Slider(value: form.pathSimplificationTolerance, in: 1...50, step: 1) {
                            Text("Tolerance")
                        } minimumValueLabel: {
                            Text("1").font(.caption)
                        } maximumValueLabel: {
                            Text("50").font(.caption)
                        }
                    }
                    VStack(alignment: .leading, spacing: 6) {
                        LabeledContent("Maximum Points", value: value.pathMaxPoints == 0 ? "No Limit" : "\(value.pathMaxPoints)")
                        Slider(
                            value: Binding(
                                get: { Double(form.wrappedValue.pathMaxPoints) },
                                set: { form.wrappedValue.pathMaxPoints = Int($0) }), in: 0...500, step: 10
                        ) {
                            Text("Maximum Points")
                        } minimumValueLabel: {
                            Text("0").font(.caption)
                        } maximumValueLabel: {
                            Text("500").font(.caption)
                        }
                    }
                    Toggle("Adaptive", isOn: form.pathAdaptiveSimplification)
                }
            } header: {
                Text("Paths")
            } footer: {
                Text(
                    value.pathSimplificationEnabled
                        ? "Lower tolerance keeps more detail; higher draws fewer points. Over the maximum, the tolerance goes up on its own. Adaptive simplifies long trips more than short ones."
                        : "Paths are drawn with every point. Your data doesn't change either way.")
            }
            Section {
                Picker("Opens On", selection: form.defaultDateRangePreset) {
                    Text("Today (Default)").tag("")
                    ForEach(TimelineDisplayForm.dateRangePresets) { Text($0.label).tag($0.value) }
                }
                Toggle("Show Unknown Activity", isOn: form.showUnknownActivity)
                Toggle("Current-Location Telemetry", isOn: form.showCurrentLocationTelemetry)
            } header: {
                Text("GeoPulse Web")
            } footer: {
                Text(
                    "How the web's Timeline, Dashboard and Reports open, whether its timeline shows data gaps, and whether its current-location popup shows battery and speed."
                )
            }
            Section {
                Button("Reset to Defaults") {
                    withAnimation { form.wrappedValue = form.wrappedValue.defaults() }
                }
                .disabled(value == value.defaults())
            }
        }
        .scrollDismissesKeyboard(.interactively)
        .settingsSaving(changed: value != original, valid: problems.isEmpty, saving: saving) { Task { await save() } }
        .saveFailure($failure)
    }

    private func save() async {
        guard let form else { return }
        saving = true
        defer { saving = false }
        do {
            try await saveDisplay(try form.request(), account: account)
            if let profile = account.profile { reset(profile) }
        } catch {
            account.handle(error)
            failure = error.localizedDescription
        }
    }
}

/// A URL typed into a list row, full width, with its name above it.
struct URLField: View {
    let title: String
    let prompt: String
    @Binding var text: String

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title).font(.footnote).foregroundStyle(Color(.secondaryLabel))
            TextField(title, text: $text, prompt: Text(verbatim: prompt), axis: .vertical)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .keyboardType(.URL)
                .lineLimit(1...3)
        }
    }
}

// MARK: - Appearance

struct AppearanceSettingsView: View {
    @EnvironmentObject private var account: AccountModel
    @State private var original: AppearanceForm?
    @State private var form: AppearanceForm?
    @State private var saving = false
    @State private var failure: String?

    var body: some View {
        Group {
            if let original, let form = Binding($form) {
                content(form, original: original)
            } else {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .navigationTitle("Appearance")
        .navigationBarTitleDisplayMode(.inline)
        .task {
            if account.profile == nil { await account.loadProfile() }
            if form == nil, let profile = account.profile { reset(profile) }
        }
    }

    private func reset(_ profile: UserProfile) {
        original = AppearanceForm(profile.preferences)
        form = original
    }

    private func content(_ form: Binding<AppearanceForm>, original: AppearanceForm) -> some View {
        let value = form.wrappedValue
        let appearance = value.resolved
        let schemeName = AppearanceForm.schemeName(value.colorScheme)
        return Form {
            Section {
                PathPreview(appearance: appearance)
                    .listRowInsets(EdgeInsets(top: 12, leading: 12, bottom: 12, trailing: 12))
            } footer: {
                Text(
                    "Your choices on light, dark and satellite maps, before you save: trips in the path color, a selected car trip in speed colors."
                )
            }
            Section {
                ForEach(MapAppearance.colorSchemes, id: \.self) { scheme in
                    Button {
                        withAnimation { form.wrappedValue.choose(scheme: scheme) }
                    } label: {
                        HStack(alignment: .top, spacing: 12) {
                            VStack(alignment: .leading, spacing: 4) {
                                Text(AppearanceForm.schemeName(scheme)).foregroundStyle(Color(.label))
                                Text(AppearanceForm.schemeDescription(scheme)).font(.footnote).foregroundStyle(Color(.secondaryLabel))
                                Swatches(colors: schemeSwatches(scheme))
                            }
                            Spacer()
                            if value.colorScheme == scheme {
                                Image(systemName: "checkmark").foregroundStyle(Color.accentColor).fontWeight(.semibold)
                            }
                        }
                        .padding(.vertical, 2)
                    }
                    .accessibilityAddTraits(value.colorScheme == scheme ? .isSelected : [])
                }
            } header: {
                Text("Color Vision")
            } footer: {
                Text(
                    value.isCustomized
                        ? "Customized: some colors below differ from \(schemeName). Choosing a preset sets them all again."
                        : "A preset sets path, speed, day and heatmap colors at once, and the movement colors in charts. You can still change single colors below."
                )
            }
            Section {
                ColorRow(title: "Path Color", value: form.defaultPathColor, schemeColor: value.preset.defaultPathColor)
                ColorRow(title: "Selected Trip", value: form.activePathColor, schemeColor: value.preset.activePathColor)
                VStack(alignment: .leading, spacing: 6) {
                    LabeledContent("Line Width", value: "\(value.pathWidth) pt")
                    Slider(
                        value: Binding(get: { Double(form.wrappedValue.pathWidth) }, set: { form.wrappedValue.pathWidth = Int($0) }),
                        in: 2...10, step: 1
                    ) {
                        Text("Line Width")
                    } minimumValueLabel: {
                        Text("Thin").font(.caption)
                    } maximumValueLabel: {
                        Text("Thick").font(.caption)
                    }
                }
                Toggle("Outline", isOn: form.pathOutlineEnabled)
            } header: {
                Text("Paths")
            } footer: {
                Text(
                    "An unset color follows the color scheme. The selected trip is drawn a little thicker; an outline keeps lines visible on any map."
                )
            }
            Section {
                Picker(selection: form.speedBandPalette) {
                    PaletteOption(title: "Follow \(schemeName)", colors: value.speedBandSwatches(value.preset.speedBandPalette)).tag("")
                    ForEach(AppearanceForm.speedBandOptions, id: \.self) { key in
                        PaletteOption(title: AppearanceForm.speedBandName(key), colors: value.speedBandSwatches(key)).tag(key)
                    }
                } label: {
                    Text("Driving Speed")
                }
                .pickerStyle(.navigationLink)
            } header: {
                Text("Speed Colors")
            } footer: {
                Text(speedFooter)
            }
            Section {
                Toggle("Color Paths by Day", isOn: form.colorPathsByDay)
                Picker(selection: form.dayPalette) {
                    PaletteOption(
                        title: "Follow \(schemeName)",
                        colors: MapAppearance.dayPalettes[value.preset.dayPalette] ?? []
                    ).tag("")
                    ForEach(AppearanceForm.dayPaletteOptions, id: \.self) { key in
                        PaletteOption(title: AppearanceForm.dayPaletteName(key), colors: MapAppearance.dayPalettes[key] ?? []).tag(key)
                    }
                } label: {
                    Text("Day Colors")
                }
                .pickerStyle(.navigationLink)
            } header: {
                Text("Multi-Day Ranges")
            } footer: {
                Text(
                    "Each day of a range in its own color, like the dots by the day headers. Long ranges run along the heatmap colors. You can also switch this on the map."
                )
            }
            Section {
                Picker(selection: form.heatmapGradient) {
                    GradientOption(
                        title: "Follow \(schemeName)",
                        stops: MapAppearance.heatmapGradients[value.preset.heatmapGradient] ?? []
                    ).tag("")
                    ForEach(AppearanceForm.heatmapOptions, id: \.self) { key in
                        GradientOption(title: AppearanceForm.heatmapName(key), stops: MapAppearance.heatmapGradients[key] ?? []).tag(key)
                    }
                } label: {
                    Text("Heatmap Colors")
                }
                .pickerStyle(.navigationLink)
                Toggle("Scale Bar", isOn: form.showMapScale)
            } header: {
                Text("Map")
            } footer: {
                Text("Viridis and Cividis stay readable for every color vision type. The scale bar uses your distance unit.")
            }
            Section {
                Button("Reset to Defaults") { withAnimation { form.wrappedValue = .defaults } }
                    .disabled(value == .defaults)
            }
        }
        .settingsSaving(changed: value != original, saving: saving) { Task { await save() } }
        .saveFailure($failure)
    }

    private var speedFooter: String {
        let miles = Formatting.preferences.miles
        let (slow, medium, unit) = miles ? (6, 16, "mph") : (10, 25, "km/h")
        return
            "A selected car trip is colored by speed: slow under \(slow) \(unit), medium \(slow)–\(medium) \(unit), fast over \(medium) \(unit). Off draws it in the selected trip color."
    }

    private func schemeSwatches(_ scheme: String) -> [String] {
        let preset = MapAppearance.preset(scheme)
        let bands = MapAppearance.speedBandPalettes[preset.speedBandPalette]
        return [preset.defaultPathColor, preset.activePathColor] + [bands?.slow, bands?.medium, bands?.fast].compactMap { $0 }
    }

    private func save() async {
        guard let form else { return }
        saving = true
        defer { saving = false }
        do {
            try await saveDisplay(try form.request(), account: account)
            if let profile = account.profile { reset(profile) }
        } catch {
            account.handle(error)
            failure = error.localizedDescription
        }
    }
}

/// A color that follows the scheme until the user picks one.
private struct ColorRow: View {
    let title: String
    @Binding var value: String
    let schemeColor: String

    var body: some View {
        HStack {
            ColorPicker(
                selection: Binding(
                    get: { Color(hex: value.isEmpty ? schemeColor : value) },
                    set: { value = AppearanceForm.hex($0.hex) }), supportsOpacity: false
            ) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(title)
                    Text(value.isEmpty ? "From color scheme" : value.uppercased())
                        .font(.footnote).foregroundStyle(Color(.secondaryLabel))
                }
            }
            if !value.isEmpty {
                Button("Use Scheme Color", systemImage: "arrow.uturn.backward.circle.fill") { value = "" }
                    .labelStyle(.iconOnly)
                    .foregroundStyle(Color(.secondaryLabel))
                    .buttonStyle(.borderless)
            }
        }
    }
}

private struct Swatches: View {
    let colors: [String]
    var body: some View {
        HStack(spacing: 4) {
            ForEach(Array(colors.enumerated()), id: \.offset) { _, color in
                Circle().fill(Color(hex: color)).frame(width: 14, height: 14)
                    .overlay { Circle().strokeBorder(Color(.separator), lineWidth: 0.5) }
            }
        }
        .accessibilityHidden(true)
    }
}

private struct PaletteOption: View {
    let title: String
    let colors: [String]
    var body: some View {
        HStack(spacing: 10) {
            Text(title)
            Spacer()
            Swatches(colors: colors)
        }
    }
}

private struct GradientOption: View {
    let title: String
    let stops: [(stop: Double, color: String)]
    var body: some View {
        HStack(spacing: 10) {
            Text(title)
            Spacer()
            LinearGradient(
                stops: stops.map { Gradient.Stop(color: Color(hex: $0.color), location: $0.stop) },
                startPoint: .leading, endPoint: .trailing
            )
            .frame(width: 70, height: 12)
            .clipShape(Capsule())
            .accessibilityHidden(true)
        }
    }
}

/// A sample route on three backgrounds: a trip in the path color and a selected car trip in speed colors (or the
/// selected color with speed colors off), with the line width and outline chosen.
private struct PathPreview: View {
    let appearance: MapAppearance

    var body: some View {
        HStack(spacing: 8) {
            tile(
                "Light",
                background: LinearGradient(colors: [Color(hex: "#f2efe9"), Color(hex: "#e4e0d8")], startPoint: .top, endPoint: .bottom),
                roads: Color.white)
            tile(
                "Dark",
                background: LinearGradient(colors: [Color(hex: "#262a33"), Color(hex: "#1b1e24")], startPoint: .top, endPoint: .bottom),
                roads: Color(hex: "#3a3f4a"))
            tile(
                "Satellite",
                background: LinearGradient(
                    colors: [Color(hex: "#4b5a3a"), Color(hex: "#2f3b2a"), Color(hex: "#5a5040")],
                    startPoint: .topLeading, endPoint: .bottomTrailing),
                roads: Color(hex: "#7a7464").opacity(0.6))
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Preview of the path colors on light, dark and satellite maps")
    }

    private func tile(_ name: String, background: LinearGradient, roads: Color) -> some View {
        VStack(spacing: 4) {
            Canvas { context, size in
                // A few roads.
                var grid = Path()
                grid.move(to: CGPoint(x: 0, y: size.height * 0.3))
                grid.addLine(to: CGPoint(x: size.width, y: size.height * 0.42))
                grid.move(to: CGPoint(x: size.width * 0.62, y: 0))
                grid.addLine(to: CGPoint(x: size.width * 0.5, y: size.height))
                context.stroke(grid, with: .color(roads), lineWidth: 3)

                let trip = path([(0.08, 0.85), (0.25, 0.7), (0.35, 0.74), (0.5, 0.55)], in: size)
                draw(trip, color: appearance.defaultPathColor, width: appearance.pathWidth, dashed: true, in: &context)
                let car = [(0.5, 0.55), (0.62, 0.42), (0.7, 0.3), (0.82, 0.22), (0.93, 0.12)]
                let colors: [String] =
                    appearance.speedBandColors.map { [$0.slow, $0.medium, $0.fast, $0.fast] }
                    ?? Array(repeating: appearance.activePathColor, count: 4)
                if appearance.outlineEnabled {
                    context.stroke(
                        path(car, in: size), with: .color(Color(hex: MapAppearance.outlineColor(appearance.activePathColor))),
                        style: StrokeStyle(lineWidth: appearance.highlightedPathWidth + 3, lineCap: .round, lineJoin: .round))
                }
                for index in 0..<car.count - 1 {
                    let piece = path([car[index], car[index + 1]], in: size)
                    context.stroke(
                        piece, with: .color(Color(hex: colors[index])),
                        style: StrokeStyle(lineWidth: appearance.highlightedPathWidth, lineCap: .round, lineJoin: .round))
                }
            }
            .background(background)
            .frame(height: 96)
            .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
            Text(name).font(.caption2).foregroundStyle(Color(.secondaryLabel))
        }
        .frame(maxWidth: .infinity)
    }

    private func path(_ points: [(Double, Double)], in size: CGSize) -> Path {
        var path = Path()
        for (index, point) in points.enumerated() {
            let location = CGPoint(x: point.0 * size.width, y: point.1 * size.height)
            if index == 0 { path.move(to: location) } else { path.addLine(to: location) }
        }
        return path
    }

    private func draw(_ path: Path, color: String, width: Double, dashed: Bool, in context: inout GraphicsContext) {
        if appearance.outlineEnabled {
            context.stroke(
                path, with: .color(Color(hex: MapAppearance.outlineColor(color))),
                style: StrokeStyle(lineWidth: width + 3, lineCap: .round, lineJoin: .round, dash: dashed ? [width * 2, width * 1.5] : []))
        }
        context.stroke(
            path, with: .color(Color(hex: color)),
            style: StrokeStyle(lineWidth: width, lineCap: .round, lineJoin: .round, dash: dashed ? [width * 2, width * 1.5] : []))
    }
}
