package gps

import (
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/gpssource"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

var start = time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)

// line returns n points a minute apart, about 111 m each to the north, with one 500 m to the side.
func line(n, detour int) []PathPoint {
	points := make([]PathPoint, n)
	for i := range points {
		points[i] = PathPoint{ID: int64(i), Latitude: 50 + float64(i)*0.001, Longitude: 30, Timestamp: start.Add(time.Duration(i) * time.Minute)}
	}
	if detour >= 0 {
		points[detour].Longitude += 0.007
	}
	return points
}

func TestSimplifyKeepsShapeAndDropsPointsOutsideSpans(t *testing.T) {
	cfg := &timelineconfig.Config{PathSimplificationEnabled: true, PathSimplificationTolerance: 15}
	got := simplify(line(200, 50), []span{{Trip: true, Start: start, Duration: 99 * 60}}, cfg)
	if len(got) == 0 || len(got) > 100 || got[0].ID != 0 || got[len(got)-1].ID != 99 {
		t.Fatalf("%d points", len(got))
	}
	for _, p := range got {
		if p.ID == 50 {
			return
		}
	}
	t.Error("the detour is gone")
}

func TestSimplifyKeepsAShortSpanWhole(t *testing.T) {
	cfg := &timelineconfig.Config{PathSimplificationEnabled: true, PathSimplificationTolerance: 15, PathAdaptiveSimplification: true}
	if got := simplify(line(8, -1), []span{{Trip: true, Start: start, Duration: 7 * 60}}, cfg); len(got) != 8 {
		t.Errorf("got %d of 8 points", len(got))
	}
}

func TestSplitAtGaps(t *testing.T) {
	points := line(6, -1)
	for i := 3; i < 6; i++ {
		points[i].Timestamp = points[i].Timestamp.Add(4 * time.Hour)
	}
	got := splitAtGaps(points, 3*time.Hour)
	if len(got) != 2 || len(got[0]) != 3 || len(got[1]) != 3 {
		t.Errorf("got %v", got)
	}
	if splitAtGaps(nil, time.Hour) != nil {
		t.Error("no points, no segments")
	}
}

func TestRenderTelemetry(t *testing.T) {
	fields := []gpssource.Field{
		{Key: "door", Label: "Door", Type: "boolean", Enabled: true, ShowInGpsData: true, ShowInCurrentPopup: true, TrueValues: []string{"offen"}},
		{Key: "volt", Label: "volt", Type: "number", Unit: new("V"), Enabled: true, ShowInGpsData: true},
		{Key: "hidden", Enabled: false, ShowInGpsData: true},
	}
	gpsData, popup := render(fields, []byte(`{"volt": "12.345", "door": " Offen ", "hidden": 1, "other": 2}`))
	if len(gpsData) != 2 || len(popup) != 1 {
		t.Fatalf("got %v and %v", gpsData, popup)
	}
	if v := gpsData[0]; v.Label != "Door" || v.Value != "Yes" {
		t.Errorf("got %+v", v)
	}
	if v := gpsData[1]; v.Label != "volt" || v.Value != "12.35" || *v.Unit != "V" {
		t.Errorf("got %+v", v)
	}
	if gpsData, popup := render(fields, []byte(`{"other": 2}`)); gpsData != nil || popup != nil {
		t.Error("nothing to show must be nil")
	}
}
