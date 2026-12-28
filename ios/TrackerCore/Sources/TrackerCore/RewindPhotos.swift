import Foundation

// The Rewind film's Immich photos, like the web's photoMemoryCuration.js (which photos a scene shows) and
// useRewindPhotos.js (one search per filmed trip).

/// Which photos belong to a trip, a journey or a place in the film.
public enum RewindPhotoCuration {
    static let tripRadius = 30_000.0
    static let afterArrival: TimeInterval = 48 * 3600
    static let placeRadius = 500.0
    static let maxTripPhotos = 4

    /// Higher is better: favorites and rated photos first. Nil: not worth showing (too small, or a sliver).
    public static func quality(_ photo: ImmichPhoto) -> Double? {
        var score = (photo.isFavorite == true ? 100.0 : 0) + Double(max(0, photo.rating ?? 0)) * 20
        if let width = photo.width, let height = photo.height, width > 0, height > 0 {
            let ratio = Double(width) / Double(height)
            if min(width, height) < 480 || ratio < 0.45 || ratio > 2.25 { return nil }
            score += 5
        }
        return score
    }

    private static func isLandscape(_ photo: ImmichPhoto) -> Bool {
        guard let width = photo.width, let height = photo.height, width > 0, height > 0 else { return true }
        return width >= height
    }

    private struct Candidate {
        var photo: ImmichPhoto
        var score: Double
        var ms: Double { photo.takenAt.timeIntervalSince1970 * 1_000 }
    }

    /// The photos worth showing that no other scene took.
    private static func candidates(_ photos: [ImmichPhoto], excluding used: Set<String>) -> [Candidate] {
        photos.compactMap { photo in
            guard !photo.id.isEmpty, !used.contains(photo.id), let score = quality(photo) else { return nil }
            return Candidate(photo: photo, score: score)
        }
    }

    /// Where most journeys left from. A single trip that ends there doesn't collect the photos taken at home after it.
    public static func homeName(_ trips: [DigestReplay.Trip]) -> String? {
        var counts: [String: Int] = [:]
        var order: [String] = []
        for trip in trips where trip.kind?.uppercased() == "JOURNEY" {
            guard let origin = trip.originName, !origin.isEmpty else { continue }
            if counts[origin] == nil { order.append(origin) }
            counts[origin, default: 0] += 1
        }
        // The most journeys; on a tie, the one seen first.
        return order.reduce(nil) { best, origin in best.map { counts[origin]! > counts[$0]! ? origin : $0 } ?? origin }
    }

    /// Up to four photos of a trip, in the order they were taken, never one from elsewhere in the period. A photo belongs
    /// when it was taken during the trip, or geotagged within 30 km of where it ended in the 48 h after (most photos are
    /// taken there: nobody photographs while driving). Not after a trip home (`homeName`).
    public static func tripPhotos(
        _ trip: DigestReplay.Trip, from photos: [ImmichPhoto], excluding used: Set<String> = [],
        homeName: String? = nil
    ) -> [ImmichPhoto] {
        let start = trip.startTime
        let end = max(start, trip.endTime ?? start.addingTimeInterval(max(0, trip.tripDuration ?? 0)))
        let destination = trip.path.last.map { (latitude: $0.latitude, longitude: $0.longitude) }
        let returningHome = homeName != nil && trip.destinationName == homeName
        let chosen = candidates(photos, excluding: used).filter { candidate in
            let taken = candidate.photo.takenAt
            guard taken >= start else { return false }
            if taken <= end { return true }
            guard !returningHome, taken <= end.addingTimeInterval(afterArrival), let destination,
                let latitude = candidate.photo.latitude, let longitude = candidate.photo.longitude
            else { return false }
            return distance(latitude, longitude, destination.latitude, destination.longitude) <= tripRadius
        }
        return spread(chosen)
    }

    /// How many photos a journey shows: four, and one more per night away, up to eight.
    public static func journeyLimit(_ trip: DigestReplay.Trip) -> Int {
        min(8, max(4, 4 + (trip.destination?.nights ?? trip.nightsAway ?? 0)))
    }

    /// A journey's photos, taken while away: first the destination's (during the stay, or geotagged within 30 km of
    /// it), then the travel's, spread over the time and in the order they were taken.
    public static func journeyPhotos(_ trip: DigestReplay.Trip, from photos: [ImmichPhoto], excluding used: Set<String> = [])
        -> [ImmichPhoto]
    {
        guard let end = trip.endTime, end >= trip.startTime else { return [] }
        var seen = Set<String>()
        let inWindow = candidates(photos, excluding: used).filter { candidate in
            guard seen.insert(candidate.photo.id).inserted else { return false }
            return candidate.photo.takenAt >= trip.startTime && candidate.photo.takenAt <= end
        }
        let atDestination: [Candidate]
        if let destination = trip.destination {
            atDestination = inWindow.filter { candidate in
                if let arrival = destination.arrivalTime, let departure = destination.departureTime,
                    candidate.photo.takenAt >= arrival, candidate.photo.takenAt <= departure
                {
                    return true
                }
                guard let latitude = candidate.photo.latitude, let longitude = candidate.photo.longitude else { return false }
                return distance(latitude, longitude, destination.latitude, destination.longitude) <= tripRadius
            }
        } else {
            atDestination = []
        }
        let limit = journeyLimit(trip)
        let selected = spread(atDestination, limit: limit)
        let selectedIds = Set(selected.map(\.id))
        let rest = spread(inWindow.filter { !selectedIds.contains($0.photo.id) }, limit: limit - selected.count)
        return inTakenOrder(selected + rest)
    }

    /// Up to four photos geotagged within 500 m of a place, spread over the period.
    public static func placePhotos(_ place: UserStatistics.TopPlace, from photos: [ImmichPhoto], excluding used: Set<String> = [])
        -> [ImmichPhoto]
    {
        guard let latitude = place.latitude, let longitude = place.longitude, latitude.isFinite, longitude.isFinite else { return [] }
        return spread(
            candidates(photos, excluding: used).filter { candidate in
                guard let photoLatitude = candidate.photo.latitude, let photoLongitude = candidate.photo.longitude else { return false }
                return distance(photoLatitude, photoLongitude, latitude, longitude) <= placeRadius
            })
    }

    /// The best photo of each part of the photographed time (`limit` parts), then the next best at least half a part
    /// from every one chosen, so a scene shows the whole visit rather than one burst of shots. In the order taken.
    private static func spread(_ unsorted: [Candidate], limit: Int = maxTripPhotos) -> [ImmichPhoto] {
        guard !unsorted.isEmpty, limit > 0 else { return [] }
        let ranked = unsorted.sorted { a, b in
            if a.score != b.score { return a.score > b.score }
            let (aWide, bWide) = (isLandscape(a.photo), isLandscape(b.photo))
            if aWide != bWide { return aWide }
            if a.ms != b.ms { return a.ms < b.ms }
            return a.photo.id < b.photo.id
        }
        let first = ranked.map(\.ms).min()!
        let span = max(1, ranked.map(\.ms).max()! - first)
        func part(_ candidate: Candidate) -> Int { min(limit - 1, Int(((candidate.ms - first) / span * Double(limit)).rounded(.down))) }
        var chosen: [Candidate] = []
        for index in 0..<limit {
            if let best = ranked.first(where: { part($0) == index }) { chosen.append(best) }
        }
        for candidate in ranked where chosen.count < limit {
            if chosen.allSatisfy({ abs($0.ms - candidate.ms) >= span / Double(2 * limit) }) { chosen.append(candidate) }
        }
        return inTakenOrder(chosen.map(\.photo))
    }

    /// Oldest first; photos taken at the same moment keep their order.
    private static func inTakenOrder(_ photos: [ImmichPhoto]) -> [ImmichPhoto] {
        photos.enumerated().sorted { a, b in
            a.element.takenAt != b.element.takenAt ? a.element.takenAt < b.element.takenAt : a.offset < b.offset
        }.map(\.element)
    }

    /// Metres between two points (haversine).
    static func distance(_ latitude1: Double, _ longitude1: Double, _ latitude2: Double, _ longitude2: Double) -> Double {
        let dLat = (latitude2 - latitude1) * .pi / 180
        let dLon = (longitude2 - longitude1) * .pi / 180
        let h =
            sin(dLat / 2) * sin(dLat / 2)
            + cos(latitude1 * .pi / 180) * cos(latitude2 * .pi / 180) * sin(dLon / 2) * sin(dLon / 2)
        return 2 * 6_371_000 * asin(min(1, sqrt(h)))
    }
}

extension RewindFilm {
    /// When a trip's photos are searched for: during it and, for a single trip, the 48 h after (the visit at its end).
    public static func photoSearchWindow(_ trip: DigestReplay.Trip) -> (from: Date, to: Date) {
        let end = max(trip.startTime, trip.endTime ?? trip.startTime.addingTimeInterval(max(0, trip.tripDuration ?? 0)))
        return (trip.startTime, trip.kind?.uppercased() == "JOURNEY" ? end : end.addingTimeInterval(RewindPhotoCuration.afterArrival))
    }
}

extension GeoPulseClient {
    /// The photos of each trip the film shows, searched in its own window (three searches at a time, each tried twice),
    /// by index into the replay's trips. `progress` is told how many searches are done, of how many.
    public func rewindTripPhotos(
        _ replay: DigestReplay,
        progress: @escaping @Sendable (_ done: Int, _ total: Int) -> Void = { _, _ in }
    ) async throws -> [Int: [ImmichPhoto]] {
        let trips = RewindFilm.filmedTrips(replay)
        let windows = trips.map { RewindFilm.photoSearchWindow(replay.trips[$0]) }
        var found: [Int: [ImmichPhoto]] = [:]
        progress(0, trips.count)
        try await withThrowingTaskGroup(of: (Int, [ImmichPhoto]).self) { group in
            var next = 0
            func start() {
                guard next < trips.count else { return }
                let (trip, window) = (trips[next], windows[next])
                next += 1
                group.addTask { (trip, try await self.rewindPhotos(from: window.from, to: window.to)) }
            }
            for _ in 0..<min(3, trips.count) { start() }
            while let (trip, photos) = try await group.next() {
                found[trip] = photos
                progress(found.count, trips.count)
                start()
            }
        }
        return found
    }

    /// The photos taken in a range, tried once more if the search fails (not when signed out or cancelled).
    public func rewindPhotos(from: Date, to: Date) async throws -> [ImmichPhoto] {
        do {
            return try await photos(from: from, to: to)
        } catch APIError.signedOut {
            throw APIError.signedOut
        } catch is CancellationError {
            throw CancellationError()
        } catch {
            try Task.checkCancellation()
            return try await photos(from: from, to: to)
        }
    }
}
