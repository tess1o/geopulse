package geo

import "math"

// Simplify appends the points to result that are needed to keep a line within tolerance meters of the original (Douglas-Peucker). At returns the coordinate of
// a point.
func Simplify[P any](result, points []P, at func(*P) (lat, lon float64), tolerance float64) []P {
	if len(points) <= 2 {
		return append(result, points...)
	}
	result = append(result, points[0])
	result = between(result, points, at, tolerance)
	return append(result, points[len(points)-1])
}

func between[P any](result, points []P, at func(*P) (lat, lon float64), tolerance float64) []P {
	if len(points) <= 2 {
		return result
	}
	lat1, lon1 := at(&points[0])
	lat2, lon2 := at(&points[len(points)-1])
	line := NewSegment(lat1, lon1, lat2, lon2)
	farthest, index := 0.0, 0
	for i := 1; i < len(points)-1; i++ {
		lat, lon := at(&points[i])
		if d := line.Distance(lat, lon); d > farthest {
			farthest, index = d, i
		}
	}
	if farthest <= tolerance || math.IsNaN(farthest) {
		return result
	}
	result = between(result, points[:index+1], at, tolerance)
	result = append(result, points[index])
	return between(result, points[index:], at, tolerance)
}
