package memories

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/journey"
)

const (
	awayMeters     = 50_000
	nearMeters     = 5_000         // from home is not another city, whatever its name is: providers and languages spell the same one differently
	shortCityVisit = 2 * time.Hour // at places that are not routine
	longTripMeters = 100_000
	mostPlaces     = 3
	maxGap         = 3 * 24 * time.Hour
)

// finder finds what may be remembered in the weeks of an edition.
type finder struct {
	windows    []period
	stays      []stay
	trips      []trip
	context    *journey.Context
	latest     map[string]*stay // by the key of the place
	journeys   []*candidate
	awayStays  map[*candidate][]*stay
	candidates []*candidate
}

func newFinder(windows []period, stays []stay, context *journey.Context) *finder {
	f := &finder{windows: windows, stays: stays, context: context, latest: map[string]*stay{}, awayStays: map[*candidate][]*stay{}}
	for i := range stays {
		f.latest[stays[i].place.Key()] = &stays[i]
	}
	return f
}

// inWindow tells whether something that lasts from start to end touches one of the weeks.
func (f *finder) inWindow(start, end time.Time) bool {
	if !end.After(start) {
		end = start.Add(1)
	}
	return slices.ContainsFunc(f.windows, func(w period) bool { return start.Before(w.to) && end.After(w.from) })
}

func (f *finder) inferFromStays() {
	for i := range f.context.Journeys {
		if j := &f.context.Journeys[i]; j.Destination.Key != "" && f.inWindow(j.Start, j.End) {
			f.addJourney(j)
		}
	}
	f.addCityVisits()
}

func (f *finder) periods() []period {
	all := make([]period, len(f.candidates))
	for i, c := range f.candidates {
		all[i] = period{c.start, c.end}
	}
	return all
}

func (f *finder) addJourney(j *journey.Journey) {
	d := &j.Destination
	c := newCandidate(away, j.Start.Unix(), j.Start, j.End)
	at := f.latest[d.Key]
	name, address := splitName(d.Name, at != nil && at.Personal)
	if d.City != nil && strings.TrimSpace(*d.City) != "" {
		name, address = *d.City, ""
	}
	c.headline, c.address, c.anchor = name, address, &point{d.Latitude, d.Longitude}
	c.nights, c.atLeast, c.focus = &j.Nights, j.Open, &d.Arrival
	c.weight, c.second = int64(j.Nights), round(j.Farthest)
	if at != nil {
		at.locate(c)
	}
	if c.city != "" && c.country != "" {
		c.target = cityKey(c.country, c.city)
	} else {
		c.target = "place:" + encode(d.Key)
	}
	c.fromHome = new(geo.Distance(j.Home.Latitude, j.Home.Longitude, d.Latitude, d.Longitude))
	var stays []*stay
	for i := range f.stays {
		s := &f.stays[i]
		if s.Start.Before(j.End) && s.end().After(j.Start) && s.place.Key() != j.Home.Key && geo.Distance(s.Latitude, s.Longitude, j.Home.Latitude, j.Home.Longitude) > awayMeters {
			stays = append(stays, s)
		}
	}
	f.awayStays[c] = stays
	c.places = namedPlaces(stays, c.headline)
	f.journeys = append(f.journeys, c)
	f.candidates = append(f.candidates, c)
}

// near tells whether something is so close to home that nobody goes there for a visit.
func near(home *journey.Place, latitude, longitude float64) bool {
	return home != nil && geo.Distance(home.Latitude, home.Longitude, latitude, longitude) <= nearMeters
}

// sameVisit is about the city, or about the place when no city is known.
func sameVisit(a, b *stay) bool {
	if a.hasCity() && b.hasCity() {
		return a.City == b.City && a.Country == b.Country
	}
	return !a.hasCity() && !b.hasCity() && a.place.Key() == b.place.Key()
}

// addCityVisits puts stays in the same city together that follow each other, outside of journeys.
func (f *finder) addCityVisits() {
	var run []*stay
	end := func() {
		if len(run) > 0 {
			f.addCityVisit(run)
		}
		run = nil
	}
	for i := range f.stays {
		s := &f.stays[i]
		if slices.ContainsFunc(f.journeys, func(j *candidate) bool { return j.contains(s.Start) }) {
			end()
			continue
		}
		if len(run) > 0 && (s.Start.Sub(run[len(run)-1].end()) > maxGap || !sameVisit(run[0], s)) {
			end()
		}
		run = append(run, s)
	}
	end()
}

func (f *finder) addCityVisit(run []*stay) {
	first := run[0]
	end := slices.MaxFunc(run, func(a, b *stay) int { return a.end().Compare(b.end()) }).end()
	if !f.inWindow(first.Start, end) {
		return
	}
	home := f.context.HomeAt(first.Start)
	if first.hasCity() {
		if city, country := f.homeCity(first.Start); first.City == city && first.Country == country {
			return
		}
	} else if home == nil || !first.hasName() { // only the distance tells that the user was out
		return
	}
	var seconds, notRoutine int64
	for _, s := range run {
		seconds += s.Seconds
		if !near(home, s.Latitude, s.Longitude) && !f.context.IsRoutine(s.place.Key(), s.Start) {
			notRoutine += s.Seconds
		}
	}
	if notRoutine < int64(shortCityVisit/time.Second) {
		return
	}
	c := newCandidate(cityVisit, first.ID, first.Start, end)
	c.anchor, c.focus = &point{first.Latitude, first.Longitude}, &first.Start
	if first.hasCity() {
		c.headline, c.target = first.City, cityKey(first.Country, first.City)
		c.at("", "", first.City, first.Country)
	} else {
		c.headline, c.address = splitName(first.Name, first.Personal)
		c.target = "place:" + encode(first.place.Key())
		c.at(first.placeKey(), first.Name, "", first.Country)
	}
	c.seconds, c.weight, c.notRoutine = seconds, seconds, notRoutine
	c.places = namedPlaces(run, c.headline)
	if home != nil {
		c.fromHome = new(geo.Distance(home.Latitude, home.Longitude, first.Latitude, first.Longitude))
	}
	f.candidates = append(f.candidates, c)
}

// homeCity returns "" for what is not known.
func (f *finder) homeCity(t time.Time) (city, country string) {
	if home := f.context.HomeAt(t); home != nil {
		if s := f.latest[home.Key]; s != nil {
			return s.City, s.Country
		}
	}
	return "", ""
}

// addTrips describes how the user travelled, and drops journeys that were routine and about which they have written nothing.
func (f *finder) addTrips(trips []trip, notes []noted, labels, named nameds) {
	for _, j := range f.journeys {
		var within []trip
		for _, t := range trips {
			if !t.Start.Before(j.start) && t.Start.Before(j.end) {
				within = append(within, t)
			}
		}
		j.describe(within)
		touches := func(n nameds) bool {
			return slices.ContainsFunc(n, func(one namedPeriod) bool { return j.overlaps(one.Start, one.endOr(forever)) })
		}
		marked := slices.ContainsFunc(notes, func(n noted) bool { return j.contains(n.Time) }) || touches(labels) || touches(named)
		routine := !slices.ContainsFunc(f.awayStays[j], func(s *stay) bool { return !f.context.IsRoutine(s.place.Key(), s.Start) })
		if routine && !marked {
			f.candidates = slices.DeleteFunc(f.candidates, func(c *candidate) bool { return c == j })
		}
	}
	for i := range trips {
		if t := &trips[i]; t.Meters >= longTripMeters && f.inWindow(t.Start, t.Start) && !f.isCommute(t) {
			f.addLongTrip(t)
		}
	}
}

// describe tells how far the user travelled, and how for most of it.
func (c *candidate) describe(trips []trip) {
	meters := map[string]int64{}
	for _, t := range trips {
		c.meters += t.Meters
		if t.Movement != nil {
			meters[*t.Movement] += t.Meters
		}
	}
	most := int64(-1)
	for movement, n := range meters {
		if n > most || n == most && movement > c.movement {
			c.movement, most = movement, n
		}
	}
}

func (f *finder) isCommute(t *trip) bool {
	from, to := f.before(t.Start), f.from(t.Start)
	if from == nil || to == nil || from.place.Key() == to.place.Key() {
		return false
	}
	return f.context.IsRoutine(from.place.Key(), from.Start) && f.context.IsRoutine(to.place.Key(), to.Start)
}

func (f *finder) addLongTrip(t *trip) {
	c := newCandidate(longTrip, t.ID, t.Start, t.end())
	c.anchor, c.meters, c.weight = &point{t.StartLatitude, t.StartLongitude}, t.Meters, t.Meters
	if t.Movement != nil {
		c.movement = *t.Movement
	}
	if to := f.from(t.Start); to != nil {
		name, address := splitName(to.Name, to.Personal)
		if strings.TrimSpace(to.City) != "" {
			name, address = to.City, ""
		}
		c.headline, c.address = name, address
		to.locate(c)
	}
	switch from := f.before(t.Start); {
	case c.city != "" && c.country != "":
		c.target = cityKey(c.country, c.city)
	case from != nil:
		c.target = "place:" + encode(from.place.Key())
	default:
		c.target = "place:" + encode(fmt.Sprintf("point:%d,%d", round(t.StartLatitude*100), round(t.StartLongitude*100)))
	}
	f.candidates = append(f.candidates, c)
}

func (f *finder) addNotes(notes []noted) {
	for i := range notes {
		n := &notes[i]
		c := newCandidate(note, n.ID, n.Time, n.Time)
		c.headline, c.title, c.text, c.key = firstText(n.Title, n.Snippet), n.Title, firstText(n.Snippet, n.Title), fmt.Sprint("note:", n.ID)
		if n.Latitude != nil && n.Longitude != nil {
			c.anchor = &point{*n.Latitude, *n.Longitude}
			if at := f.covering(n.Time); at != nil {
				at.locate(c)
			}
		}
		f.candidates = append(f.candidates, c)
	}
}

func (f *finder) addNamed(labels, trips nameds) {
	add := func(k kind, prefix string, n *namedPeriod) {
		c := newCandidate(k, n.ID, n.Start, n.endOr(n.Start))
		c.headline, c.key = n.Name, fmt.Sprint(prefix, n.ID)
		if k == namedTrip {
			c.labelID = n.LabelID
		}
		from := f.covering(n.Start)
		if from == nil {
			from = f.before(n.Start)
		}
		if from != nil {
			c.anchor = &point{from.Latitude, from.Longitude}
		}
		f.candidates = append(f.candidates, c)
	}
	for i := range trips {
		add(namedTrip, "trip:", &trips[i])
	}
	for i := range labels {
		add(label, "label:", &labels[i])
	}
}

// addFirstVisits leaves out the country and the city where the user lived.
func (f *finder) addFirstVisits(firsts []firstVisit) {
	for _, k := range []kind{firstCountry, firstCity} {
		for i := range firsts {
			v := &firsts[i]
			if (v.City == "") != (k == firstCountry) || !f.inWindow(v.Start, v.Start) {
				continue
			}
			city, country := f.homeCity(v.Start)
			if v.Country == country && (k == firstCountry || v.City == city) || near(f.context.HomeAt(v.Start), v.Latitude, v.Longitude) {
				continue
			}
			c := newCandidate(k, v.StayID, v.Start, v.Start)
			c.anchor, c.focus = &point{v.Latitude, v.Longitude}, &v.Start
			c.headline, c.key = v.Country, "first-country:"+encode(v.Country)
			if k == firstCity {
				c.headline, c.key = v.City, "first-city:"+encode(v.Country)+":"+encode(v.City)
			}
			c.at("", "", v.City, v.Country)
			f.candidates = append(f.candidates, c)
		}
	}
}

// covering, before and from return the last stay at a moment, the last one that began until then, and the first one that began then or later.
func (f *finder) covering(t time.Time) (found *stay) {
	for i := range f.stays {
		if s := &f.stays[i]; !s.Start.After(t) && s.end().After(t) {
			found = s
		}
	}
	return found
}

func (f *finder) before(t time.Time) *stay {
	i := slices.IndexFunc(f.stays, func(s stay) bool { return s.Start.After(t) })
	if i < 0 {
		i = len(f.stays)
	}
	if i == 0 {
		return nil
	}
	return &f.stays[i-1]
}

func (f *finder) from(t time.Time) *stay {
	if i := slices.IndexFunc(f.stays, func(s stay) bool { return !s.Start.Before(t) }); i >= 0 {
		return &f.stays[i]
	}
	return nil
}

// namedPlaces are those where the user was longest.
func namedPlaces(stays []*stay, headline string) []string {
	seconds := map[string]int64{}
	for _, s := range stays {
		if name, _ := splitName(s.Name, s.Personal); isName(s.Name, s.Personal) && !strings.EqualFold(name, headline) {
			seconds[name] += s.Seconds
		}
	}
	names := make([]string, 0, len(seconds))
	for name := range seconds {
		names = append(names, name)
	}
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(cmp.Compare(seconds[b], seconds[a]), strings.Compare(a, b)) })
	return names[:min(mostPlaces, len(names))]
}

func round(v float64) int64 { return int64(math.Floor(v + .5)) }
