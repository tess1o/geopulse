import SwiftUI
import TrackerCore

// The Trips tab, like the web's TripsManagementPage.vue: the user's trips (and those friends shared) by status,
// creating one (or one from a timeline label), and each trip's page.

/// A page pushed in the Trips tab.
enum TripsRoute: Hashable {
    case trip(Int64)
    /// Every day of a trip.
    case days(Int64)
    /// Every place of a trip.
    case places(Int64)
    /// A place, city, country, stays or photos page, as on the Timeline.
    case page(TimelineRoute)
}

@MainActor
final class TripsModel: ObservableObject {
    @Published private(set) var trips: [TravelTrip] = []
    @Published private(set) var loaded = false
    @Published private(set) var error: String?

    struct Group: Identifiable {
        let status: TripStatus
        let trips: [TravelTrip]
        var id: TripStatus { status }

        var title: String {
            switch status {
            case .active: return "Now"
            case .upcoming: return "Upcoming"
            case .completed: return "Past"
            case .unplanned: return "No Dates Yet"
            case .cancelled: return "Cancelled"
            }
        }
    }

    /// Now, upcoming (soonest first), past (latest first), no dates yet, cancelled.
    func groups(now: Date = Date()) -> [Group] {
        let order: [TripStatus] = [.active, .upcoming, .completed, .unplanned, .cancelled]
        return order.compactMap { status in
            var trips = self.trips.filter { $0.currentStatus(now: now) == status }
            switch status {
            case .upcoming, .active: trips.sort { ($0.startTime ?? .distantFuture) < ($1.startTime ?? .distantFuture) }
            case .completed, .cancelled: trips.sort { ($0.startTime ?? .distantPast) > ($1.startTime ?? .distantPast) }
            case .unplanned: trips.sort { $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending }
            }
            return trips.isEmpty ? nil : Group(status: status, trips: trips)
        }
    }

    func trip(_ id: Int64) -> TravelTrip? { trips.first { $0.id == id } }

    /// The account the list belongs to.
    private(set) var identity: String?

    func load() async {
        // The account and its client before anything is awaited: a sign-in meanwhile makes the answer stale.
        let identity = AccountModel.shared.identity
        guard let client = AccountModel.shared.client, AccountModel.shared.isSignedIn, identity != nil else { return }
        if identity != self.identity {
            trips = []
            loaded = false
            self.identity = identity
        }
        if AccountModel.shared.profile == nil { await AccountModel.shared.loadProfile() }
        do {
            let loaded = try await client.trips()
            guard identity == AccountModel.shared.identity else { return }
            trips = loaded
            self.loaded = true
            error = nil
        } catch {
            guard identity == AccountModel.shared.identity else { return }
            AccountModel.shared.handle(error)
            self.error = error.localizedDescription
        }
    }

    /// A trip changed on its page: the list shows it at once.
    func replace(_ trip: TravelTrip) {
        if let index = trips.firstIndex(where: { $0.id == trip.id }) { trips[index] = trip } else { trips.append(trip) }
    }

    func removed(_ id: Int64) {
        trips.removeAll { $0.id == id }
    }
}

struct TripsScreen: View {
    @EnvironmentObject private var account: AccountModel
    @StateObject private var model = TripsModel()
    @State private var routes: [TripsRoute] = []
    @State private var creating = false
    @State private var choosingLabel = false
    @State private var signingIn = false

    var body: some View {
        NavigationStack(path: $routes) {
            content
                .navigationTitle("Trips")
                .toolbar {
                    if account.isSignedIn {
                        ToolbarItem(placement: .topBarTrailing) {
                            Menu {
                                Button("New Trip", systemImage: "plus") { creating = true }
                                Button("From a Timeline Label…", systemImage: "tag") { choosingLabel = true }
                            } label: {
                                Label("Add Trip", systemImage: "plus")
                            }
                        }
                    }
                }
                .navigationDestination(for: TripsRoute.self) { route in
                    switch route {
                    case let .trip(id): TripDetailView(tripId: id, trips: model, routes: $routes)
                    case let .days(id): TripDaysView(tripId: id)
                    case let .places(id): TripPlacesView(tripId: id)
                    case let .page(page): TimelineRouteDestination(route: page, model: TimelineModel.shared)
                    }
                }
                .sheet(isPresented: $creating) {
                    TripEditSheet(trip: nil) { draft in
                        let identity = account.identity
                        guard let client = AccountModel.shared.client else { throw APIError.signedOut }
                        let created = try await client.createTrip(draft)
                        opened(created, for: identity)
                    }
                }
                .sheet(isPresented: $choosingLabel) {
                    TripFromLabelSheet(linked: Set(model.trips.compactMap(\.timelineLabelId))) { created, identity in
                        opened(created, for: identity)
                    }
                }
                .sheet(isPresented: $signingIn) { SignInFlow() }
        }
        .environment(\.timelineNavigation, navigation)
        .environment(\.locale, Formatting.locale)
        // Runs again whenever the tab is shown: it refreshes the list, and only another account closes the pages.
        .task(id: account.identity ?? "") {
            let firstForAccount = model.identity != account.identity
            if firstForAccount { routes = [] }
            await model.load()
            if firstForAccount { applyDebugArguments() }
        }
    }

    /// A new trip: in the list and open, unless another account signed in meanwhile. Its label is on the Timeline too.
    private func opened(_ trip: TravelTrip, for identity: String?) {
        guard identity == account.identity else { return }
        model.replace(trip)
        routes = [.trip(trip.id)]
        Task { await TimelineModel.shared.labelsChanged() }
    }

    /// Place pages open in this tab; a stay opens on the Timeline.
    private var navigation: TimelineNavigation {
        TimelineNavigation(
            open: { routes.append(.page($0)) },
            showStay: { id, start in AppRouter.shared.showOnTimeline(.stay(id, start)) },
            close: { routes = Array(routes.prefix(1)) })
    }

    @ViewBuilder private var content: some View {
        if !account.isSignedIn {
            ContentUnavailableView {
                Label("Sign in to see your trips", systemImage: "suitcase")
            } description: {
                Text("Your GeoPulse trips show here.")
            } actions: {
                Button("Sign In") { signingIn = true }.buttonStyle(.borderedProminent)
            }
        } else if !model.loaded {
            if let error = model.error {
                ContentUnavailableView {
                    Label("Couldn't load your trips", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(error)
                } actions: {
                    Button("Try Again") { Task { await model.load() } }
                }
            } else {
                ProgressView()
            }
        } else if model.trips.isEmpty {
            ContentUnavailableView {
                Label("No trips yet", systemImage: "suitcase")
            } description: {
                Text("A trip is a name for some days: GeoPulse shows where you went, what you did and your photos from them.")
            } actions: {
                Button("New Trip") { creating = true }.buttonStyle(.borderedProminent)
                Button("From a Timeline Label…") { choosingLabel = true }
            }
        } else {
            List {
                ForEach(model.groups()) { group in
                    Section(group.title) {
                        ForEach(group.trips) { trip in
                            NavigationLink(value: TripsRoute.trip(trip.id)) { TripRow(trip: trip) }
                        }
                    }
                }
            }
            .listStyle(.insetGrouped)
            .refreshable { await model.load() }
        }
    }

    /// Screenshots (debug builds): `-debugTrip 4` opens that trip, `-debugTripPage edit|days|places|stays`.
    private func applyDebugArguments() {
        #if DEBUG
        let defaults = UserDefaults.standard
        if let id = Int64(defaults.string(forKey: "debugTrip") ?? "") {
            routes = [.trip(id)]
            switch defaults.string(forKey: "debugTripPage") {
            case "days": routes.append(.days(id))
            case "places": routes.append(.places(id))
            case "stays": routes.append(.page(.stays(.trip(id, name: model.trip(id)?.name ?? "Trip"))))
            default: break
            }
        }
        if defaults.string(forKey: "debugTripPage") == "new" { creating = true }
        if defaults.string(forKey: "debugTripPage") == "label" { choosingLabel = true }
        #endif
    }
}

/// A trip in the list: its color, name, dates and length.
struct TripRow: View {
    let trip: TravelTrip

    var body: some View {
        HStack(spacing: 12) {
            RoundedRectangle(cornerRadius: 3).fill(Color(hex: trip.color ?? "#3b82f6")).frame(width: 6, height: 40)
            VStack(alignment: .leading, spacing: 3) {
                Text(trip.name).font(.body.weight(.semibold)).lineLimit(2)
                Text(TripText.dates(trip, in: Formatting.calendar)).font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                if !trip.owned {
                    Label("Shared by \(trip.ownerFullName ?? "a friend")", systemImage: "person.2")
                        .font(.caption).foregroundStyle(Color(.secondaryLabel))
                }
            }
        }
        .padding(.vertical, 2)
    }
}

enum TripText {
    /// "3–18 Mar 2026 · 16 days", or "No dates yet".
    static func dates(_ trip: TravelTrip, in calendar: Calendar) -> String {
        guard let range = trip.range else { return "No dates yet" }
        let last = range.end.addingTimeInterval(-0.001)
        let days = trip.days(in: calendar).count
        let thisYear =
            calendar.isDate(range.start, equalTo: Date(), toGranularity: .year)
            && calendar.isDate(last, equalTo: Date(), toGranularity: .year)
        var text = Formatting.range(from: range.start, to: last, in: calendar)
        if !thisYear, calendar.isDate(range.start, equalTo: last, toGranularity: .year) {
            text += " \(calendar.component(.year, from: range.start))"
        }
        return text + " · " + (days == 1 ? "1 day" : "\(days) days")
    }

    /// "Starts in 12 days", "Day 3 of 7", "Ended 2 months ago".
    static func when(_ trip: TravelTrip, in calendar: Calendar, now: Date = Date()) -> String? {
        guard let range = trip.range else { return nil }
        let today = calendar.startOfDay(for: now)
        switch trip.currentStatus(now: now) {
        case .upcoming:
            let days = calendar.dateComponents([.day], from: today, to: calendar.startOfDay(for: range.start)).day ?? 0
            return days <= 0 ? "Starts today" : days == 1 ? "Starts tomorrow" : "Starts in \(days) days"
        case .active:
            let days = trip.days(in: calendar)
            let index = (days.firstIndex { calendar.isDate($0, inSameDayAs: now) } ?? 0) + 1
            return "Day \(index) of \(days.count)"
        default:
            return nil
        }
    }
}

/// Choosing one of the user's timeline labels to make a trip of (it takes the label's name, dates and color).
private struct TripFromLabelSheet: View {
    /// Labels that already have a trip.
    let linked: Set<Int64>
    /// The trip, and the account it was made for.
    let onCreated: (TravelTrip, String?) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var labels: [TimelineLabel]?
    @State private var failure: String?
    @State private var creating: Int64?

    var body: some View {
        NavigationStack {
            Group {
                if let labels {
                    // Like the web: a label still going on (no end) can't become a trip.
                    let free = labels.filter { !linked.contains($0.id) && $0.endTime != nil }.sorted { $0.startTime > $1.startTime }
                    if free.isEmpty {
                        ContentUnavailableView(
                            "No labels to use", systemImage: "tag",
                            description: Text("Every finished timeline label already has a trip, or you have none yet."))
                    } else {
                        List(free) { label in
                            Button {
                                create(label)
                            } label: {
                                HStack(spacing: 12) {
                                    Circle().fill(Color(hex: label.hexColor)).frame(width: 12, height: 12)
                                    VStack(alignment: .leading, spacing: 2) {
                                        Text(label.name).foregroundStyle(Color(.label))
                                        Text(range(label)).font(.footnote).foregroundStyle(Color(.secondaryLabel))
                                    }
                                    Spacer()
                                    if creating == label.id { ProgressView() }
                                }
                            }
                            .disabled(creating != nil)
                        }
                    }
                } else if let failure {
                    ContentUnavailableView(
                        "Couldn't load your labels", systemImage: "exclamationmark.triangle",
                        description: Text(failure))
                } else {
                    ProgressView()
                }
            }
            .navigationTitle("Trip from a Label")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } } }
            .safeAreaInset(edge: .bottom) {
                if labels != nil, let failure {
                    Text(failure).font(.footnote).foregroundStyle(.red).padding()
                }
            }
            .task {
                do {
                    guard let client = AccountModel.shared.client else { throw APIError.signedOut }
                    labels = try await client.timelineLabels()
                } catch {
                    AccountModel.shared.handle(error)
                    failure = error.localizedDescription
                }
            }
        }
        .presentationDetents([.medium, .large])
    }

    private func range(_ label: TimelineLabel) -> String {
        let calendar = Formatting.calendar
        guard let end = label.endTime else { return Formatting.day(label.startTime, in: calendar) }
        return Formatting.range(from: label.startTime, to: end.addingTimeInterval(-0.001), in: calendar)
    }

    private func create(_ label: TimelineLabel) {
        creating = label.id
        let identity = AccountModel.shared.identity
        Task {
            do {
                guard let client = AccountModel.shared.client else { throw APIError.signedOut }
                let created = try await client.createTrip(fromLabel: label.id)
                dismiss()
                onCreated(created, identity)
            } catch {
                AccountModel.shared.handle(error)
                failure = error.localizedDescription
            }
            creating = nil
        }
    }
}
