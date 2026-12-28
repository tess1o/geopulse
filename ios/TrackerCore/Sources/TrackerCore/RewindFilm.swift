import Foundation

// The cinematic Rewind (`/api/v1/digests/monthly-replay|yearly-replay`), like the web's CinematicRewindDialog.vue and
// useCinematicRewind.js: a timed story of the period's trips, drawn and followed on the map. This is the clock and the
// story; the app turns it into camera moves.

/// The period's trips for the film.
public struct DigestReplay: Decodable, Equatable, Sendable {
    public struct Point: Decodable, Equatable, Sendable {
        public var latitude: Double
        public var longitude: Double
        public var timestamp: Date?
        /// A gap in recording before this point: the line doesn't join it to the one before.
        public var breakBefore: Bool?
    }

    public struct Destination: Decodable, Equatable, Sendable {
        public var name: String?
        public var city: String?
        public var latitude: Double
        public var longitude: Double
        public var nights: Int?
        /// When the stay there began and ended.
        public var arrivalTime: Date?
        public var departureTime: Date?
    }

    public struct Trip: Decodable, Equatable, Sendable {
        /// "TRIP" (one movement) or "JOURNEY" (away and back, with a stay).
        public var kind: String?
        public var id: Int64?
        public var startTime: Date
        public var endTime: Date?
        /// Seconds.
        public var tripDuration: Double?
        public var distanceMeters: Double?
        public var movementType: String?
        public var path: [Point]
        public var name: String?
        public var legCount: Int?
        public var originName: String?
        public var destinationName: String?
        public var nightsAway: Int?
        public var destination: Destination?
        /// Journeys: where on the path it arrives at the destination and leaves it.
        public var arrivalPathIndex: Int?
        public var departurePathIndex: Int?

        public init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            kind = try c.decodeIfPresent(String.self, forKey: .kind)
            id = try c.decodeIfPresent(Int64.self, forKey: .id)
            startTime = try c.decode(Date.self, forKey: .startTime)
            endTime = try c.decodeIfPresent(Date.self, forKey: .endTime)
            tripDuration = try c.decodeIfPresent(Double.self, forKey: .tripDuration)
            distanceMeters = try c.decodeIfPresent(Double.self, forKey: .distanceMeters)
            movementType = try c.decodeIfPresent(String.self, forKey: .movementType)
            path = try c.decodeIfPresent([Point].self, forKey: .path) ?? []
            name = try c.decodeIfPresent(String.self, forKey: .name)
            legCount = try c.decodeIfPresent(Int.self, forKey: .legCount)
            originName = try c.decodeIfPresent(String.self, forKey: .originName)
            destinationName = try c.decodeIfPresent(String.self, forKey: .destinationName)
            nightsAway = try c.decodeIfPresent(Int.self, forKey: .nightsAway)
            destination = try c.decodeIfPresent(Destination.self, forKey: .destination)
            arrivalPathIndex = try c.decodeIfPresent(Int.self, forKey: .arrivalPathIndex)
            departurePathIndex = try c.decodeIfPresent(Int.self, forKey: .departurePathIndex)
        }

        private enum CodingKeys: String, CodingKey {
            case kind, id, startTime, endTime, tripDuration, distanceMeters, movementType, path, name, legCount, originName
            case destinationName, nightsAway, destination, arrivalPathIndex, departurePathIndex
        }

        /// A journey with a destination: there, a stay, and back. Other trips draw their route as one.
        public var isJourney: Bool { kind?.uppercased() == "JOURNEY" && destination != nil }
    }

    public var year: Int?
    public var month: Int?
    public var trips: [Trip]

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        year = try c.decodeIfPresent(Int.self, forKey: .year)
        month = try c.decodeIfPresent(Int.self, forKey: .month)
        trips = try c.decodeIfPresent([Trip].self, forKey: .trips) ?? []
    }

    private enum CodingKeys: String, CodingKey { case year, month, trips }
}

/// The film: its scenes in order, each with its start and length (milliseconds), like `buildCinematicStory`.
public struct RewindFilm: Equatable, Sendable {
    public enum Kind: Equatable, Sendable { case intro, overview, trip, journey, place, closing }

    /// Where in a trip scene each phase ends (fractions of the scene), like `buildTripPhases`/`buildJourneyPhases`.
    public struct Phases: Equatable, Sendable {
        public var flightEnd: Double
        /// Trips: the route has been followed to its end. Journeys: back from the destination.
        public var followEnd: Double
        public var revealEnd: Double
        /// Journeys: arrived, and the stay is over.
        public var outboundEnd: Double?
        public var stayEnd: Double?
    }

    public struct Scene: Equatable, Sendable {
        public var kind: Kind
        public var startMs: Double
        public var durationMs: Double
        /// Index into the replay's trips (trip and journey scenes).
        public var trip: Int?
        /// Index into the top places (place scenes).
        public var place: Int?
        public var phases: Phases?
        /// The Immich photos shown in this scene, in the order they were taken.
        public var photos: [ImmichPhoto] = []

        public var endMs: Double { startMs + durationMs }
    }

    public static let introMs = 3_000.0, overviewMs = 3_000.0, placeMs = 4_000.0, closingMs = 4_000.0
    public static let maxTrips = 12
    static let flightMs = 1_500.0, revealMs = 800.0, followMs = 3_500.0, holdMs = 1_200.0
    static let outboundMs = 3_000.0, stayMs = 4_000.0, returnMs = 1_800.0
    /// Every photo stays on screen at least this long: a scene with more photos lasts longer instead of rushing them.
    public static let photoDwellMs = 1_600.0
    /// A place with photos stays on screen this much longer.
    static let placePhotosExtraMs = 2_000.0
    /// A place's photos play from the camera's arrival until just before the scene ends.
    static let placePhotoWindow = (start: 0.4, end: 0.95)
    /// A journey's photos start once the camera has settled over the destination (this far into the stay).
    static let journeyStayPhotoStart = 0.15

    public var scenes: [Scene]
    public var totalMs: Double { scenes.last?.endMs ?? 0 }

    /// The trips in date order (at most 12) or, without trips, up to five places with a valid position; then the
    /// closing scene, like `buildCinematicStory`. `tripPhotos`: the photos found for each trip's own window (by index into
    /// the replay's trips); `periodPhotos`: those of the whole period, for a film of places. A photo is shown once.
    public init(
        replay: DigestReplay, places: [UserStatistics.TopPlace] = [], tripPhotos: [Int: [ImmichPhoto]] = [:],
        periodPhotos: [ImmichPhoto] = []
    ) {
        var scenes: [Scene] = []
        var start = 0.0
        func add(
            _ kind: Kind, _ duration: Double, trip: Int? = nil, place: Int? = nil, phases: Phases? = nil,
            photos: [ImmichPhoto] = []
        ) {
            scenes.append(
                Scene(
                    kind: kind, startMs: start, durationMs: duration, trip: trip, place: place, phases: phases,
                    photos: photos))
            start += duration
        }
        var used = Set<String>()
        add(.intro, Self.introMs)
        add(.overview, Self.overviewMs)
        let trips = Self.filmedTrips(replay)
        let home = RewindPhotoCuration.homeName(replay.trips)
        for index in trips {
            let trip = replay.trips[index]
            let candidates = tripPhotos[index] ?? []
            let photos =
                trip.kind?.uppercased() == "JOURNEY"
                ? RewindPhotoCuration.journeyPhotos(trip, from: candidates, excluding: used)
                : RewindPhotoCuration.tripPhotos(trip, from: candidates, excluding: used, homeName: home)
            used.formUnion(photos.map(\.id))
            let shown = Double(photos.count) * Self.photoDwellMs
            if trip.isJourney {
                let outbound = trip.arrivalPathIndex == nil ? 0 : Self.outboundMs
                let back = trip.departurePathIndex == nil ? 0 : Self.returnMs
                let stay = max(Self.stayMs, (shown / (1 - Self.journeyStayPhotoStart)).rounded(.up))
                let total = Self.flightMs + outbound + stay + back + Self.revealMs + Self.holdMs
                add(
                    .journey, total, trip: index,
                    phases: Phases(
                        flightEnd: Self.flightMs / total,
                        followEnd: (Self.flightMs + outbound + stay + back) / total,
                        revealEnd: (total - Self.holdMs) / total,
                        outboundEnd: (Self.flightMs + outbound) / total,
                        stayEnd: (Self.flightMs + outbound + stay) / total), photos: photos)
            } else {
                let follow = max(Self.followMs, shown)
                let total = Self.flightMs + follow + Self.revealMs + Self.holdMs
                add(
                    .trip, total, trip: index,
                    phases: Phases(
                        flightEnd: Self.flightMs / total, followEnd: (Self.flightMs + follow) / total,
                        revealEnd: (Self.flightMs + follow + Self.revealMs) / total), photos: photos)
            }
        }
        if trips.isEmpty {
            for index in places.indices.filter({ Self.hasPosition(places[$0]) }).prefix(5) {
                let photos = RewindPhotoCuration.placePhotos(places[index], from: periodPhotos, excluding: used)
                used.formUnion(photos.map(\.id))
                let window = Self.placePhotoWindow.end - Self.placePhotoWindow.start
                let duration = max(
                    Self.placeMs + (photos.isEmpty ? 0 : Self.placePhotosExtraMs),
                    (Double(photos.count) * Self.photoDwellMs / window).rounded(.up))
                add(.place, duration, place: index, photos: photos)
            }
        }
        add(.closing, Self.closingMs)
        self.scenes = scenes
    }

    /// The trips the film shows, in its order: those with a path, by start time, at most 12 (indexes into the replay's trips).
    public static func filmedTrips(_ replay: DigestReplay) -> [Int] {
        Array(
            replay.trips.indices.filter { !replay.trips[$0].path.isEmpty }
                .sorted { replay.trips[$0].startTime < replay.trips[$1].startTime }.prefix(maxTrips))
    }

    /// A place the camera can fly to.
    public static func hasPosition(_ place: UserStatistics.TopPlace) -> Bool {
        guard let latitude = place.latitude, let longitude = place.longitude else { return false }
        return latitude.isFinite && (-90...90).contains(latitude) && longitude.isFinite && (-180...180).contains(longitude)
    }

    /// The photos on screen at `progress` through a scene, like the web's `photoReel`: they play one after another while
    /// they have the screen (a trip's while the camera follows the route, a journey's during the stay, a place's once the
    /// camera has arrived). Only `loaded` photos play. `photos`: those loaded; `index`: the one shown large, the ones
    /// before it already collected in the strip.
    public struct Reel: Equatable, Sendable {
        public var photos: [ImmichPhoto]
        public var index: Int
    }

    public static func reel(_ scene: Scene, at progress: Double, loaded: Set<String>) -> Reel? {
        let window: (start: Double, end: Double)
        switch scene.kind {
        case .trip:
            guard let phases = scene.phases else { return nil }
            window = (phases.flightEnd, phases.followEnd)
        case .journey:
            guard let phases = scene.phases, let outboundEnd = phases.outboundEnd, let stayEnd = phases.stayEnd else { return nil }
            window = (outboundEnd + (stayEnd - outboundEnd) * journeyStayPhotoStart, stayEnd)
            // The photos leave with the stay.
            if progress >= window.end { return nil }
        case .place:
            window = placePhotoWindow
        case .intro, .overview, .closing:
            return nil
        }
        guard progress >= window.start else { return nil }
        let photos = scene.photos.filter { loaded.contains($0.id) }
        guard !photos.isEmpty else { return nil }
        let travel = (progress - window.start) / max(0.0001, window.end - window.start)
        return Reel(photos: photos, index: min(photos.count - 1, Int((travel * Double(photos.count)).rounded(.down))))
    }

    /// The scene at `ms` and how far through it (0…1).
    public func scene(at ms: Double) -> (index: Int, progress: Double) {
        guard !scenes.isEmpty else { return (0, 0) }
        let index = scenes.firstIndex { ms < $0.endMs } ?? scenes.count - 1
        let scene = scenes[index]
        return (index, scene.durationMs > 0 ? min(1, max(0, (ms - scene.startMs) / scene.durationMs)) : 0)
    }

    /// Where "previous" goes: the start of this scene if it has played a moment, else the scene before.
    public func previousStart(from ms: Double) -> Double {
        let (index, _) = scene(at: ms)
        let current = scenes[index]
        return ms - current.startMs > 800 ? current.startMs : scenes[max(0, index - 1)].startMs
    }

    public func nextStart(from ms: Double) -> Double {
        let (index, _) = scene(at: ms)
        return scenes[min(scenes.count - 1, index + 1)].startMs
    }

    /// How much of a route is drawn (0…1) at `progress` through its scene: it draws while the camera follows, with a
    /// gentle start and finish. A journey draws there during the outbound phase and back during the return.
    public static func routeProgress(_ scene: Scene, at progress: Double) -> (outbound: Double, back: Double) {
        guard let phases = scene.phases else { return (1, 1) }
        func eased(_ start: Double, _ end: Double) -> Double {
            if end <= start { return progress >= end ? 1 : 0 }
            let linear = min(1, max(0, (progress - start) / (end - start)))
            return (1 - cos(Double.pi * linear)) / 2
        }
        if scene.kind == .journey, let outboundEnd = phases.outboundEnd, let stayEnd = phases.stayEnd {
            return (eased(phases.flightEnd, outboundEnd), eased(stayEnd, phases.followEnd))
        }
        let drawn = eased(phases.flightEnd, phases.followEnd)
        return (drawn, drawn)
    }

    /// The part of a path drawn at `fraction` (0…1 of its length, by distance), as segments split at recording gaps,
    /// and the point the marker is at.
    public static func drawn(_ path: [DigestReplay.Point], fraction: Double, from first: Int = 0, to last: Int? = nil)
        -> (segments: [[(latitude: Double, longitude: Double)]], cursor: (latitude: Double, longitude: Double)?)
    {
        let last = min(path.count - 1, last ?? path.count - 1)
        guard first <= last, path.indices.contains(first) else { return ([], nil) }
        let points = Array(path[first...last])
        guard points.count > 1 else { return ([], points.first.map { ($0.latitude, $0.longitude) }) }
        var lengths = [0.0]
        for (a, b) in zip(points, points.dropFirst()) { lengths.append(lengths.last! + distance(a, b)) }
        let total = lengths.last!
        let target = total * min(1, max(0, fraction))
        var segments: [[(latitude: Double, longitude: Double)]] = [[(points[0].latitude, points[0].longitude)]]
        var cursor = (latitude: points[0].latitude, longitude: points[0].longitude)
        for index in 1..<points.count {
            let point = points[index]
            if lengths[index] <= target {
                if point.breakBefore == true { segments.append([]) }
                segments[segments.count - 1].append((point.latitude, point.longitude))
                cursor = (point.latitude, point.longitude)
            } else {
                let span = lengths[index] - lengths[index - 1]
                let t = span > 0 ? (target - lengths[index - 1]) / span : 0
                let previous = points[index - 1]
                cursor = (
                    previous.latitude + (point.latitude - previous.latitude) * t,
                    previous.longitude + (point.longitude - previous.longitude) * t
                )
                if point.breakBefore != true { segments[segments.count - 1].append(cursor) }
                break
            }
        }
        return (segments.filter { $0.count > 1 }, cursor)
    }

    /// Metres between two points (haversine).
    static func distance(_ a: DigestReplay.Point, _ b: DigestReplay.Point) -> Double {
        let radius = 6_371_000.0
        let dLat = (b.latitude - a.latitude) * .pi / 180
        let dLon = (b.longitude - a.longitude) * .pi / 180
        let h = sin(dLat / 2) * sin(dLat / 2) + cos(a.latitude * .pi / 180) * cos(b.latitude * .pi / 180) * sin(dLon / 2) * sin(dLon / 2)
        return 2 * radius * asin(min(1, sqrt(h)))
    }
}

extension GeoPulseClient {
    public func digestReplay(_ period: DigestPeriod) async throws -> DigestReplay {
        try await authorizedJSON("api/v1/digests/\(period.path)-replay", query: period.query)
    }

    /// The Rewind as a PDF (`includePhotos`: with Immich photos).
    public func digestPDF(_ period: DigestPeriod, includePhotos: Bool) async throws -> Data {
        var query = period.query
        query.append(URLQueryItem(name: "viewMode", value: period.path))
        query.append(URLQueryItem(name: "includePhotos", value: includePhotos ? "true" : "false"))
        return try await authorized("api/v1/digests/pdf", method: "GET", query: query, body: nil, accept: "application/pdf").body
    }
}
