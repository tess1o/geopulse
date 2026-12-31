package journey

import (
	"fmt"
	"math/rand"
	"slices"
	"testing"
	"time"
)

var (
	kyiv, _ = time.LoadLocation("Europe/Kyiv")
	now     = at("2027-01-01T00:00:00Z")
)

const day = 24 * time.Hour

func at(text string) time.Time {
	t, err := time.Parse(time.RFC3339, text)
	if err != nil {
		panic(err)
	}
	return t
}

func stay(start time.Time, length time.Duration, lat, lon float64, name string) Stay {
	return Stay{Start: start, End: start.Add(length), Latitude: lat, Longitude: lon, Name: name}
}

func home(start string, length time.Duration) Stay {
	s := stay(at(start), length, 50.4501, 30.5234, "Home")
	s.FavoriteID = new(int64(10))
	return s
}

func lviv(start string, length time.Duration) Stay {
	s := stay(at(start), length, 49.8397, 24.0297, "Hotel Lviv")
	s.GeocodingID, s.City = new(int64(1)), new("Lviv")
	return s
}

func krakow(start string, length time.Duration) Stay {
	return stay(at(start), length, 50.0647, 19.9450, "Krakow")
}

// draw shows journeys in lines: "from > to (open), nights at destination of nights: start - end".
func draw(journeys []Journey) (lines []string) {
	for _, j := range journeys {
		open := ""
		if j.Open {
			open = " (open)"
		}
		lines = append(lines, fmt.Sprintf("%s > %s%s, %d of %d: %s - %s", j.Home.Name, j.Destination.Name, open, j.Destination.Nights, j.Nights, j.Start.Format("01-02T15"), j.End.Format("01-02T15")))
	}
	return lines
}

func TestFind(t *testing.T) {
	for _, c := range []struct {
		name  string
		stays []Stay
		now   time.Time
		want  string
	}{
		{"between two stays at home", []Stay{home("2026-07-01T00:00:00Z", 31*day), lviv("2026-08-01T09:00:00Z", 46*time.Hour), krakow("2026-08-03T10:00:00Z", 15*time.Hour),
			lviv("2026-08-04T01:30:00Z", 6*time.Hour), home("2026-08-05T09:00:00Z", 5*day)}, now, "[Home > Hotel Lviv, 2 of 3: 08-01T00 - 08-05T09]"},
		{"a day out", []Stay{home("2026-07-01T00:00:00Z", 31*day), lviv("2026-08-01T09:00:00Z", 10*time.Hour), home("2026-08-01T22:00:00Z", 5*day)}, now, "[Home > Hotel Lviv, 0 of 0: 08-01T00 - 08-01T22]"},
		{"a day where the data ends", []Stay{home("2026-07-01T00:00:00Z", 31*day), lviv("2026-08-01T09:00:00Z", 10*time.Hour)}, now, "[]"},
		{"home after a gap", []Stay{home("2026-01-01T00:00:00Z", 74*day), lviv("2026-05-27T15:00:00Z", 40*time.Hour), home("2026-05-29T12:00:00Z", 90*day)}, now, "[Home > Hotel Lviv, 2 of 2: 05-26T15 - 05-29T12]"},
		{"a gap ends a journey", []Stay{home("2026-01-01T00:00:00Z", 120*day), lviv("2026-05-01T09:00:00Z", 2*day), krakow("2026-05-24T09:00:00Z", 2*day), home("2026-05-26T12:00:00Z", 120*day)}, now,
			"[Home > Hotel Lviv (open), 2 of 2: 05-01T00 - 05-03T09 Home > Krakow, 2 of 2: 05-23T09 - 05-26T12]"},
		{"no home", []Stay{lviv("2026-08-01T09:00:00Z", 3*day)}, now, "[]"},
		{"a long holiday", []Stay{home("2026-04-01T00:00:00Z", 91*day), lviv("2026-07-01T09:00:00Z", 40*day), home("2026-08-10T12:00:00Z", 90*day)}, now, "[Home > Hotel Lviv, 40 of 40: 07-01T00 - 08-10T12]"},
		{"still away", []Stay{home("2026-10-01T00:00:00Z", 20*day), lviv("2026-10-21T09:00:00Z", 10*day)}, at("2026-10-25T00:00:00Z"), "[Home > Hotel Lviv (open), 3 of 3: 10-21T00 - 10-25T00]"},
		{"nothing", nil, now, "[]"},
	} {
		if got := fmt.Sprint(draw(Find(c.stays, kyiv, c.now))); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

func TestDestination(t *testing.T) {
	j := Find([]Stay{home("2026-07-01T00:00:00Z", 31*day), lviv("2026-08-01T09:00:00Z", 46*time.Hour), krakow("2026-08-03T10:00:00Z", 10*time.Hour), home("2026-08-05T09:00:00Z", 5*day)}, kyiv, now)[0]
	if d := j.Destination; *d.City != "Lviv" || !d.Arrival.Equal(at("2026-08-01T09:00:00Z")) || !d.Departure.Equal(at("2026-08-03T07:00:00Z")) {
		t.Errorf("got %+v", d)
	}
	if j.Farthest < 700_000 {
		t.Errorf("Krakow is farther than Lviv: %v", j.Farthest)
	}
	if !j.Contains(j.Start) || j.Contains(j.End) || j.Overlaps(j.End, j.End.Add(day)) || !j.Overlaps(j.Start.Add(-day), j.Start.Add(1)) {
		t.Error("a journey ends before the next stay at home begins")
	}
}

// evenings returns a stay of 14 hours for each night.
func evenings(from, to string, where func(night time.Time) Stay) (stays []Stay) {
	for night := at(from); night.Before(at(to)); night = night.Add(day) {
		s := where(night)
		s.Start, s.End = night, night.Add(14*time.Hour)
		stays = append(stays, s)
	}
	return stays
}

func TestMoving(t *testing.T) {
	flat := lviv("2025-07-01T17:00:00Z", 0)
	flat.GeocodingID, flat.FavoriteID, flat.Name, flat.Latitude = nil, new(int64(20)), "Flat Lviv", 49.8419
	stays := append(evenings("2025-01-01T17:00:00Z", "2025-07-01T17:00:00Z", func(time.Time) Stay { return home("2025-01-01T17:00:00Z", 0) }),
		evenings("2025-07-01T17:00:00Z", "2026-07-01T17:00:00Z", func(night time.Time) Stay {
			if weekend := at("2026-01-16T17:00:00Z"); !night.Before(weekend) && night.Before(weekend.Add(2*day)) {
				return krakow("2026-01-16T17:00:00Z", 0)
			}
			return flat
		})...)
	if got, want := fmt.Sprint(draw(Find(stays, kyiv, now))), "[Flat Lviv > Krakow, 2 of 2: 01-16T07 - 01-18T17]"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestMonthAway(t *testing.T) {
	stays := evenings("2026-01-01T17:00:00Z", "2026-07-30T17:00:00Z", func(night time.Time) Stay {
		if left := at("2026-04-01T17:00:00Z"); !night.Before(left) && night.Before(left.Add(30*day)) {
			return lviv("2026-04-01T17:00:00Z", 0)
		}
		return home("2026-01-01T17:00:00Z", 0)
	})
	if got, want := fmt.Sprint(draw(Find(stays, kyiv, now))), "[Home > Hotel Lviv, 30 of 30: 04-01T07 - 05-01T17]"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestSummarize(t *testing.T) {
	stays := []Stay{home("2026-07-01T00:00:00Z", 31*day), lviv("2026-08-01T09:00:00Z", 2*day), home("2026-08-03T12:00:00Z", 5*day)}
	s := Summarize(stays, at("2026-08-01T00:00:00Z"), at("2026-08-04T00:00:00Z"), kyiv)
	if s.Home.Name != "Home" || s.Nights != 2 || s.Destination.Name != "Hotel Lviv" {
		t.Errorf("got %+v", s)
	}
	if s := Summarize(nil, at("2026-08-01T00:00:00Z"), at("2026-08-04T00:00:00Z"), kyiv); s.Home != nil || s.Destination != nil {
		t.Errorf("without stays: %+v", s)
	}
}

// The window that moves along finds the same home as looking at all stays each time.
func TestHomesAgreeWithScan(t *testing.T) {
	compared := 0
	for seed := range int64(60) {
		random := rand.New(rand.NewSource(seed))
		stays := randomStays(random)
		h := newHomes(stays, kyiv)
		isAway := make([]bool, len(stays))
		for moment := stays[0].Start.Add(-time.Duration(random.Intn(120)) * day); moment.Before(stays[len(stays)-1].End.Add(120 * day)); {
			got, want := h.at(moment), scan(stays, isAway, moment)
			if (got == nil) != (want == nil) || got != nil && *got != *want {
				t.Fatalf("seed %d at %s: got %+v, want %+v", seed, moment, got, want)
			}
			if want != nil {
				compared++
			}
			if random.Intn(4) == 0 {
				first := random.Intn(len(stays))
				for i := first; i < min(len(stays), first+1+random.Intn(4)); i++ {
					isAway[i] = true
					h.markAway(i)
				}
			}
			if random.Intn(4) != 0 {
				moment = moment.Add(time.Duration(random.Intn(4*24*60)) * time.Minute)
			}
		}
	}
	if compared < 1000 {
		t.Errorf("only %d homes were compared", compared)
	}
}

// randomStays are at six places. Some are long, empty, or overlap.
func randomStays(random *rand.Rand) (stays []Stay) {
	start := at("2025-01-01T00:00:00Z").Add(time.Duration(random.Intn(100_000)) * time.Minute)
	for i := range 20 + random.Intn(200) {
		length := time.Duration(8*3600+random.Intn(8*3600)) * time.Second
		switch random.Intn(5) {
		case 0:
			length = 0
		case 1:
			length = time.Duration(random.Intn(4*3600)) * time.Second
		case 2:
			length = time.Duration(random.Intn(3*86400)) * time.Second
		case 3:
			length = time.Duration(random.Intn(40*86400)) * time.Second
		}
		where := random.Intn(6)
		s := stay(start, length, 50+float64(where)+random.Float64()*0.001, 30+float64(where), fmt.Sprint("Place ", where, " #", i))
		if where < 3 {
			s.FavoriteID = new(int64(where))
		} else if where < 5 {
			s.GeocodingID = new(int64(where))
		}
		stays = append(stays, s)
		if random.Intn(6) == 0 {
			start = start.Add(time.Duration(random.Int63n(int64(max(time.Second, length)))))
		} else {
			start = start.Add(length + time.Duration(random.Intn(86400))*time.Second)
		}
	}
	slices.SortStableFunc(stays, func(a, b Stay) int { return a.Start.Compare(b.Start) })
	return stays
}

func scan(stays []Stay, isAway []bool, t time.Time) *Place {
	from, to := t.Add(-homeWindow), t.Add(homeWindow)
	var keys []string
	count, latest := map[string]int{}, map[string]Stay{}
	for i, s := range stays {
		if isAway[i] || !s.Start.Before(to) || s.End.Before(from) {
			continue
		}
		if _, known := latest[s.Key()]; !known {
			keys = append(keys, s.Key())
		}
		count[s.Key()] += nights(later(s.Start, from), earlier(s.End, to), kyiv)
		latest[s.Key()] = s
	}
	var home *Place
	most := 0
	for _, key := range keys {
		if count[key] > most {
			most, home = count[key], &Place{key, latest[key].Name, latest[key].Latitude, latest[key].Longitude}
		}
	}
	return home
}

func TestNights(t *testing.T) {
	for _, c := range []struct {
		start, end string
		want       int
	}{
		{"2026-08-01T00:00:00Z", "2026-08-01T00:00:01Z", 1}, // exactly three in Kyiv
		{"2026-08-01T00:00:01Z", "2026-08-02T00:00:00Z", 0},
		{"2026-08-01T00:00:01Z", "2026-08-02T00:00:01Z", 1},
		{"2026-08-01T00:00:00Z", "2026-08-01T00:00:00Z", 0},
		{"2026-07-31T20:00:00Z", "2026-08-10T20:00:00Z", 10},
	} {
		if got := nights(at(c.start), at(c.end), kyiv); got != c.want {
			t.Errorf("%s to %s: got %d, want %d", c.start, c.end, got, c.want)
		}
	}
}
