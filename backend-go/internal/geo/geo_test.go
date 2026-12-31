package geo

import (
	"math"
	"math/rand"
	"testing"
)

func TestMean(t *testing.T) {
	r := rand.New(rand.NewSource(642))
	var mean Mean
	var lat, lon float64
	for i := range 1024 {
		a, b := r.Float64()*160-80, r.Float64()*170 // in one half of the world
		mean.Add(a, b)
		lat, lon = lat+a, lon+b
		n := float64(i + 1)
		if gotLat, gotLon := mean.Center(); gotLat != Round(lat/n) || gotLon != Round(lon/n) {
			t.Fatalf("after %d: %v %v, want %v %v", i, gotLat, gotLon, lat/n, lon/n)
		}
	}
	mean = Mean{}
	mean.Add(10, 179)
	mean.Add(12, -178)
	if lat, lon := mean.Center(); lat != 11 || lon != -179.5 {
		t.Errorf("across the 180th meridian: %v %v", lat, lon)
	}
}

func TestDistance(t *testing.T) {
	if d := Distance(0, 0, 0, 1); math.Abs(d-111_195) > 1 {
		t.Errorf("a degree is %v m", d)
	}
	if d := Distance(0, 179.5, 0, -179.5); math.Abs(d-111_195) > 1 {
		t.Errorf("across the 180th meridian: %v m", d)
	}
}
