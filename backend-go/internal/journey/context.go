package journey

import (
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	routineWindow = 90 * 24 * time.Hour
	routinePlaces = 3 // besides home
	routineDays   = 6 // on which one was there
	routineSpan   = 28
	secondsPerDay = 86_400
)

// Context tells what was usual for the user at a moment: where home was, and where they were all the time.
type Context struct {
	stays      []Stay
	zone       *time.Location
	Journeys   []Journey
	keys       []string
	latestEnds []time.Time // of the stays until each one
	days       [][2]int    // the first and the last of each stay

	homes    *homes
	lastHome time.Time
	home     map[int]*Place
	routine  map[int]map[string]bool
}

func NewContext(stays []Stay, zone *time.Location, observed time.Time) *Context {
	c := &Context{stays: stays, zone: zone, Journeys: Find(stays, zone, observed), home: map[int]*Place{}, routine: map[int]map[string]bool{}}
	for i := range stays {
		s := &stays[i]
		c.keys = append(c.keys, s.Key())
		end := s.End
		if i > 0 {
			end = later(end, c.latestEnds[i-1])
		}
		c.latestEnds = append(c.latestEnds, end)
		c.days = append(c.days, [2]int{dayOf(s.Start, zone), c.lastDay(s.Start, s.End)})
	}
	return c
}

// dayOf is the number of a day in a time zone.
func dayOf(t time.Time, zone *time.Location) int {
	year, month, day := t.In(zone).Date()
	return int(time.Date(year, month, day, 0, 0, 0, 0, time.UTC).Unix() / secondsPerDay)
}

func (c *Context) lastDay(start, end time.Time) int {
	if end.After(start) {
		end = end.Add(-1)
	}
	return dayOf(end, c.zone)
}

func (c *Context) startOfDay(t time.Time) time.Time {
	year, month, day := t.In(c.zone).Date()
	return time.Date(year, month, day, 0, 0, 0, 0, c.zone)
}

// HomeAt returns nil when nobody knows it.
func (c *Context) HomeAt(t time.Time) *Place {
	day := dayOf(t, c.zone)
	if home, ok := c.home[day]; ok {
		return home
	}
	start := c.startOfDay(t)
	if c.homes == nil || start.Before(c.lastHome) { // it only goes forward
		c.homes = newHomes(c.stays, c.zone)
	}
	c.lastHome = start
	c.home[day] = c.homes.at(start)
	return c.home[day]
}

// IsRoutine tells whether a place was home or one of the few where the user was regularly around that time, such as the office.
func (c *Context) IsRoutine(key string, t time.Time) bool {
	day := dayOf(t, c.zone)
	places, ok := c.routine[day]
	if !ok {
		places = c.routineAt(t)
		c.routine[day] = places
	}
	return places[key]
}

func (c *Context) routineAt(t time.Time) map[string]bool {
	type visits struct {
		key         string
		seconds     int64
		days        map[int]bool
		first, last int
	}
	at := c.startOfDay(t)
	from, to := at.Add(-routineWindow), at.Add(routineWindow)
	byKey := map[string]*visits{}
	for i := sort.Search(len(c.stays), func(i int) bool { return !c.latestEnds[i].Before(from) }); i < len(c.stays); i++ {
		s := &c.stays[i]
		if !s.Start.Before(to) {
			break
		}
		if s.End.Before(from) {
			continue
		}
		start, end, days := later(s.Start, from), earlier(s.End, to), c.days[i]
		if s.Start.Before(from) || s.End.After(to) {
			days = [2]int{dayOf(start, c.zone), c.lastDay(start, end)}
		}
		v := byKey[c.keys[i]]
		if v == nil {
			v = &visits{key: c.keys[i], days: map[int]bool{}, first: days[0], last: days[1]}
			byKey[v.key] = v
		}
		v.seconds += int64(end.Sub(start) / time.Second)
		v.first, v.last = min(v.first, days[0]), max(v.last, days[1])
		for d := days[0]; d <= days[1]; d++ {
			v.days[d] = true
		}
	}
	routine := map[string]bool{}
	if home := c.HomeAt(t); home != nil {
		routine[home.Key] = true
	}
	var regular []*visits
	for _, v := range byKey {
		if !routine[v.key] && len(v.days) >= routineDays && v.last-v.first >= routineSpan {
			regular = append(regular, v)
		}
	}
	slices.SortFunc(regular, func(a, b *visits) int {
		if a.seconds != b.seconds {
			return int(min(max(b.seconds-a.seconds, -1), 1))
		}
		return strings.Compare(a.key, b.key)
	})
	for _, v := range regular[:min(routinePlaces, len(regular))] {
		routine[v.key] = true
	}
	return routine
}
