import XCTest

@testable import TrackerCore

final class AreaDrawingTests: XCTestCase {
    private typealias P = AreaDrawing.Point

    /// A finger tracing a 200 × 120 pt rectangle, a point every 2 pt, with a little wobble.
    private func tracedRectangle() -> [P] {
        var points: [P] = []
        func edge(from a: P, to b: P) {
            let steps = Int(max(abs(b.x - a.x), abs(b.y - a.y)) / 2)
            for step in 0..<steps {
                let t = Double(step) / Double(steps)
                let wobble = step % 2 == 0 ? 0.8 : -0.8
                points.append(
                    P(
                        x: a.x + (b.x - a.x) * t + (a.y == b.y ? 0 : wobble),
                        y: a.y + (b.y - a.y) * t + (a.y == b.y ? wobble : 0)))
            }
        }
        let corners = [P(x: 100, y: 100), P(x: 300, y: 100), P(x: 300, y: 220), P(x: 100, y: 220)]
        for index in corners.indices { edge(from: corners[index], to: corners[(index + 1) % corners.count]) }
        return points
    }

    func testTracedRectangleBecomesFourCorners() {
        let corners = AreaDrawing.corners(fromTrace: tracedRectangle())
        XCTAssertEqual(corners.count, 4)
        for expected in [P(x: 100, y: 100), P(x: 300, y: 100), P(x: 300, y: 220), P(x: 100, y: 220)] {
            XCTAssertTrue(corners.contains { abs($0.x - expected.x) < 3 && abs($0.y - expected.y) < 3 }, "missing \(expected)")
        }
    }

    func testTraceThatDoesNotCloseStillMakesAnArea() {
        // The finger lifts a bit before it reaches the start again.
        let open = Array(tracedRectangle().dropLast(20))
        XCTAssertEqual(AreaDrawing.corners(fromTrace: open).count, 4)
    }

    func testAShortStrokeIsNoArea() {
        XCTAssertEqual(AreaDrawing.corners(fromTrace: [P(x: 0, y: 0), P(x: 4, y: 3)]), [])
        // A straight line has no area, however long.
        let line = (0..<100).map { P(x: Double($0) * 3, y: 50) }
        XCTAssertEqual(AreaDrawing.corners(fromTrace: line), [])
        // A scribble smaller than a fingertip.
        let dot = (0..<30).map { P(x: 50 + cos(Double($0)) * 4, y: 50 + sin(Double($0)) * 4) }
        XCTAssertEqual(AreaDrawing.corners(fromTrace: dot), [])
    }

    func testCircleIsCappedAtTheCornerLimit() {
        let circle = (0..<720).map { step -> P in
            let angle = Double(step) / 720 * 2 * .pi
            return P(x: 200 + cos(angle) * 150, y: 300 + sin(angle) * 150)
        }
        let corners = AreaDrawing.corners(fromTrace: circle, tolerance: 0.5, maxCorners: 24)
        XCTAssertGreaterThanOrEqual(corners.count, 8)
        XCTAssertLessThanOrEqual(corners.count, 24)
        // Still round: every corner on the circle.
        for corner in corners { XCTAssertEqual(hypot(corner.x - 200, corner.y - 300), 150, accuracy: 1) }
    }

    func testMidpoints() {
        let square = [P(x: 0, y: 0), P(x: 10, y: 0), P(x: 10, y: 10), P(x: 0, y: 10)]
        XCTAssertEqual(AreaDrawing.midpoints(square), [P(x: 5, y: 0), P(x: 10, y: 5), P(x: 5, y: 10), P(x: 0, y: 5)])
        XCTAssertEqual(AreaDrawing.midpoints([P(x: 0, y: 0)]), [])
    }
}

final class EditorFrameTests: XCTestCase {
    func testANewSquareStartsInTheMiddleOfTheFreeSpace() {
        let frame = EditorFrame(width: 400, height: 800, topSpace: 70, bottomSpace: 200)
        XCTAssertEqual(frame.middle, AreaDrawing.Point(x: 200, y: 335), "halfway between the hint and the controls")
        XCTAssertEqual(frame.startSide, 240, "60 % of the width on a tall screen")
        XCTAssertEqual(frame.startSquare.first, AreaDrawing.Point(x: 80, y: 215))
        XCTAssertEqual(frame.startSquare.count, 4)

        let wide = EditorFrame(width: 800, height: 400, topSpace: 70, bottomSpace: 170)
        XCTAssertEqual(wide.startSide, 112, accuracy: 0.001, "70 % of the free height on a wide one")
        XCTAssertEqual(
            EditorFrame(width: 300, height: 200, topSpace: 70, bottomSpace: 200).startSide, 0,
            "no free space: no negative square")
    }
}
