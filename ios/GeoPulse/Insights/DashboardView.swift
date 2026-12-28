import Charts
import CoreLocation
import SwiftUI
import TrackerCore

/// The web Dashboard, native: one period at a time (the last 7 or 30 days, or chosen dates) instead of the web's
/// three columns side by side. Activity summary, distance per day by movement type, top places on a map, and
/// routes. Units, dates and colors follow the user's GeoPulse preferences.
@MainActor
final class DashboardModel: ObservableObject {
    enum Period: Hashable {
        case lastDays(Int)
        case range(Date, Date)
    }

    @Published var period: Period = .lastDays(7)

    #if DEBUG
    init() {
        // Screenshots: `-debugDashboard 30` or `-debugDashboard 2026-03-01,2026-03-31`.
        guard let value = UserDefaults.standard.string(forKey: "debugDashboard") else { return }
        let dates = value.split(separator: ",").compactMap { try? Date(String($0) + "T12:00:00Z", strategy: .iso8601) }
        if dates.count == 2 { period = .range(dates[0], dates[1]) } else if let days = Int(value) { period = .lastDays(days) }
    }
    #endif
    @Published private(set) var stats: UserStatistics?
    @Published private(set) var loading = false
    @Published private(set) var error: String?
    /// What `stats` belongs to: an account and a period. Shown only while both match.
    private var loadedKey: String?

    private var key: String { "\(AccountModel.shared.identity ?? "")|\(period)" }

    /// The days the period covers, for its caption: the server counts "last 7 days" from 7 days ago to today.
    func bounds(calendar: Calendar, now: Date = Date()) -> (from: Date, to: Date) {
        switch period {
        case .lastDays(let days):
            let today = calendar.startOfDay(for: now)
            return (calendar.date(byAdding: .day, value: -days, to: today) ?? today, today)
        case let .range(from, to):
            return (from, to)
        }
    }

    var shown: UserStatistics? { loadedKey == key ? stats : nil }

    func load(force: Bool = false) async {
        // Units, date order and timezone come from the profile; the Timeline may not have loaded it yet.
        if AccountModel.shared.profile == nil { await AccountModel.shared.loadProfile() }
        // The client and the key are taken together after that wait, so both belong to the same session.
        let key = key
        guard let client = AccountModel.shared.client, AccountModel.shared.identity != nil,
            force || loadedKey != key
        else { return }
        loading = true
        defer { if key == self.key { loading = false } }
        do {
            let result: UserStatistics
            switch period {
            case .lastDays(let days):
                result = try await client.statistics(lastDays: days)
            case let .range(from, to):
                let days = DayRange.instants(from: from, to: to, in: Formatting.calendar)
                result = try await client.statistics(from: days.start, to: days.end)
            }
            guard key == self.key else { return }
            stats = result
            loadedKey = key
            error = nil
        } catch {
            guard key == self.key else { return }
            AccountModel.shared.handle(error)
            self.error = error.localizedDescription
        }
    }
}

/// The Dashboard section of the Insights tab (inside its navigation stack).
struct DashboardView: View {
    @StateObject private var model = DashboardModel()
    @ObservedObject private var account = AccountModel.shared
    @State private var pickingDates = false
    @State private var selectedPlace: Int?

    var body: some View {
        ScrollViewReader { reader in
            ScrollView {
                VStack(alignment: .leading, spacing: 20) {
                    periodPicker
                    content
                }
                .padding(.horizontal, 16)
                .padding(.bottom, 24)
            }
            #if DEBUG
            // Screenshots: `-debugDashboardScroll places`.
            .onChange(of: model.shown) {
                if let id = UserDefaults.standard.string(forKey: "debugDashboardScroll") {
                    Task {
                        try? await Task.sleep(for: .seconds(1))
                        reader.scrollTo(id, anchor: .top)
                    }
                }
            }
            #endif
        }
        .background(Color(.systemGroupedBackground))
        .refreshable { await model.load(force: true) }
        .task(id: "\(account.identity ?? "")|\(model.period)") {
            selectedPlace = nil
            await model.load()
        }
        .sheet(isPresented: $pickingDates) {
            let bounds = model.bounds(calendar: Formatting.calendar)
            RangePickerView(calendar: Formatting.calendar, start: bounds.from, end: bounds.to, maxDays: nil) { from, to in
                model.period = .range(from, to)
            }
        }
    }

    // MARK: - Period

    private var periodPicker: some View {
        let calendar = Formatting.calendar
        let bounds = model.bounds(calendar: calendar)
        return VStack(alignment: .leading, spacing: 8) {
            Picker(
                "Period",
                selection: Binding(
                    get: { if case .lastDays(let days) = model.period { days } else { 0 } },
                    set: { days in
                        if days == 0 { pickingDates = true } else { model.period = .lastDays(days) }
                    })
            ) {
                Text("7 Days").tag(7)
                Text("30 Days").tag(30)
                Text("Dates").tag(0)
            }
            .pickerStyle(.segmented)
            Button {
                pickingDates = true
            } label: {
                HStack(spacing: 4) {
                    Text(Formatting.range(from: bounds.from, to: bounds.to, in: calendar))
                    Image(systemName: "chevron.down").font(.caption.weight(.semibold))
                }
                .font(.subheadline.weight(.medium))
                .foregroundStyle(Color(.secondaryLabel))
            }
            .accessibilityLabel("Period: \(Formatting.range(from: bounds.from, to: bounds.to, in: calendar)). Choose dates")
        }
        .padding(.top, 4)
    }

    @ViewBuilder private var content: some View {
        if let stats = model.shown {
            if stats.isEmpty {
                ContentUnavailableView(
                    "No activity", systemImage: "chart.bar",
                    description: Text("Nothing was recorded in this period. Try a longer one.")
                )
                .padding(.top, 40)
            } else {
                SummaryGrid(stats: stats)
                DistanceChartCard(charts: stats.distanceChartsByTripType ?? [:])
                TopPlacesCard(places: stats.places ?? [], selected: $selectedPlace).id("places")
                if let routes = stats.routes, (routes.uniqueRoutesCount ?? 0) > 0 { RoutesCard(routes: routes) }
            }
        } else if let error = model.error {
            ContentUnavailableView {
                Label("Couldn't load the dashboard", systemImage: "exclamationmark.triangle")
            } description: {
                Text(error)
            } actions: {
                Button("Try Again") { Task { await model.load(force: true) } }
            }
            .padding(.top, 40)
        } else {
            ProgressView().frame(maxWidth: .infinity).padding(.top, 60)
        }
    }
}

// MARK: - Cards

/// A rounded card with a title, like the Timeline's panels.
struct Card<Content: View>: View {
    let title: String
    var subtitle: String?
    @ViewBuilder var content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.headline)
                if let subtitle { Text(subtitle).font(.footnote).foregroundStyle(Color(.secondaryLabel)) }
            }
            content
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color(.secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 16))
    }
}

private struct SummaryGrid: View {
    let stats: UserStatistics

    var body: some View {
        // A Grid, not a lazy one: tiles of a row share its height.
        Grid(horizontalSpacing: 12, verticalSpacing: 12) {
            GridRow {
                MetricTile(
                    title: "Distance", value: Formatting.distance(stats.totalDistanceMeters ?? 0),
                    icon: "point.topleft.down.to.point.bottomright.curvepath", tint: .blue)
                MetricTile(title: "Time Moving", value: Formatting.duration(stats.timeMoving ?? 0), icon: "clock", tint: .orange)
            }
            GridRow {
                MetricTile(
                    title: "Daily Average", value: Formatting.distance(stats.dailyAverageDistanceMeters ?? 0),
                    icon: "chart.line.uptrend.xyaxis", tint: .green)
                MetricTile(
                    title: "Average Speed", value: Formatting.speed(kmh: stats.averageSpeed ?? 0),
                    icon: "speedometer", tint: .purple)
            }
            GridRow {
                MetricTile(title: "Places", value: "\(stats.uniqueLocationsCount ?? 0)", icon: "mappin.and.ellipse", tint: .red)
                if let day = stats.mostActiveDay, let name = day.day {
                    MetricTile(
                        title: "Most Active Day", value: name, icon: "flame", tint: .pink,
                        detail: [
                            day.distanceTraveled.map { Formatting.distance($0 * 1000) },
                            day.travelTime.map(Formatting.duration)
                        ].compactMap { $0 }.joined(separator: " · "))
                } else {
                    MetricTile(title: "Most Active Day", value: "–", icon: "flame", tint: .pink)
                }
            }
        }
    }
}

private struct MetricTile: View {
    let title: String
    let value: String
    let icon: String
    let tint: Color
    var detail: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Label(title, systemImage: icon)
                .font(.footnote.weight(.medium))
                .foregroundStyle(tint)
                .lineLimit(1)
            Text(value)
                .font(.title3.weight(.semibold).monospacedDigit())
                .lineLimit(1)
                .minimumScaleFactor(0.7)
            if let detail, !detail.isEmpty {
                Text(detail).font(.caption).foregroundStyle(Color(.secondaryLabel)).lineLimit(1)
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, minHeight: 84, maxHeight: .infinity, alignment: .topLeading)
        .background(Color(.secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 16))
        .accessibilityElement(children: .combine)
    }
}

/// Distance per day (or week, for long periods) stacked by movement type, in the user's chart colors. The days
/// are categories labelled like the rest of the app: the server's own days and weeks, not the chart's.
/// Distance per day, week or month, stacked by movement type (the Dashboard's, and a Rewind's).
struct DistanceChartCard: View {
    let charts: [String: UserStatistics.Chart]
    /// A year's chart: one bar per month.
    var byMonth = false

    var body: some View {
        let calendar = Formatting.calendar
        let chart = UserStatistics.distanceChart(charts, calendar: calendar, byMonth: byMonth)
        let miles = Formatting.preferences.miles
        let colors = MapAppearance(preferences: AccountModel.shared.profile?.preferences).movementColors
        // Categories are the buckets' keys (unique per day); their labels are only for drawing.
        let days = Dictionary(uniqueKeysWithValues: chart.buckets.map { ($0.key, $0.day) })
        let keys = chart.buckets.map(\.key)
        let short = chart.granularity == .day && keys.count <= 8
        let style = Date.FormatStyle(locale: Formatting.locale, calendar: calendar, timeZone: calendar.timeZone)
        let label = { (key: String) -> String in
            guard let day = days[key] else { return key }
            switch chart.granularity {
            case .month: return day.formatted(style.month(.abbreviated))
            case .day where short: return day.formatted(style.weekday(.abbreviated))
            default: return Formatting.preferences.day(day, in: calendar.timeZone, weekday: false)
            }
        }
        let every = chart.granularity == .month ? (keys.count > 6 ? 2 : 1) : keys.count > 14 ? 7 : keys.count > 8 ? 3 : 1
        let shownKeys = keys.enumerated().filter { $0.offset % every == 0 }.map(\.element)
        let subtitle: String =
            switch chart.granularity {
            case .month: "Per month, by movement"
            case .week: "Per week, by movement"
            case .day: "Per day, by movement"
            }
        if !chart.bars.isEmpty {
            Card(title: "Distance", subtitle: subtitle) {
                Chart(Array(chart.bars.enumerated()), id: \.offset) { _, bar in
                    BarMark(
                        x: .value("Day", bar.key),
                        y: .value(miles ? "Miles" : "Kilometers", miles ? bar.kilometers / 1.609344 : bar.kilometers)
                    )
                    .foregroundStyle(by: .value("Movement", Formatting.movementLabel(bar.movement)))
                    .cornerRadius(3)
                }
                .chartForegroundStyleScale(
                    domain: chart.movements.map(Formatting.movementLabel),
                    range: chart.movements.map { Color(hex: colors[$0] ?? "#94a3b8") }
                )
                .chartXScale(domain: keys)
                .chartXAxis {
                    AxisMarks(values: shownKeys) { value in
                        AxisValueLabel { if let key = value.as(String.self) { Text(label(key)) } }
                    }
                }
                .chartYAxis {
                    AxisMarks { value in
                        AxisGridLine()
                        AxisValueLabel {
                            if let number = value.as(Double.self) { Text("\(number, format: .number) \(miles ? "mi" : "km")") }
                        }
                    }
                }
                .chartLegend(position: .bottom, alignment: .leading)
                .frame(height: 200)
            }
        }
    }
}

/// The most visited places: on a map, numbered, and as a list. Tapping one shows it on the map.
struct TopPlacesCard: View {
    let places: [UserStatistics.TopPlace]
    @Binding var selected: Int?
    @ObservedObject private var account = AccountModel.shared
    /// Changes only when what the map frames changes, so it keeps the user's pan otherwise.
    @State private var focusId = UUID()

    var body: some View {
        Card(title: "Top Places") {
            if places.isEmpty {
                Text("No places in this period.").font(.subheadline).foregroundStyle(Color(.secondaryLabel))
            } else {
                if places.contains(where: { $0.latitude != nil }) {
                    GeoPulseMapView(
                        style: MapStyle(profile: account.profile, server: AppConfig.serverURL),
                        content: mapContent,
                        onSelectStays: { ids in selected = ids.first.flatMap { Int($0) } }
                    )
                    .frame(height: 200)
                    .clipShape(RoundedRectangle(cornerRadius: 12))
                    .onChange(of: selected) { focusId = UUID() }
                    .onChange(of: places) { focusId = UUID() }
                }
                VStack(spacing: 0) {
                    ForEach(Array(places.enumerated()), id: \.offset) { index, place in
                        if index > 0 { Divider().padding(.leading, 40) }
                        Button {
                            selected = selected == index ? nil : index
                        } label: {
                            row(place, index: index)
                        }
                        .buttonStyle(.plain)
                        .contextMenu {
                            if let latitude = place.latitude, let longitude = place.longitude {
                                Button("Open in Maps", systemImage: "map") {
                                    var components = URLComponents(string: "maps://")!
                                    components.queryItems = [
                                        URLQueryItem(name: "q", value: place.name),
                                        URLQueryItem(name: "ll", value: "\(latitude),\(longitude)")
                                    ]
                                    if let url = components.url { UIApplication.shared.open(url) }
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    private func row(_ place: UserStatistics.TopPlace, index: Int) -> some View {
        HStack(spacing: 12) {
            Text("\(index + 1)")
                .font(.footnote.weight(.bold).monospacedDigit())
                .foregroundStyle(.white)
                .frame(width: 28, height: 28)
                .background(Circle().fill(selected == index ? Color.red : Color.accentColor))
            VStack(alignment: .leading, spacing: 2) {
                Text(place.name).font(.subheadline.weight(.medium)).lineLimit(2)
                Text(
                    [
                        place.visits.map { "\($0) visit\($0 == 1 ? "" : "s")" },
                        place.duration.map(Formatting.duration)
                    ].compactMap { $0 }.joined(separator: " · ")
                )
                .font(.caption)
                .foregroundStyle(Color(.secondaryLabel))
            }
            Spacer(minLength: 0)
        }
        .padding(.vertical, 8)
        .contentShape(Rectangle())
    }

    private var mapContent: MapContent {
        var content = MapContent()
        content.clusterStays = false
        let inputs = places.enumerated().compactMap { index, place -> MapContent.StayInput? in
            guard let latitude = place.latitude, let longitude = place.longitude else { return nil }
            return MapContent.StayInput(
                id: "\(index)", itemId: "\(index)", number: index + 1, placeKey: "top:\(index)",
                coordinate: CLLocationCoordinate2D(latitude: latitude, longitude: longitude))
        }
        content.stays = MapContent.markers(inputs, selectedIds: Set([selected.map { "\($0)" }].compactMap { $0 }))
        if let selected, let place = places[safe: selected], let latitude = place.latitude, let longitude = place.longitude {
            content.focus = [CLLocationCoordinate2D(latitude: latitude, longitude: longitude)]
        } else {
            content.focus = inputs.map(\.coordinate)
        }
        content.focusId = focusId
        return content
    }
}

private struct RoutesCard: View {
    let routes: UserStatistics.Routes

    var body: some View {
        Card(title: "Routes") {
            if let route = routes.mostCommonRoute, let name = route.name, !name.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    Text("Most Common").font(.caption.weight(.medium)).foregroundStyle(Color(.secondaryLabel))
                    Text(name.replacingOccurrences(of: " -> ", with: " → ")).font(.subheadline.weight(.medium))
                    if let count = route.count { Text("\(count) times").font(.caption).foregroundStyle(Color(.secondaryLabel)) }
                }
                Divider()
            }
            Grid(alignment: .leading, horizontalSpacing: 16, verticalSpacing: 10) {
                GridRow {
                    fact("Different Routes", "\(routes.uniqueRoutesCount ?? 0)")
                    fact("Average Trip", Formatting.duration(routes.avgTripDurationSeconds ?? 0))
                }
                GridRow {
                    fact("Longest Trip", Formatting.duration(routes.longestTripDurationSeconds ?? 0))
                    fact("Farthest Trip", Formatting.distance(routes.longestTripDistanceMeters ?? 0))
                }
            }
        }
    }

    private func fact(_ title: String, _ value: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title).font(.caption).foregroundStyle(Color(.secondaryLabel))
            Text(value).font(.body.weight(.semibold).monospacedDigit())
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
    }
}

private extension Array {
    subscript(safe index: Int) -> Element? { indices.contains(index) ? self[index] : nil }
}
