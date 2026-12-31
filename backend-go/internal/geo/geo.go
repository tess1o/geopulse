// Package geo has distance calculations. They match GeoUtils in the Java backend, so that both backends draw the same
// conclusions from the same points.
package geo

import "math"

const earthRadius = 6371000 // meters

func Radians(degrees float64) float64 { return degrees * (math.Pi / 180) }

// Distance returns the great-circle distance in meters.
func Distance(lat1, lon1, lat2, lon2 float64) float64 {
	dLat, dLon := Radians(lat2-lat1), Radians(lon2-lon1)
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(Radians(lat1))*math.Cos(Radians(lat2))*math.Sin(dLon/2)*math.Sin(dLon/2)
	return earthRadius * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

// Segment measures distances to the line between two points on a plane that is accurate over a few hundred kilometers.
type Segment struct {
	lat1, lon1 float64
	short      bool // under a meter: distances are to the first point
	scaleX     float64
	x1, y1     float64
	dx, dy     float64
	lengthSq   float64
}

func NewSegment(lat1, lon1, lat2, lon2 float64) Segment {
	scaleX := earthRadius * math.Cos((Radians(lat1)+Radians(lat2))/2)
	s := Segment{lat1: lat1, lon1: lon1, short: Distance(lat1, lon1, lat2, lon2) < 1,
		scaleX: scaleX, x1: Radians(lon1) * scaleX, y1: Radians(lat1) * earthRadius}
	s.dx, s.dy = Radians(lon2)*scaleX-s.x1, Radians(lat2)*earthRadius-s.y1
	s.lengthSq = s.dx*s.dx + s.dy*s.dy
	return s
}

func (s *Segment) Distance(lat, lon float64) float64 {
	if s.short {
		return Distance(lat, lon, s.lat1, s.lon1)
	}
	px, py := Radians(lon)*s.scaleX-s.x1, Radians(lat)*earthRadius-s.y1
	along := 0.0
	if s.lengthSq > 0 {
		along = min(max((px*s.dx+py*s.dy)/s.lengthSq, 0), 1)
	}
	px, py = px-along*s.dx, py-along*s.dy
	return math.Sqrt(px*px + py*py)
}

// Round limits a coordinate to 8 decimals, about a millimeter. This is the precision of stored places.
func Round(degrees float64) float64 { return math.Round(degrees*1e8) / 1e8 }

// Mean averages coordinates. It handles places on both sides of the 180th meridian, where the plain average of 179 and
// -179 would be on the other side of the globe.
type Mean struct {
	n                          int
	lat, lon, east             float64
	min, max, eastMin, eastMax float64
}

func (m *Mean) Add(lat, lon float64) {
	east := lon
	if lon < 0 {
		east += 360
	}
	if m.n == 0 {
		m.min, m.max, m.eastMin, m.eastMax = lon, lon, east, east
	}
	m.n++
	m.lat, m.lon, m.east = m.lat+lat, m.lon+lon, m.east+east
	m.min, m.max = min(m.min, lon), max(m.max, lon)
	m.eastMin, m.eastMax = min(m.eastMin, east), max(m.eastMax, east)
}

func (m *Mean) Center() (lat, lon float64) {
	n := float64(m.n)
	if m.max-m.min > 180 && m.eastMax-m.eastMin <= 180 {
		return Round(m.lat / n), Round(math.Remainder(m.east/n, 360))
	}
	return Round(m.lat / n), Round(m.lon / n)
}

// MiddleLongitude is halfway between two longitudes, the short way around.
func MiddleLongitude(a, b float64) float64 {
	if math.Abs(a-b) <= 180 {
		return (a + b) / 2
	}
	return math.Remainder(a+math.Remainder(b-a, 360)/2, 360)
}

// Ring is the closed outline of an area.
type Ring struct {
	Lons, Lats               []float64
	west, east, south, north float64
}

func NewRing(lons, lats []float64) Ring {
	r := Ring{Lons: lons, Lats: lats, west: math.Inf(1), east: math.Inf(-1), south: math.Inf(1), north: math.Inf(-1)}
	for i := range lons {
		r.west, r.east = min(r.west, lons[i]), max(r.east, lons[i])
		r.south, r.north = min(r.south, lats[i]), max(r.north, lats[i])
	}
	return r
}

// Covers tells whether a point is inside the ring or on its line.
func (r *Ring) Covers(lat, lon float64) bool {
	if lon < r.west || lon > r.east || lat < r.south || lat > r.north {
		return false
	}
	inside := false
	for i := 1; i < len(r.Lons); i++ {
		x1, y1, x2, y2 := r.Lons[i-1], r.Lats[i-1], r.Lons[i], r.Lats[i]
		side := (x2-x1)*(lat-y1) - (lon-x1)*(y2-y1)
		if side == 0 && lon >= min(x1, x2) && lon <= max(x1, x2) && lat >= min(y1, y2) && lat <= max(y1, y2) {
			return true
		}
		if (y1 > lat) != (y2 > lat) && (side > 0) == (y2 > y1) {
			inside = !inside
		}
	}
	return inside
}
