import XCTest

@testable import TrackerCore

/// Reverse geocoding management, like the web's `GeocodingManagementPage.vue` and its dialogs.
final class GeocodingTests: XCTestCase {
    private func decode<T: Decodable>(_ type: T.Type, _ json: String) throws -> T {
        try GeoPulseClient.decode(Data(json.utf8))
    }

    func testTheServersPagesProvidersAndJobsDecode() throws {
        var page = try decode(
            Page<GeocodingResult>.self,
            """
            {"items":[{"id":16728,"longitude":-0.08240214,"latitude":51.51781429,"displayName":"RBS (Hope Square)","city":"London",
            "country":"United Kingdom","providerName":"Photon","createdAt":"2026-12-22T16:33:12.971749Z",
            "lastAccessedAt":"2026-12-22T22:33:22.944607Z","userSpecific":true}],"page":1,"size":2,"totalElements":11,"totalPages":6}
            """)
        page.page -= 1
        XCTAssertEqual(page.items.first?.displayName, "RBS (Hope Square)")
        XCTAssertEqual(page.items.first?.userSpecific, true)
        XCTAssertNotNil(page.items.first?.lastAccessedAt)
        XCTAssertTrue(page.hasMore)
        let place = page.items[0].asPlace
        XCTAssertEqual(
            [place.id, place.displayName, place.city] as [AnyHashable?], [16728, "RBS (Hope Square)", "London"],
            "the place pages' rename form edits it")

        let providers = try decode(
            [GeocodingProvider].self,
            """
            [{"name":"Nominatim","displayName":"Nominatim","type":"nominatim","enabled":true,"isPrimary":false,"isFallback":false},
             {"name":"Photon","displayName":"Photon","type":"photon","enabled":false,"isPrimary":true,"isFallback":false}]
            """)
        XCTAssertEqual(providers.map(\.isPrimary), [false, true])
        XCTAssertEqual(GeocodingProvider.usable(providers).map(\.name), ["Nominatim"], "only enabled providers re-geocode")

        let job = try decode(
            GeocodingJob.self,
            """
            {"jobId":"5d7c1a8e-0000-4000-8000-000000000001","userId":"30eccb09-aac8-4d9a-8c62-a1f3611eaa3b","status":"COMPLETED",
             "providerName":null,"progressPercentage":100,"totalItems":4,"processedItems":4,"successCount":3,"failedCount":1,
             "startTime":"2026-12-23T10:00:00Z","endTime":"2026-12-23T10:00:05Z","errorMessage":null,
             "metadata":{"geocodingUpdated":2,"favoritesUpdated":1,"mode":"ALL"}}
            """)
        XCTAssertTrue(job.isFinished)
        XCTAssertEqual(job.metadata?.geocodingUpdated, 2)
        XCTAssertEqual(job.metadata?.favoritesUpdated, 1)
        XCTAssertFalse(try decode(GeocodingJob.self, #"{"jobId":"x","status":"RUNNING","progressPercentage":40}"#).isFinished)

        let preview = try decode(
            GeocodingCandidates.self,
            """
            {"previewId":"5d7c1a8e-0000-4000-8000-000000000002","candidates":[{"id":0,"displayName":"Tower Bridge","category":"bridge",
             "address":"Tower Bridge Road","city":"London","country":"United Kingdom","latitude":51.5055,"longitude":-0.0754,"distanceMeters":12.4}]}
            """)
        XCTAssertEqual(preview.candidates.first?.distanceMeters, 12.4)
    }

    func testTheListQueryFollowsTheWeb() {
        var query = GeocodingQuery()
        XCTAssertEqual(
            query.items(page: 0, limit: 50).map { "\($0.name)=\($0.value ?? "")" },
            ["page=1", "limit=50", "sortField=lastAccessedAt", "sortDirection=desc"], "the server counts pages from 1")
        query.provider = "Photon"
        query.search = "  tower "
        query.sort = .city
        query.ascending = true
        XCTAssertEqual(
            query.items(page: 2, limit: 25).map { "\($0.name)=\($0.value ?? "")" },
            ["page=3", "limit=25", "sortField=city", "sortDirection=asc", "providerName=Photon", "searchText=tower"])
        XCTAssertTrue(query.isFiltered)
        XCTAssertFalse(GeocodingQuery().isFiltered)
    }

    /// "Re-geocode all" takes the provider filter only (the server ignores the search text), so its scope is all the
    /// places of that provider, not the search results.
    func testReGeocodingSendsTheSelectionOrEverythingOfTheProvider() throws {
        let selected = GeocodingReconcile.request(provider: "Nominatim", scope: .selected([3, 1]))
        XCTAssertEqual(selected["providerName"] as? String, "Nominatim")
        XCTAssertEqual(selected["reconcileAll"] as? Bool, false)
        XCTAssertEqual(selected["geocodingIds"] as? [Int64], [3, 1])
        XCTAssertNil(selected["filterByProvider"])

        let all = GeocodingReconcile.request(provider: "Nominatim", scope: .all(provider: "Photon"))
        XCTAssertEqual(all["reconcileAll"] as? Bool, true)
        XCTAssertEqual(all["geocodingIds"] as? [Int64], [])
        XCTAssertEqual(all["filterByProvider"] as? String, "Photon")
        XCTAssertNil(GeocodingReconcile.request(provider: "Nominatim", scope: .all(provider: nil))["filterByProvider"])
        XCTAssertEqual(GeocodingQuery(provider: "Photon", search: "x").reconcileAllScope, .all(provider: "Photon"))
    }

    func testBulkEditNeedsAFieldAndWarnsOfValuesThatLookLikeTypos() {
        var edit = GeocodingBulkEdit()
        XCTAssertEqual(edit.problem, "Choose a field to change.")
        edit.changeCity = true
        XCTAssertEqual(edit.problem, "Enter a city.")
        edit.city = " Lonon "
        XCTAssertNil(edit.problem)
        let existing = DistinctValues(cities: ["London", "Lisbon", "City of Westminster"], countries: ["United Kingdom"])
        XCTAssertEqual(edit.typos(existing).map(\.value), ["Lonon"])
        XCTAssertEqual(edit.typos(existing).first?.suggestions, ["London"], "within 2 letters, like the web")
        edit.city = "London"
        XCTAssertTrue(edit.typos(existing).isEmpty, "a value that exists is fine")

        let body = edit.body(ids: [7, 9])
        XCTAssertEqual(body["geocodingIds"] as? [Int64], [7, 9])
        XCTAssertEqual(body["updateCity"] as? Bool, true)
        XCTAssertEqual(body["city"] as? String, "London")
        XCTAssertEqual(body["updateCountry"] as? Bool, false)
        XCTAssertTrue(body["country"] is NSNull)
    }

    func testARuleSendsOnlyItsOwnKindAndSuggestionsMergeBothLists() {
        var draft = NormalizationRuleDraft()
        XCTAssertFalse(draft.isValid)
        draft.from = " Болгарія "
        draft.to = "Bulgaria"
        XCTAssertTrue(draft.isValid)
        let country = draft.body
        XCTAssertEqual(country["ruleType"] as? String, "COUNTRY")
        XCTAssertEqual(country["sourceCountry"] as? String, "Болгарія")
        XCTAssertTrue(country["sourceCity"] is NSNull)
        draft.kind = .city
        XCTAssertEqual(draft.body["sourceCity"] as? String, "Болгарія")
        XCTAssertTrue(draft.body["targetCountry"] is NSNull)

        let rule = NormalizationRule(id: 4, ruleType: .city, sourceCountry: nil, sourceCity: "Kyiv", targetCountry: nil, targetCity: "Київ")
        XCTAssertEqual(NormalizationRuleDraft(rule).from, "Kyiv")
        XCTAssertEqual(rule.source, "Kyiv")
        XCTAssertEqual(rule.target, "Київ")

        let merged = DistinctValues.merged(
            DistinctValues(cities: ["London ", "Kyiv"], countries: ["Ukraine"]),
            DistinctValues(cities: ["London", ""], countries: ["United Kingdom"]))
        XCTAssertEqual(merged.cities, ["Kyiv", "London"])
        XCTAssertEqual(DistinctValues.suggestions("lon", in: merged.cities), ["London"])
        XCTAssertEqual(DistinctValues.suggestions("London", in: merged.cities), [], "nothing to suggest for an exact value")
    }
}
