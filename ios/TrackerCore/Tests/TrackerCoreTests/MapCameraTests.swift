import XCTest

@testable import TrackerCore

final class MapCameraTests: XCTestCase {
    /// Stepping through the day with the card's arrows: a trip is fitted, and a stay must be zoomed to as well,
    /// like the web (`VectorTimelineLayer.syncHighlightedStayFocus`: center at zoom 16, or closer if already
    /// closer), even when the stay is already somewhere on screen.
    func testASelectedStayIsZoomedToLikeTheWeb() {
        XCTAssertEqual(
            MapCamera.move(count: 1, span: 0, selection: true, force: false, inView: true, zoom: 12.5, closeUp: 16),
            .center(zoom: 16, animated: true), "the whole day in view: zoom in to the stay")
        XCTAssertEqual(
            MapCamera.move(count: 1, span: 0, selection: true, force: false, inView: false, zoom: 17.2, closeUp: 16),
            .center(zoom: 17.2, animated: true), "already closer: keep the zoom, center the stay")
        XCTAssertEqual(
            MapCamera.move(count: 1, span: 0, selection: false, force: false, inView: false, zoom: 3, closeUp: 16),
            .center(zoom: 16, animated: false), "opened with a stay selected")
    }

    /// Other single places (a favorite, a GPS point tapped on the map) keep the camera when in view.
    func testOtherPlacesKeepTheCameraWhenInView() {
        XCTAssertEqual(MapCamera.move(count: 1, span: 0, selection: true, force: false, inView: true, zoom: 13), CameraMove.none)
        XCTAssertEqual(
            MapCamera.move(count: 1, span: 0, selection: true, force: false, inView: false, zoom: 10),
            .center(zoom: 14, animated: true))
        XCTAssertEqual(
            MapCamera.move(count: 40, span: 2_000, selection: true, force: false, inView: true, zoom: 13), .fit,
            "a trip is fitted")
        XCTAssertEqual(
            MapCamera.move(count: 3, span: 20, selection: false, force: false, inView: true, zoom: 5),
            .center(zoom: 14, animated: false), "a day at one place")
    }
}
