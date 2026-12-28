import XCTest

@testable import TrackerCore

final class GpsDataTests: XCTestCase {
    private func row(_ id: Int64, _ time: String, _ lat: Double) -> [String: Any] {
        [
            "id": id, "timestamp": time, "coordinates": ["lat": lat, "lng": -0.1], "accuracy": 6.5, "battery": NSNull(),
            "velocity": 0.72, "altitude": 18.0, "sourceType": "MOBILE_APP", "telemetryGpsData": NSNull()
        ]
    }

    func testPagesCountFromZeroAndFiltersAreSent() async throws {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/gps/points": { request in
                let page = URLComponents(url: request.url!, resolvingAgainstBaseURL: false)?.queryItems?.first { $0.name == "page" }?.value
                return jsonResult([
                    "page": Int(page ?? "1")!, "size": 2, "totalElements": 3, "totalPages": 2,
                    "items": [self.row(2, "2026-03-18T14:07:00Z", 51.5), self.row(1, "2026-03-18T14:06:00Z", 51.501)]
                ])
            },
            "GET /geopulse/api/v1/gps/points/summary": { _ in
                jsonResult([
                    "totalPoints": 368, "pointsToday": 0, "firstPointDate": "2026-03-03T08:40:00Z",
                    "lastPointDate": "2026-03-18T14:07:00Z", "filteredPoints": 12
                ])
            }
        ])
        let client = testClient(transport)
        let filter = GpsFilter(
            from: GeoPulseClient.parseInstant("2026-03-01T00:00:00Z"), accuracyMin: 50, speedMax: 200,
            sourceTypes: ["OWNTRACKS", "MOBILE_APP"])
        let first = try await client.gpsPoints(page: 0, size: 2, sort: .leastAccurate, filter: filter)
        XCTAssertEqual(transport.query("page"), "1", "the server's pages start at 1")
        XCTAssertEqual(transport.query("sortBy"), "accuracy")
        XCTAssertEqual(transport.query("sortDirection"), "desc")
        XCTAssertEqual(transport.query("accuracyMin"), "50.0")
        XCTAssertEqual(transport.query("speedMax"), "200.0")
        XCTAssertNil(transport.query("accuracyMax"))
        XCTAssertEqual(transport.query("sourceTypes"), "MOBILE_APP,OWNTRACKS")
        XCTAssertEqual(transport.query("from"), "2026-03-01T00:00:00.000Z")
        XCTAssertEqual(first.page, 0)
        XCTAssertTrue(first.hasMore)
        XCTAssertEqual(first.items.first?.velocity, 0.72)
        XCTAssertNil(first.items.first?.battery)
        let last = try await client.gpsPoints(page: 1, size: 2)
        XCTAssertEqual(transport.query("page"), "2")
        XCTAssertFalse(last.hasMore, "the last page")
        let summary = try await client.gpsSummary(filter)
        XCTAssertEqual(summary.filteredPoints, 12)
        XCTAssertTrue(filter.isActive)
        XCTAssertFalse(GpsFilter().isActive)
    }

    func testCorrectionsAndDeletions() async throws {
        let change: [String: Any] = [
            "timelineJobId": "6a1d4f6e-0000-4000-8000-000000000001", "timelineRegenerationScheduled": true,
            "coverageRebuildScheduled": true
        ]
        let transport = RouteRecorder([
            "PUT /geopulse/api/v1/gps/points/7": { _ in
                var answer = change
                answer["point"] = self.row(7, "2026-03-18T14:07:00Z", 51.5)
                return jsonResult(answer)
            },
            "DELETE /geopulse/api/v1/gps/points/7": { _ in
                var answer = change
                answer["deletedCount"] = 1
                return jsonResult(answer)
            },
            "POST /geopulse/api/v1/gps/points/bulk": { _ in
                var answer = change
                answer["deletedCount"] = 2
                return jsonResult(answer)
            }
        ])
        let client = testClient(transport)
        let updated = try await client.updateGpsPoint(id: 7, latitude: 51.5, longitude: -0.12, velocity: nil, accuracy: 10)
        let body = try XCTUnwrap(transport.body())
        XCTAssertEqual((body["coordinates"] as? [String: Double])?["lng"], -0.12)
        // The server sets speed and accuracy to exactly what is sent (GpsPointService): nil must clear, so it is sent as
        // null, and the editor sends the stored values back when they weren't changed.
        XCTAssertTrue(body["velocity"] is NSNull, "an unknown speed is sent as unknown")
        XCTAssertEqual(body["accuracy"] as? Double, 10)
        XCTAssertEqual(updated.timelineJobId, "6a1d4f6e-0000-4000-8000-000000000001")
        let one = try await client.deleteGpsPoints(ids: [7])
        XCTAssertEqual(transport.last?.httpMethod, "DELETE")
        XCTAssertEqual(one.deletedCount, 1)
        let two = try await client.deleteGpsPoints(ids: [7, 8])
        XCTAssertEqual(transport.body()?["gpsPointIds"] as? [Int], [7, 8])
        XCTAssertEqual(two.deletedCount, 2)
    }

    func testDeltasAreToThePreviousPointInTime() throws {
        let rows: [GpsPointRow] = try [
            row(3, "2026-03-18T14:08:00Z", 51.502), row(2, "2026-03-18T14:07:00Z", 51.501),
            row(1, "2026-03-18T14:06:00Z", 51.5)
        ].map {
            try GeoPulseClient.decode(JSONSerialization.data(withJSONObject: $0))
        }
        let deltas = GpsPointRow.deltas(rows)
        XCTAssertNil(deltas[1], "the earliest has none")
        XCTAssertEqual(deltas[2]?.seconds, 60)
        XCTAssertEqual(deltas[3]?.meters ?? 0, 111, accuracy: 2, "0.001° of latitude")
    }

    func testOrdersByAValueListOnlyPointsThatHaveIt() async throws {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/gps/points": { _ in jsonResult(["page": 1, "size": 50, "totalElements": 0, "totalPages": 0, "items": []])
            }
        ])
        let client = testClient(transport)
        _ = try await client.gpsPoints(page: 0, sort: .leastAccurate)
        XCTAssertEqual(transport.query("accuracyMin"), "0.0", "unknown accuracy would come first")
        _ = try await client.gpsPoints(page: 0, sort: .fastest, filter: GpsFilter(speedMin: 5))
        XCTAssertEqual(transport.query("speedMin"), "5.0", "the user's own minimum stays")
        _ = try await client.gpsPoints(page: 0, sort: .newest)
        XCTAssertNil(transport.query("accuracyMin"))
        XCTAssertTrue(GpsSort.oldest.byTime)
        XCTAssertFalse(GpsSort.fastest.byTime)
    }

    func testSameNamedCitiesInSearchHaveTheirOwnIds() throws {
        let results: [PlaceSearchResult] = try GeoPulseClient.decode(
            Data(
                """
                [{"type": "city", "name": "Paris", "country": "France"}, {"type": "city", "name": "Paris", "country": "United States"}]
                """.utf8))
        XCTAssertNotEqual(results[0].id, results[1].id)
    }
}

final class GpsInputTests: XCTestCase {
    private let miles = DisplayPreferences(miles: true)

    func testTypedNumbersTellBlankFromMalformedAndNonFinite() {
        XCTAssertEqual(NumberInput(" "), .blank)
        XCTAssertEqual(NumberInput("12,5"), .value(12.5), "a comma decimal")
        XCTAssertEqual(NumberInput("inf"), .invalid, "Double(\"inf\") is a number, but not one to save")
        XCTAssertEqual(NumberInput("nan"), .invalid)
        XCTAssertEqual(NumberInput("-3"), .invalid)
        XCTAssertEqual(NumberInput("12 km"), .invalid)
    }

    func testAnUntouchedFieldSavesTheStoredValueExactlyAndAnEditedOneConverts() throws {
        var draft = GpsPointDraft(velocity: 50.123, accuracy: 7.77, preferences: miles)
        XCTAssertEqual(draft.speed, "31.1")
        XCTAssertEqual(draft.accuracy, "25.5")
        var values = try XCTUnwrap(draft.values)
        XCTAssertEqual(values.velocity, 50.123, "shown rounded, sent back as stored")
        XCTAssertEqual(values.accuracy, 7.77)

        draft.speed = "10"
        draft.accuracy = ""
        values = try XCTUnwrap(draft.values)
        XCTAssertEqual(values.velocity!, 16.0934, accuracy: 0.001)
        XCTAssertNil(values.accuracy, "cleared: unknown")

        draft.speed = "inf"
        XCTAssertNil(draft.values)
        XCTAssertEqual(draft.problem, "The speed must be a number of 0 or more.")
    }

    func testFilterLimitsMustBeNumbersInOrder() throws {
        var limits = GpsLimitsDraft(GpsFilter(accuracyMax: 100), preferences: DisplayPreferences())
        XCTAssertEqual(limits.accuracyMax, "100")
        limits.speedMin = "120"
        limits.speedMax = "20"
        XCTAssertEqual(limits.problem, "The lowest speed is above the highest.")
        XCTAssertNil(limits.applied(to: GpsFilter()))
        limits.speedMax = "abc"
        XCTAssertEqual(
            limits.problem, "The speed limits must be numbers of 0 or more.",
            "a typo is not silently 'no limit'")
        limits.speedMax = "200"
        let filter = try XCTUnwrap(limits.applied(to: GpsFilter(sourceTypes: ["GPX"])))
        XCTAssertEqual(filter, GpsFilter(accuracyMax: 100, speedMin: 120, speedMax: 200, sourceTypes: ["GPX"]))
    }
}
