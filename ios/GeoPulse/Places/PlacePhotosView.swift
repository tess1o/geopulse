import CoreLocation
import SwiftUI
import TrackerCore

/// The latest Immich photos of a place, city or country (the web's "Latest photos" section). The page loads them
/// once it knows when the user was there, shows them in a card and puts them on its map.
@MainActor
final class PlacePhotos: ObservableObject {
    enum State: Equatable {
        case off, loading, loaded
        case failed(String)
    }

    @Published private(set) var state = State.off
    @Published private(set) var photos: [ImmichPhoto] = []
    @Published private(set) var total = 0
    private(set) var query: PhotoQuery?
    private var identity: String?

    static let limit = 20

    /// Nil, or Immich not set up: nothing to show.
    func load(_ query: PhotoQuery?) async {
        // Another account's photos for the same dates are other photos: the strip empties at once.
        let identity = AccountModel.shared.identity
        if identity != self.identity {
            photos = []
            total = 0
            state = .off
            self.identity = identity
        }
        self.query = query
        guard let query, let client = AccountModel.shared.client else {
            state = .off
            photos = []
            return
        }
        if state != .loaded { state = .loading }
        do {
            guard try await client.immichEnabled() else {
                state = .off
                photos = []
                return
            }
            let result = try await client.photos(query, limit: Self.limit)
            guard query == self.query, identity == AccountModel.shared.identity else { return }
            photos = result.photos
            total = result.total
            state = .loaded
        } catch {
            guard query == self.query, identity == AccountModel.shared.identity else { return }
            AccountModel.shared.handle(error)
            state = .failed(error.localizedDescription)
        }
    }

    func retry() async { await load(query) }

    /// Photo pins for the page's map.
    var mapPhotos: [MapContent.Photo] {
        photos.compactMap { photo in
            guard let latitude = photo.latitude, let longitude = photo.longitude else { return nil }
            return MapContent.Photo(
                id: photo.id, coordinate: CLLocationCoordinate2D(latitude: latitude, longitude: longitude),
                thumbnailPath: photo.thumbnailUrl)
        }
    }

    /// Photo pins tapped on the map: those photos, full screen.
    func viewer(ids: [String]) -> PhotoViewerItem? {
        let tapped = photos.filter { ids.contains($0.id) }
        return tapped.isEmpty ? nil : PhotoViewerItem(photos: tapped, start: 0)
    }
}

/// The photos card: a strip of the latest, tap one to see them full screen.
struct PlacePhotosCard: View {
    @ObservedObject var photos: PlacePhotos
    /// The grid's title: "Photos at British Museum".
    let title: String
    let calendar: Calendar
    @Binding var viewing: PhotoViewerItem?
    @Environment(\.timelineNavigation) private var navigation

    var body: some View {
        switch photos.state {
        case .off:
            EmptyView()
        case .loading:
            DetailCard(title: "Photos") { ProgressView().frame(maxWidth: .infinity) }
        case .failed(let message):
            DetailCard(title: "Photos") {
                Text("Couldn't load photos from Immich: \(message)")
                    .font(.footnote).foregroundStyle(Color(.secondaryLabel))
                Button("Try Again") { Task { await photos.retry() } }
            }
        case .loaded:
            let shown = photos.photos
            DetailCard(
                title: photos.total == 1 ? "1 Photo" : "\(photos.total) Photos",
                subtitle: shown.isEmpty
                    ? nil
                    : photos.total > shown.count ? "The latest \(shown.count), from Immich." : "From Immich, latest first."
            ) {
                if shown.isEmpty {
                    Text("No photos from Immich here.").font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                } else {
                    ScrollView(.horizontal, showsIndicators: false) {
                        LazyHStack(spacing: 8) {
                            ForEach(Array(shown.enumerated()), id: \.element.id) { index, photo in
                                Button {
                                    viewing = PhotoViewerItem(photos: shown, start: index)
                                } label: {
                                    PhotoThumbnail(photo: photo, size: 96)
                                }
                                .buttonStyle(.plain)
                                .accessibilityLabel("Photo taken \(Formatting.dayAndTime(photo.takenAt, in: calendar))")
                            }
                        }
                    }
                    .scrollClipDisabled()
                    if photos.total > shown.count, let query = photos.query {
                        Button {
                            navigation.open(.photos(query, title: title))
                        } label: {
                            HStack {
                                Text("All \(photos.total) Photos").font(.body.weight(.medium))
                                Spacer()
                                Image(systemName: "chevron.right").font(.footnote.weight(.semibold))
                                    .foregroundStyle(Color(.tertiaryLabel))
                            }
                            .padding(.top, 4)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .foregroundStyle(Color.accentColor)
                        #if DEBUG
                        // Screenshots: `-debugAllPhotos YES` opens the grid once the card has loaded.
                        .task {
                            if UserDefaults.standard.bool(forKey: "debugAllPhotos") {
                                navigation.open(.photos(query, title: title))
                            }
                        }
                        #endif
                    }
                }
            }
        }
    }
}

/// Every photo of a place, city or country, newest first, in a grid like Photos. The search takes only a limit,
/// so scrolling near the end asks again for more (the server keeps the search for a few minutes).
struct PhotoGridView: View {
    let query: PhotoQuery
    let title: String
    let calendar: Calendar
    @State private var photos: [ImmichPhoto] = []
    @State private var total: Int?
    @State private var limit = 0
    @State private var loading = false
    @State private var failure: String?
    @State private var viewing: PhotoViewerItem?

    private static let page = 60
    private let columns = [GridItem(.adaptive(minimum: 100, maximum: 160), spacing: 2)]

    var body: some View {
        ScrollView {
            LazyVGrid(columns: columns, spacing: 2) {
                ForEach(Array(photos.enumerated()), id: \.element.id) { index, photo in
                    Button {
                        viewing = PhotoViewerItem(photos: photos, start: index)
                    } label: {
                        Color.clear
                            .aspectRatio(1, contentMode: .fit)
                            .overlay { GridThumbnail(photo: photo) }
                            .clipped()
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Photo taken \(Formatting.dayAndTime(photo.takenAt, in: calendar))")
                    .onAppear { if index >= photos.count - 12 { Task { await loadMore() } } }
                }
            }
            if loading {
                ProgressView().padding()
            } else if let failure {
                VStack(spacing: 8) {
                    Text("Couldn't load photos from Immich: \(failure)").font(.footnote).foregroundStyle(Color(.secondaryLabel))
                    Button("Try Again") { Task { await loadMore() } }
                }
                .padding()
            } else if let total {
                Text(total == 1 ? "1 Photo" : "\(total) Photos")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Color(.secondaryLabel))
                    .padding()
            }
        }
        .contentMargins(.bottom, 72, for: .scrollContent)
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
        .fullScreenCover(item: $viewing) { item in PhotoViewer(item: item, calendar: calendar) }
        .task { if photos.isEmpty { await loadMore() } }
    }

    private func loadMore() async {
        guard !loading, total.map({ photos.count < $0 }) ?? true, let client = AccountModel.shared.client else { return }
        loading = true
        failure = nil
        defer { loading = false }
        let next = limit + Self.page
        do {
            let result = try await client.photos(query, limit: next)
            // Newest first: the longer list starts with the photos already shown.
            photos = result.photos
            total = result.total
            limit = next
        } catch {
            AccountModel.shared.handle(error)
            failure = error.localizedDescription
        }
    }
}

/// A square grid cell: the thumbnail filling it.
private struct GridThumbnail: View {
    let photo: ImmichPhoto
    @State private var image: UIImage?

    var body: some View {
        ZStack {
            Color(.secondarySystemFill)
            if let image {
                Image(uiImage: image).resizable().scaledToFill()
            }
        }
        .task(id: photo.id) {
            guard image == nil, let path = photo.thumbnailUrl else { return }
            image = PhotoLoader.shared.cachedThumbnail(path)
            if image == nil { image = await PhotoLoader.shared.thumbnail(path) }
        }
    }
}
