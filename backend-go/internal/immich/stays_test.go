package immich

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

const (
	latA, lonA = 50.45, 30.52
	latB, lonB = 50.50, 30.60
)

func taken(clock string) time.Time {
	t, err := time.Parse("2006-01-02 15:04", "2015-06-01 "+clock)
	if err != nil {
		panic(err)
	}
	return t
}

func TestStaysOfPhotos(t *testing.T) {
	at := func(id, clock string, lat, lon float64) located { return located{id, taken(clock), lat, lon} }
	for name, c := range map[string]struct {
		photos   []located
		shortest time.Duration
		want     string // from, to and the photos of each stay
	}{
		"one photo":                     {[]located{at("a", "10:00", latA, lonA)}, shortestStay, "10:00-10:15 a"},
		"the user wants longer stays":   {[]located{at("a", "10:00", latA, lonA)}, 30 * time.Minute, "10:00-10:30 a"},
		"near each other, any order":    {[]located{at("b", "11:30", latA+0.0004, lonA), at("a", "10:00", latA, lonA), at("c", "12:10", latA+0.0008, lonA)}, shortestStay, "10:00-12:10 a b c"},
		"two and a half hours between":  {[]located{at("a", "10:00", latA, lonA), at("b", "12:30", latA, lonA)}, shortestStay, "10:00-10:15 a, 12:30-12:45 b"},
		"exactly two hours between":     {[]located{at("a", "10:00", latA, lonA), at("b", "12:00", latA, lonA)}, shortestStay, "10:00-12:00 a b"},
		"a gap is left before the next": {[]located{at("a", "10:00", latA, lonA), at("b", "10:12", latB, lonB)}, shortestStay, "10:00-10:06 a, 10:12-10:27 b"},
		"not shorter than its photos":   {[]located{at("a", "10:00", latA, lonA), at("b", "10:02", latB, lonB)}, shortestStay, "10:00-10:00 a, 10:02-10:17 b"},
	} {
		var got []string
		for _, s := range group(c.photos, c.shortest) {
			got = append(got, s.Start.Format("15:04")+"-"+s.End.Format("15:04")+" "+strings.Join(s.Photos, " "))
		}
		if text := strings.Join(got, ", "); text != c.want {
			t.Errorf("%s: got %s, want %s", name, text, c.want)
		}
	}
	middle := group([]located{at("a", "10:00", latA, lonA), at("b", "11:00", latA+0.0008, lonA)}, shortestStay)
	if len(middle) != 1 || math.Abs(middle[0].Lat-latA-0.0004) > 1e-9 {
		t.Errorf("got %+v", middle)
	}
}

func TestPointsOfAStay(t *testing.T) {
	times := func(from, to string) (texts []string) {
		for _, at := range (&Stay{Start: taken(from), End: taken(to)}).Times() {
			texts = append(texts, at.Format("15:04"))
		}
		return texts
	}
	if got := fmt.Sprint(times("10:00", "10:15"), times("10:00", "10:06"), times("10:00", "10:00")); got != "[10:00 10:05 10:10 10:15] [10:00 10:05 10:06] [10:00]" {
		t.Error(got)
	}
	kyiv := time.FixedZone("", 3*3600)
	if got := fmt.Sprint((&Stay{Start: taken("23:30"), End: taken("23:45")}).days(kyiv), (&Stay{Start: taken("20:50"), End: taken("21:05")}).days(kyiv)); got != "[2015-06-02] [2015-06-01 2015-06-02]" {
		t.Error(got)
	}
}

func TestPhotosThatMakeNoStay(t *testing.T) {
	photo := func(change func(*asset)) asset {
		a := asset{ID: "x", Type: "IMAGE", OwnerID: "me", CreatedAt: new(taken("10:00")), Exif: &exif{Latitude: new(latA), Longitude: new(lonA)}}
		change(&a)
		return a
	}
	assets := []asset{
		photo(func(a *asset) { a.Type = "VIDEO" }), photo(func(a *asset) { a.OwnerID = "somebody" }), photo(func(a *asset) { a.Archived = true }), photo(func(a *asset) { a.Visibility = "locked" }),
		photo(func(a *asset) { a.CreatedAt = nil }), photo(func(a *asset) { a.Exif = nil }), photo(func(a *asset) { a.Exif = &exif{Latitude: new(0.0), Longitude: new(0.0)} }),
		photo(func(a *asset) { a.ID, a.Visibility = "good", "timeline" }), photo(func(a *asset) { a.ID, a.Type, a.OwnerID = "also good", "", "" }),
	}
	var p Plan
	photos := p.usable(assets, "me")
	if len(photos) != 2 || photos[0].id != "good" || p.Skipped != (Skipped{NotAnImage: 1, NotOwned: 1, Hidden: 2, NoTime: 1, NoLocation: 2}) {
		t.Errorf("got %+v, skipped %+v", photos, p.Skipped)
	}
}
