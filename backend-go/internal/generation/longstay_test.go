package generation

import (
	"math"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
)

// A tracker that lies at home for years must not fill the memory: a stay with 2.5 million points ended a container with 512 MiB.
func TestALongStayKeepsOnlyWhatItNeeds(t *testing.T) {
	const many = 100_000
	cfg := detectorOptions()
	garden := Area{ID: 1, Ring: geo.NewRing([]float64{23.99, 24.01, 24.01, 23.99, 23.99}, []float64{49.79, 49.79, 49.81, 49.81, 49.79}), Till: math.MaxInt64}
	for name, c := range map[string]struct {
		areas  []Area
		far    int // the point that is far from the others, but in the area
		inArea bool
		most   int
	}{
		"anywhere":           {nil, -1, false, 2},
		"in an area":         {[]Area{garden}, -1, false, 2},
		"walk in the garden": {[]Area{garden}, many / 2, true, 2},
	} {
		d := NewDetector(cfg, c.areas)
		var lat, lon float64
		for i := range many {
			p := Point{ID: int64(i), Time: Micros(i) * 30 * second, Lat: 49.8 + 1e-5*math.Sin(float64(i)), Lon: 24 + 1e-5*math.Cos(float64(i)), Accuracy: 5}
			if i == c.far {
				p.Lat += .005 // 550 m
			}
			lat, lon = lat+p.Lat/many, lon+p.Lon/many
			d.Add(p)
		}
		if len(d.points) > c.most {
			t.Errorf("%s: keeps %d points", name, len(d.points))
		}
		events := d.Finish()
		if len(events) != 1 || events[0].Kind != Stay || events[0].Start != 0 || events[0].End != (many-1)*30*second || math.Abs(events[0].Lat-lat) > 1e-7 || math.Abs(events[0].Lon-lon) > 1e-7 {
			t.Fatalf("%s: got %+v", name, events)
		}
		found := false
		for _, note := range events[0].Explanation.Notes {
			found = found || note.Code == "FAVORITE_AREA"
		}
		if found != c.inArea {
			t.Errorf("%s: notes %+v", name, events[0].Explanation.Notes)
		}
	}
}
