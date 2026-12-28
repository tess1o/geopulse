import XCTest

@testable import TrackerCore

final class LocationAnalyticsTests: XCTestCase {
    private func date(_ text: String) -> Date { GeoPulseClient.parseInstant(text)! }

    func testDecodesMapPlacesCitiesCountriesAndSearch() async throws {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/location-analytics/map/places": { _ in
                jsonResult([
                    [
                        "type": "favorite", "id": 311, "locationName": "Home", "visitCount": 40,
                        "lastVisit": "2026-03-18T20:00:00Z", "latitude": 51.52, "longitude": -0.13,
                        "city": "London", "country": "United Kingdom"
                    ]
                ])
            },
            "GET /geopulse/api/v1/location-analytics/cities": { _ in
                jsonResult([
                    [
                        "cityName": "London", "country": "United Kingdom", "visitCount": 120, "totalDuration": 864000,
                        "uniquePlaces": 30
                    ]
                ])
            },
            "GET /geopulse/api/v1/location-analytics/countries": { _ in
                jsonResult([
                    [
                        "countryName": "United Kingdom", "visitCount": 130, "totalDuration": 900000, "cityCount": 3,
                        "uniquePlaces": 35
                    ]
                ])
            },
            "GET /geopulse/api/v1/location-analytics/search": { _ in
                jsonResult([
                    [
                        "type": "place", "name": "Tower of London", "displayName": "Tower of London", "category": "favorite",
                        "id": 312, "visitCount": 2, "latitude": 51.508, "longitude": -0.076
                    ],
                    [
                        "type": "city", "name": "London", "displayName": "London, United Kingdom", "country": "United Kingdom",
                        "visitCount": 120, "latitude": NSNull(), "longitude": NSNull(), "id": NSNull(), "category": NSNull()
                    ],
                    ["type": "country", "name": "United Kingdom", "displayName": "United Kingdom", "visitCount": 130]
                ])
            }
        ])
        let client = testClient(transport)
        let places = try await client.mapPlaces()
        XCTAssertEqual(transport.query("limit"), "5000")
        XCTAssertEqual(places.first?.ref, PlaceRef(kind: .favorite, id: 311))
        XCTAssertEqual(places.first?.lastVisit, date("2026-03-18T20:00:00Z"))
        let cities = try await client.cities()
        XCTAssertEqual(cities.first?.uniquePlaces, 30)
        let countries = try await client.countries()
        XCTAssertEqual(countries.first?.cityCount, 3)
        let results = try await client.searchLocations("Lon")
        XCTAssertEqual(transport.query("q"), "Lon")
        XCTAssertNil(transport.query("type"), "all kinds")
        XCTAssertEqual(results.map(\.target), [.place(PlaceRef(kind: .favorite, id: 312)), .city("London"), .country("United Kingdom")])
        XCTAssertEqual(Set(results.map(\.id)).count, 3, "ids are unique across kinds")
    }

    func testPlacesInViewAreTheLatestVisitedInsideTheBounds() {
        func place(_ id: Int64, _ lat: Double, _ lon: Double, _ last: String?) -> MapPlace {
            MapPlace(
                type: "geocoding", placeId: id, locationName: "P\(id)", visitCount: 1, lastVisit: last.map(date),
                latitude: lat, longitude: lon)
        }
        let places = [
            place(1, 51.5, -0.1, "2026-03-01T00:00:00Z"), place(2, 51.6, -0.2, "2026-03-05T00:00:00Z"),
            place(3, 48.8, 2.35, "2026-03-09T00:00:00Z"), place(4, 51.51, -0.11, nil)
        ]
        let london = MapPlace.Bounds(south: 51.3, west: -0.5, north: 51.7, east: 0.3)
        XCTAssertEqual(MapPlace.inView(places, bounds: london, limit: 60).map(\.placeId), [2, 1, 4], "latest first; no visit last")
        XCTAssertEqual(MapPlace.inView(places, bounds: london, limit: 1).map(\.placeId), [2])
        XCTAssertEqual(MapPlace.inView(places, bounds: nil, limit: 60).map(\.placeId), [3, 2, 1, 4])
    }

    func testBoundsAcrossTheAntimeridian() {
        let pacific = MapPlace.Bounds(south: -50, west: 170, north: 10, east: -170)
        XCTAssertTrue(pacific.contains(latitude: -17.7, longitude: 178.0), "Fiji")
        XCTAssertTrue(pacific.contains(latitude: -14.3, longitude: -175.0), "Samoa side")
        XCTAssertFalse(pacific.contains(latitude: -33.9, longitude: 151.2), "Sydney")
        XCTAssertTrue(
            MapPlace.Bounds(south: -90, west: -540, north: 90, east: 540).contains(latitude: 0, longitude: 100),
            "zoomed out past the whole world")
        XCTAssertTrue(
            MapPlace.Bounds(south: 0, west: 190, north: 10, east: 200).contains(latitude: 5, longitude: -165),
            "longitudes beyond 180 wrap")
    }
}
