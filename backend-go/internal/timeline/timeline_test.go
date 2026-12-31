package timeline

import (
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/geonames"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

func TestExplanationJSONUsesEmptyNotesAndParameters(t *testing.T) {
	stored := &reasons{Start: &reason{Code: "FIRST_POINT"}, End: &reason{Code: "MOVED_AWAY", Params: map[string]any{"speed": 9.0}}}
	for want, gap := range map[string]DataGap{
		`"explanation":{"start":{"code":"FIRST_POINT","params":{}},"notes":[],"end":{"code":"MOVED_AWAY","params":{"speed":9}}}`: {Explanation: stored},
		`"activeEditCount":0}`: {}, // nothing after the last regular field: left out when NULL
	} {
		if got, err := json.Marshal(gap); err != nil || !strings.Contains(string(got), want) {
			t.Errorf("got %s (%v), want %s", got, err, want)
		}
	}
}

func TestGapsUseZonesFromTheirNeighbors(t *testing.T) {
	start := time.Date(2025, 7, 10, 8, 0, 0, 0, time.UTC)
	kyiv := &geonames.Zone{Timezone: "Europe/Kyiv", Status: geonames.Resolved}
	warsaw := &geonames.Zone{Timezone: "Europe/Warsaw", Status: geonames.Resolved}
	sofia := &geonames.Zone{Timezone: "Europe/Sofia", Status: geonames.Resolved}
	tripEnd, stayStart := start.Add(time.Hour), start.Add(5*time.Hour)
	stayEnd := stayStart.Add(time.Hour)
	timeline := Timeline{
		Stays: []Stay{{Timestamp: stayStart, StayDuration: 3600, LocationTimezone: sofia}},
		Trips: []Trip{{Timestamp: start, TripDuration: 3600, StartLocationTimezone: kyiv, EndLocationTimezone: warsaw}},
		DataGaps: []DataGap{{StartTime: start.Add(-time.Hour), EndTime: start},
			{StartTime: tripEnd, EndTime: stayStart}, {StartTime: stayEnd, EndTime: stayEnd.Add(time.Hour)}},
	}
	timeline.gapTimezones()
	for i, want := range [][2]*geonames.Zone{{nil, kyiv}, {warsaw, sofia}, {sofia, nil}} {
		gap := timeline.DataGaps[i]
		if gap.StartLocationTimezone != want[0] || gap.EndLocationTimezone != want[1] {
			t.Errorf("gap %d: start %+v, end %+v", i, gap.StartLocationTimezone, gap.EndLocationTimezone)
		}
	}
}

func TestTripExplanationMarksStopAndArrival(t *testing.T) {
	start := time.Date(2026, 10, 8, 17, 0, 0, 0, time.UTC)
	event := explanationDetails{Kind: "TRIP", Start: start, End: start.Add(10 * time.Minute)}
	why := reasons{Start: &reason{Code: "SHORT_STOP", Params: map[string]any{"stopSeconds": float64(120)}},
		End: &reason{Code: "ARRIVAL", Params: map[string]any{"points": float64(3)}}}
	points := make([]explanationPoint, 6)
	for i, minute := range []int{0, 2, 4, 10, 12, 14} {
		points[i].Timestamp = start.Add(time.Duration(minute) * time.Minute)
	}
	event.classify(points, why, &timelineconfig.Config{})
	for i, want := range [][]string{{"SHORT_STOP"}, {"SHORT_STOP"}, {}, {"ARRIVAL"}, {"ARRIVAL"}, {"ARRIVAL"}} {
		if !slices.Equal(points[i].Reasons, want) {
			t.Errorf("point %d has reasons %v, want %v", i, points[i].Reasons, want)
		}
	}
}

func TestDataGapExplanationMarksTheEdgesAndFilteredPoints(t *testing.T) {
	start := time.Date(2026, 10, 8, 17, 0, 0, 0, time.UTC)
	end := start.Add(2 * time.Hour)
	event := explanationDetails{Kind: "DATA_GAP", Start: start, End: end, Filtered: filtered{Max: new(60.0)}}
	points := []explanationPoint{
		{Timestamp: start, Accuracy: new(5.0)},
		{Timestamp: start.Add(30 * time.Minute), Accuracy: new(400.0)},
		{Timestamp: start.Add(time.Hour), Accuracy: new(400.0)},
		{Timestamp: end, Accuracy: new(5.0)},
	}
	event.classify(points, reasons{}, &timelineconfig.Config{})
	for i, want := range []string{"BEFORE", "EVENT", "EVENT", "AFTER"} {
		if points[i].Part != want {
			t.Errorf("point %d is %q, want %q", i, points[i].Part, want)
		}
	}
	if event.Filtered.Event != 2 || event.Centre != nil || !slices.Equal(points[0].Reasons, []string{"NO_POINTS"}) ||
		!slices.Equal(points[3].Reasons, []string{"NO_POINTS"}) {
		t.Fatalf("gap classification: %+v", points)
	}
}

func TestExplanationThinningKeepsContextFilteredAndDecidingPoints(t *testing.T) {
	start := time.Date(2026, 10, 8, 17, 0, 0, 0, time.UTC)
	points := make([]explanationPoint, maxEventPoints*2+1)
	for i := range points {
		points[i] = explanationPoint{Timestamp: start.Add(time.Duration(i) * time.Second), Part: "EVENT", Used: true}
	}
	points[7].Used = false
	points[3].Reasons = []string{"ARRIVAL"}
	points[len(points)-1].Part = "AFTER"
	got := thinExplanation(points)
	if len(got) != maxEventPoints+1 || !slices.ContainsFunc(got, func(p explanationPoint) bool { return !p.Used }) ||
		!slices.ContainsFunc(got, func(p explanationPoint) bool { return slices.Contains(p.Reasons, "ARRIVAL") }) || got[len(got)-1].Part != "AFTER" {
		t.Fatalf("thinning discarded a required point or kept too many: %d", len(got))
	}
}
