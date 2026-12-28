import CoreLocation
import SwiftUI
import TrackerCore

// A city or a country, like the web's city and country pages: statistics over all time, the places (and cities)
// stayed at most on a numbered map, and every stay there.

struct CityDetailsView: View {
    let name: String
    @ObservedObject var model: TimelineModel
    @StateObject private var stays = StayList(pageSize: 5)
    @State private var details: CityDetails?
    @State private var failure: String?
    @State private var focusId = UUID()
    @StateObject private var photos = PlacePhotos()
    /// Bumped by every load: an older one finishing late doesn't overwrite a newer one.
    @State private var loadGeneration = 0
    @State private var viewingPhotos: PhotoViewerItem?
    @Environment(\.timelineNavigation) private var navigation

    var body: some View {
        AreaPage(title: details?.cityName ?? name, failure: failure, loaded: details != nil, retry: load) {
            if let details {
                let places = (details.topPlaces ?? []).filter { $0.ref != nil }
                if let content = AreaMap.content(
                    places.map { ($0.id, $0.latitude, $0.longitude) }, photos: photos.mapPhotos, focusId: focusId)
                {
                    DetailMap(
                        content: content,
                        onSelectStays: { ids in
                            if let id = ids.first, let place = places.first(where: { $0.id == id }), let ref = place.ref {
                                navigation.open(.place(ref))
                            }
                        }, onSelectPhotos: { viewingPhotos = photos.viewer(ids: $0) })
                }
                AreaHeader(
                    icon: "building.2.fill", tint: .indigo, title: details.cityName,
                    summary: summary(details.statistics), country: details.country)
                if !places.isEmpty {
                    DetailCard(title: "Top Places") {
                        RankedPlaces(places: places)
                    }
                    .id("places")
                }
                PlacePhotosCard(photos: photos, title: "Photos in \(details.cityName)", calendar: model.calendar, viewing: $viewingPhotos)
                if let statistics = details.statistics {
                    PlaceStatsCard(statistics: statistics, calendar: model.calendar)
                }
                StaysSection(list: stays, source: .city(name), calendar: model.calendar).id("stays")
            }
        }
        .task { await load() }
        .onChange(of: model.rebuild == nil) { _, done in if done { Task { await load() } } }
        .fullScreenCover(item: $viewingPhotos) { item in PhotoViewer(item: item, calendar: model.calendar) }
    }

    private func load() async {
        guard let client = AccountModel.shared.client else {
            failure = APIError.signedOut.localizedDescription
            return
        }
        loadGeneration += 1
        let generation = loadGeneration
        do {
            let loaded = try await client.cityDetails(name)
            guard generation == loadGeneration else { return }
            if details?.topPlaces != loaded.topPlaces { focusId = UUID() }
            details = loaded
            failure = nil
            let name = name
            stays.fetch = StaysSource.city(name).fetcher(client)
            Task {
                await photos.load(
                    PhotoQuery.area(
                        city: loaded.cityName, country: loaded.country,
                        statistics: loaded.statistics, geometry: loaded.geometry))
            }
            await stays.reload()
        } catch {
            guard generation == loadGeneration else { return }
            AccountModel.shared.handle(error)
            if details == nil { failure = error.localizedDescription }
        }
    }
}

struct CountryDetailsView: View {
    let name: String
    @ObservedObject var model: TimelineModel
    @StateObject private var stays = StayList(pageSize: 5)
    @State private var details: CountryDetails?
    @State private var failure: String?
    @State private var focusId = UUID()
    @State private var allCities = false
    @StateObject private var photos = PlacePhotos()
    /// Bumped by every load: an older one finishing late doesn't overwrite a newer one.
    @State private var loadGeneration = 0
    @State private var viewingPhotos: PhotoViewerItem?
    @Environment(\.timelineNavigation) private var navigation

    var body: some View {
        AreaPage(title: details?.countryName ?? name, failure: failure, loaded: details != nil, retry: load) {
            if let details {
                let cities = details.cities ?? []
                if let content = AreaMap.content(
                    cities.map { ($0.id, $0.latitude, $0.longitude) }, photos: photos.mapPhotos, focusId: focusId)
                {
                    DetailMap(
                        content: content,
                        onSelectStays: { ids in
                            if let id = ids.first { navigation.open(.city(id)) }
                        }, onSelectPhotos: { viewingPhotos = photos.viewer(ids: $0) })
                }
                AreaHeader(
                    icon: "globe.europe.africa.fill", tint: .teal, title: details.countryName,
                    summary: [cities.count == 1 ? "1 city" : "\(cities.count) cities", summary(details.statistics)]
                        .compactMap { $0 }.joined(separator: " · "),
                    country: nil, flag: CountryFlags.emoji(for: details.countryName))
                if !cities.isEmpty {
                    DetailCard(title: "Cities") {
                        VStack(spacing: 0) {
                            ForEach(Array((allCities ? cities : Array(cities.prefix(5))).enumerated()), id: \.element.id) { index, city in
                                if index > 0 { Divider().padding(.leading, 40) }
                                Button {
                                    navigation.open(.city(city.cityName))
                                } label: {
                                    RankedRow(
                                        number: index + 1, title: city.cityName,
                                        detail: [
                                            Formatting.visitsAndTime(city.visitCount, city.totalDuration),
                                            city.uniquePlaces.map { $0 == 1 ? "1 place" : "\($0) places" }
                                        ]
                                        .compactMap { $0 }.joined(separator: " · "))
                                }
                                .buttonStyle(.plain)
                            }
                            if cities.count > 5 {
                                Button(allCities ? "Show Top 5" : "Show All \(cities.count) Cities") {
                                    withAnimation { allCities.toggle() }
                                }
                                .font(.subheadline.weight(.medium))
                                .padding(.top, 8)
                            }
                        }
                    }
                }
                let places = (details.topPlaces ?? []).filter { $0.ref != nil }
                if !places.isEmpty {
                    DetailCard(title: "Top Places") { RankedPlaces(places: places) }
                }
                PlacePhotosCard(
                    photos: photos, title: "Photos in \(details.countryName)", calendar: model.calendar,
                    viewing: $viewingPhotos)
                if let statistics = details.statistics {
                    PlaceStatsCard(statistics: statistics, calendar: model.calendar)
                }
                StaysSection(list: stays, source: .country(name), calendar: model.calendar).id("stays")
            }
        }
        .task { await load() }
        .onChange(of: model.rebuild == nil) { _, done in if done { Task { await load() } } }
        .fullScreenCover(item: $viewingPhotos) { item in PhotoViewer(item: item, calendar: model.calendar) }
    }

    private func load() async {
        guard let client = AccountModel.shared.client else {
            failure = APIError.signedOut.localizedDescription
            return
        }
        loadGeneration += 1
        let generation = loadGeneration
        do {
            let loaded = try await client.countryDetails(name)
            guard generation == loadGeneration else { return }
            if details?.cities != loaded.cities { focusId = UUID() }
            details = loaded
            failure = nil
            let name = name
            stays.fetch = StaysSource.country(name).fetcher(client)
            Task {
                await photos.load(
                    PhotoQuery.area(
                        city: nil, country: loaded.countryName,
                        statistics: loaded.statistics, geometry: loaded.geometry))
            }
            await stays.reload()
        } catch {
            guard generation == loadGeneration else { return }
            AccountModel.shared.handle(error)
            if details == nil { failure = error.localizedDescription }
        }
    }
}

/// "17 visits · 11 places".
private func summary(_ statistics: PlaceStatistics?) -> String? {
    guard let statistics else { return nil }
    return [
        statistics.totalVisits == 1 ? "1 visit" : "\(statistics.totalVisits) visits",
        statistics.uniquePlaces.map { $0 == 1 ? "1 place" : "\($0) places" }
    ].compactMap { $0 }.joined(separator: " · ")
}

/// The scrolling page around a city or country, with its loading and error states.
private struct AreaPage<Content: View>: View {
    let title: String
    let failure: String?
    let loaded: Bool
    let retry: () async -> Void
    @ViewBuilder var content: Content

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                if loaded {
                    VStack(alignment: .leading, spacing: 16) { content }
                        .padding(.horizontal)
                        .padding(.bottom, 24)
                } else if let failure {
                    ContentUnavailableView {
                        Label("Couldn't load \(title)", systemImage: "exclamationmark.triangle")
                    } description: {
                        Text(failure)
                    } actions: {
                        Button("Try Again") { Task { await retry() } }
                    }
                    .padding(.top, 60)
                } else {
                    ProgressView().frame(maxWidth: .infinity).padding(.top, 80)
                }
            }
            .onChange(of: loaded) { debugScroll(proxy) }
        }
        .background(Color(.systemGroupedBackground))
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
        .refreshable { await retry() }
    }
}

private struct AreaHeader: View {
    let icon: String
    let tint: Color
    let title: String
    let summary: String?
    /// A city's country, a link to its page.
    let country: String?

    /// A country's flag instead of the icon.
    var flag: String?

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            if let flag {
                Text(flag).font(.largeTitle).frame(width: 40, height: 40)
            } else {
                Image(systemName: icon)
                    .font(.headline)
                    .foregroundStyle(.white)
                    .frame(width: 40, height: 40)
                    .background(tint, in: Circle())
            }
            VStack(alignment: .leading, spacing: 4) {
                Text(title).font(.title2.weight(.bold)).fixedSize(horizontal: false, vertical: true)
                CityCountryLinks(city: nil, country: country)
                if let summary, !summary.isEmpty {
                    Text(summary).font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                }
            }
            Spacer(minLength: 0)
        }
    }
}

/// The places stayed at most, numbered like the map; each opens its page.
private struct RankedPlaces: View {
    let places: [RankedPlace]
    @Environment(\.timelineNavigation) private var navigation

    var body: some View {
        VStack(spacing: 0) {
            ForEach(Array(places.enumerated()), id: \.element.id) { index, place in
                if index > 0 { Divider().padding(.leading, 40) }
                Button {
                    if let ref = place.ref { navigation.open(.place(ref)) }
                } label: {
                    RankedRow(
                        number: index + 1, title: place.name ?? "Place",
                        detail: Formatting.visitsAndTime(place.visitCount, place.totalDuration),
                        icon: place.ref?.kind == .favorite ? "star.fill" : nil)
                }
                .buttonStyle(.plain)
            }
        }
    }
}

/// Numbered markers for ranked places or cities.
private enum AreaMap {
    static func content(
        _ points: [(id: String, latitude: Double?, longitude: Double?)], photos: [MapContent.Photo],
        focusId: UUID
    ) -> MapContent? {
        let inputs = points.enumerated().compactMap { index, point -> MapContent.StayInput? in
            guard let latitude = point.latitude, let longitude = point.longitude else { return nil }
            return MapContent.StayInput(
                id: point.id, itemId: point.id, number: index + 1, placeKey: point.id,
                coordinate: CLLocationCoordinate2D(latitude: latitude, longitude: longitude))
        }
        guard !inputs.isEmpty else { return nil }
        var content = MapContent()
        content.clusterStays = false
        content.stays = MapContent.markers(inputs, selectedIds: [])
        content.photos = photos
        content.focus = inputs.map(\.coordinate)
        content.focusId = focusId
        return content
    }
}
