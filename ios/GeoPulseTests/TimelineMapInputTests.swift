import CoreLocation
import TrackerCore
import XCTest

@testable import GeoPulse

/// The Timeline's map, worked out from the model's values alone.
@MainActor
final class TimelineMapInputTests: XCTestCase {
    private let dayStart = Date(timeIntervalSince1970: 1_797_897_600)  // 2026-12-22 00:00 UTC

    private func day() async throws -> TimelineDay {
        let account = TestAccount()
        account.backend.on(
            "GET", "/api/v1/timeline",
            json: [
                "stays": [
                    [
                        "id": 1, "timestamp": "2026-12-22T00:00:00Z", "locationName": "Home", "stayDuration": 28_800,
                        "latitude": 49.8419, "longitude": 24.0315, "favoriteId": 7
                    ],
                    [
                        "id": 2, "timestamp": "2026-12-22T08:30:00Z", "locationName": "Office", "stayDuration": 3_600,
                        "latitude": 49.86, "longitude": 24.0315
                    ],
                    [
                        "id": 4, "timestamp": "2026-12-22T10:00:00Z", "locationName": "Home", "stayDuration": 3_600,
                        "latitude": 49.8419, "longitude": 24.0315, "favoriteId": 7
                    ]
                ],
                "trips": [
                    [
                        "id": 3, "timestamp": "2026-12-22T08:00:00Z", "latitude": 49.8419, "longitude": 24.0315,
                        "endLatitude": 49.86, "endLongitude": 24.0315, "tripDuration": 1_800, "distanceMeters": 2_100,
                        "movementType": "WALK"
                    ]
                ],
                "dataGaps": []
            ])
        let timeline = try await account.model.client!.timeline(from: dayStart, to: dayStart.addingTimeInterval(86_400))
        return TimelineDay(timeline: timeline, dayStart: dayStart, dayEnd: dayStart.addingTimeInterval(86_400))
    }

    private func input(_ day: TimelineDay, selected: String? = nil) -> TimelineMapInput {
        let path = [
            (0...20).map {
                PathPoint(
                    latitude: 49.8419 + Double($0) * 0.0009, longitude: 24.0315,
                    timestamp: dayStart.addingTimeInterval(8 * 3_600 + Double($0) * 60))
            }
        ]
        return TimelineMapInput(
            appearance: MapAppearance(preferences: nil), drawnPath: path, path: path, days: [day], dayCount: 1,
            dayColorsOn: false, layers: MapLayers(), filter: TimelineFilter(), routeAvailable: false, eligibleTrips: [],
            matching: [:], selectedId: selected, selectedPlaceIds: nil, shownFavorites: [], selectedFavorite: nil,
            rawPoints: nil, selectedRawPoint: nil, photos: [], notes: [], heatmap: [], placeVisits: [], droppedPin: nil,
            buildings3D: false)
    }

    func testStaysAtOneFavoriteShareTheirMarker() async throws {
        let content = input(try await day()).content()
        XCTAssertEqual(content.stays.count, 2, "Home twice and the Office")
        XCTAssertEqual(content.stays.first?.ids.count, 2)
        XCTAssertEqual(content.path.count, 1)
        XCTAssertTrue(content.focus.isEmpty, "nothing selected: the camera shows everything")
    }

    func testASelectedTripIsHighlightedAlongItsOwnPartOfThePath() async throws {
        let day = try await day()
        let trip = try XCTUnwrap(day.entries.first { $0.isTrip })
        let content = input(day, selected: trip.id).content()
        XCTAssertTrue(content.pathFaded)
        XCTAssertTrue(content.highlightDashed, "a walk is dashed, only car trips are colored by speed")
        XCTAssertEqual(content.highlight.flatMap(\.coordinates).count, 21, "the trip's points from 08:00 to 08:30")
        XCTAssertNotNil(content.tripEnds)

        let stay = try XCTUnwrap(day.entries.first { !$0.isTrip })
        let stayContent = input(day, selected: stay.id).content()
        XCTAssertEqual(stayContent.focusCloseUp, 16, "a selected stay is zoomed to street level, like the web")
        XCTAssertEqual(stayContent.focus.count, 1)
    }
}
