package weather

import (
	"math"
	"slices"
	"testing"
	"time"
)

func TestSampleTimes(t *testing.T) {
	day := time.Date(2026, 7, 23, 0, 0, 0, 0, time.UTC)
	always := day.AddDate(100, 0, 0)
	for name, c := range map[string]struct {
		start    time.Duration
		duration time.Duration
		trip     bool
		hours    []int
	}{
		"a short stay":           {10*time.Hour + 15*time.Minute, time.Hour, false, []int{10}},
		"an hour and more":       {10 * time.Hour, 119 * time.Minute, false, []int{10}},
		"eight hours":            {0, 8 * time.Hour, false, []int{1, 3, 5, 7}},
		"a day at one place":     {0, 24 * time.Hour, false, []int{3, 9, 15, 21}},
		"a day on the road":      {0, 24 * time.Hour, true, []int{1, 4, 7, 10, 13, 16, 19, 22}},
		"no time":                {0, 0, false, nil},
		"three days on the road": {0, 72 * time.Hour, true, []int{4, 13, 22, 31, 40, 49, 58, 67}},
	} {
		var hours []int
		for _, at := range sampleTimes(day.Add(c.start), c.duration, c.trip, time.Time{}, always) {
			hours = append(hours, int(at.Sub(day).Hours()))
		}
		if !slices.Equal(hours, c.hours) {
			t.Errorf("%s: %v, want %v", name, hours, c.hours)
		}
	}
}

// A stay may last for years. Looking at a part of it gives the same as looking at all and leaving out the rest.
func TestSampleTimesOfAPart(t *testing.T) {
	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, days := range []int{1, 3, 40, 5 * 365} {
		for _, more := range []time.Duration{0, 17 * time.Minute, 5*time.Hour + 59*time.Minute + 59*time.Second} {
			duration := time.Duration(days)*24*time.Hour + more
			all := sampleTimes(start, duration, false, time.Time{}, start.AddDate(100, 0, 0))
			for _, part := range []struct{ from, to time.Duration }{{0, duration}, {duration / 3, duration / 2}, {duration / 2, duration/2 + time.Minute}, {-time.Hour, time.Hour}, {duration, duration * 2}} {
				from, to := start.Add(part.from), start.Add(part.to)
				want := slices.DeleteFunc(slices.Clone(all), func(at time.Time) bool { return at.Before(from) || at.After(to) })
				if got := sampleTimes(start, duration, false, from, to); !slices.EqualFunc(got, want, time.Time.Equal) {
					t.Errorf("%v, from %v to %v: %d times, want %d", duration, part.from, part.to, len(got), len(want))
				}
			}
		}
	}
}

func TestPirateWeather(t *testing.T) {
	got, err := pirate{}.parse([]byte(`{"latitude":50.4,"longitude":30.5,"timezone":"Europe/Kyiv","hourly":{"data":[
		{"time":1767232800,"icon":"rain","precipType":"rain","precipIntensity":1.5,"temperature":4.5,"humidity":0.81,"cloudCover":0.5,"windBearing":270},
		{"time":1767236400,"icon":"partly-cloudy-day","precipType":"none","snowIntensity":0},{"icon":"clear-day"}]}}`))
	if err != nil || len(got) != 2 {
		t.Fatal(got, err)
	}
	rain, cloudy := got[time.Unix(1767232800, 0).UTC()], got[time.Unix(1767236400, 0).UTC()]
	if *rain.code != 61 || *rain.rain != 1.5 || rain.snowfall != nil || math.Abs(*rain.humidity-81) > 1e-9 || *rain.cloudCover != 50 || *rain.temperature != 4.5 || *rain.timezone != "Europe/Kyiv" {
		t.Errorf("rain: %+v", rain)
	}
	if *cloudy.code != 2 || cloudy.rain != nil || *cloudy.snowfall != 0 || cloudy.temperature != nil {
		t.Errorf("cloudy: %+v", cloudy)
	}
	for icon, code := range map[string]int{"thunderstorm": 95, "sleet": 67, "snow": 71, "light-rain": 51, "precipitation": 61, "fog": 45, "cloudy": 3, "mostly-cloudy-night": 2, "clear-night": 0, "wind": -1} {
		if got := (&piratePoint{Icon: icon}).code(); got == nil && code != -1 || got != nil && *got != code {
			t.Errorf("%s: %v", icon, got)
		}
	}
	if _, err := (pirate{}).parse([]byte(`<html>`)); err == nil {
		t.Error("a page is no weather")
	}
}
