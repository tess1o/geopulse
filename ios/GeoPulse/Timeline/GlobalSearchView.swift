import SwiftUI
import TrackerCore

/// The global search, like the web's navbar search (`LocationSearchBar.vue`): the places, cities and countries
/// you have been to and your timeline labels ("Locations", the most stays first), then the app's pages. A
/// place, city or country opens its page, a label its days on the Timeline, a page its screen (or the web UI for
/// pages only the web has). The ranking is `TrackerCore` `GlobalSearch`.
struct GlobalSearchView: View {
    var initialQuery = ""
    let labels: [TimelineLabel]
    let calendar: Calendar
    var onSelect: (GlobalSearch.Hit) -> Void
    @EnvironmentObject private var account: AccountModel
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""
    @State private var fieldActive = false
    @State private var locations: [GlobalSearch.Hit] = []
    @State private var pages: [GlobalSearch.Hit] = []
    /// The text the locations are for (they arrive after a pause in typing).
    @State private var searched = ""
    @State private var loading = false
    @State private var failure: String?
    @State private var started = false

    var body: some View {
        NavigationStack {
            List {
                if !locations.isEmpty || failure != nil || (loading && searched.isEmpty) {
                    Section("Locations") {
                        ForEach(locations) { row($0) }
                        if let failure {
                            Label("Couldn't search places: \(failure)", systemImage: "exclamationmark.triangle")
                                .font(.footnote).foregroundStyle(.orange)
                        }
                        if loading && locations.isEmpty { ProgressView().frame(maxWidth: .infinity) }
                    }
                }
                if !pages.isEmpty {
                    Section("Pages") { ForEach(pages) { row($0) } }
                }
            }
            .listStyle(.insetGrouped)
            .overlay { emptyState }
            .navigationTitle("Search")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Close") { dismiss() } }
            }
            .searchable(
                text: $query, isPresented: $fieldActive, placement: .navigationBarDrawer(displayMode: .always),
                prompt: "Places, cities, periods, pages"
            )
            .autocorrectionDisabled()
            .task(id: query) { await search() }
        }
        .onAppear {
            guard !started else { return }
            started = true
            query = initialQuery
            // The keyboard comes up at once, like the web's search dialog.
            Task { fieldActive = true }
        }
    }

    @ViewBuilder
    private var emptyState: some View {
        let text = query.trimmingCharacters(in: .whitespacesAndNewlines)
        if text.count < GlobalSearch.minimumLength {
            ContentUnavailableView(
                "Search GeoPulse", systemImage: "magnifyingglass",
                description: Text("Places, cities and countries you've been to, your periods and pages."))
        } else if !loading, searched == text, locations.isEmpty, pages.isEmpty, failure == nil {
            ContentUnavailableView.search(text: text)
        }
    }

    /// Pages at once; locations after a pause in typing (the web waits 250 ms too).
    private func search() async {
        let text = query.trimmingCharacters(in: .whitespacesAndNewlines)
        pages = GlobalSearch.pages(text, access: .init(signedIn: account.isSignedIn, profile: account.profile))
        guard text.count >= GlobalSearch.minimumLength else {
            locations = []
            searched = ""
            failure = nil
            return
        }
        loading = true
        defer { if !Task.isCancelled { loading = false } }
        try? await Task.sleep(for: .milliseconds(250))
        guard !Task.isCancelled, let client = account.client else { return }
        do {
            let found = try await client.searchLocations(text)
            guard !Task.isCancelled else { return }
            locations = GlobalSearch.locations(text, results: found, labels: labels)
            failure = nil
        } catch {
            guard !Task.isCancelled else { return }
            account.handle(error)
            // The labels are on the phone: they still show.
            locations = GlobalSearch.locations(text, results: [], labels: labels)
            failure = error.localizedDescription
        }
        searched = text
        #if DEBUG
        // Screenshots: `-debugGlobalSearch lon -debugGlobalPick 0` opens the first result (locations, then pages).
        if let index = Int(UserDefaults.standard.string(forKey: "debugGlobalPick") ?? ""), (locations + pages).indices.contains(index) {
            onSelect((locations + pages)[index])
            dismiss()
        }
        #endif
    }

    private func row(_ hit: GlobalSearch.Hit) -> some View {
        Button {
            onSelect(hit)
            dismiss()
        } label: {
            HStack(spacing: 12) {
                icon(hit)
                VStack(alignment: .leading, spacing: 2) {
                    Text(hit.title).font(.body.weight(.semibold)).foregroundStyle(Color(.label)).lineLimit(2)
                    Text(detail(hit)).font(.subheadline).foregroundStyle(Color(.secondaryLabel)).lineLimit(1)
                }
                Spacer(minLength: 0)
                Image(systemName: isWeb(hit) ? "arrow.up.forward.square" : "chevron.right")
                    .font(.footnote.weight(.semibold)).foregroundStyle(Color(.tertiaryLabel))
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private func isWeb(_ hit: GlobalSearch.Hit) -> Bool {
        if case .page(.web) = hit.target { return true }
        return false
    }

    @ViewBuilder
    private func icon(_ hit: GlobalSearch.Hit) -> some View {
        if case let .country(name) = hit.target, let flag = CountryFlags.emoji(for: name) {
            Text(flag).font(.title2).frame(width: 34, height: 34)
        } else {
            let (symbol, tint) = style(hit)
            Image(systemName: symbol)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(.white)
                .frame(width: 34, height: 34)
                .background(tint, in: Circle())
        }
    }

    private func style(_ hit: GlobalSearch.Hit) -> (String, Color) {
        switch hit.target {
        case let .place(ref):
            return ref.kind == .favorite ? ("star.fill", Color(GeoPulseMapView.Coordinator.favoriteColor)) : ("mappin", .orange)
        case .city: return ("building.2", .blue)
        case .country: return ("globe.europe.africa", .green)
        case let .label(label): return ("tag.fill", Color(hex: label.hexColor))
        case let .page(page):
            switch page {
            case .web: return ("globe", .gray)
            case .admin: return ("shield", .gray)
            case let .app(screen):
                switch screen {
                case .timeline: return ("map", .accentColor)
                case .friends: return ("person.2", .accentColor)
                case .trips: return ("suitcase", .accentColor)
                case .dashboard, .journeys: return ("chart.bar.xaxis", .accentColor)
                case .places: return ("mappin.and.ellipse", .accentColor)
                case .rewind: return ("film", .accentColor)
                case .gpsData: return ("location.circle", .accentColor)
                case .geocoding: return ("mappin.circle", .accentColor)
                case .favorites: return ("star", .accentColor)
                case .sharedLinks, .openSharedLink: return ("link", .accentColor)
                case .settings: return ("gearshape", .accentColor)
                case .tracking: return ("location", .accentColor)
                case .trackingSettings: return ("gearshape", .accentColor)
                case .log: return ("list.bullet.rectangle", .accentColor)
                case .timelinePreferences: return ("slider.horizontal.3", .accentColor)
                case .geofences: return ("square.dashed", .accentColor)
                case .dataExportImport: return ("square.and.arrow.up.on.square", .accentColor)
                }
            }
        }
    }

    /// "City · Ukraine · 17 stays", "Period · 12–18 Mar", "Page", "Web page".
    private func detail(_ hit: GlobalSearch.Hit) -> String {
        var parts: [String] = []
        switch hit.target {
        case let .place(ref): parts.append(ref.kind == .favorite ? "Favorite" : "Place")
        case .city: parts.append("City")
        case .country: parts.append("Country")
        case let .label(label):
            parts.append("Period")
            parts.append(
                label.endTime.map { Formatting.range(from: label.startTime, to: $0, in: calendar) }
                    ?? "Since \(Formatting.day(label.startTime, in: calendar))")
        case let .page(page):
            if hit.admin { parts.append("Administration") }
            if case .web = page { parts.append("Opens the web UI") } else { parts.append("Page") }
        }
        if let country = hit.country { parts.append(country) }
        if let stays = hit.stays, stays > 0 { parts.append(stays == 1 ? "1 stay" : "\(stays) stays") }
        return parts.joined(separator: " · ")
    }
}
