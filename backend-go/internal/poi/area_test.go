package poi

import (
	"math"
	"testing"
)

// The length of a degree of longitude is zero at the poles, and the area must not become endless.
func TestAreasNearThePoles(t *testing.T) {
	for _, lat := range []float64{90, -90, 89.9999999, 89.99, -89.99} {
		a := around(lat, 0, 8000)
		if a.north > 90 || a.south < -90 || a.north <= a.south || a.west < -180 || a.east > 180 || a.east-a.west < 8000/111_320.0 {
			t.Errorf("%v: %+v", lat, a)
		}
	}
	if a := around(60, 30, 8000); math.Abs((a.east-a.west)/(a.north-a.south)-2) > 1e-9 {
		t.Errorf("%+v", a) // a degree is half as long there
	}
}
