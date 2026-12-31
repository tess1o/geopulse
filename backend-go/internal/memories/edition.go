package memories

import (
	"time"
)

// day is a date without a time and a zone: the number of days since 1970-01-01.
type day int

func date(year int, month time.Month, d int) day {
	return day(time.Date(year, month, d, 0, 0, 0, 0, time.UTC).Unix() / 86_400)
}

// dayOf is the date somewhere.
func dayOf(t time.Time, zone *time.Location) day { return date(t.In(zone).Date()) }

func (d day) utc() time.Time { return time.Unix(int64(d)*86_400, 0).UTC() }

// start is the first moment of the day in a time zone.
func (d day) start(zone *time.Location) time.Time {
	year, month, n := d.utc().Date()
	return time.Date(year, month, n, 0, 0, 0, 0, zone)
}

// addYears makes February 28 of the 29th where there is none.
func (d day) addYears(n int) day {
	year, month, number := d.utc().Date()
	added := date(year+n, month, number)
	if added.utc().Month() != month {
		added = date(year+n, month+1, 0)
	}
	return added
}

func (d day) String() string { return d.utc().Format(time.DateOnly) }

func (d day) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

func (d *day) UnmarshalText(text []byte) error {
	t, err := time.Parse(time.DateOnly, string(text))
	*d = date(t.Date())
	return err
}

// edition is a week of memories, named by the Sunday it begins with.
type edition day

const firstEdition = 3 // 1970-01-04

func editionOf(today day) edition { return edition(today - (today-firstEdition)%7) }

func (e edition) first() day  { return day(e) }
func (e edition) last() day   { return day(e) + 6 }
func (e edition) number() int { return (int(e) - firstEdition) / 7 }

func (e edition) has(d day) bool { return d >= e.first() && d <= e.last() }

// yearsSince returns how many years ago a date was in this week. The week may be in two years.
func (e edition) yearsSince(d day) (years int, ok bool) {
	for _, in := range []day{e.first(), e.last()} {
		if years = in.utc().Year() - d.utc().Year(); years >= 1 && e.has(d.addYears(years)) {
			return years, true
		}
	}
	return 0, false
}

// overlap is like yearsSince for some days, of which one must be in this week. It also tells whether they began in it.
func (e edition) overlap(from, to day) (years int, begins, ok bool) {
	for years = max(1, e.first().utc().Year()-to.utc().Year()); years <= e.last().utc().Year()-from.utc().Year(); years++ {
		if start := from.addYears(years); start <= e.last() && to.addYears(years) >= e.first() {
			return years, e.has(start), true
		}
	}
	return 0, false, false
}

type period struct{ from, to time.Time }

// windows are the same weeks of the years before, since the first one with data. They are wider, because it is not known yet in which time zones the user was.
func (e edition) windows(history day) (all []period) {
	const wider = 26 * time.Hour
	for years := 1; e.last().addYears(-years)+1 >= history; years++ {
		all = append(all, period{(e.first().addYears(-years) - 1).utc().Add(-wider), (e.last().addYears(-years) + 2).utc().Add(wider)})
	}
	return all
}
