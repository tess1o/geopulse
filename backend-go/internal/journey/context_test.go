package journey

import (
	"slices"
	"testing"
	"time"
)

// regular is somewhere a person is again and again. Its id is its number in this list.
type regular int64

const (
	flat regular = iota + 1
	office
	gym
	parents
	cafe
	hotel
	newFlat
)

func (r regular) key() string { return (&Stay{FavoriteID: new(int64(r))}).Key() }

// The day with number 0 is the first of 2025.
func hourOf(day, hour int) time.Time { return time.Date(2025, 1, 1+day, hour, 0, 0, 0, kyiv) }

func (r regular) stay(day, hour int, length time.Duration) Stay {
	start := hourOf(day, hour)
	return Stay{Start: start, End: start.Add(length), Latitude: 50.4 + float64(r)*0.01, Longitude: 30.5, Name: r.key(), FavoriteID: new(int64(r))}
}

func (r regular) nights(first, days int) (stays []Stay) {
	for day := range days {
		stays = append(stays, r.stay(first+day, 20, 12*time.Hour))
	}
	return stays
}

// everyday is half a year with nights at home, the office on weekdays, the gym three times a week, the parents on Sundays and a cafe on Saturdays.
func everyday() []Stay {
	const days = 180
	stays := flat.nights(0, days)
	for day := range days {
		weekday := hourOf(day, 0).Weekday()
		if weekday >= time.Monday && weekday <= time.Friday {
			stays = append(stays, office.stay(day, 9, 8*time.Hour))
		}
		switch weekday {
		case time.Monday, time.Wednesday, time.Friday:
			stays = append(stays, gym.stay(day, 18, 90*time.Minute))
		case time.Sunday:
			stays = append(stays, parents.stay(day, 12, 5*time.Hour))
		case time.Saturday:
			stays = append(stays, cafe.stay(day, 11, 2*time.Hour))
		}
	}
	return stays
}

func contextOf(days int, stays ...Stay) *Context {
	slices.SortStableFunc(stays, func(a, b Stay) int { return a.Start.Compare(b.Start) })
	return NewContext(stays, kyiv, hourOf(days, 0))
}

func TestRoutine(t *testing.T) {
	spring := hourOf(90, 12)
	c := contextOf(400, everyday()...)
	for place, want := range map[regular]bool{flat: true, office: true, gym: true, parents: true, cafe: false} {
		if got := c.IsRoutine(place.key(), spring); got != want {
			t.Errorf("place %d: routine %v", place, got)
		}
	}
	for _, day := range []int{90, 150, 20} { // in any order
		if home := c.HomeAt(hourOf(day, 0)); home == nil || home.Key != flat.key() {
			t.Errorf("home on day %d: %+v", day, home)
		}
	}
}

// Two weeks of whole days in a hotel of the same city are more time than anywhere else but at home, and yet no routine.
func TestAHotelIsNoRoutine(t *testing.T) {
	const from, days = 78, 14
	stays := slices.DeleteFunc(flat.nights(0, 180), func(s Stay) bool { return !s.Start.Before(hourOf(from, 0)) && s.Start.Before(hourOf(from+days, 0)) })
	for day := range days {
		stays = append(stays, hotel.stay(from+day, 0, 23*time.Hour))
	}
	if contextOf(400, stays...).IsRoutine(hotel.key(), hourOf(90, 12)) {
		t.Error("it is a routine")
	}
}

func TestRoutineAfterMoving(t *testing.T) {
	c := contextOf(600, append(everyday(), newFlat.nights(180, 365)...)...)
	before, after := hourOf(90, 12), hourOf(450, 12)
	if old, now := c.HomeAt(before), c.HomeAt(after); old.Key != flat.key() || now.Key != newFlat.key() {
		t.Errorf("home was %s and is %s", old.Key, now.Key)
	}
	for place, want := range map[regular]bool{newFlat: true, flat: false, office: false} {
		if got := c.IsRoutine(place.key(), after); got != want {
			t.Errorf("place %d: routine %v", place, got)
		}
	}
}
