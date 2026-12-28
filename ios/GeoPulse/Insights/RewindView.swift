import CoreLocation
import SwiftUI
import TrackerCore

/// The Rewind section of the Insights tab, like the web's Rewind: a month or a year at a glance — distance and how it
/// compares, photos, highlights, the distance chart, top places, milestones, and a heatmap of where the user was.
struct RewindView: View {
    @EnvironmentObject private var account: AccountModel
    @State private var period = DigestPeriod.containing(Date(), yearly: false, calendar: Formatting.calendar)
    @State private var digest: TimeDigest?
    @State private var loadedKey: String?
    @State private var failure: String?
    @State private var heat: [HeatmapPoint] = []
    /// What `heat` belongs to (period, account and layer); nil while loading, "failed" when it couldn't load.
    @State private var heatKey: String?
    /// The period starts as this month once the profile (and its timezone) is known.
    @State private var periodReady = false
    @State private var heatLayer = "combined"
    @State private var heatFocus = UUID()
    @State private var selectedPlace: Int?
    @State private var viewingPhotos: PhotoViewerItem?
    @StateObject private var photos = PlacePhotos()
    @State private var replaying = false
    @State private var exporting = false
    @State private var preparingPDF = false
    @State private var pdfURL: URL?
    @State private var exportError: String?

    private var calendar: Calendar { Formatting.calendar }
    private var key: String { "\(account.identity ?? "")|\(period)" }
    private var yearly: Bool { if case .year = period { true } else { false } }

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    periodBar
                    content
                }
                .padding(.horizontal)
                .padding(.bottom, 24)
            }
            .onChange(of: loadedKey) { debugScroll(proxy) }
        }
        .background(Color(.systemGroupedBackground))
        .refreshable { await load() }
        .task {
            // This month in the profile's timezone, not the phone's.
            guard !periodReady else { return }
            if account.profile == nil { await account.loadProfile() }
            #if DEBUG
            if UserDefaults.standard.string(forKey: "debugRewind") != nil {
                periodReady = true
                return
            }
            #endif
            period = DigestPeriod.containing(Date(), yearly: false, calendar: Formatting.calendar)
            periodReady = true
        }
        .task(id: "\(key)|\(periodReady)") { if periodReady { await load() } }
        .task(id: "\(key)|\(heatLayer)|\(periodReady)") { if periodReady { await loadHeat() } }
        .fullScreenCover(item: $viewingPhotos) { item in PhotoViewer(item: item, calendar: calendar) }
        .fullScreenCover(isPresented: $replaying) {
            if let digest { RewindReplayView(period: period, digest: digest).environmentObject(account) }
        }
        .shareSheet($pdfURL)
        .confirmationDialog("Export \(period.title) as a PDF", isPresented: $exporting, titleVisibility: .visible) {
            if photos.state == .loaded, photos.total > 0 {
                Button("With Photos") { exportPDF(photos: true) }
                Button("Without Photos") { exportPDF(photos: false) }
            } else {
                Button("Export PDF") { exportPDF(photos: false) }
            }
        } message: {
            Text("The Rewind as a PDF to save or share.")
        }
        .alert("Couldn't export the PDF", isPresented: Binding(get: { exportError != nil }, set: { if !$0 { exportError = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(exportError ?? "")
        }
        #if DEBUG
        .onAppear {
            // Screenshots: `-debugRewind 2026-03` or `2026`.
            if UserDefaults.standard.string(forKey: "debugRewindPDF") == "YES" {
                DispatchQueue.main.asyncAfter(deadline: .now() + 4) { exportPDF(photos: false) }
            }
            if UserDefaults.standard.string(forKey: "debugReplay") == "YES" {
                DispatchQueue.main.asyncAfter(deadline: .now() + 3) { replaying = true }
            }
            if let value = UserDefaults.standard.string(forKey: "debugRewind") {
                let parts = value.split(separator: "-").compactMap { Int($0) }
                if parts.count == 2 {
                    period = .month(year: parts[0], month: parts[1])
                } else if let year = parts.first {
                    period = .year(year)
                }
            }
        }
        #endif
    }

    // MARK: Period

    private var periodBar: some View {
        VStack(spacing: 10) {
            Picker(
                "Period",
                selection: Binding(
                    get: { yearly },
                    set: { year in
                        period =
                            year
                            ? .year(period.year)
                            : DigestPeriod.containing(
                                min(Date(), period.range(in: calendar).end.addingTimeInterval(-1)),
                                yearly: false, calendar: calendar)
                    })
            ) {
                Text("Month").tag(false)
                Text("Year").tag(true)
            }
            .pickerStyle(.segmented)
            HStack {
                Button {
                    period = period.shifted(-1)
                } label: {
                    Image(systemName: "chevron.left").font(.body.weight(.semibold)).frame(width: 44, height: 36)
                }
                .accessibilityLabel(yearly ? "Previous year" : "Previous month")
                Spacer()
                Text(period.title).font(.title2.weight(.bold))
                Spacer()
                Button {
                    period = period.shifted(1)
                } label: {
                    Image(systemName: "chevron.right").font(.body.weight(.semibold)).frame(width: 44, height: 36)
                }
                .disabled(!period.shifted(1).hasStarted(calendar: calendar))
                .accessibilityLabel(yearly ? "Next year" : "Next month")
            }
            .buttonStyle(.plain)
        }
        .padding(.top, 4)
    }

    @ViewBuilder private var content: some View {
        if let digest, loadedKey == key {
            if digest.isEmpty {
                ContentUnavailableView(
                    "Nothing recorded", systemImage: "calendar",
                    description: Text("No trips or stays in \(period.title). Try another \(yearly ? "year" : "month").")
                )
                .padding(.top, 30)
            } else {
                actions
                metricsCard(digest)
                PlacePhotosCard(photos: photos, title: "Photos of \(period.title)", calendar: calendar, viewing: $viewingPhotos)
                    .id("photos")
                if let highlights = digest.highlights { highlightsCard(highlights).id("highlights") }
                DistanceChartCard(charts: digest.activityChart?.chartsByTripType ?? [:], byMonth: yearly).id("chart")
                TopPlacesCard(places: digest.topPlaces ?? [], selected: $selectedPlace).id("places")
                if let milestones = digest.milestones, !milestones.isEmpty { milestonesCard(milestones).id("milestones") }
                heatmapCard.id("heatmap")
            }
        } else if let failure {
            ContentUnavailableView {
                Label("Couldn't load the Rewind", systemImage: "exclamationmark.triangle")
            } description: {
                Text(failure)
            } actions: {
                Button("Try Again") { Task { await load() } }
            }
            .padding(.top, 30)
        } else {
            ProgressView().frame(maxWidth: .infinity).padding(.top, 60)
        }
    }

    private func load() async {
        let key = key
        let period = period
        guard let client = account.client, account.isSignedIn else { return }
        if account.profile == nil { await account.loadProfile() }
        failure = nil
        selectedPlace = nil
        do {
            let loaded = try await client.digest(period)
            guard key == self.key else { return }
            digest = loaded
            loadedKey = key
            let range = period.range(in: calendar)
            await photos.load(PhotoQuery.period(from: range.start, to: min(range.end, Date())))
        } catch {
            guard key == self.key else { return }
            account.handle(error)
            failure = error.localizedDescription
        }
    }

    private func loadHeat() async {
        let key = "\(key)|\(heatLayer)"
        let period = period
        let layer = heatLayer
        guard let client = account.client else { return }
        heat = []
        heatKey = nil
        do {
            let points = try await client.digestHeatmap(period, layer: layer)
            guard key == "\(self.key)|\(heatLayer)" else { return }
            heat = points
            heatKey = key
            heatFocus = UUID()
        } catch {
            guard key == "\(self.key)|\(heatLayer)" else { return }
            account.handle(error)
            heatKey = "failed"
        }
    }

    // MARK: Actions

    /// Play the film, or export the PDF (like the web's buttons above the Rewind).
    private var actions: some View {
        HStack(spacing: 10) {
            Button {
                replaying = true
            } label: {
                Label("Play Rewind", systemImage: "play.fill").font(.body.weight(.semibold)).frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
            .buttonBorderShape(.roundedRectangle(radius: 12))
            Button {
                exporting = true
            } label: {
                Group {
                    if preparingPDF { ProgressView() } else { Label("PDF", systemImage: "doc.richtext") }
                }
                .font(.body.weight(.semibold))
                .frame(minWidth: 80)
            }
            .buttonStyle(.bordered)
            .buttonBorderShape(.roundedRectangle(radius: 12))
            .disabled(preparingPDF)
        }
        .controlSize(.large)
    }

    private func exportPDF(photos: Bool) {
        let period = period
        preparingPDF = true
        Task {
            defer { preparingPDF = false }
            do {
                guard let client = account.client else { throw APIError.signedOut }
                let data = try await client.digestPDF(period, includePhotos: photos)
                let url = FileManager.default.temporaryDirectory.appendingPathComponent("GeoPulse Rewind \(period.title).pdf")
                try data.write(to: url, options: .atomic)
                pdfURL = url
            } catch {
                account.handle(error)
                exportError = error.localizedDescription
            }
        }
    }

    // MARK: Metrics

    private func metricsCard(_ digest: TimeDigest) -> some View {
        let metrics = digest.metrics
        let preferences = Formatting.preferences
        let tiles: [(String, String, String, Color)] = [
            ("Active Days", "\(metrics?.activeDays ?? 0)", "calendar", .blue),
            ("Trips", "\(metrics?.tripCount ?? 0)", "car", .orange),
            ("Stays", "\(metrics?.stayCount ?? 0)", "mappin.and.ellipse", .green),
            ("Cities", "\(metrics?.citiesVisited ?? 0)", "building.2", .purple),
            ("Time Moving", Formatting.duration(metrics?.timeMoving ?? 0), "timer", .pink),
            ("Daily Average", preferences.distance(metrics?.dailyAverageDistance ?? 0), "chart.line.uptrend.xyaxis", .teal)
        ]
        return VStack(alignment: .leading, spacing: 14) {
            VStack(alignment: .leading, spacing: 4) {
                Text("Distance").font(.caption.weight(.bold)).textCase(.uppercase).foregroundStyle(Color.accentColor)
                Text(preferences.distance(metrics?.totalDistance ?? 0)).font(.largeTitle.weight(.bold)).monospacedDigit()
                if let comparison = comparisonText(digest.comparison) {
                    Label(comparison.text, systemImage: comparison.icon).font(.subheadline.weight(.medium))
                        .foregroundStyle(comparison.color)
                }
            }
            LazyVGrid(
                columns: [GridItem(.flexible(), spacing: 10), GridItem(.flexible(), spacing: 10), GridItem(.flexible(), spacing: 10)],
                spacing: 10
            ) {
                ForEach(tiles, id: \.0) { tile in
                    VStack(alignment: .leading, spacing: 4) {
                        Label(tile.0, systemImage: tile.2).font(.caption.weight(.medium)).foregroundStyle(tile.3).lineLimit(1)
                            .minimumScaleFactor(0.75)
                        Text(tile.1).font(.headline.monospacedDigit()).lineLimit(1).minimumScaleFactor(0.7)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(10)
                    .background(Color(.tertiarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 12))
                    .accessibilityElement(children: .combine)
                }
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color(.secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 16))
    }

    /// "↑ 215% more than February" / "↓ 30% less than 2025" / "Same as …".
    private func comparisonText(_ comparison: TimeDigest.Comparison?) -> (text: String, icon: String, color: Color)? {
        guard let comparison, let change = comparison.percentChange, (comparison.totalDistance ?? 0) > 0 else { return nil }
        let previous = previousName
        switch comparison.direction?.lowercased() {
        case "increase": return ("\(Int(abs(change).rounded()))% more than \(previous)", "arrow.up.right", .green)
        case "decrease": return ("\(Int(abs(change).rounded()))% less than \(previous)", "arrow.down.right", .orange)
        default: return ("About the same as \(previous)", "equal", Color(.secondaryLabel))
        }
    }

    private var previousName: String {
        let before = period.shifted(-1)
        if case let .month(year, _) = before, year == period.year { return before.title.components(separatedBy: " ").first ?? before.title }
        return before.title
    }

    // MARK: Highlights

    private func highlightsCard(_ highlights: TimeDigest.Highlights) -> some View {
        let preferences = Formatting.preferences
        func day(_ date: Date?) -> String? { date.map { preferences.day($0, in: calendar.timeZone) } }
        var rows: [(String, String, String, String?)] = []
        if let trip = highlights.longestTrip, let distance = trip.distance, distance > 0 {
            rows.append(
                (
                    "arrow.triangle.swap", "Longest Trip", preferences.distance(distance),
                    [trip.destination.map { "to \($0)" }, day(trip.date)].compactMap { $0 }.joined(separator: " · ")
                ))
        }
        if let place = highlights.mostVisited, let name = place.name {
            rows.append(("star", "Most Visited", name, place.visits.map { $0 == 1 ? "1 visit" : "\($0) visits" }))
        }
        if let busiest = highlights.busiestDay, let date = busiest.date {
            rows.append(
                (
                    "flame", "Busiest Day", day(date) ?? "",
                    [busiest.trips.map { $0 == 1 ? "1 trip" : "\($0) trips" }, busiest.distance.map { preferences.distance($0) }]
                        .compactMap { $0 }.joined(separator: " · ")
                ))
        }
        if let hours = highlights.peakHours, !hours.isEmpty {
            rows.append(("clock", "Peak Hours", hours.joined(separator: ", "), nil))
        }
        return DetailCard(title: "Highlights") {
            VStack(spacing: 0) {
                ForEach(Array(rows.enumerated()), id: \.offset) { index, row in
                    if index > 0 { Divider().padding(.leading, 40) }
                    HStack(alignment: .top, spacing: 12) {
                        Image(systemName: row.0).font(.body.weight(.semibold)).foregroundStyle(Color.accentColor).frame(width: 28)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(row.1).font(.caption.weight(.semibold)).foregroundStyle(Color(.secondaryLabel)).textCase(.uppercase)
                            Text(row.2).font(.body.weight(.semibold))
                            if let detail = row.3, !detail.isEmpty {
                                Text(detail).font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                            }
                        }
                        Spacer(minLength: 0)
                    }
                    .padding(.vertical, 8)
                    .accessibilityElement(children: .combine)
                }
            }
        }
    }

    // MARK: Milestones

    private func milestonesCard(_ milestones: [TimeDigest.Milestone]) -> some View {
        DetailCard(title: milestones.count == 1 ? "1 Milestone" : "\(milestones.count) Milestones") {
            VStack(spacing: 0) {
                ForEach(Array(milestones.enumerated()), id: \.offset) { index, milestone in
                    if index > 0 { Divider().padding(.leading, 52) }
                    HStack(spacing: 12) {
                        Text(milestone.icon ?? "🏅").font(.title2)
                            .frame(width: 40, height: 40)
                            .background(tierColor(milestone.tier).opacity(0.22), in: Circle())
                            .overlay(Circle().stroke(tierColor(milestone.tier), lineWidth: 2))
                        VStack(alignment: .leading, spacing: 2) {
                            Text(milestone.title?.text ?? milestone.id).font(.body.weight(.semibold))
                            if let description = milestone.description?.text, !description.isEmpty {
                                Text(description).font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                                    .fixedSize(horizontal: false, vertical: true)
                            }
                        }
                        Spacer(minLength: 0)
                        if let tier = milestone.tier {
                            Tag(text: tier.capitalized, tint: tierColor(tier))
                        }
                    }
                    .padding(.vertical, 8)
                    .accessibilityElement(children: .combine)
                }
            }
        }
    }

    private func tierColor(_ tier: String?) -> Color {
        switch tier?.lowercased() {
        case "bronze": return Color(hex: "#cd7f32")
        case "silver": return Color(hex: "#a8b0b8")
        case "gold": return Color(hex: "#f5b700")
        case "diamond": return Color(hex: "#5ec8f2")
        default: return .accentColor
        }
    }

    // MARK: Heatmap

    private var heatmapCard: some View {
        DetailCard(title: "Heatmap", subtitle: "Where you spent your time and moved") {
            Picker("Layer", selection: $heatLayer) {
                Text("Both").tag("combined")
                Text("Stays").tag("stays")
                Text("Trips").tag("trips")
            }
            .pickerStyle(.segmented)
            if heatKey == "failed" {
                HStack {
                    Text("Couldn't load the heatmap.").font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                    Button("Try Again") { Task { await loadHeat() } }
                }
            } else if heatKey == nil {
                ProgressView().frame(maxWidth: .infinity)
            } else if heat.isEmpty {
                Text("Nothing to show.").font(.subheadline).foregroundStyle(Color(.secondaryLabel))
            } else {
                DetailMap(content: heatContent, height: 280, layers: Self.heatLayers)
            }
        }
    }

    private static let heatLayers: MapLayers = {
        var layers = MapLayers()
        layers.heatmap = "stays"
        return layers
    }()

    private var heatContent: MapContent {
        var content = MapContent()
        content.focusId = heatFocus
        content.heat = MapContent.HeatPoint.layer(heat)
        content.heatGradient = Dictionary(
            MapAppearance(preferences: account.profile?.preferences).heatmapGradient.map { ($0.stop, $0.color) },
            uniquingKeysWith: { $1 })
        content.focus = heat.map { CLLocationCoordinate2D(latitude: $0.lat, longitude: $0.lng) }
        return content
    }
}
