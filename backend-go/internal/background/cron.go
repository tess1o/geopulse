package background

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Schedule is a cron expression as Quartz and the Java backend write it: second, minute, hour, day of the month, month and
// day of the week, for example "0 0 3 1 * ?" for three o'clock on the first of every month.
type Schedule struct {
	seconds, minutes, hours, days, months, weekdays []bool // by number; nil is for any
}

var (
	monthNames   = []string{"", "JAN", "FEB", "MAR", "APR", "MAY", "JUN", "JUL", "AUG", "SEP", "OCT", "NOV", "DEC"}
	weekdayNames = []string{"", "SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"}
)

// ParseSchedule returns nil for "off" and "disabled".
func ParseSchedule(text string) (*Schedule, error) {
	if text = strings.TrimSpace(text); text == "off" || text == "disabled" {
		return nil, nil
	}
	fields := strings.Fields(text)
	if len(fields) != 6 && !(len(fields) == 7 && fields[6] == "*") {
		return nil, fmt.Errorf("%q must have six parts: second, minute, hour, day, month, weekday", text)
	}
	s := &Schedule{}
	for i, f := range []struct {
		set         *[]bool
		least, most int
		names       []string
	}{{&s.seconds, 0, 59, nil}, {&s.minutes, 0, 59, nil}, {&s.hours, 0, 23, nil}, {&s.days, 1, 31, nil}, {&s.months, 1, 12, monthNames}, {&s.weekdays, 1, 7, weekdayNames}} {
		set, err := parseField(fields[i], f.least, f.most, f.names)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", text, err)
		}
		*f.set = set
	}
	if s.Next(time.Now()).IsZero() {
		return nil, fmt.Errorf("%q never happens", text)
	}
	return s, nil
}

func parseField(text string, least, most int, names []string) ([]bool, error) {
	if text == "*" || text == "?" {
		return nil, nil
	}
	set := make([]bool, most+1)
	number := func(text string) (int, error) {
		n := slices.Index(names, strings.ToUpper(text))
		if n < 0 {
			var err error
			if n, err = strconv.Atoi(text); err != nil {
				return 0, fmt.Errorf("cannot read %q", text)
			}
		}
		if n < least || n > most {
			return 0, fmt.Errorf("%s is not between %d and %d", text, least, most)
		}
		return n, nil
	}
	for part := range strings.SplitSeq(text, ",") {
		span, stepText, stepped := strings.Cut(part, "/")
		first, last, step := least, most, 1
		var err error
		if stepped {
			if step, err = strconv.Atoi(stepText); err != nil || step < 1 {
				return nil, fmt.Errorf("cannot read %q", part)
			}
		}
		if span != "*" {
			from, to, isRange := strings.Cut(span, "-")
			if first, err = number(from); err != nil {
				return nil, err
			}
			if isRange {
				if last, err = number(to); err != nil {
					return nil, err
				}
			} else if !stepped {
				last = first
			}
		}
		for n := first; n <= last; n += step {
			set[n] = true
		}
	}
	return set, nil
}

// Next returns the first moment after t, or the zero time when there is none within five years.
func (s *Schedule) Next(t time.Time) time.Time {
	has := func(set []bool, n int) bool { return set == nil || set[n] }
	end := t.AddDate(5, 0, 0)
	t = t.Truncate(time.Second).Add(time.Second)
	for t.Before(end) {
		switch {
		case !has(s.months, int(t.Month())):
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, t.Location())
		case !has(s.days, t.Day()) || !has(s.weekdays, int(t.Weekday())+1):
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, t.Location())
		case !has(s.hours, t.Hour()):
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, t.Location())
		case !has(s.minutes, t.Minute()):
			t = t.Truncate(time.Minute).Add(time.Minute)
		case !has(s.seconds, t.Second()):
			t = t.Add(time.Second)
		default:
			return t
		}
	}
	return time.Time{}
}

// At runs work at the times of a schedule. Without a schedule it does nothing. Errors are logged.
func (g *Group) At(name string, s *Schedule, work func(context.Context) error) {
	if s == nil {
		return
	}
	g.Go(func(ctx context.Context) {
		for next := s.Next(time.Now()); !next.IsZero(); next = s.Next(time.Now()) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Until(next)):
			}
			if g.Ready(ctx) != nil {
				return
			}
			if err := work(ctx); err != nil && ctx.Err() == nil {
				slog.Error("background job failed", "job", name, "error", err)
			}
		}
	})
}
