import CoreLocation
import MapLibre
import SwiftUI
import TrackerCore

// The cinematic Rewind, like the web's CinematicRewindDialog.vue: the period's trips played as a film. The story and
// its timing come from `RewindFilm` (TrackerCore); here a display link moves the clock, the camera (a pure function of
// the scene and its progress, so pausing freezes it and seeking lands on the exact frame) and the route being drawn.

/// One camera position: where it looks, from how high (metres), tilted and turned.
private struct CameraView {
    var center: CLLocationCoordinate2D
    var altitude: Double
    var pitch: Double
    var heading: Double

    func camera() -> MLNMapCamera {
        MLNMapCamera(lookingAtCenter: center, altitude: altitude, pitch: pitch, heading: heading)
    }

    static func interpolate(_ a: CameraView, _ b: CameraView, _ t: Double) -> CameraView {
        let t = min(1, max(0, t))
        var dLon = b.center.longitude - a.center.longitude
        if dLon > 180 { dLon -= 360 } else if dLon < -180 { dLon += 360 }
        let dHeading = ((b.heading - a.heading).truncatingRemainder(dividingBy: 360) + 540).truncatingRemainder(dividingBy: 360) - 180
        return CameraView(
            center: CLLocationCoordinate2D(
                latitude: a.center.latitude + (b.center.latitude - a.center.latitude) * t,
                longitude: a.center.longitude + dLon * t),
            altitude: exp(log(a.altitude) + (log(b.altitude) - log(a.altitude)) * t),
            pitch: a.pitch + (b.pitch - a.pitch) * t,
            heading: a.heading + dHeading * t)
    }

    /// A flight from `a` to `b` that rises to `peak` on the way, like the web's `flightView`.
    static func flight(_ a: CameraView, _ b: CameraView, peak: Double, _ p: Double) -> CameraView {
        let e = easeInOut(p)
        var view = interpolate(a, b, e)
        let lift = max(0, log(peak) - max(log(a.altitude), log(b.altitude)))
        view.altitude = exp(log(view.altitude) + lift * sin(Double.pi * e))
        view.pitch = view.pitch * (1 - 0.6 * sin(Double.pi * e))
        return view
    }

    static func easeInOut(_ t: Double) -> Double { t < 0.5 ? 4 * t * t * t : 1 - pow(-2 * t + 2, 3) / 2 }
    static func easeOut(_ t: Double) -> Double { 1 - pow(1 - t, 3) }
}

/// The camera's key views for one scene, planned once the map's size is known.
private struct Shot {
    var from: CameraView
    var to: CameraView
    var followStart: CameraView?
    var followAltitude = 0.0
    var bearing = 0.0
    var reveal: CameraView?
    var peak = 0.0
    var arrival: CameraView?
    var stay: CameraView?
    var stayEnd: CameraView?
}

@MainActor
final class RewindReplayPlayer: NSObject, ObservableObject {
    @Published private(set) var sceneIndex = 0
    @Published private(set) var playing = false
    /// The clock, published a few times a second for the controls (the map moves every frame on its own).
    @Published private(set) var shownMs = 0.0
    @Published private(set) var playedTrips: [Int] = []
    /// The photos on screen, if any.
    @Published private(set) var reel: RewindFilm.Reel?
    /// Playing, but the clock waits for this scene's photos.
    @Published private(set) var waitingForPhotos = false

    /// Rebuilt once the photos are known (they make scenes longer), before it plays.
    private(set) var film: RewindFilm
    let replay: DigestReplay
    let places: [UserStatistics.TopPlace]
    let photos = RewindFilmPhotos()
    var proxy: MapProxy?
    var routeColor = "#ef4444"
    private var elapsedMs = 0.0
    private var link: CADisplayLink?
    private var lastTimestamp: CFTimeInterval?
    private var shots: [Shot] = []
    private var lastPublish = 0.0

    init(replay: DigestReplay, places: [UserStatistics.TopPlace]) {
        self.replay = replay
        self.places = places.filter { $0.latitude != nil && $0.longitude != nil }
        film = RewindFilm(replay: replay, places: self.places)
    }

    /// Finds the film's photos; the film is remade with them.
    func loadPhotos(client: GeoPulseClient, period: (start: Date, end: Date)) {
        photos.start(client: client, replay: replay, period: period) { [weak self] tripPhotos, periodPhotos in
            guard let self else { return nil }
            self.remake(tripPhotos: tripPhotos, periodPhotos: periodPhotos)
            return self.film
        }
    }

    /// The viewer goes on without photos (Immich failed or is slow).
    func playWithoutPhotos() {
        photos.skip()
        remake(tripPhotos: [:], periodPhotos: [])
    }

    private func remake(tripPhotos: [Int: [ImmichPhoto]], periodPhotos: [ImmichPhoto]) {
        film = RewindFilm(replay: replay, places: places, tripPhotos: tripPhotos, periodPhotos: periodPhotos)
        shots = []
        elapsedMs = 0
        render(force: true)
    }

    var totalMs: Double { film.totalMs }
    var scene: RewindFilm.Scene { film.scenes[sceneIndex] }
    var hasStory: Bool { film.scenes.contains { $0.trip != nil || $0.place != nil } }

    // MARK: Clock

    func play() {
        guard !playing, totalMs > 0, photos.canPlay else { return }
        if elapsedMs >= totalMs { elapsedMs = 0 }
        playing = true
        lastTimestamp = nil
        if link == nil {
            let link = CADisplayLink(target: self, selector: #selector(tick(_:)))
            link.add(to: .main, forMode: .common)
            self.link = link
        }
    }

    func pause() {
        playing = false
        render()
    }

    func toggle() { playing ? pause() : play() }

    func seek(_ ms: Double) {
        elapsedMs = min(totalMs, max(0, ms))
        lastTimestamp = nil
        render(force: true)
    }

    func next() { seek(film.nextStart(from: elapsedMs)) }
    func previous() { seek(film.previousStart(from: elapsedMs)) }
    func restart() {
        seek(0)
        play()
    }

    func stop() {
        link?.invalidate()
        link = nil
        playing = false
        photos.cancel()
    }

    @objc private func tick(_ link: CADisplayLink) {
        if playing {
            // A scene waits for its photos; a long gap between frames (the app was in the background) isn't played.
            let ready = photos.isReady(film.scenes[film.scene(at: elapsedMs).index])
            if let last = lastTimestamp, ready { elapsedMs = min(totalMs, elapsedMs + min(0.1, link.timestamp - last) * 1_000) }
            lastTimestamp = link.timestamp
            if waitingForPhotos == ready { waitingForPhotos = !ready }
            if elapsedMs >= totalMs { playing = false }
        } else {
            if waitingForPhotos { waitingForPhotos = false }
            lastTimestamp = nil
        }
        render()
    }

    // MARK: Frame

    private func render(force: Bool = false) {
        guard !film.scenes.isEmpty else { return }
        if shots.isEmpty { planShots() }
        let (index, progress) = film.scene(at: elapsedMs)
        if index != sceneIndex || force {
            sceneIndex = index
            // Trips already played stay drawn.
            playedTrips = film.scenes.prefix(index).compactMap(\.trip)
        }
        if abs(elapsedMs - lastPublish) > 100 || force || !playing {
            shownMs = elapsedMs
            lastPublish = elapsedMs
        }
        let scene = film.scenes[index]
        let reel = RewindFilm.reel(scene, at: progress, loaded: photos.loaded)
        if reel != self.reel { self.reel = reel }
        var cursor: CLLocationCoordinate2D?
        var lines: [MapContent.Line] = []
        if let tripIndex = scene.trip {
            let trip = replay.trips[tripIndex]
            let progressDrawn = RewindFilm.routeProgress(scene, at: progress)
            if trip.isJourney {
                let arrival = trip.arrivalPathIndex ?? 0
                let departure = trip.departurePathIndex ?? trip.path.count - 1
                let there = RewindFilm.drawn(trip.path, fraction: progressDrawn.outbound, from: 0, to: arrival)
                let back = RewindFilm.drawn(trip.path, fraction: progressDrawn.back, from: departure)
                lines = (there.segments + back.segments).map(line)
                let onTheWayBack = progressDrawn.back > 0
                cursor = (onTheWayBack ? back.cursor : there.cursor).map {
                    CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude)
                }
                if progressDrawn.outbound >= 1, progressDrawn.back <= 0, let destination = trip.destination {
                    cursor = CLLocationCoordinate2D(latitude: destination.latitude, longitude: destination.longitude)
                }
            } else {
                let drawn = RewindFilm.drawn(trip.path, fraction: progressDrawn.outbound)
                lines = drawn.segments.map(line)
                cursor = drawn.cursor.map { CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude) }
            }
        }
        proxy?.setLiveLines(lines)
        proxy?.setReplay(cursor)
        if index < shots.count, let map = proxy?.map {
            map.setCamera(camera(shots[index], scene: scene, progress: progress, cursor: cursor).camera(), animated: false)
        }
    }

    private func line(_ points: [(latitude: Double, longitude: Double)]) -> MapContent.Line {
        MapContent.Line(
            coordinates: points.map { CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude) }, color: routeColor)
    }

    /// The camera at `progress` through a scene, like the web's `resolveCinematicCamera`.
    private func camera(_ shot: Shot, scene: RewindFilm.Scene, progress p: Double, cursor: CLLocationCoordinate2D?) -> CameraView {
        switch scene.kind {
        case .intro: return CameraView.interpolate(shot.from, shot.to, CameraView.easeOut(p))
        case .overview, .closing: return CameraView.flight(shot.from, shot.to, peak: max(shot.from.altitude, shot.to.altitude), p)
        case .place:
            guard let arrival = shot.arrival else { return shot.to }
            if p < 0.4 { return CameraView.flight(shot.from, arrival, peak: shot.peak, p / 0.4) }
            return CameraView.interpolate(arrival, shot.to, (p - 0.4) / 0.6)
        case .trip, .journey:
            guard let phases = scene.phases, let followStart = shot.followStart, let reveal = shot.reveal else { return shot.to }
            if p < phases.flightEnd { return CameraView.flight(shot.from, followStart, peak: shot.peak, p / phases.flightEnd) }
            let route = RewindFilm.routeProgress(scene, at: p)
            let follow = CameraView(
                center: cursor ?? followStart.center, altitude: shot.followAltitude, pitch: 52,
                heading: shot.bearing + 6 * (scene.kind == .journey ? route.outbound + route.back : route.outbound))
            if scene.kind == .journey, let outboundEnd = phases.outboundEnd, let stayEnd = phases.stayEnd,
                let arrival = shot.arrival, let stay = shot.stay, let stayLast = shot.stayEnd
            {
                if p < outboundEnd { return follow }
                if p < stayEnd {
                    let t = (p - outboundEnd) / max(0.0001, stayEnd - outboundEnd)
                    return t < 0.2
                        ? CameraView.interpolate(arrival, stay, CameraView.easeInOut(t / 0.2))
                        : CameraView.interpolate(stay, stayLast, (t - 0.2) / 0.8)
                }
                if p < phases.followEnd {
                    let t = (p - stayEnd) / max(0.0001, phases.followEnd - stayEnd)
                    return CameraView.interpolate(stayLast, follow, CameraView.easeInOut(min(1, t / 0.2)))
                }
            } else if p < phases.followEnd {
                return follow
            }
            if p < phases.revealEnd {
                return CameraView.interpolate(
                    follow, reveal, CameraView.easeInOut((p - phases.followEnd) / max(0.0001, phases.revealEnd - phases.followEnd)))
            }
            return CameraView.interpolate(reveal, shot.to, (p - phases.revealEnd) / max(0.0001, 1 - phases.revealEnd))
        }
    }

    // MARK: Plan

    /// The key views of every scene, from the routes and places themselves, like `buildCinematicCameraPlan`.
    private func planShots() {
        guard let map = proxy?.map, map.bounds.width > 0 else { return }
        let padding = min(160, max(40, min(map.bounds.width, map.bounds.height) * 0.16))
        func fit(_ coordinates: [CLLocationCoordinate2D], maxZoom: Double = 18) -> CameraView? {
            guard let first = coordinates.first else { return nil }
            var south = first.latitude
            var north = first.latitude
            var west = first.longitude
            var east = first.longitude
            for c in coordinates {
                south = min(south, c.latitude)
                north = max(north, c.latitude)
                west = min(west, c.longitude)
                east = max(east, c.longitude)
            }
            let bounds = MLNCoordinateBounds(
                sw: CLLocationCoordinate2D(latitude: south, longitude: west),
                ne: CLLocationCoordinate2D(latitude: north, longitude: east))
            let base = MLNMapCamera(lookingAtCenter: first, altitude: 10_000, pitch: 0, heading: 0)
            let fitted = map.camera(
                base, fitting: bounds, edgePadding: UIEdgeInsets(top: padding, left: padding, bottom: padding + 120, right: padding))
            let minimum = MLNAltitudeForZoomLevel(maxZoom, 0, fitted.centerCoordinate.latitude, map.bounds.size)
            return CameraView(center: fitted.centerCoordinate, altitude: max(fitted.altitude, minimum), pitch: 0, heading: 0)
        }
        func altitude(zoom: Double, at latitude: Double) -> Double { MLNAltitudeForZoomLevel(zoom, 0, latitude, map.bounds.size) }
        func coordinates(_ trip: DigestReplay.Trip) -> [CLLocationCoordinate2D] {
            trip.path.map { CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude) }
        }
        let tripCoordinates = film.scenes.compactMap(\.trip).flatMap { coordinates(replay.trips[$0]) }
        let placeCoordinates = film.scenes.compactMap(\.place).compactMap { index -> CLLocationCoordinate2D? in
            guard let latitude = places[index].latitude, let longitude = places[index].longitude else { return nil }
            return CLLocationCoordinate2D(latitude: latitude, longitude: longitude)
        }
        let everything = tripCoordinates + placeCoordinates
        guard var overview = fit(everything, maxZoom: 13) else { return }
        // Never further out than a whole region.
        overview.altitude = min(overview.altitude, altitude(zoom: 3.5, at: overview.center.latitude))
        overview.pitch = 18
        let introStart = CameraView(
            center: CLLocationCoordinate2D(latitude: overview.center.latitude, longitude: overview.center.longitude - 25),
            altitude: overview.altitude * 6, pitch: 0, heading: 0)
        let introEnd = CameraView(center: overview.center, altitude: overview.altitude * 2.5, pitch: 0, heading: 0)
        var closingEnd = overview
        closingEnd.altitude *= 2
        closingEnd.heading = 20

        var plan: [Shot] = []
        var previous = introStart
        for scene in film.scenes {
            var shot: Shot
            switch scene.kind {
            case .intro: shot = Shot(from: introStart, to: introEnd)
            case .overview: shot = Shot(from: previous, to: overview)
            case .closing: shot = Shot(from: previous, to: closingEnd)
            case .place:
                guard let index = scene.place, let latitude = places[index].latitude, let longitude = places[index].longitude else {
                    shot = Shot(from: previous, to: previous)
                    break
                }
                let center = CLLocationCoordinate2D(latitude: latitude, longitude: longitude)
                let arrival = CameraView(center: center, altitude: altitude(zoom: 13, at: latitude), pitch: 48, heading: previous.heading)
                var end = arrival
                end.heading += 30
                shot = Shot(from: previous, to: end, peak: fit([previous.center, center])?.altitude ?? arrival.altitude, arrival: arrival)
            case .trip, .journey:
                guard let index = scene.trip else {
                    shot = Shot(from: previous, to: previous)
                    break
                }
                let trip = replay.trips[index]
                let route = coordinates(trip)
                guard let start = route.first, let end = route.last, var reveal = fit(route, maxZoom: 15) else {
                    shot = Shot(from: previous, to: previous)
                    break
                }
                let destination = trip.destination.map { CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude) }
                let towards = destination ?? end
                let rawBearing = Self.bearing(from: start, to: towards)
                let bearing =
                    (start.latitude == towards.latitude && start.longitude == towards.longitude)
                    ? previous.heading : min(60, max(-60, ((rawBearing + 540).truncatingRemainder(dividingBy: 360)) - 180))
                // The chase camera is a little closer than the whole-route view.
                let followAltitude = reveal.altitude / 1.5
                let followStart = CameraView(center: start, altitude: followAltitude, pitch: 52, heading: bearing)
                reveal.pitch = 28
                reveal.heading = bearing + 6
                var last = reveal
                last.altitude /= 1.15
                last.heading += 3
                let peak = max(fit([previous.center, start])?.altitude ?? followAltitude, previous.altitude, followAltitude) * 1.3
                shot = Shot(
                    from: previous, to: last, followStart: followStart, followAltitude: followAltitude, bearing: bearing,
                    reveal: reveal, peak: peak)
                if scene.kind == .journey, let destination {
                    let arrivalIndex = trip.arrivalPathIndex ?? 0
                    let departureIndex = trip.departurePathIndex ?? route.count - 1
                    let local =
                        Array(route[min(arrivalIndex, route.count - 1)...min(max(arrivalIndex, departureIndex), route.count - 1)]) + [
                            destination
                        ]
                    var stay =
                        fit(local, maxZoom: 13)
                        ?? CameraView(center: destination, altitude: altitude(zoom: 11, at: destination.latitude), pitch: 0, heading: 0)
                    stay.center = destination
                    stay.altitude = min(
                        max(stay.altitude, altitude(zoom: 13, at: destination.latitude)), altitude(zoom: 9, at: destination.latitude))
                    stay.pitch = 40
                    stay.heading = bearing + 6
                    var stayEnd = stay
                    stayEnd.heading += 4
                    shot.arrival = CameraView(
                        center: route[min(arrivalIndex, route.count - 1)], altitude: followAltitude, pitch: 52, heading: bearing + 6)
                    shot.stay = stay
                    shot.stayEnd = stayEnd
                }
            }
            plan.append(shot)
            previous = shot.to
        }
        shots = plan
    }

    private static func bearing(from a: CLLocationCoordinate2D, to b: CLLocationCoordinate2D) -> Double {
        let lat1 = a.latitude * .pi / 180
        let lat2 = b.latitude * .pi / 180
        let dLon = (b.longitude - a.longitude) * .pi / 180
        let y = sin(dLon) * cos(lat2)
        let x = cos(lat1) * sin(lat2) - sin(lat1) * cos(lat2) * cos(dLon)
        return (atan2(y, x) * 180 / .pi + 360).truncatingRemainder(dividingBy: 360)
    }
}

/// The film, full screen: the map, a caption card per scene, and the controls.
struct RewindReplayView: View {
    let period: DigestPeriod
    let digest: TimeDigest
    @EnvironmentObject private var account: AccountModel
    @Environment(\.dismiss) private var dismiss
    @State private var player: RewindReplayPlayer?
    @State private var failure: String?
    @State private var proxy = MapProxy()

    var body: some View {
        ZStack {
            Color.black.ignoresSafeArea()
            if let player {
                if player.hasStory {
                    ReplayStage(player: player, period: period, digest: digest, proxy: proxy)
                } else {
                    ContentUnavailableView(
                        "Not enough to show", systemImage: "film",
                        description: Text("\(period.title) has no trips or places to play yet."))
                }
            } else if let failure {
                ContentUnavailableView {
                    Label("Couldn't prepare the Rewind", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(failure)
                } actions: {
                    Button("Try Again") { Task { await load() } }
                }
            } else {
                VStack(spacing: 12) {
                    ProgressView()
                    Text("Preparing your Rewind…").foregroundStyle(.secondary)
                }
            }
            VStack {
                HStack {
                    Spacer()
                    Button {
                        player?.stop()
                        dismiss()
                    } label: {
                        Image(systemName: "xmark").font(.headline).foregroundStyle(.white)
                            .frame(width: 40, height: 40).background(.ultraThinMaterial, in: Circle())
                    }
                    .accessibilityLabel("Close")
                }
                Spacer()
            }
            .padding()
        }
        .preferredColorScheme(.dark)
        .task { await load() }
        .onDisappear { player?.stop() }
    }

    private func load() async {
        failure = nil
        do {
            guard let client = account.client else { throw APIError.signedOut }
            let replay = try await client.digestReplay(period)
            let player = RewindReplayPlayer(replay: replay, places: digest.topPlaces ?? [])
            player.routeColor = MapAppearance(preferences: account.profile?.preferences).activePathColor
            player.proxy = proxy
            self.player = player
            // The map loads while the photos are found and fetched; neither waits for the other.
            player.loadPhotos(client: client, period: period.range(in: Formatting.calendar))
        } catch {
            account.handle(error)
            failure = error.localizedDescription
        }
    }
}

private struct ReplayStage: View {
    @ObservedObject var player: RewindReplayPlayer
    @ObservedObject var photos: RewindFilmPhotos
    let period: DigestPeriod
    let digest: TimeDigest
    let proxy: MapProxy
    @EnvironmentObject private var account: AccountModel
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    /// The film starts on its own once, when it can; with Reduce Motion nothing moves until the viewer presses Play.
    @State private var autoStarted = false
    @State private var viewing: PhotoViewerItem?
    @State private var resumeAfterViewer = false

    init(player: RewindReplayPlayer, period: DigestPeriod, digest: TimeDigest, proxy: MapProxy) {
        self.player = player
        photos = player.photos
        self.period = period
        self.digest = digest
        self.proxy = proxy
    }

    var body: some View {
        ZStack(alignment: .bottom) {
            GeoPulseMapView(
                style: MapStyle(profile: account.profile, server: AppConfig.serverURL),
                content: content, proxy: proxy
            )
            .ignoresSafeArea()
            .allowsHitTesting(false)
            LinearGradient(colors: [.black.opacity(0.55), .clear, .clear, .black.opacity(0.7)], startPoint: .top, endPoint: .bottom)
                .ignoresSafeArea()
                .allowsHitTesting(false)
            VStack(spacing: 14) {
                if let reel = player.reel { reelView(reel).padding(.top, 64) }
                Spacer(minLength: 0)
                caption
                    .id(player.sceneIndex)
                    .transition(.opacity.combined(with: .move(edge: .bottom)))
                    .animation(.easeInOut(duration: 0.35), value: player.sceneIndex)
                controls
            }
            .padding(.horizontal)
            .padding(.bottom, 8)
            if !photos.canPlay {
                photoGate.frame(maxHeight: .infinity)
            } else if reduceMotion, !player.playing, player.shownMs == 0 {
                Button {
                    player.play()
                } label: {
                    Label("Play", systemImage: "play.fill").font(.title3.weight(.semibold))
                        .padding(.horizontal, 26).padding(.vertical, 14)
                        .background(.ultraThinMaterial, in: Capsule())
                }
                .foregroundStyle(.white)
                .frame(maxHeight: .infinity)
            }
            if player.waitingForPhotos {
                Label("Loading photos…", systemImage: "photo.on.rectangle")
                    .font(.footnote.weight(.semibold)).foregroundStyle(.white)
                    .padding(.horizontal, 12).padding(.vertical, 6)
                    .background(.ultraThinMaterial, in: Capsule())
                    .frame(maxHeight: .infinity, alignment: .top)
                    .padding(.top, 14)
            }
        }
        .task(id: photos.canPlay) { await autoStart() }
        .fullScreenCover(
            item: $viewing,
            onDismiss: {
                if resumeAfterViewer { player.play() }
                resumeAfterViewer = false
            }
        ) { item in PhotoViewer(item: item, calendar: Formatting.calendar) }
    }

    /// Plays once the photos are ready and the map has its style (up to 4 seconds, so it never starts over a blank map).
    private func autoStart() async {
        guard photos.canPlay, !autoStarted, !reduceMotion else { return }
        #if DEBUG
        // Screenshots: `-debugReplayAt 9000` shows that moment, paused.
        if let ms = Double(UserDefaults.standard.string(forKey: "debugReplayAt") ?? "") {
            autoStarted = true
            try? await Task.sleep(for: .seconds(3))
            player.play()
            player.pause()
            player.seek(ms)
            return
        }
        #endif
        for _ in 0..<40 where !proxy.isStyleLoaded {
            try? await Task.sleep(for: .milliseconds(100))
            if Task.isCancelled { return }
        }
        autoStarted = true
        player.play()
    }

    // MARK: Photos

    /// While the photos are found and loaded the film waits behind this; the viewer can always go on without them.
    private var photoGate: some View {
        let alert = photos.phase == .failed || photos.phase == .stalled
        let message: String =
            switch photos.phase {
            case .failed: "Couldn't load your photos from Immich."
            case .stalled: "Your photos are taking a while to load."
            case let .loading(done, total) where total > 0: "Loading photos \(done) of \(total)…"
            case let .searching(done, total) where total > 1: "Finding your photos \(done) of \(total)…"
            default: "Finding your photos…"
            }
        return VStack(spacing: 14) {
            if alert {
                Image(systemName: "exclamationmark.circle").font(.title).foregroundStyle(.yellow)
            } else {
                ProgressView().controlSize(.large).tint(.white)
            }
            Text(message).font(.headline).foregroundStyle(.white).multilineTextAlignment(.center)
            HStack(spacing: 10) {
                if alert {
                    Button("Keep Waiting") { photos.keepWaiting() }.buttonStyle(.borderedProminent)
                }
                Button("Play Without Photos") { player.playWithoutPhotos() }.buttonStyle(.bordered)
            }
            .controlSize(.regular)
        }
        .padding(22)
        .frame(maxWidth: 340)
        .background(.ultraThinMaterial, in: RoundedRectangle(cornerRadius: 22))
        .environment(\.colorScheme, .dark)
        .padding()
    }

    /// The photo on screen, large, with when it was taken; the scene's photos so far in a strip below. A tap opens them.
    private func reelView(_ reel: RewindFilm.Reel) -> some View {
        let current = reel.photos[reel.index]
        return VStack(spacing: 8) {
            Button {
                open(reel, at: reel.index)
            } label: {
                if let image = photos.images[current.id] {
                    Image(uiImage: image).resizable().scaledToFit()
                        .clipShape(RoundedRectangle(cornerRadius: 14))
                        .overlay(RoundedRectangle(cornerRadius: 14).stroke(.white.opacity(0.85), lineWidth: 3))
                        .shadow(color: .black.opacity(0.45), radius: 14, y: 6)
                }
            }
            .buttonStyle(.plain)
            .frame(maxHeight: 300)
            .id(current.id)
            .transition(.opacity.combined(with: .scale(scale: 0.96)))
            .accessibilityLabel("Photo taken \(Formatting.dayAndTime(current.takenAt, in: Formatting.calendar))")
            .accessibilityHint("Opens the photo")
            Text(Formatting.dayAndTime(current.takenAt, in: Formatting.calendar))
                .font(.caption.weight(.semibold)).foregroundStyle(.white)
                .padding(.horizontal, 10).padding(.vertical, 4)
                .background(.black.opacity(0.45), in: Capsule())
            if reel.photos.count > 1 {
                HStack(spacing: 6) {
                    ForEach(Array(reel.photos.prefix(reel.index + 1).enumerated()), id: \.element.id) { index, photo in
                        Button {
                            open(reel, at: index)
                        } label: {
                            Color.clear.frame(width: 40, height: 40)
                                .overlay {
                                    if let image = photos.images[photo.id] { Image(uiImage: image).resizable().scaledToFill() }
                                }
                                .clipShape(RoundedRectangle(cornerRadius: 7))
                                .overlay(
                                    RoundedRectangle(cornerRadius: 7)
                                        .stroke(index == reel.index ? Color(hex: player.routeColor) : .white.opacity(0.6), lineWidth: 2))
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel("Photo \(index + 1) of \(reel.photos.count)")
                    }
                }
            }
        }
        .animation(.easeInOut(duration: 0.3), value: current.id)
    }

    private func open(_ reel: RewindFilm.Reel, at index: Int) {
        resumeAfterViewer = player.playing
        player.pause()
        viewing = PhotoViewerItem(photos: reel.photos, start: index)
    }

    /// The trips already played, drawn under the one being drawn; places as pins in a places-only film.
    private var content: MapContent {
        var content = MapContent()
        let appearance = MapAppearance(preferences: account.profile?.preferences)
        content.lineStyle = MapContent.LineStyle(pathWidth: 4, highlightWidth: 5, outline: true)
        content.path = player.playedTrips.flatMap { index in
            RewindFilm.drawn(player.replay.trips[index].path, fraction: 1).segments.map { segment in
                MapContent.Line(
                    coordinates: segment.map { CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude) },
                    color: appearance.defaultPathColor)
            }
        }
        content.clusterStays = false
        content.stays = MapContent.markers(
            player.film.scenes.compactMap(\.place).enumerated().compactMap { order, index in
                let place = player.places[index]
                guard let latitude = place.latitude, let longitude = place.longitude else { return nil }
                return MapContent.StayInput(
                    id: "place-\(index)", itemId: "place-\(index)", number: order + 1, placeKey: "\(index)",
                    coordinate: CLLocationCoordinate2D(latitude: latitude, longitude: longitude))
            }, selectedIds: [])
        content.focusId = UUID(uuidString: "00000000-0000-0000-0000-000000000001")!
        return content
    }

    // MARK: Captions

    @ViewBuilder private var caption: some View {
        let scene = player.scene
        let preferences = Formatting.preferences
        let metrics = digest.metrics
        let monthly: Bool = { if case .month = period { true } else { false } }()
        switch scene.kind {
        case .intro:
            card(
                kicker: monthly ? "Your month" : "Your year", title: period.title, hero: true,
                detail: "\(preferences.distance(metrics?.totalDistance ?? 0, rounded: true)) · \(trips(metrics?.tripCount ?? 0))")
        case .overview:
            let count = player.film.scenes.filter { $0.trip != nil }.count
            card(
                kicker: monthly ? "The month" : "The year",
                title: count > 0 ? (count == 1 ? "1 highlight" : "\(count) highlights") : "Places to remember", hero: false,
                detail: count > 0 ? "from \(trips(metrics?.tripCount ?? 0))" : nil)
        case .trip, .journey:
            if let index = scene.trip {
                let trip = player.replay.trips[index]
                card(kicker: chapter(trip), title: title(trip), hero: false, detail: details(trip))
            }
        case .place:
            if let index = scene.place {
                let place = player.places[index]
                card(
                    kicker: "A place to remember", title: place.name, hero: false,
                    detail: place.visits.map { $0 == 1 ? "1 visit" : "\($0) visits" })
            }
        case .closing:
            card(
                kicker: monthly ? "Your month in motion" : "Your year in motion",
                title: preferences.distance(metrics?.totalDistance ?? 0, rounded: true), hero: true,
                detail: [cities(metrics?.citiesVisited ?? 0), trips(metrics?.tripCount ?? 0), days(metrics?.activeDays ?? 0)].joined(
                    separator: " · "))
        }
    }

    private func trips(_ count: Int) -> String { count == 1 ? "1 trip" : "\(count) trips" }
    private func cities(_ count: Int) -> String { count == 1 ? "1 city" : "\(count) cities" }
    private func days(_ count: Int) -> String { count == 1 ? "1 active day" : "\(count) active days" }

    private func card(kicker: String, title: String, hero: Bool, detail: String?) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(kicker.uppercased()).font(.caption.weight(.bold)).foregroundStyle(Color(hex: player.routeColor))
            Text(title).font(hero ? .largeTitle.weight(.heavy) : .title2.weight(.bold)).foregroundStyle(.white)
                .lineLimit(2).minimumScaleFactor(0.7)
            if let detail, !detail.isEmpty { Text(detail).font(.subheadline).foregroundStyle(.white.opacity(0.85)) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(16)
        .background(.ultraThinMaterial, in: RoundedRectangle(cornerRadius: 18))
        .environment(\.colorScheme, .dark)
    }

    /// "Tue 3 Mar" (a month's film) or "March" (a year's).
    private func chapter(_ trip: DigestReplay.Trip) -> String {
        let calendar = Formatting.calendar
        if case .year = period {
            var english = Calendar(identifier: .gregorian)
            english.locale = Locale(identifier: "en_US_POSIX")
            return english.standaloneMonthSymbols[calendar.component(.month, from: trip.startTime) - 1]
        }
        return Formatting.preferences.day(trip.startTime, in: calendar.timeZone)
    }

    private func title(_ trip: DigestReplay.Trip) -> String {
        if trip.isJourney, let name = trip.destination?.name ?? trip.name { return name }
        switch (trip.originName, trip.destinationName) {
        case let (from?, to?): return "\(from) → \(to)"
        case let (nil, to?): return "To \(to)"
        default: return trip.name ?? "A trip"
        }
    }

    private func details(_ trip: DigestReplay.Trip) -> String {
        var parts: [String] = []
        if let distance = trip.distanceMeters, distance > 0 { parts.append(Formatting.preferences.distance(distance)) }
        if let duration = trip.tripDuration, duration > 0 { parts.append(Formatting.duration(duration)) }
        if let movement = trip.movementType { parts.append(Formatting.movementLabel(movement)) }
        if let nights = trip.destination?.nights ?? trip.nightsAway, nights > 0 {
            parts.append(nights == 1 ? "1 night" : "\(nights) nights")
        }
        return parts.joined(separator: " · ")
    }

    // MARK: Controls

    private var controls: some View {
        VStack(spacing: 6) {
            Slider(value: Binding(get: { player.shownMs }, set: { player.seek($0) }), in: 0...max(1, player.totalMs))
                .tint(Color(hex: player.routeColor))
            HStack(spacing: 18) {
                Text(clock(player.shownMs)).monospacedDigit().font(.footnote).fixedSize()
                Spacer()
                Button {
                    player.restart()
                } label: {
                    Image(systemName: "backward.end.alt.fill")
                }
                .accessibilityLabel("Restart")
                Button {
                    player.previous()
                } label: {
                    Image(systemName: "backward.fill")
                }
                .accessibilityLabel("Previous scene")
                Button {
                    player.toggle()
                } label: {
                    Image(systemName: player.playing ? "pause.fill" : "play.fill").font(.title2)
                }
                .accessibilityLabel(player.playing ? "Pause" : "Play")
                Button {
                    player.next()
                } label: {
                    Image(systemName: "forward.fill")
                }
                .accessibilityLabel("Next scene")
                Spacer()
                Text(clock(player.totalMs)).monospacedDigit().font(.footnote).fixedSize()
            }
            .font(.headline)
            .foregroundStyle(.white)
        }
        .padding(12)
        .background(.ultraThinMaterial, in: RoundedRectangle(cornerRadius: 18))
        .environment(\.colorScheme, .dark)
        .disabled(!photos.canPlay)
    }

    private func clock(_ ms: Double) -> String {
        let seconds = Int(ms / 1_000)
        return String(format: "%d:%02d", seconds / 60, seconds % 60)
    }
}
