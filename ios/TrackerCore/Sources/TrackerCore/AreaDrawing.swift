import Foundation

/// Drawing a favorite area with a finger: a traced outline becomes a few corners, and the editor's "+" handles sit
/// halfway along each edge. Works on screen points, so the tolerance is in points whatever the zoom.
public enum AreaDrawing {
    public struct Point: Equatable, Sendable {
        public var x: Double
        public var y: Double
        public init(x: Double, y: Double) {
            self.x = x
            self.y = y
        }
    }

    /// The corners of a traced outline (Douglas–Peucker on the closed trace), at most `maxCorners`. Empty when the
    /// trace encloses no real area: a tap, a line, a scribble smaller than a fingertip.
    public static func corners(
        fromTrace trace: [Point], tolerance: Double = 8, maxCorners: Int = 40,
        minimumArea: Double = 900
    ) -> [Point] {
        var points: [Point] = []
        for point in trace where points.last.map({ distance($0, point) >= 1 }) ?? true { points.append(point) }
        guard points.count >= 3, abs(signedArea(points)) >= minimumArea else { return [] }
        var tolerance = max(tolerance, 0.1)
        while true {
            // The trace is closed: simplify it as a line that comes back to its start, then drop that repeat.
            var simplified = simplify(points + [points[0]], tolerance: tolerance)
            simplified.removeLast()
            if simplified.count <= max(3, maxCorners) {
                return simplified.count >= 3 && abs(signedArea(simplified)) >= minimumArea ? simplified : []
            }
            tolerance *= 1.5
        }
    }

    /// Halfway along each edge of the closed shape, edge i going from corner i to corner i + 1.
    public static func midpoints(_ corners: [Point]) -> [Point] {
        guard corners.count >= 2 else { return [] }
        return corners.indices.map { index in
            let a = corners[index]
            let b = corners[(index + 1) % corners.count]
            return Point(x: (a.x + b.x) / 2, y: (a.y + b.y) / 2)
        }
    }

    /// Shoelace area of the closed shape (its sign tells the direction).
    static func signedArea(_ points: [Point]) -> Double {
        guard points.count >= 3 else { return 0 }
        var sum = 0.0
        for index in points.indices {
            let a = points[index]
            let b = points[(index + 1) % points.count]
            sum += a.x * b.y - b.x * a.y
        }
        return sum / 2
    }

    private static func distance(_ a: Point, _ b: Point) -> Double { hypot(a.x - b.x, a.y - b.y) }

    /// Distance from `point` to the segment a–b.
    private static func distance(_ point: Point, toSegment a: Point, _ b: Point) -> Double {
        let dx = b.x - a.x
        let dy = b.y - a.y
        let length = dx * dx + dy * dy
        guard length > 0 else { return distance(point, a) }
        let t = max(0, min(1, ((point.x - a.x) * dx + (point.y - a.y) * dy) / length))
        return distance(point, Point(x: a.x + t * dx, y: a.y + t * dy))
    }

    /// Douglas–Peucker, iterative. The first and last points stay.
    private static func simplify(_ points: [Point], tolerance: Double) -> [Point] {
        guard points.count > 2 else { return points }
        var keep = [Bool](repeating: false, count: points.count)
        keep[0] = true
        keep[points.count - 1] = true
        var ranges = [(0, points.count - 1)]
        while let (start, end) = ranges.popLast() {
            guard end > start + 1 else { continue }
            var farthest = start
            var largest = 0.0
            for index in (start + 1)..<end {
                // A closed line starts and ends at the same point: measure from that point.
                let away =
                    points[start] == points[end]
                    ? distance(points[index], points[start])
                    : distance(points[index], toSegment: points[start], points[end])
                if away > largest {
                    largest = away
                    farthest = index
                }
            }
            if largest > tolerance {
                keep[farthest] = true
                ranges.append((start, farthest))
                ranges.append((farthest, end))
            }
        }
        return points.indices.filter { keep[$0] }.map { points[$0] }
    }
}

/// Where a shape editor works over the map: the part between its hint (top) and its controls (bottom). Its middle is
/// where a new shape starts, as a square of `startSide`; an existing shape is framed with `fitPadding` around it, and
/// a small one no closer than `maximumZoom` (street level).
public struct EditorFrame: Equatable, Sendable {
    public static let maximumZoom = 18.0

    public var width: Double
    public var height: Double
    public var topSpace: Double
    public var bottomSpace: Double

    public init(width: Double, height: Double, topSpace: Double, bottomSpace: Double) {
        self.width = width
        self.height = height
        self.topSpace = topSpace
        self.bottomSpace = bottomSpace
    }

    public var middle: AreaDrawing.Point {
        AreaDrawing.Point(x: width / 2, y: (topSpace + height - bottomSpace) / 2)
    }

    /// The side of a new square: most of the free space, wide or tall.
    public var startSide: Double {
        max(0, min(width * 0.6, (height - topSpace - bottomSpace) * 0.7))
    }

    /// A new square's corners, clockwise from the top left.
    public var startSquare: [AreaDrawing.Point] {
        let half = startSide / 2
        let m = middle
        return [
            AreaDrawing.Point(x: m.x - half, y: m.y - half), AreaDrawing.Point(x: m.x + half, y: m.y - half),
            AreaDrawing.Point(x: m.x + half, y: m.y + half), AreaDrawing.Point(x: m.x - half, y: m.y + half)
        ]
    }

    /// Insets for framing an existing shape: clear of the hint and the controls.
    public var fitPadding: (top: Double, left: Double, bottom: Double, right: Double) {
        (topSpace + 40, 56, bottomSpace + 40, 56)
    }
}
