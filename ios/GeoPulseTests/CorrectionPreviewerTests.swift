import TrackerCore
import XCTest

@testable import GeoPulse

/// Save sends exactly the inputs the server previewed, never a token of earlier inputs.
@MainActor
final class CorrectionPreviewerTests: XCTestCase {
    private func stay(longitude: Double) -> CorrectionRequest {
        let place = TimelineCorrections.Place(latitude: 50.45, longitude: longitude, name: "Home")
        return CorrectionRequest(
            GapFill.request(
                [
                    GapFill.Activity(
                        kind: .stay, start: Date(timeIntervalSince1970: 0),
                        end: Date(timeIntervalSince1970: 600), place: place)
                ],
                context: nil))
    }

    /// Previews answer with a token naming the longitude they saw; the first one waits at `gate` when given.
    private func previewRoute(_ account: TestAccount, holding gate: Gate? = nil) {
        account.backend.on("POST", "/api/v1/timeline/corrections/preview") { request in
            let body = try JSONSerialization.jsonObject(with: request.httpBody ?? Data()) as? [String: Any]
            let longitude = ((body?["activities"] as? [[String: Any]])?.first?["longitude"] as? Double) ?? 0
            if longitude == 30.52, let gate { await gate.pass() }
            return json(["events": [], "warnings": [], "token": "token-\(longitude)"])
        }
    }

    private func waitUntil(_ condition: @autoclosure () -> Bool) async {
        for _ in 0..<500 where !condition() { try? await Task.sleep(for: .milliseconds(2)) }
    }

    func testChangingAnInputDuringTheWaitTurnsSaveOffUntilItsPreview() async throws {
        let account = TestAccount()
        previewRoute(account)
        let previewer = CorrectionPreviewer(delay: .milliseconds(50), account: account.model)

        previewer.update(stay(longitude: 30.52))
        await waitUntil(previewer.canSave)
        XCTAssertTrue(previewer.canSave)

        previewer.update(stay(longitude: 30.53))
        XCTAssertFalse(previewer.canSave, "Save stayed on with the preview of the earlier longitude")
        await waitUntil(previewer.canSave)
        XCTAssertEqual(previewer.preview?.token, "token-30.53")
    }

    func testALatePreviewOfEarlierInputsIsIgnoredAndSaveSendsThePreviewedRequest() async throws {
        let account = TestAccount()
        let slow = Gate()
        previewRoute(account, holding: slow)
        var saved: Data?
        account.backend.on("POST", "/api/v1/timeline/corrections") { _ in json(["timelineJobQueued": false]) }
        let previewer = CorrectionPreviewer(delay: .zero, account: account.model)

        previewer.update(stay(longitude: 30.52))
        await slow.reached()
        previewer.update(stay(longitude: 30.53))
        await waitUntil(previewer.canSave)
        slow.open()
        try await Task.sleep(for: .milliseconds(20))
        XCTAssertEqual(previewer.preview?.token, "token-30.53", "the late answer for 30.52 replaced the current preview")

        previewer.save(with: { saved = $0 })
        await waitUntil(saved != nil)
        let body = try XCTUnwrap(saved.flatMap { try JSONSerialization.jsonObject(with: $0) as? [String: Any] })
        XCTAssertEqual(body["previewToken"] as? String, "token-30.53")
        XCTAssertEqual(((body["activities"] as? [[String: Any]])?.first?["longitude"]) as? Double, 30.53)
    }
}
