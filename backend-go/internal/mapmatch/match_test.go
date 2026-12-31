package mapmatch

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
	"time"
)

var ten = time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)

func at(minutes ...float64) (points []point) {
	for i, m := range minutes {
		points = append(points, point{Time: ten.Add(time.Duration(m * float64(time.Minute))), Lat: 50 + float64(i)/1000, Lon: 30})
	}
	return points
}

func TestSplit(t *testing.T) {
	for _, c := range []struct {
		points []point
		most   int
		want   string
	}{
		{at(0, 1, 2, 3, 4), 3, "0-2 2-4"},
		{at(0, 1, 2), 3, "0-2"},
		{at(0, 1, 2, 3), 3, "0-2 2-3"},
		{at(0, 1, 11, 12), 100, "0-12"},
		{at(0, 1, 11.1, 12), 100, "0-1 11.1-12"},
		{at(0, 20, 40, 41), 100, "40-41"},
		{at(0, 20, 40), 100, ""},
		{at(0), 100, ""},
	} {
		var got string
		for i, part := range split(c.points, c.most) {
			if i > 0 {
				got += " "
			}
			got += fmt.Sprint(part[0].Time.Sub(ten).Minutes(), "-", part[len(part)-1].Time.Sub(ten).Minutes())
		}
		if got != c.want {
			t.Errorf("%d points, at most %d: got %q, want %q", len(c.points), c.most, got, c.want)
		}
	}
}

func TestProfiles(t *testing.T) {
	for movement, want := range map[string]string{"WALK": "pedestrian", "running": "pedestrian", " BICYCLE ": "bicycle", "CAR": "auto", "MOTORCYCLE": "auto", "PUBLIC_TRANSPORT": "auto",
		"TRAIN": "", "FLIGHT": "", "BOAT": "", "UNKNOWN": "", "": ""} {
		if got := profileOf(movement); got != want {
			t.Errorf("%s: %s", movement, got)
		}
	}
}

// The Java backend stores results under this hash. With another one all trips would have to be matched again.
func TestTheHashIsTheOneOfJava(t *testing.T) {
	points := []point{{ten, 50.1, 30, new(5.0)}, {ten.Add(1500 * time.Millisecond), 0.00001, 12345678, nil}, {ten.Add(1234 * time.Microsecond), -50.123456789, 30.1, new(7.25)}}
	want := func(text string) string {
		sum := sha256.Sum256([]byte(text))
		return hex.EncodeToString(sum[:])
	}
	rows := "2026-01-01T10:00:00Z|50.1|30.0|5.0\n2026-01-01T10:00:01.500Z|1.0E-5|1.2345678E7|null\n2026-01-01T10:00:00.001234Z|-50.123456789|30.1|7.25\n"
	if hashOf(points, nil) != want("maxAccuracy=null\n"+rows) || hashOf(points, new(60.0)) != want("maxAccuracy=60.0\n"+rows) {
		t.Error("the hash is another one")
	}
}

func TestProgress(t *testing.T) {
	for _, c := range []struct {
		progress
		want string
	}{
		{progress{TotalTrips: 200, ScannedTrips: 50, TotalUsers: 3, CompletedUsers: 1}, "150 25 2"},
		{progress{TotalTrips: 10, ScannedTrips: 20, TotalUsers: 1, CompletedUsers: 2}, "0 100 0"},
		{progress{TotalUsers: 2, CompletedUsers: 2}, "0 100 0"},
		{progress{TotalUsers: 2, CompletedUsers: 1}, "0 0 1"},
		{progress{}, "0 0 0"},
	} {
		c.calculate()
		if got := fmt.Sprint(c.RemainingTrips, c.Percent, c.RemainingUsers); got != c.want {
			t.Errorf("got %s, want %s", got, c.want)
		}
	}
}
