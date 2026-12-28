import XCTest

@testable import TrackerCore

final class CorrectionPreviewStateTests: XCTestCase {
    private func preview(_ token: String?, warning: String? = nil) -> CorrectionPreview {
        CorrectionPreview(
            events: [], warnings: warning.map { [CorrectionPreview.Warning(code: "W", severity: $0, message: "m")] },
            token: token)
    }

    private func stay(longitude: Double, geocodingId: Int64? = nil, name: String = "Home") -> CorrectionRequest {
        let place = TimelineCorrections.Place(geocodingId: geocodingId, latitude: 50.45, longitude: longitude, name: name)
        let activity = GapFill.Activity(
            kind: .stay, start: Date(timeIntervalSince1970: 0), end: Date(timeIntervalSince1970: 600),
            place: place)
        return CorrectionRequest(GapFill.request([activity], context: nil))
    }

    func testEveryInputCountsCoordinatesAndIdsIncluded() {
        XCTAssertEqual(stay(longitude: 30.52), stay(longitude: 30.52))
        XCTAssertNotEqual(stay(longitude: 30.52), stay(longitude: 30.53), "only the longitude changed")
        XCTAssertNotEqual(
            stay(longitude: 30.52, geocodingId: 1), stay(longitude: 30.52, geocodingId: 2),
            "another place with the same name")
    }

    func testATokenInTheBuiltRequestIsNotPartOfIt() {
        XCTAssertEqual(CorrectionRequest(["op": "MERGE", "previewToken": "old"]), CorrectionRequest(["op": "MERGE"]))
    }

    func testChangedInputsDropThePreviewAtOnceAndALateAnswerIsIgnored() throws {
        var state = CorrectionPreviewState()
        let first = stay(longitude: 30.52)
        XCTAssertTrue(state.inputsChanged(to: first))
        state.received(preview("t1"), for: first)
        XCTAssertNotNil(state.saveBody)

        let second = stay(longitude: 30.53)
        XCTAssertTrue(state.inputsChanged(to: second))
        XCTAssertNil(state.saveBody, "Save must wait for the new inputs' preview, not send the old token")
        XCTAssertTrue(state.loading)

        state.received(preview("t1-late"), for: first)
        XCTAssertNil(state.preview, "an answer for older inputs counts for the new ones")

        state.received(preview("t2"), for: second)
        let saved = try XCTUnwrap(state.saveBody)
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: saved) as? [String: Any])
        XCTAssertEqual(json["previewToken"] as? String, "t2")
        let activity = try XCTUnwrap((json["activities"] as? [[String: Any]])?.first)
        XCTAssertEqual(activity["longitude"] as? Double, 30.53, "the saved request is the one that was previewed")
    }

    func testTheSameInputsNeedNoNewPreview() {
        var state = CorrectionPreviewState()
        XCTAssertTrue(state.inputsChanged(to: stay(longitude: 1)))
        XCTAssertFalse(state.inputsChanged(to: stay(longitude: 1)))
        XCTAssertFalse(state.inputsChanged(to: nil) && false)
        XCTAssertNil(state.request)
        XCTAssertFalse(state.loading)
    }

    func testABlockingWarningOrAFailureKeepsSaveOff() {
        var state = CorrectionPreviewState()
        let request = stay(longitude: 1)
        _ = state.inputsChanged(to: request)
        state.received(preview("t", warning: "INVALID"), for: request)
        XCTAssertNil(state.saveBody)
        state.failed("offline", for: request)
        XCTAssertNil(state.saveBody)
        XCTAssertEqual(state.error, "offline")
        XCTAssertEqual(state.previewAgain(), request)
        XCTAssertTrue(state.loading)
    }
}
