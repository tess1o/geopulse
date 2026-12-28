import ImageIO
import SwiftUI
import TrackerCore

/// The Rewind film's Immich photos, like the web's useRewindPhotos.js: each filmed trip's are searched in its own window
/// (a film of places searches the whole period), the film picks its scenes' photos, then their previews load in film
/// order. The film starts once the first two scenes with photos have theirs; later scenes hold the clock until theirs
/// are in. When it takes too long or fails, the viewer can keep waiting or play without photos.
@MainActor
final class RewindFilmPhotos: ObservableObject {
    enum Phase: Equatable {
        case searching(done: Int, total: Int)
        case loading(done: Int, total: Int)
        /// The first scenes' photos are in; the rest load while the film plays.
        case ready
        /// Immich isn't set up, or the viewer went on without photos.
        case off
        case failed
        /// Still working after `budget`.
        case stalled
    }

    @Published private(set) var phase = Phase.searching(done: 0, total: 0)
    /// The loaded previews, scaled down for the screen, by photo id.
    @Published private(set) var images: [String: UIImage] = [:]
    private(set) var loaded: Set<String> = []
    /// Loaded or given up on.
    private var settled: Set<String> = []
    /// The last searching or loading phase, to go back to when the viewer keeps waiting.
    private var progress = Phase.searching(done: 0, total: 0)
    private var work: Task<Void, Never>?
    private var budgetTimer: Task<Void, Never>?
    private var restart: (() -> Void)?
    private var generation = 0

    static let budget: Duration = .seconds(90)
    nonisolated static let previewTimeout: Duration = .seconds(20)
    static let readyScenes = 2
    /// The longest side of a preview kept in memory, in pixels.
    nonisolated static let previewPixels = 900

    var canPlay: Bool { phase == .ready || phase == .off }

    /// A scene can play once its photos are loaded or given up on.
    func isReady(_ scene: RewindFilm.Scene) -> Bool {
        phase == .off || scene.photos.allSatisfy { settled.contains($0.id) }
    }

    /// Finds the photos, hands them to `use` (which returns the film made with them) and loads that film's previews.
    func start(
        client: GeoPulseClient, replay: DigestReplay, period: (start: Date, end: Date),
        use: @escaping ([Int: [ImmichPhoto]], [ImmichPhoto]) -> RewindFilm?
    ) {
        cancel()
        generation += 1
        let token = generation
        restart = { [weak self] in self?.start(client: client, replay: replay, period: period, use: use) }
        show(.searching(done: 0, total: 0))
        startBudget()
        work = Task { [weak self] in
            do {
                guard try await client.immichEnabled() else {
                    self?.finish(token)
                    return
                }
                var tripPhotos: [Int: [ImmichPhoto]] = [:]
                var periodPhotos: [ImmichPhoto] = []
                if RewindFilm.filmedTrips(replay).isEmpty {
                    self?.show(.searching(done: 0, total: 1), token)
                    periodPhotos = try await client.rewindPhotos(from: period.start, to: period.end)
                } else {
                    tripPhotos = try await client.rewindTripPhotos(replay) { done, total in
                        Task { @MainActor in self?.show(.searching(done: done, total: total), token) }
                    }
                }
                guard let self, token == self.generation, let film = use(tripPhotos, periodPhotos) else { return }
                await self.preload(film, client: client, token: token)
            } catch {
                guard let self, token == self.generation, !(error is CancellationError) else { return }
                AccountModel.shared.handle(error)
                self.budgetTimer?.cancel()
                self.phase = .failed
            }
        }
    }

    /// The film goes on without photos.
    func skip() {
        cancel()
        generation += 1
        phase = .off
    }

    /// After a failure, search again; when slow, give it another 90 seconds.
    func keepWaiting() {
        if phase == .failed {
            restart?()
        } else if phase == .stalled {
            phase = progress
            startBudget()
        }
    }

    func cancel() {
        work?.cancel()
        work = nil
        budgetTimer?.cancel()
        budgetTimer = nil
    }

    // MARK: Loading

    private func show(_ phase: Phase, _ token: Int? = nil) {
        guard token == nil || token == generation else { return }
        progress = phase
        if self.phase != .stalled { self.phase = phase }
    }

    private func finish(_ token: Int) {
        guard token == generation else { return }
        budgetTimer?.cancel()
        phase = .off
    }

    private func startBudget() {
        budgetTimer?.cancel()
        budgetTimer = Task { [weak self] in
            try? await Task.sleep(for: Self.budget)
            guard !Task.isCancelled, let self, !self.canPlay, self.phase != .failed else { return }
            self.phase = .stalled
        }
    }

    /// The previews in film order, four at a time; ready once the first scenes with photos have theirs.
    private func preload(_ film: RewindFilm, client: GeoPulseClient, token: Int) async {
        var order: [ImmichPhoto] = []
        var seen = Set<String>()
        for scene in film.scenes {
            for photo in scene.photos where seen.insert(photo.id).inserted { order.append(photo) }
        }
        let first = Array(film.scenes.filter { !$0.photos.isEmpty }.prefix(Self.readyScenes))
        func checkReady() {
            guard !canPlay, first.allSatisfy(isReady) else { return }
            budgetTimer?.cancel()
            phase = .ready
        }
        show(.loading(done: 0, total: order.count), token)
        checkReady()
        await withTaskGroup(of: (String, UIImage?).self) { group in
            var next = 0
            func startNext() {
                guard next < order.count else { return }
                let photo = order[next]
                next += 1
                group.addTask { (photo.id, await Self.preview(photo, client: client)) }
            }
            for _ in 0..<4 { startNext() }
            while let (id, image) = await group.next() {
                guard token == generation, !Task.isCancelled else {
                    group.cancelAll()
                    return
                }
                settled.insert(id)
                if let image {
                    images[id] = image
                    loaded.insert(id)
                }
                if !canPlay { show(.loading(done: settled.count, total: order.count), token) }
                checkReady()
                startNext()
            }
        }
    }

    /// A photo's preview, scaled down; tried twice, 20 seconds each.
    nonisolated private static func preview(_ photo: ImmichPhoto, client: GeoPulseClient) async -> UIImage? {
        guard let path = photo.previewUrl ?? photo.thumbnailUrl else { return nil }
        for _ in 0..<2 {
            guard !Task.isCancelled else { return nil }
            let data = await withTaskGroup(of: Data?.self) { group -> Data? in
                group.addTask { try? await client.photoData(path: path) }
                group.addTask {
                    try? await Task.sleep(for: previewTimeout)
                    return nil
                }
                let first = await group.next() ?? nil
                group.cancelAll()
                return first
            }
            if let data, let image = downsample(data) { return image }
        }
        return nil
    }

    /// Decodes straight to screen size: a film's worth of full previews would not fit in memory.
    nonisolated private static func downsample(_ data: Data) -> UIImage? {
        guard let source = CGImageSourceCreateWithData(data as CFData, [kCGImageSourceShouldCache: false] as CFDictionary),
            let image = CGImageSourceCreateThumbnailAtIndex(
                source, 0,
                [
                    kCGImageSourceCreateThumbnailFromImageAlways: true,
                    kCGImageSourceCreateThumbnailWithTransform: true,
                    kCGImageSourceShouldCacheImmediately: true,
                    kCGImageSourceThumbnailMaxPixelSize: previewPixels
                ] as CFDictionary)
        else { return nil }
        return UIImage(cgImage: image)
    }
}
