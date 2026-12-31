package memories

import (
	"fmt"
	"slices"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/journey"
)

const longVisit = 30 * time.Minute // a shorter one does not stand out

// findWeek tells the whole week in the last year in which something was recorded. That is for editions without a memory of their own.
// It returns nil when there is none, and whether that is because of something the user has hidden.
func findWeek(e edition, history day, zone *time.Location, stays []stay, trips []trip, known *journey.Context, rules []Rule) (c *candidate, hidden bool) {
	for years := 1; e.last().addYears(-years)+1 >= history-1; years++ {
		first, last := e.first().addYears(-years), e.last().addYears(-years)
		from, to := first.start(zone), (last + 1).start(zone)
		var out []*stay // those not at home
		recorded, partly := false, false
		for i := range stays {
			s := &stays[i]
			if !s.Start.Before(to) || !s.end().After(from) {
				continue
			}
			recorded = true
			if slices.ContainsFunc(rules, func(r Rule) bool { return r.hidesStay(s) }) {
				partly = true
			} else if home := known.HomeAt(s.Start); home == nil || home.Key != s.place.Key() {
				out = append(out, s)
			}
		}
		var travelled []trip
		for _, t := range trips {
			if !t.Start.Before(from) && t.Start.Before(to) {
				travelled = append(travelled, t)
			}
		}
		if !recorded && len(travelled) == 0 {
			continue
		}
		// A week that only looks like one at home, because the rest of it is hidden, is not told.
		if slices.ContainsFunc(rules, func(r Rule) bool { return r.hidesWeek(first, last) }) || partly && len(out) == 0 {
			hidden = true
			continue
		}
		if partly { // the distance would tell of the way to a hidden place
			travelled = nil
		}
		c := newCandidate(week, int64(first), from.UTC(), to.UTC())
		c.key, c.zone, c.first, c.last, c.yearsAgo, c.startsInWeek, c.qualifies = weekKey(first), zone, first, last, years, true, true
		c.describe(travelled)
		c.describeWeek(out, known, zone)
		return c, hidden
	}
	return nil, hidden
}

func (c *candidate) describeWeek(out []*stay, known *journey.Context, zone *time.Location) {
	places := map[string]bool{}
	var longest *stay
	for _, s := range out {
		places[s.place.Key()] = true
		if home := known.HomeAt(s.Start); home != nil {
			if far := geo.Distance(home.Latitude, home.Longitude, s.Latitude, s.Longitude); c.fromHome == nil || far > *c.fromHome {
				c.fromHome = &far
			}
		}
		if s.hasName() && s.Seconds >= int64(longVisit/time.Second) && (longest == nil || s.Seconds > longest.Seconds) && !known.IsRoutine(s.place.Key(), s.Start) {
			longest = s
		}
	}
	c.placeCount = new(len(places))
	name := ""
	if longest != nil {
		name, _ = splitName(longest.Name, longest.Personal)
		c.longest = &visit{name, longest.Seconds / 60, dayOf(longest.Start, zone)}
		c.at(longest.placeKey(), name, "", "")
	}
	c.places = namedPlaces(out, name)
}

func weekKey(first day) string { return fmt.Sprint("week:", first) }

func (r *Rule) hidesStay(s *stay) bool {
	switch r.Kind {
	case "PLACE":
		return r.SubjectKey == s.placeKey()
	case "CITY":
		return s.City != "" && s.Country != "" && r.SubjectKey == cityKey(s.Country, s.City)
	case "COUNTRY":
		return s.Country != "" && r.SubjectKey == countryKey(s.Country)
	}
	return false
}

// hidesWeek is also about days of a hidden event, because the week would name its places.
func (r *Rule) hidesWeek(first, last day) bool {
	switch r.Kind {
	case "MEMORY":
		return r.SubjectKey == weekKey(first)
	case "EVENT", "DATES":
		return r.DateFrom != nil && r.DateTo != nil && *r.DateFrom <= last && *r.DateTo >= first
	}
	return false
}
