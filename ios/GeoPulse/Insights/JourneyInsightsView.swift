import SwiftUI
import TrackerCore

/// The Journeys section of the Insights tab, like the web's Journey Insights: how far the user has moved and how,
/// where, when, the weather on the way, and achievements.
struct JourneyInsightsView: View {
    @EnvironmentObject private var account: AccountModel
    @State private var insights: JourneyInsights?
    @State private var loadedIdentity: String?
    @State private var failure: String?
    @Environment(\.timelineNavigation) private var navigation

    private var calendar: Calendar { Formatting.calendar }

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                if let insights, loadedIdentity == account.identity {
                    if insights.hasData {
                        VStack(alignment: .leading, spacing: 16) {
                            movementCard(insights.distanceTraveled)
                            placesCard(insights.geographic)
                            if let patterns = insights.timePatterns { patternsCard(patterns) }
                            if let weather = insights.weather, (weather.samplesCount ?? 0) > 0 { weatherCard(weather).id("weather") }
                            achievementsCard(insights).id("achievements")
                        }
                        .padding(.horizontal)
                        .padding(.bottom, 24)
                    } else {
                        ContentUnavailableView(
                            "No journeys yet", systemImage: "safari",
                            description: Text("Once GeoPulse has your trips and stays, your journeys show here.")
                        )
                        .padding(.top, 60)
                    }
                } else if let failure {
                    ContentUnavailableView {
                        Label("Couldn't load your insights", systemImage: "exclamationmark.triangle")
                    } description: {
                        Text(failure)
                    } actions: {
                        Button("Try Again") { Task { await load() } }
                    }
                    .padding(.top, 60)
                } else {
                    ProgressView().frame(maxWidth: .infinity).padding(.top, 80)
                }
            }
            .onChange(of: insights == nil) { debugScroll(proxy) }
        }
        .background(Color(.systemGroupedBackground))
        .refreshable { await load() }
        .task(id: account.identity ?? "") { if loadedIdentity != account.identity { await load() } }
    }

    private func load() async {
        let identity = account.identity
        guard let client = account.client, account.isSignedIn else { return }
        if account.profile == nil { await account.loadProfile() }
        do {
            let loaded = try await client.journeyInsights()
            guard identity == account.identity else { return }
            insights = loaded
            loadedIdentity = identity
            failure = nil
        } catch {
            guard identity == account.identity else { return }
            account.handle(error)
            failure = error.localizedDescription
        }
    }

    // MARK: Movement

    private func movementCard(_ distance: JourneyInsights.Distance?) -> some View {
        let shares = distance?.shares ?? []
        let colors = MapAppearance(preferences: account.profile?.preferences).movementColors
        return VStack(alignment: .leading, spacing: 14) {
            Label("Your Journeys", systemImage: "safari").font(.caption.weight(.bold)).textCase(.uppercase)
                .foregroundStyle(Color.accentColor)
            Text("You've moved \(Formatting.preferences.distance(Double(distance?.total ?? 0) * 1_000, rounded: true))")
                .font(.largeTitle.weight(.bold))
                .fixedSize(horizontal: false, vertical: true)
            if shares.isEmpty {
                Text("No trips yet.").font(.subheadline).foregroundStyle(Color(.secondaryLabel))
            } else {
                GeometryReader { geometry in
                    // Sized by distance (the rounded percentages can add up to more than 100), at least 2 pt each.
                    let total = CGFloat(max(1, distance?.total ?? 1))
                    let free = geometry.size.width - CGFloat(shares.count - 1) * 2 - CGFloat(shares.count) * 2
                    HStack(spacing: 2) {
                        ForEach(shares, id: \.type) { share in
                            Rectangle().fill(Color(hex: colors[share.type] ?? "#9ca3af"))
                                .frame(width: 2 + max(0, free) * CGFloat(share.km) / total)
                        }
                    }
                }
                .frame(height: 10)
                .clipShape(Capsule())
                .accessibilityHidden(true)
                VStack(spacing: 8) {
                    ForEach(shares, id: \.type) { share in
                        HStack(spacing: 10) {
                            Circle().fill(Color(hex: colors[share.type] ?? "#9ca3af")).frame(width: 10, height: 10)
                            Image(systemName: Formatting.movementIcon(share.type)).frame(width: 22)
                            Text(Formatting.movementLabel(share.type))
                            Spacer()
                            Text(Formatting.preferences.distance(Double(share.km) * 1_000, rounded: true))
                                .foregroundStyle(Color(.secondaryLabel)).monospacedDigit()
                            Text("\(share.percent)%").font(.body.weight(.semibold)).monospacedDigit().frame(
                                minWidth: 44, alignment: .trailing)
                        }
                        .font(.subheadline)
                        .accessibilityElement(children: .combine)
                    }
                }
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            LinearGradient(
                colors: [Color.accentColor.opacity(0.22), Color(.secondarySystemGroupedBackground)],
                startPoint: .topLeading, endPoint: .bottomTrailing),
            in: RoundedRectangle(cornerRadius: 20))
    }

    // MARK: Places

    private static let inlineCities = 6

    private func placesCard(_ geographic: JourneyInsights.Geographic?) -> some View {
        let countries = geographic?.countries ?? []
        let cities = (geographic?.cities ?? []).sorted { $0.visits > $1.visits }
        return DetailCard(
            title: "Where You've Been",
            subtitle: "\(countries.count == 1 ? "1 country" : "\(countries.count) countries") · "
                + (cities.count == 1 ? "1 city" : "\(cities.count) cities")
        ) {
            if !countries.isEmpty {
                FlowChips(items: countries.map(\.name)) { navigation.open(.country($0)) }
            }
            VStack(spacing: 0) {
                ForEach(Array(cities.prefix(Self.inlineCities).enumerated()), id: \.offset) { index, city in
                    if index > 0 { Divider() }
                    cityRow(city)
                }
                if cities.count > Self.inlineCities {
                    Divider()
                    NavigationLink {
                        List(cities, id: \.name) { city in cityRow(city) }
                            .navigationTitle("Cities")
                            .navigationBarTitleDisplayMode(.inline)
                    } label: {
                        HStack {
                            Text("All \(cities.count) Cities").font(.body.weight(.medium))
                            Spacer()
                            Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(Color(.tertiaryLabel))
                        }
                        .padding(.vertical, 11)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .foregroundStyle(Color.accentColor)
                }
            }
        }
    }

    private func cityRow(_ city: JourneyInsights.City) -> some View {
        Button {
            navigation.open(.city(city.name))
        } label: {
            HStack {
                Image(systemName: "building.2").foregroundStyle(.blue).frame(width: 24)
                Text(city.name).foregroundStyle(Color(.label))
                Spacer()
                Text(city.visits == 1 ? "1 visit" : "\(city.visits) visits").font(.subheadline)
                    .foregroundStyle(Color(.secondaryLabel)).monospacedDigit()
                Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(Color(.tertiaryLabel))
            }
            .padding(.vertical, 9)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    // MARK: Patterns

    private func patternsCard(_ patterns: JourneyInsights.TimePatterns) -> some View {
        let tiles: [(String, String, String, String?)] = [
            ("📅", "Most Active Month", monthName(patterns.mostActiveYearMonth) ?? "–", "Your busiest month for travel"),
            ("📊", "This Month", monthName(Self.yearMonth(Date(), calendar: calendar)) ?? "–", patterns.monthlyComparison?.text),
            ("📍", "Busiest Day", weekdayName(patterns.busiestDayOfWeek) ?? "–", patterns.dayInsight?.text),
            ("🕐", "Most Active Time", hourText(patterns.mostActiveHour) ?? "–", patterns.timeInsight?.text)
        ]
        return DetailCard(title: "Patterns") {
            LazyVGrid(columns: [GridItem(.flexible(), spacing: 10), GridItem(.flexible(), spacing: 10)], spacing: 10) {
                ForEach(tiles, id: \.1) { tile in
                    InsightTile(emoji: tile.0, title: tile.1, value: tile.2, detail: tile.3)
                }
            }
        }
    }

    private static func yearMonth(_ date: Date, calendar: Calendar) -> String {
        let parts = calendar.dateComponents([.year, .month], from: date)
        return String(format: "%04d-%02d", parts.year ?? 0, parts.month ?? 0)
    }

    /// Month and weekday names in English, like the rest of the app.
    private static let english: Calendar = {
        var calendar = Calendar(identifier: .gregorian)
        calendar.locale = Locale(identifier: "en_US_POSIX")
        return calendar
    }()

    /// "2026-03" → "March 2026".
    private func monthName(_ yearMonth: String?) -> String? {
        let parts = yearMonth?.split(separator: "-").compactMap { Int($0) } ?? []
        guard parts.count == 2, (1...12).contains(parts[1]) else { return nil }
        return "\(Self.english.standaloneMonthSymbols[parts[1] - 1]) \(parts[0])"
    }

    /// ISO day of the week (1 Monday … 7 Sunday) → "Wednesday".
    private func weekdayName(_ day: Int?) -> String? {
        guard let day, (1...7).contains(day) else { return nil }
        return Self.english.weekdaySymbols[day % 7]
    }

    /// The server's hour is a UTC hour; shown like the web, at half past, in the profile timezone.
    private func hourText(_ hour: Int?) -> String? {
        guard let hour, (0...23).contains(hour) else { return nil }
        var utc = Calendar(identifier: .gregorian)
        utc.timeZone = TimeZone(identifier: "UTC")!
        guard let date = utc.date(bySettingHour: hour, minute: 30, second: 0, of: Date()) else { return nil }
        return Formatting.time(date, in: calendar)
    }

    // MARK: Weather

    private func weatherCard(_ weather: JourneyInsights.Weather) -> some View {
        let preferences = Formatting.preferences
        func when(_ sample: JourneyInsights.WeatherSample?) -> String? {
            sample?.observedAt.map { Formatting.preferences.day($0, in: calendar.timeZone, year: true) }
        }
        let wettest: String? = weather.wettestDay?.date.flatMap { text in
            (try? Date(text + "T12:00:00Z", strategy: .iso8601)).map { preferences.day($0, in: TimeZone(identifier: "UTC")!, year: true) }
        }
        let rainy = weather.rainySamplesCount ?? 0
        let tiles: [(String, String, String, String?)] = [
            (
                Formatting.weatherIcon(weather.hottestTemperature?.weatherCode), "Hottest",
                weather.hottestTemperature?.temperature.map(Formatting.temperature) ?? "–", when(weather.hottestTemperature)
            ),
            (
                Formatting.weatherIcon(weather.coldestTemperature?.weatherCode), "Coldest",
                weather.coldestTemperature?.temperature.map(Formatting.temperature) ?? "–", when(weather.coldestTemperature)
            ),
            (
                "cloud.rain", "Wettest Day",
                weather.wettestDay?.precipitation.map { preferences.precipitation(mm: $0) ?? (preferences.miles ? "0 in" : "0 mm") } ?? "–",
                [wettest, rainy == 1 ? "1 rainy reading" : "\(rainy) rainy readings"].compactMap { $0 }.joined(separator: " · ")
            ),
            (
                Formatting.weatherIcon(weather.dominantCondition?.weatherCode), "Most Common",
                weather.dominantCondition?.label ?? "–",
                weather.averageTemperature.map { "Average \(Formatting.temperature($0))" }
            )
        ]
        return DetailCard(
            title: "Weather on the Way",
            subtitle: (weather.samplesCount ?? 0) == 1 ? "From 1 weather reading" : "From \(weather.samplesCount ?? 0) weather readings"
        ) {
            LazyVGrid(columns: [GridItem(.flexible(), spacing: 10), GridItem(.flexible(), spacing: 10)], spacing: 10) {
                ForEach(tiles, id: \.1) { tile in
                    InsightTile(symbol: tile.0, title: tile.1, value: tile.2, detail: tile.3)
                }
            }
        }
    }

    // MARK: Achievements

    private func achievementsCard(_ insights: JourneyInsights) -> some View {
        let groups = insights.badgesByGroup()
        let badges = insights.achievements?.badges ?? []
        return DetailCard(title: "Achievements", subtitle: "\(badges.filter(\.earned).count) of \(badges.count) earned") {
            if groups.isEmpty {
                Text("No achievements yet.").font(.subheadline).foregroundStyle(Color(.secondaryLabel))
            }
            ForEach(groups, id: \.key) { group in
                VStack(alignment: .leading, spacing: 8) {
                    HStack {
                        Text("\(group.icon) \(group.title)").font(.subheadline.weight(.semibold))
                        Spacer()
                        Text("\(group.badges.filter(\.earned).count)/\(group.badges.count)").font(.caption)
                            .foregroundStyle(Color(.secondaryLabel)).monospacedDigit()
                    }
                    LazyVGrid(columns: [GridItem(.flexible(), spacing: 10), GridItem(.flexible(), spacing: 10)], spacing: 10) {
                        ForEach(group.badges) { badge in BadgeTile(badge: badge, calendar: calendar) }
                    }
                }
                .padding(.top, 4)
            }
        }
    }
}

/// A small fact: an emoji or symbol, a title, the value and a line under it.
private struct InsightTile: View {
    var emoji: String?
    var symbol: String?
    let title: String
    let value: String
    let detail: String?

    init(emoji: String, title: String, value: String, detail: String?) {
        self.emoji = emoji
        self.title = title
        self.value = value
        self.detail = detail
    }

    init(symbol: String, title: String, value: String, detail: String?) {
        self.symbol = symbol
        self.title = title
        self.value = value
        self.detail = detail
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 6) {
                if let emoji { Text(emoji) }
                if let symbol { Image(systemName: symbol).symbolRenderingMode(.multicolor) }
                Text(title).font(.caption.weight(.semibold)).foregroundStyle(Color(.secondaryLabel)).textCase(.uppercase)
                    .lineLimit(1).minimumScaleFactor(0.8)
            }
            Text(value).font(.title3.weight(.semibold)).lineLimit(2).minimumScaleFactor(0.7)
            if let detail, !detail.isEmpty {
                Text(detail).font(.caption).foregroundStyle(Color(.secondaryLabel)).fixedSize(horizontal: false, vertical: true)
            }
        }
        .frame(maxWidth: .infinity, minHeight: 92, alignment: .topLeading)
        .padding(10)
        .background(Color(.tertiarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 12))
        .accessibilityElement(children: .combine)
    }
}

/// An achievement: earned (with its date) or the progress towards it.
private struct BadgeTile: View {
    let badge: JourneyInsights.Badge
    let calendar: Calendar

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .top) {
                Text(badge.icon ?? "🏅").font(.title)
                Spacer()
                Text(badge.earned ? "EARNED" : "\(badge.percent)%").font(.caption2.weight(.bold))
                    .padding(.horizontal, 6).padding(.vertical, 2)
                    .foregroundStyle(badge.earned ? Color.orange : Color(.secondaryLabel))
                    .background((badge.earned ? Color.orange : Color(.secondaryLabel)).opacity(0.16), in: Capsule())
            }
            Text(badge.title ?? badge.id).font(.subheadline.weight(.semibold)).lineLimit(2)
            if let description = badge.description {
                Text(description).font(.caption).foregroundStyle(Color(.secondaryLabel)).lineLimit(3)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 0)
            if badge.earned {
                if let date = earnedDate { Text("Earned \(date)").font(.caption2).foregroundStyle(Color(.secondaryLabel)) }
            } else {
                ProgressView(value: Double(badge.percent), total: 100).tint(.accentColor)
                Text("\((badge.current ?? 0).formatted())/\((badge.target ?? 0).formatted())").font(.caption2).foregroundStyle(
                    Color(.secondaryLabel)
                ).monospacedDigit()
            }
        }
        .frame(maxWidth: .infinity, minHeight: 150, alignment: .topLeading)
        .padding(10)
        .background(
            badge.earned ? Color.orange.opacity(0.12) : Color(.tertiarySystemGroupedBackground),
            in: RoundedRectangle(cornerRadius: 12)
        )
        .overlay(RoundedRectangle(cornerRadius: 12).stroke(badge.earned ? Color.orange.opacity(0.5) : .clear))
        .accessibilityElement(children: .combine)
    }

    /// The date it was earned: an instant, or a day.
    private var earnedDate: String? {
        guard let text = badge.earnedDate else { return nil }
        if let instant = GeoPulseClient.parseInstant(text) {
            return Formatting.preferences.day(instant, in: calendar.timeZone, year: true)
        }
        if let day = try? Date(text + "T12:00:00Z", strategy: .iso8601) {
            return Formatting.preferences.day(day, in: TimeZone(identifier: "UTC")!, year: true)
        }
        return text
    }
}

/// Names as tappable chips that wrap onto more lines.
struct FlowChips: View {
    let items: [String]
    let onTap: (String) -> Void

    var body: some View {
        WrapLayout(spacing: 8) {
            ForEach(items, id: \.self) { item in
                Button {
                    onTap(item)
                } label: {
                    HStack(spacing: 6) {
                        if let flag = CountryFlags.emoji(for: item) { Text(flag) } else { Image(systemName: "globe.europe.africa") }
                        Text(item)
                    }
                    .font(.subheadline.weight(.medium))
                    .padding(.horizontal, 10).padding(.vertical, 6)
                    .background(Color(.tertiarySystemGroupedBackground), in: Capsule())
                }
                .buttonStyle(.plain)
            }
        }
    }
}

/// Lays out views in rows, wrapping when a row is full.
struct WrapLayout: Layout {
    var spacing: CGFloat = 8

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? .infinity
        var x: CGFloat = 0
        var y: CGFloat = 0
        var rowHeight: CGFloat = 0
        var widest: CGFloat = 0
        for view in subviews {
            let size = view.sizeThatFits(.unspecified)
            if x > 0, x + size.width > width {
                x = 0
                y += rowHeight + spacing
                rowHeight = 0
            }
            x += size.width + spacing
            widest = max(widest, x - spacing)
            rowHeight = max(rowHeight, size.height)
        }
        return CGSize(width: min(widest, width), height: y + rowHeight)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var x = bounds.minX
        var y = bounds.minY
        var rowHeight: CGFloat = 0
        for view in subviews {
            let size = view.sizeThatFits(.unspecified)
            if x > bounds.minX, x + size.width > bounds.maxX {
                x = bounds.minX
                y += rowHeight + spacing
                rowHeight = 0
            }
            view.place(at: CGPoint(x: x, y: y), proposal: ProposedViewSize(size))
            x += size.width + spacing
            rowHeight = max(rowHeight, size.height)
        }
    }
}
