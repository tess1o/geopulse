import CoreLocation
import SwiftUI
import TrackerCore

// The map's long-press actions, like the web timeline map's context menu: "Was I here?" for any point, adding
// a favorite point or area, and editing or deleting a favorite.

/// "Dropped Pin" · coordinates.
struct DroppedPinHeader: View {
    let coordinate: CLLocationCoordinate2D
    var onClose: () -> Void

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            Image(systemName: "mappin")
                .font(.subheadline.weight(.bold))
                .foregroundStyle(.white)
                .frame(width: 34, height: 34)
                .background(Color.red, in: Circle())
            VStack(alignment: .leading, spacing: 2) {
                Text("Dropped Pin").font(.title3.weight(.semibold))
                Text(String(format: "%.5f, %.5f", coordinate.latitude, coordinate.longitude))
                    .font(.subheadline.monospacedDigit())
                    .foregroundStyle(Color(.secondaryLabel))
                    .textSelection(.enabled)
            }
            Spacer(minLength: 4)
            CloseButton(action: onClose)
        }
    }
}

extension DroppedPinView {
    static func coordinateText(_ coordinate: CLLocationCoordinate2D) -> String {
        String(format: "%.6f, %.6f", coordinate.latitude, coordinate.longitude)
    }

    static func mapsURL(_ coordinate: CLLocationCoordinate2D) -> URL {
        var components = URLComponents(string: "maps://")!
        components.queryItems = [
            URLQueryItem(name: "ll", value: "\(coordinate.latitude),\(coordinate.longitude)"),
            URLQueryItem(name: "q", value: "Dropped Pin")
        ]
        return components.url!
    }
}

/// The pin's actions and "Was I here?": favorites around it, and the places there with earlier visits.
struct DroppedPinView: View {
    let lookup: LocationLookup?
    let failed: Bool
    let calendar: Calendar
    var onAddFavorite: () -> Void
    var onAddArea: () -> Void
    /// "Add missing activity…": a stay here, in a data gap or at another time.
    var onAddActivity: () -> Void
    var onOpenFavorite: (Int64) -> Void
    var onOpenVisit: (LocationLookup.Visit) -> Void
    /// The pin itself, for Maps and copying.
    var coordinate: CLLocationCoordinate2D
    /// Street-level photos here (Panoramax), when the server offers them.
    var streetView: URL?
    @State private var expanded: String?
    @Environment(\.openURL) private var openURL

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                HStack(spacing: 10) {
                    ActionButton(title: "Add Favorite", icon: "star", action: onAddFavorite)
                    ActionButton(title: "Add Area", icon: "square.dashed", action: onAddArea)
                    ActionButton(title: "Add Activity", icon: "plus.circle", action: onAddActivity)
                        .accessibilityLabel("Add missing activity")
                    Menu {
                        if let streetView {
                            Button("Street View", systemImage: "binoculars") { openURL(streetView) }
                        }
                        Button("Open in Maps", systemImage: "map") { openURL(Self.mapsURL(coordinate)) }
                        Button("Copy Coordinates", systemImage: "doc.on.doc") {
                            UIPasteboard.general.string = Self.coordinateText(coordinate)
                        }
                    } label: {
                        ActionLabel(title: "More", icon: "ellipsis.circle")
                    }
                    .buttonStyle(.bordered)
                    .buttonBorderShape(.roundedRectangle(radius: 12))
                }
                VStack(alignment: .leading, spacing: 10) {
                    Text("Was I Here?").font(.headline)
                    if failed {
                        Text("Couldn't check this place.").font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                    } else if let lookup {
                        results(lookup)
                    } else {
                        ProgressView().frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
            }
            .padding(.horizontal)
            .padding(.vertical, 12)
        }
        .contentMargins(.bottom, 72, for: .scrollContent)
    }

    @ViewBuilder
    private func results(_ lookup: LocationLookup) -> some View {
        let favorites = lookup.favoriteMatches ?? []
        let places = lookup.visitMatches ?? []
        if favorites.isEmpty && places.isEmpty {
            Text("No stays within \(Formatting.distance(lookup.matchRadiusMeters ?? 100)) of this point.")
                .font(.subheadline).foregroundStyle(Color(.secondaryLabel))
        }
        ForEach(favorites) { favorite in
            Button {
                onOpenFavorite(favorite.id)
            } label: {
                HStack(spacing: 10) {
                    Image(systemName: "star.fill").foregroundStyle(Color(GeoPulseMapView.Coordinator.favoriteColor))
                    VStack(alignment: .leading, spacing: 2) {
                        Text(favorite.name ?? "Favorite").font(.body.weight(.semibold)).foregroundStyle(Color(.label))
                        Text(favoriteDetail(favorite)).font(.caption).foregroundStyle(Color(.secondaryLabel))
                    }
                    Spacer()
                    Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(Color(.tertiaryLabel))
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        }
        ForEach(places) { place in
            VStack(alignment: .leading, spacing: 6) {
                Button {
                    withAnimation { expanded = expanded == place.id ? nil : place.id }
                } label: {
                    HStack(spacing: 10) {
                        Image(systemName: "clock.arrow.circlepath").foregroundStyle(Color.accentColor)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(place.name ?? "Place").font(.body.weight(.semibold)).foregroundStyle(Color(.label))
                            Text(placeDetail(place)).font(.caption).foregroundStyle(Color(.secondaryLabel))
                        }
                        Spacer()
                        Image(systemName: expanded == place.id ? "chevron.up" : "chevron.down")
                            .font(.footnote.weight(.semibold)).foregroundStyle(Color(.tertiaryLabel))
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                if expanded == place.id {
                    ForEach((place.visits ?? []).sorted { $0.timestamp > $1.timestamp }) { visit in
                        Button {
                            onOpenVisit(visit)
                        } label: {
                            HStack {
                                Text(Formatting.day(visit.timestamp, in: calendar)).foregroundStyle(Color(.label))
                                Text(Formatting.time(visit.timestamp, in: calendar)).foregroundStyle(Color(.secondaryLabel))
                                Spacer()
                                if let duration = visit.stayDuration {
                                    Text(Formatting.duration(duration)).foregroundStyle(Color(.secondaryLabel))
                                }
                                Image(systemName: "chevron.right").font(.caption.weight(.semibold))
                                    .foregroundStyle(Color(.tertiaryLabel))
                            }
                            .font(.subheadline.monospacedDigit())
                            .padding(.leading, 30)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
        }
    }

    private func favoriteDetail(_ favorite: LocationLookup.FavoriteMatch) -> String {
        let kind = favorite.type?.lowercased() == "area" ? "Favorite area" : "Favorite"
        guard let distance = favorite.distanceMeters, distance >= 1 else { return kind }
        return "\(kind) · \(Formatting.distance(distance)) away"
    }

    private func placeDetail(_ place: LocationLookup.Place) -> String {
        let count = place.visitCount ?? place.visits?.count ?? 0
        var parts = [count == 1 ? "1 stay" : "\(count) stays"]
        if let last = place.lastVisit { parts.append("last \(Formatting.day(last, in: calendar))") }
        return parts.joined(separator: " · ")
    }
}

/// When a favorite applies, like the web's "Applies" choice.
enum FavoritePeriod: String, CaseIterable, Identifiable {
    case always, from, until, period
    var id: String { rawValue }

    var title: String {
        switch self {
        case .always: return "Always"
        case .from: return "From"
        case .until: return "Until"
        case .period: return "Between"
        }
    }
}

/// Naming a new favorite point or area, and when it applies.
struct AddFavoriteSheet: View {
    let isArea: Bool
    let calendar: Calendar
    /// Name, from, until.
    var onSave: (String, Date?, Date?) async throws -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var name: String
    @State private var period = FavoritePeriod.always
    @State private var from = Date()
    @State private var until = Date()
    @State private var saving = false
    @State private var error: String?
    @FocusState private var nameFocused: Bool
    @Environment(\.favoriteBatch) private var batch

    init(isArea: Bool, calendar: Calendar, initialName: String = "", onSave: @escaping (String, Date?, Date?) async throws -> Void) {
        self.isArea = isArea
        self.calendar = calendar
        self.onSave = onSave
        _name = State(initialValue: initialName)
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField(isArea ? "Area name" : "Place name", text: $name)
                        .focused($nameFocused)
                        .submitLabel(.done)
                }
                Section {
                    Picker("Applies", selection: $period) {
                        ForEach(FavoritePeriod.allCases) { Text($0.title).tag($0) }
                    }
                    .pickerStyle(.segmented)
                    if period == .from || period == .period {
                        DatePicker("From", selection: $from, in: ...(period == .period ? until : .distantFuture))
                    }
                    if period == .until || period == .period {
                        DatePicker("Until", selection: $until, in: (period == .period ? from : .distantPast)...)
                    }
                } header: {
                    Text("Applies")
                } footer: {
                    Text(footer)
                }
            }
            .environment(\.timeZone, calendar.timeZone)
            .environment(\.locale, Formatting.locale)
            .navigationTitle(isArea ? "New Favorite Area" : "New Favorite")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() }.disabled(saving) }
                ToolbarItem(placement: .confirmationAction) {
                    if saving {
                        ProgressView()
                    } else {
                        Button(batch ? "Add to Batch" : "Save") { save() }
                            .bold()
                            .disabled(name.trimmingCharacters(in: .whitespaces).isEmpty)
                    }
                }
            }
            .disabled(saving)
            .interactiveDismissDisabled(saving || !name.isEmpty)
            .onAppear { nameFocused = true }
            .alert("Couldn't save the favorite", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {
                Button("OK", role: .cancel) {}
            } message: {
                Text(error ?? "")
            }
        }
    }

    private var footer: String {
        let base =
            batch
            ? "Visits here are named after it once you save the batch."
            : "Visits here are named after it, and GeoPulse updates your timeline."
        switch period {
        case .always: return base
        case .from: return "Only visits from \(Formatting.day(from, in: calendar)) on. " + base
        case .until: return "Only visits until \(Formatting.day(until, in: calendar)). " + base
        case .period: return "Only visits between these dates. " + base
        }
    }

    private func save() {
        saving = true
        Task {
            defer { saving = false }
            do {
                try await onSave(
                    name.trimmingCharacters(in: .whitespaces),
                    period == .from || period == .period ? from : nil,
                    period == .until || period == .period ? until : nil)
                dismiss()
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}

/// Editing a favorite from the map (a sheet).
struct EditFavoriteSheet: View {
    let favorite: FavoritePlace
    let calendar: Calendar
    var onSave: (String, String?, String?, FavoriteEditScope) async throws -> Void
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            EditFavoriteForm(
                favorite: favorite, stay: nil, calendar: calendar, onSave: onSave,
                onDone: { dismiss() }, onCancel: { dismiss() })
        }
    }
}

/// A favorite's name, city and country, for the stays the user chooses. From a stay, it starts with that stay
/// only; "from this stay on" and "everywhere" are a tap away.
struct EditFavoriteForm: View {
    let favorite: FavoritePlace
    /// The stay the edit started from, if any.
    let stay: TimelineEntry?
    let calendar: Calendar
    var onSave: (String, String?, String?, FavoriteEditScope) async throws -> Void
    var onDone: () -> Void
    /// A Cancel button (a sheet); nil when pushed, where Back leaves.
    var onCancel: (() -> Void)?
    @State private var name: String
    @State private var city: String
    @State private var country: String
    @State private var scope: Scope
    @State private var from = Date()
    @State private var saving = false
    @State private var error: String?
    @Environment(\.favoriteBatch) private var batch

    enum Scope: Hashable { case onlyStay, fromStay, everywhere, fromDate }

    init(
        favorite: FavoritePlace, stay: TimelineEntry?, calendar: Calendar,
        onSave: @escaping (String, String?, String?, FavoriteEditScope) async throws -> Void,
        onDone: @escaping () -> Void, onCancel: (() -> Void)?
    ) {
        self.favorite = favorite
        self.stay = stay
        self.calendar = calendar
        self.onSave = onSave
        self.onDone = onDone
        self.onCancel = onCancel
        _name = State(initialValue: stay?.locationName ?? favorite.name)
        _city = State(initialValue: favorite.city ?? "")
        _country = State(initialValue: favorite.country ?? "")
        _scope = State(initialValue: stay == nil ? .everywhere : .onlyStay)
    }

    private var unchanged: Bool {
        name == (scope == .onlyStay ? (stay?.locationName ?? favorite.name) : favorite.name)
            && (scope == .onlyStay || (city == (favorite.city ?? "") && country == (favorite.country ?? "")))
    }

    var body: some View {
        Form {
            Section {
                if stay != nil {
                    Picker("For", selection: $scope) {
                        Text("Only This Stay").tag(Scope.onlyStay)
                        if let stay, stayInsideVersion(stay) {
                            Text("This Stay and Later").tag(Scope.fromStay)
                        }
                        Text("Every Stay (a Correction)").tag(Scope.everywhere)
                        Text("From a Date").tag(Scope.fromDate)
                    }
                    .pickerStyle(.inline)
                    .labelsHidden()
                } else {
                    Picker("Change", selection: $scope) {
                        Text("Fix Everywhere").tag(Scope.everywhere)
                        Text("Changed On a Date").tag(Scope.fromDate)
                    }
                    .pickerStyle(.segmented)
                }
                if scope == .fromDate {
                    DatePicker("From", selection: $from, in: dateRange)
                }
            } header: {
                if stay != nil { Text("Which Stays") }
            } footer: {
                Text(footer)
            }
            Section("Details") {
                LabeledField(label: "Name", text: $name)
                if scope != .onlyStay {
                    LabeledField(label: "City", text: $city)
                    LabeledField(label: "Country", text: $country)
                }
            }
        }
        .environment(\.timeZone, calendar.timeZone)
        .environment(\.locale, Formatting.locale)
        .navigationTitle(stay == nil ? "Edit Favorite" : "Rename Place")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if let onCancel {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel", action: onCancel).disabled(saving) }
            }
            ToolbarItem(placement: .confirmationAction) {
                if saving {
                    ProgressView()
                } else {
                    Button(batch ? "Add to Batch" : "Save") { save() }
                        .disabled(
                            name.trimmingCharacters(in: .whitespaces).isEmpty
                                || (unchanged && scope != .fromDate && scope != .fromStay))
                }
            }
        }
        .disabled(saving)
        .interactiveDismissDisabled(saving || !unchanged)
        .onChange(of: scope) { old, new in
            // Only this stay starts from its own name; the others from the favorite's.
            if old == .onlyStay, name == (stay?.locationName ?? favorite.name) { name = favorite.name }
            if new == .onlyStay, name == favorite.name { name = stay?.locationName ?? favorite.name }
        }
        .alert("Couldn't save", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(error ?? "")
        }
    }

    private var footer: String {
        switch scope {
        case .onlyStay: return "Names this stay only. It stays linked to \"\(favorite.name)\"; its stay label is separate."
        case .fromStay:
            return
                "The place became something else on \(Formatting.day(stay?.start ?? Date(), in: calendar)): earlier stays keep \"\(favorite.name)\"."
        case .everywhere: return "A correction: every stay named \"\(favorite.name)\" takes the new details."
        case .fromDate:
            return "The place became something else (a new shop at the same address): stays before this date keep \"\(favorite.name)\"."
        }
    }

    /// "From this stay on" needs the stay to start inside this version's period.
    private func stayInsideVersion(_ stay: TimelineEntry) -> Bool {
        stay.start > (favorite.validFrom ?? .distantPast) && stay.start < (favorite.validUntil ?? .distantFuture)
    }

    /// A change date inside this version's period (a period too short for a change leaves just its start).
    private var dateRange: ClosedRange<Date> {
        let lower = favorite.validFrom ?? .distantPast
        let upper = (favorite.validUntil ?? .distantFuture).addingTimeInterval(-60)
        return lower...max(lower, upper)
    }

    private func save() {
        func clean(_ text: String) -> String? {
            let trimmed = text.trimmingCharacters(in: .whitespaces)
            return trimmed.isEmpty ? nil : trimmed
        }
        let chosen: FavoriteEditScope
        switch scope {
        case .onlyStay: chosen = .onlyStay
        case .fromStay: chosen = .from(stay?.start ?? from)
        case .everywhere: chosen = .everywhere
        case .fromDate: chosen = .from(from)
        }
        saving = true
        Task {
            defer { saving = false }
            do {
                try await onSave(name.trimmingCharacters(in: .whitespaces), clean(city), clean(country), chosen)
                onDone()
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}

/// A form field with its label in front, like Contacts.
struct LabeledField: View {
    let label: String
    @Binding var text: String

    var body: some View {
        LabeledContent(label) {
            TextField(label, text: $text)
                .multilineTextAlignment(.trailing)
        }
    }
}
