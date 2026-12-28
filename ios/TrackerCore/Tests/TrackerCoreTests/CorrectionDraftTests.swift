import XCTest

@testable import TrackerCore

final class CorrectionDraftTests: XCTestCase {
    private func at(_ hour: Double) -> Date { Date(timeIntervalSince1970: 1_773_619_200 + hour * 3600) }

    private func stay(_ id: Int64, _ from: Double, _ to: Double, lat: Double = 51.5) -> TimelineEntry {
        var entry = TimelineEntry(
            id: "s\(id)", itemId: "stay-\(id)", serverId: id, start: at(from), end: at(to),
            visibleStart: at(from), visibleEnd: at(to),
            kind: .stay(name: "Place \(id)", place: nil, latitude: lat, longitude: -0.1))
        entry.locationName = "Place \(id)"
        return entry
    }

    private func trip(_ id: Int64, _ from: Double, _ to: Double, _ movement: String = "CAR") -> TimelineEntry {
        TimelineEntry(
            id: "t\(id)", itemId: "trip-\(id)", serverId: id, start: at(from), end: at(to),
            visibleStart: at(from), visibleEnd: at(to),
            kind: .trip(
                movement: movement, distanceMeters: 1000, startLatitude: 1, startLongitude: 2,
                endLatitude: 3, endLongitude: 4))
    }

    func testADraftStartsFromTheItemAndOnlyARealChangeMakesARequest() {
        let a = stay(1, 8, 9)
        let t = trip(2, 9, 10, "WALK")
        let b = stay(3, 10, 12, lat: 51.6)
        let around = TimelineCorrections.neighbours(of: t, in: [a, t, b])

        var draft = CorrectionDraft(op: .setTripType, entry: t, neighbours: around)
        XCTAssertEqual(draft.movement, "WALK")
        XCTAssertEqual(draft.problem, "Nothing changed yet.")
        XCTAssertNil(draft.request)
        draft.movement = "CAR"
        XCTAssertNil(draft.problem)
        XCTAssertNotNil(draft.request)

        var resize = CorrectionDraft(op: .resize, entry: t, neighbours: around)
        XCTAssertEqual(resize.problem, "Change a time.")
        resize.end = resize.start
        XCTAssertEqual(resize.problem, "The start must be before the end.")

        let clear = CorrectionDraft(op: .clear, entry: t, neighbours: around)
        XCTAssertEqual(clear.resolutions, [.extendPrevious, .extendNext, .gap], "stays 11 km apart can't be joined")
        XCTAssertEqual(clear.resolution, .extendPrevious, "the first choice is preselected")
    }

    func testAPlaceDraftCountsTheExactPlace() {
        let a = stay(1, 8, 9)
        var draft = CorrectionDraft(op: .setPlace, entry: a, neighbours: TimelineCorrections.neighbours(of: a, in: [a]))
        XCTAssertEqual(draft.problem, "Choose another place.", "starts at the stay's own place")
        draft.place = TimelineCorrections.Place(latitude: 51.5, longitude: -0.15, name: "Place 1")
        let first = draft.request
        draft.place = TimelineCorrections.Place(latitude: 51.5, longitude: -0.2, name: "Place 1")
        XCTAssertNotNil(first)
        XCTAssertNotEqual(draft.request, first, "a new place with the same name elsewhere is another request")
    }
}
