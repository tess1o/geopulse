package search

import (
	"slices"
	"time"
)

// date is a day of the calendar: midnight in UTC, so that dates can be compared.
type date struct{ time time.Time }

func dateOf(t time.Time) date {
	y, m, d := t.Date()
	return date{time.Date(y, m, d, 0, 0, 0, 0, time.UTC)}
}

// dayOf is the day in a time zone that t belongs to. When clocks go back over midnight, the new day begins with its first midnight.
func dayOf(t time.Time, zone *time.Location) date {
	day := dateOf(t.In(zone))
	if next := day.plus(1); !t.Before(next.start(zone)) {
		return next
	}
	return day
}

func (d date) plus(days int) date           { return date{d.time.AddDate(0, 0, days)} }
func (d date) before(other date) bool       { return d.time.Before(other.time) }
func (d date) String() string               { return d.time.Format(time.DateOnly) }
func (d date) compare(other date) int       { return d.time.Compare(other.time) }
func (d date) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

func (d *date) UnmarshalText(text []byte) (err error) {
	d.time, err = time.Parse(time.DateOnly, string(text))
	return err
}

// start is the first moment of the day: the first of two midnights, or the end of a gap that has swallowed midnight.
func (d date) start(zone *time.Location) time.Time {
	_, before := d.time.AddDate(0, 0, -1).In(zone).Zone()
	_, after := d.time.AddDate(0, 0, 1).In(zone).Zone()
	midnight := func(offset int) time.Time { return d.time.Add(-time.Duration(offset) * time.Second).In(zone) }
	for _, offset := range []int{before, after} {
		if _, actual := midnight(offset).Zone(); actual == offset {
			return midnight(offset).UTC()
		}
	}
	gapEnds, _ := midnight(before).ZoneBounds()
	return gapEnds.UTC()
}

// midnightChanges are the days from one to before another on which clocks go over midnight, which PostgreSQL cannot tell from their local time.
func midnightChanges(zone *time.Location, from, to date) []date {
	var days []date
	end := to.plus(1).start(zone)
	for t := from.plus(-1).start(zone).In(zone); ; {
		_, change := t.ZoneBounds()
		if change.IsZero() || !change.Before(end) {
			break
		}
		_, before := t.Zone()
		_, after := change.Zone()
		wall := func(offset int) time.Time { return change.UTC().Add(time.Duration(offset) * time.Second) }
		old, next := wall(before), wall(after)
		if before != after && (dateOf(old) != dateOf(next) || dateOf(old).time.Equal(old) || dateOf(next).time.Equal(next)) {
			days = append(days, dateOf(old), dateOf(next))
		}
		t = change
	}
	slices.SortFunc(days, date.compare)
	return slices.DeleteFunc(slices.Compact(days), func(d date) bool { return d.before(from) || !d.before(to) })
}
