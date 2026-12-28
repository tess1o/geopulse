import XCTest

@testable import TrackerCore

/// Against a real server (set GEOPULSE_LIVE_URL, GEOPULSE_LIVE_EMAIL, GEOPULSE_LIVE_PASSWORD): the page's requests
/// as the server takes them. Only a movement-type speed is changed (it reclassifies trips at once, no rebuild) and
/// put back; the account ends with the same effective settings (that speed is then stored as the user's own value).
final class TimelinePreferencesLiveTests: XCTestCase {
    func testReadsSavesAMovementSpeedAndPutsItBack() async throws {
        let client = try await ProfileLiveTests.liveClient()
        let before = try await client.timelinePreferences()
        addTeardownBlock {
            // Back to the starting values, also after a failed check.
            guard let now = try? await client.timelinePreferences(), now != before else { return }
            _ = try? await client.updateTimelinePreferences(try before.request(from: now))
        }
        XCTAssertEqual(Set(before.values.keys), Set(TimelineSetting.allCases), "the server sends every setting the page manages")
        XCTAssertTrue(before.problems(comparedTo: TimelinePreferences()).isEmpty, "the server's values are within the web's ranges")
        _ = try await client.boatSetup()

        let nothing = try await client.updateTimelinePreferences(try before.request(from: before))
        XCTAssertEqual(nothing, TimelinePreferencesUpdate(), "no change: 204, no job")

        var faster = before
        let speed = try XCTUnwrap(before.number(.walkingMaxAvgSpeed))
        faster.set(.walkingMaxAvgSpeed, number: speed >= 9.5 ? speed - 0.5 : speed + 0.5)
        XCTAssertEqual(faster.effect(from: before), .classification)
        let classified = try await client.updateTimelinePreferences(try faster.request(from: before))
        XCTAssertNil(classified.jobId, "movement types only: no rebuild")
        let saved = try await client.timelinePreferences()
        XCTAssertEqual(saved.number(.walkingMaxAvgSpeed), faster.number(.walkingMaxAvgSpeed))

        _ = try await client.updateTimelinePreferences(try before.request(from: saved))
        let after = try await client.timelinePreferences()
        XCTAssertEqual(after, before)
    }

    func testTheServerRefusesWhatTheWebWouldNotSendWithItsSentence() async throws {
        let client = try await ProfileLiveTests.liveClient()
        do {
            _ = try await client.updateTimelinePreferences(Data(#"{"walkingMaxAvgSpeed":50}"#.utf8))
            XCTFail("the server accepts at most 10 km/h")
        } catch let APIError.http(status, _, detail) {
            XCTAssertEqual(status, 400)
            XCTAssertEqual(detail, "Walking max average speed must be at most 10.0 km/h")
        }
    }
}
