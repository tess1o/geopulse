import MapLibre
import SwiftUI
import TrackerCore

/// Adding a missing activity (the web's missing-activity editor): stays and trips with their times and places,
/// previewed by the server, saved as one correction. Like the web it can fill one of the shown days' data gaps
/// (the only one is chosen, several are a choice) or any other time, where it replaces what the timeline has.
struct GapFillSheet: View {
    let title: String
    /// The shown days' completed gaps (`GapFill.gaps`).
    let gaps: [GapFill.Gap]
    /// The gap to start in; nil for another time.
    let initial: GapFill.Gap?
    /// The shown days, for the times of an activity outside a gap.
    let rangeStart: Date
    let rangeEnd: Date
    /// The stays around a gap: a trip's ends default to them.
    let around: (GapFill.Gap) -> (before: TimelineCorrections.Place?, after: TimelineCorrections.Place?)
    /// A point to start from (the dropped pin).
    let suggestion: CLLocationCoordinate2D?
    let calendar: Calendar
    var onSave: CorrectionSaver
    @State private var chosen: GapFill.Gap?
    @State private var started = false
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let places = chosen.map(around)
        NavigationStack {
            ActivityBatchForm(
                title: title, context: chosen?.interval, window: window,
                before: places?.before, after: places?.after, suggestion: suggestion, initial: nil,
                calendar: calendar, onSave: onSave, onDone: { dismiss() }, onCancel: { dismiss() }
            ) {
                Section {
                    if options.isEmpty {
                        TimeRangeText(interval: window, calendar: calendar)
                    } else {
                        Picker("Time", selection: $chosen) {
                            ForEach(options) { gap in
                                Text(Formatting.gap(gap, in: calendar))
                                    .tag(Optional(gap))
                            }
                            Text("Other Time").tag(GapFill.Gap?.none)
                        }
                        .pickerStyle(.menu)
                    }
                } header: {
                    Text(chosen != nil ? "Data Gap" : "When")
                } footer: {
                    Text(
                        chosen != nil
                            ? "GeoPulse has no points for this time. Recorded GPS data stays unchanged."
                            : "Set the times below. What you add replaces what the timeline shows then; recorded GPS data stays unchanged.")
                }
            }
        }
        .onAppear {
            guard !started else { return }
            started = true
            chosen = initial
        }
    }

    /// The gaps to choose from; the one the sheet opened with keeps its own times (a gap row's whole gap).
    private var options: [GapFill.Gap] {
        guard let initial, !gaps.contains(initial) else { return gaps }
        let others = gaps.filter { $0.id != initial.id }
        return (others + [initial]).sorted { $0.start < $1.start }
    }

    private var window: DateInterval {
        chosen?.interval ?? GapFill.defaultWindow(from: rangeStart, to: rangeEnd, now: Date(), calendar: calendar)
    }
}

/// "Mon 16 Mar at 09:00 – Mon 16 Mar at 11:00", in the form's first section.
struct TimeRangeText: View {
    let interval: DateInterval
    let calendar: Calendar

    var body: some View {
        Text("\(Formatting.dayAndTime(interval.start, in: calendar)) – \(Formatting.dayAndTime(interval.end, in: calendar))")
            .font(.subheadline)
            .foregroundStyle(Color(.secondaryLabel))
    }
}

/// What happened in a time range, as stays and trips: a data gap filled in, a missing activity added, or an item
/// rebuilt ("Rebuild this interval" on the web). Each change is previewed by the server and saved as one correction.
struct ActivityBatchForm<Context: View>: View {
    let title: String
    /// Bounds the preview (the chosen gap, the rebuilt item); nil lets the server bound it by the activities.
    let context: DateInterval?
    /// The time new activities fill: the gap or item, or a default when there is none.
    let window: DateInterval
    let before: TimelineCorrections.Place?
    let after: TimelineCorrections.Place?
    let suggestion: CLLocationCoordinate2D?
    /// The activities to start from; nil starts like a gap (a stay at the suggestion, or a trip between the stays).
    let initial: [GapFill.Activity]?
    let calendar: Calendar
    var onSave: CorrectionSaver
    var onDone: () -> Void
    /// Shown as a Cancel button that asks first; nil in a pushed view, where Back leaves.
    var onCancel: (() -> Void)?
    /// The form's first section: what time this is about.
    @ViewBuilder var contextSection: Context
    @State private var activities: [GapFill.Activity] = []
    @StateObject private var previewer = CorrectionPreviewer(delay: .milliseconds(400))
    @State private var confirmingDiscard = false

    var body: some View {
        Form {
            contextSection
            ForEach($activities.indices, id: \.self) { index in
                ActivityEditor(
                    activity: $activities[index], number: activities.count > 1 ? index + 1 : nil,
                    suggestion: suggestion, calendar: calendar,
                    onRemove: activities.count > 1 ? { activities.remove(at: index) } : nil)
            }
            Section {
                Button("Add Another Activity", systemImage: "plus") { addActivity() }
            }
            PreviewSection(previewer: previewer, calendar: calendar, waiting: problem)
        }
        .environment(\.timeZone, calendar.timeZone)
        .environment(\.locale, Formatting.locale)
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if let onCancel {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { confirmingDiscard = true }
                        .disabled(previewer.saving)
                        .confirmationDialog("Discard these activities?", isPresented: $confirmingDiscard, titleVisibility: .visible) {
                            Button("Discard", role: .destructive, action: onCancel)
                        }
                }
            }
            ToolbarItem(placement: .confirmationAction) {
                if previewer.saving {
                    ProgressView()
                } else {
                    Button("Save") { previewer.save(with: onSave, then: onDone) }.disabled(!previewer.canSave)
                }
            }
        }
        .disabled(previewer.saving)
        .interactiveDismissDisabled()
        .onAppear {
            guard activities.isEmpty else { return }
            if let initial, !initial.isEmpty { activities = initial } else { addActivity() }
        }
        .onChange(of: context) { _, gap in
            // Another gap chosen: the activities move to it, like the web's gap choice.
            guard let gap, !activities.isEmpty else { return }
            activities[0].start = gap.start
            activities[activities.count - 1].end = gap.end
        }
        .onChange(of: request, initial: true) { _, request in previewer.update(request) }
        .correctionSaveAlert(previewer)
    }

    /// What is missing before the activities can be previewed, or nil.
    private var problem: String? { activities.compactMap(\.problem).first }

    /// The activities as they would be saved; nil while one of them is incomplete.
    private var request: CorrectionRequest? {
        guard !activities.isEmpty, problem == nil else { return nil }
        return CorrectionRequest(GapFill.request(activities, context: context))
    }

    /// The first activity: a stay at the suggested point, else a trip between the stays around the range. Each
    /// next one starts where the last one ended.
    private func addActivity() {
        let start = activities.last?.end ?? window.start
        // The last activity may end after the window (the user moved it): the next one then gets an hour.
        let limit = window.end > start ? window.end : start.addingTimeInterval(3600)
        let end = min(limit, start.addingTimeInterval(max(600, limit.timeIntervalSince(start) / (activities.isEmpty ? 1 : 2))))
        if let suggestion, activities.isEmpty {
            activities.append(
                GapFill.Activity(
                    kind: .stay, start: start, end: end,
                    place: TimelineCorrections.Place(
                        latitude: suggestion.latitude,
                        longitude: suggestion.longitude, name: "Dropped Pin")))
        } else {
            activities.append(
                GapFill.Activity(
                    kind: before != nil && after != nil ? .trip : .stay, start: start, end: end,
                    from: activities.last?.place ?? before, to: after))
        }
    }
}

/// One activity of a gap.
private struct ActivityEditor: View {
    @Binding var activity: GapFill.Activity
    let number: Int?
    let suggestion: CLLocationCoordinate2D?
    let calendar: Calendar
    var onRemove: (() -> Void)?

    var body: some View {
        Section {
            Picker("What happened", selection: $activity.kind) {
                Text("Stay").tag(GapFill.Activity.Kind.stay)
                Text("Trip").tag(GapFill.Activity.Kind.trip)
            }
            .pickerStyle(.segmented)
            DatePicker("From", selection: $activity.start)
            DatePicker("To", selection: $activity.end)
            switch activity.kind {
            case .stay:
                PlacePickerLink(
                    place: $activity.place, around: point(activity.place) ?? suggestion, at: activity.start,
                    calendar: calendar)
                TextField("Stay label (optional)", text: $activity.visitName)
            case .trip:
                Picker("Movement", selection: $activity.movement) {
                    ForEach(TimelineCorrections.movementTypes, id: \.self) { type in
                        Label(Formatting.movementLabel(type), systemImage: Formatting.movementIcon(type)).tag(type)
                    }
                }
                PlacePickerLink(
                    place: $activity.from, around: point(activity.from) ?? suggestion, at: activity.start,
                    calendar: calendar, title: "From")
                PlacePickerLink(
                    place: $activity.to, around: point(activity.to) ?? suggestion, at: activity.end,
                    calendar: calendar, title: "To")
            }
        } header: {
            HStack {
                Text(number.map { "Activity \($0)" } ?? "Activity")
                Spacer()
                if let onRemove {
                    Button("Remove", role: .destructive, action: onRemove).font(.caption)
                }
            }
        }
    }

    private func point(_ place: TimelineCorrections.Place?) -> CLLocationCoordinate2D? {
        guard let latitude = place?.latitude, let longitude = place?.longitude else { return nil }
        return CLLocationCoordinate2D(latitude: latitude, longitude: longitude)
    }
}

/// Choosing a point: the map moves under a crosshair, like dropping a pin in Maps.
struct MapPointPicker: View {
    let start: CLLocationCoordinate2D?
    var onPick: (CLLocationCoordinate2D) -> Void
    @EnvironmentObject private var account: AccountModel
    @Environment(\.dismiss) private var dismiss
    @State private var proxy = MapProxy()

    var body: some View {
        NavigationStack {
            ZStack {
                GeoPulseMapView(
                    style: MapStyle(profile: account.profile, server: AppConfig.serverURL),
                    content: content, proxy: proxy
                )
                .ignoresSafeArea(edges: .bottom)
                Image(systemName: "plus")
                    .font(.system(size: 28, weight: .light))
                    .foregroundStyle(.red)
                    .shadow(color: .white, radius: 1)
                    .allowsHitTesting(false)
            }
            .navigationTitle("Move the Map to the Place")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Use") {
                        if let map = proxy.map { onPick(map.centerCoordinate) }
                        dismiss()
                    }
                }
            }
        }
    }

    private var content: MapContent {
        var content = MapContent()
        if let start { content.focus = [start] }
        return content
    }
}
