package digest

import (
	"bytes"
	"os"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/statistics"
)

func example() *Digest {
	charts := map[string]statistics.Chart{
		"CAR":  {Labels: []string{"08/03", "08/10"}, Data: []float64{100, 200}, SortKeys: []string{"2026-08-03", "2026-08-10"}},
		"WALK": {Labels: []string{"08/10", "08/17"}, Data: []float64{4, 12}, SortKeys: []string{"2026-08-10", "2026-08-17"}}}
	return &Digest{Period: Period{2026, new(8)}, Metrics: Metrics{Distance: 617_000, Trips: 123, ActiveDays: 30, Cities: 4, Car: 574_000, Walk: 42_000},
		Highlights: Highlights{LongestTrip: &LongestTrip{Distance: 120_000, Date: time.Date(2026, 8, 4, 22, 0, 0, 0, time.UTC)}, MostVisited: &MostVisited{"Парк Шевченка", 7}, BusiestDay: &BusiestDay{time.Date(2026, 8, 4, 22, 0, 0, 0, time.UTC), 9, 5000}},
		TopPlaces:  []statistics.Place{{Name: "Парк Шевченка", Visits: 7}, {Name: "天安门 🎉\nand a very long name of a place", Visits: 2}},
		Activity:   Activity{charts}, Milestones: milestonesOf(Metrics{Distance: 617_000, Trips: 123, ActiveDays: 30}, 12, 120_000, true)}
}

func TestDraw(t *testing.T) {
	kyiv, _ := time.LoadLocation("Europe/Kyiv")
	for name, c := range map[string]struct {
		digest *Digest
		pages  int
	}{"full": {example(), 2}, "empty": {&Digest{Period: Period{Year: 2026}}, 1}} {
		file, err := draw(c.digest, &reader{Zone: kyiv, DateFormat: "DMY_DOT"}, nil)
		if err != nil {
			t.Fatal(name, err)
		}
		if pages := bytes.Count(file, []byte("/Type /Page\n")); !bytes.HasPrefix(file, []byte("%PDF-")) || pages != c.pages || len(file) > 200_000 {
			t.Errorf("%s: %d pages, %d bytes", name, pages, len(file))
		}
		if dir := os.Getenv("KEEP_PDF"); dir != "" { // to look at
			if err := os.WriteFile(dir+"/"+name+".pdf", file, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestAmountsAndDates(t *testing.T) {
	r := report{who: &reader{Zone: time.UTC}}
	day := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	for format, want := range map[string]string{"DMY_DOT": "04.11.2026", "DMY": "04/11/2026", "YMD": "2026-11-04", "MDY": "11/04/2026", "": "11/04/2026"} {
		if r.who.DateFormat = format; r.date(day) != want {
			t.Errorf("%s: got %s, want %s", format, r.date(day), want)
		}
	}
	for meters, want := range map[float64]string{0: "0.0 km", 99_940: "99.9 km", 617_000: "617 km", 100_500: "101 km"} {
		if got := r.distance(meters); got != want {
			t.Errorf("%v: got %s, want %s", meters, got, want)
		}
	}
	r.who.Miles = true
	if got := r.distance(16_093.44); got != "10.0 mi" {
		t.Errorf("got %s", got)
	}
	if got := shorten("Парк Шевченка", 5); got != "Парк…" {
		t.Errorf("got %s", got)
	}
}
