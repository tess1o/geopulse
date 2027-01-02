package digest

import (
	"cmp"
	"context"
	"math"
	"slices"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/gps"
	"github.com/tess1o/geopulse/backend-go/internal/journey"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

const (
	maxPathPoints  = 1000 // of a chapter
	maxStayGap     = 12 * time.Hour
	daysPerChapter = 7                   // of a month; a year has a chapter for each month
	homeLookback   = 90 * 24 * time.Hour // home follows from the nights around a departure, and a journey may end after the period
)

// Replay is a film of a period, with at most one journey or trip for each of its parts.
//
//openapi:schema DigestReplay
type Replay struct {
	Year  int       `json:"year"`
	Month *int      `json:"month"`
	Trips []Chapter `json:"trips"`
}

// Chapter is a trip of the timeline (TRIP), or several of them (JOURNEY): those of a planned trip or of a time away from home.
//
//openapi:schema DigestReplayTrip
type Chapter struct {
	Kind           string       `json:"kind"`
	ID             int64        `json:"id"` // of the longest trip
	Start          time.Time    `json:"startTime"`
	End            time.Time    `json:"endTime"`
	Seconds        int64        `json:"tripDuration"`
	Distance       int64        `json:"distanceMeters"`
	MovementType   *string      `json:"movementType"`
	StartLatitude  float64      `json:"startLatitude"`
	StartLongitude float64      `json:"startLongitude"`
	EndLatitude    float64      `json:"endLatitude"`
	EndLongitude   float64      `json:"endLongitude"`
	Path           []PathPoint  `json:"path"`
	Name           *string      `json:"name"`
	Legs           int          `json:"legCount"`
	Origin         *string      `json:"originName"`
	Destination    *string      `json:"destinationName"`
	Nights         int          `json:"nightsAway"`
	Place          *Destination `json:"destination"`
	ArrivalIndex   *int         `json:"arrivalPathIndex"`
	DepartureIndex *int         `json:"departurePathIndex"`
}

//
//openapi:schema DigestReplayDestination
type Destination struct {
	Name      string    `json:"name"`
	City      *string   `json:"city"`
	Latitude  float64   `json:"latitude"`
	Longitude float64   `json:"longitude"`
	Nights    int       `json:"nights"`
	Arrival   time.Time `json:"arrivalTime"`
	Departure time.Time `json:"departureTime"`
}

//
//openapi:schema DigestReplayPathPoint
type PathPoint struct {
	Latitude  float64    `json:"latitude"`
	Longitude float64    `json:"longitude"`
	Altitude  pg.Float   `json:"altitude"`
	Timestamp *time.Time `json:"timestamp"` // nil in a journey, which is shown by distance
	Break     bool       `json:"breakBefore"`
}

func (s *Service) Replay(ctx context.Context, userID uuid.UUID, p Period) (*Replay, error) {
	db := store{s.db, userID}
	who, err := db.reader(ctx)
	if err != nil {
		return nil, err
	}
	f := film{store: db, legs: s.legs, zone: who.Zone}
	from, next := p.days(who.Zone)
	if f.stays, err = db.stays(ctx, from.Add(-homeLookback), next.Add(homeLookback)); err != nil {
		return nil, err
	}
	trips, err := db.trips(ctx, from, next)
	if err != nil {
		return nil, err
	}
	named, err := db.named(ctx, from, next)
	if err != nil {
		return nil, err
	}
	part := func(t time.Time) int { return int(t.In(who.Zone).Month()) }
	if p.Month != nil {
		part = func(t time.Time) int { return (t.In(who.Zone).Day() - 1) / daysPerChapter }
	}
	replay := &Replay{Year: p.Year, Month: p.Month, Trips: []Chapter{}}
	parts := candidates(trips, named, journey.Find(f.stays, who.Zone, time.Now().UTC()), from, next, part)
	for i := range part(next.AddDate(0, 0, -1)) + 1 {
		for _, c := range parts[i] { // the first one that can be drawn
			chapter, err := f.chapter(ctx, c)
			if err != nil {
				return nil, err
			}
			if chapter != nil {
				replay.Trips = append(replay.Trips, *chapter)
				break
			}
		}
	}
	return replay, nil
}

// named is a planned trip that has begun.
type named struct {
	ID         int64
	Name       string
	Start, End time.Time
}

func (n *named) contains(t time.Time) bool { return !t.Before(n.Start) && t.Before(n.End) }

// single is a trip of the timeline.
type single struct {
	ID     int64
	Start  time.Time
	Meters int64
}

// candidate is one of the three.
type candidate struct {
	named   *named
	journey *journey.Journey
	single  *single
}

// candidates returns what may be shown for each part of the period, the best first: planned trips, then journeys by nights and distance, then
// the longest trips. What belongs to a planned trip or a journey is not shown on its own.
func candidates(trips []single, planned []named, journeys []journey.Journey, from, next time.Time, part func(time.Time) int) map[int][]candidate {
	parts := map[int][]candidate{}
	add := func(t time.Time, c candidate) { parts[part(t)] = append(parts[part(t)], c) }

	slices.SortFunc(planned, func(a, b named) int { return cmp.Or(a.Start.Compare(b.Start), cmp.Compare(a.ID, b.ID)) })
	for i := range planned {
		if slices.ContainsFunc(trips, func(t single) bool { return planned[i].contains(t.Start) }) {
			add(planned[i].Start, candidate{named: &planned[i]})
		}
	}

	best := slices.SortedFunc(slices.Values(journeys), func(a, b journey.Journey) int {
		return cmp.Or(b.Nights-a.Nights, cmp.Compare(b.Farthest, a.Farthest), a.Start.Compare(b.Start))
	})
	for i := range best {
		j := &best[i]
		if !j.Start.Before(from) && j.Start.Before(next) && !slices.ContainsFunc(planned, func(n named) bool { return j.Overlaps(n.Start, n.End) }) {
			add(j.Start, candidate{journey: j})
		}
	}

	slices.SortFunc(trips, func(a, b single) int {
		return cmp.Or(cmp.Compare(b.Meters, a.Meters), a.Start.Compare(b.Start), cmp.Compare(a.ID, b.ID))
	})
	for i := range trips {
		t := &trips[i]
		if !slices.ContainsFunc(planned, func(n named) bool { return n.contains(t.Start) }) && !slices.ContainsFunc(journeys, func(j journey.Journey) bool { return j.Contains(t.Start) }) {
			add(t.Start, candidate{single: t})
		}
	}
	return parts
}

// film makes the chapters of one replay.
type film struct {
	store
	legs  Legs
	zone  *time.Location
	stays []journey.Stay
}

// chapter returns nil when there is nothing to draw.
func (f *film) chapter(ctx context.Context, c candidate) (*Chapter, error) {
	switch {
	case c.named != nil:
		n := c.named
		s := journey.Summarize(f.stays, n.Start, n.End, f.zone)
		return f.journey(ctx, Chapter{Name: &n.Name, Start: n.Start, End: n.End, Nights: s.Nights}, s.Home, s.Destination, false)
	case c.journey != nil:
		j := c.journey
		return f.journey(ctx, Chapter{Start: j.Start, End: j.End, Nights: j.Nights}, &j.Home, &j.Destination, j.Open)
	}
	return f.trip(ctx, c.single.ID)
}

func (f *film) trip(ctx context.Context, id int64) (*Chapter, error) {
	legs, err := f.leg(ctx, id)
	if err != nil {
		return nil, err
	}
	if legs, err = f.draw(ctx, legs); err != nil || len(legs) == 0 {
		return nil, err
	}
	l := &legs[0]
	c := &Chapter{Kind: "TRIP", ID: l.ID, Start: l.Start, End: l.end(), Seconds: l.Seconds, Distance: l.Meters, MovementType: l.MovementType, Legs: 1,
		StartLatitude: l.StartLatitude, StartLongitude: l.StartLongitude, EndLatitude: l.EndLatitude, EndLongitude: l.EndLongitude, Path: join(legs, true)}
	for _, s := range f.stays {
		if !s.Start.After(l.Start) { // the last one before
			c.Origin = nil
			if !s.End.Before(l.Start.Add(-maxStayGap)) {
				c.Origin = new(s.Name)
			}
		}
		if !s.Start.Before(l.end()) { // the first one after
			if !s.Start.After(l.end().Add(maxStayGap)) {
				c.Destination = new(s.Name)
			}
			break
		}
	}
	return c, nil
}

// journey completes a chapter with the trips between its start and end.
func (f *film) journey(ctx context.Context, c Chapter, home *journey.Place, destination *journey.Destination, open bool) (*Chapter, error) {
	legs, err := f.legsBetween(ctx, c.Start, c.End)
	if err != nil {
		return nil, err
	}
	if legs, err = f.draw(ctx, legs); err != nil || len(legs) == 0 {
		return nil, err
	}
	c.Kind, c.Legs, c.Seconds = "JOURNEY", len(legs), int64(c.End.Sub(c.Start)/time.Second)
	longest, drawn := &legs[0], 0
	for i := range legs {
		l := &legs[i]
		c.Distance += l.Meters
		if l.Meters > longest.Meters {
			longest = l
		}
		if destination != nil && l.Start.Before(destination.Arrival) {
			c.ArrivalIndex = new(drawn + len(l.path) - 1)
		}
		if destination != nil && !open && c.DepartureIndex == nil && !l.Start.Before(destination.Departure) {
			c.DepartureIndex = new(drawn)
		}
		drawn += len(l.path)
	}
	c.ID, c.MovementType, c.Path = longest.ID, longest.MovementType, join(legs, false)
	first, last := c.Path[0], c.Path[len(c.Path)-1]
	c.StartLatitude, c.StartLongitude, c.EndLatitude, c.EndLongitude = first.Latitude, first.Longitude, last.Latitude, last.Longitude
	if home != nil {
		c.Origin = &home.Name
	}
	if d := destination; d != nil {
		c.Destination = &d.Name
		c.Place = &Destination{d.Name, d.City, d.Latitude, d.Longitude, d.Nights, d.Arrival.UTC(), d.Departure.UTC()}
	}
	return &c, nil
}

// leg is a trip of the timeline that is part of a chapter.
type leg struct {
	ID                            int64
	Start                         time.Time
	Seconds, Meters               int64
	MovementType                  *string
	StartLatitude, StartLongitude float64
	EndLatitude, EndLongitude     float64
	Drawn                         []waypoint // by the user, if they have corrected the route
	path                          []PathPoint
}

type waypoint struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

func (l *leg) end() time.Time { return l.Start.Add(time.Duration(l.Seconds) * time.Second) }

// draw adds the path of each leg and leaves out those that do not go anywhere.
func (f *film) draw(ctx context.Context, legs []leg) ([]leg, error) {
	intervals := make([]gps.Interval, len(legs))
	for i := range legs {
		intervals[i] = gps.Interval{Start: legs[i].Start, End: legs[i].end()}
	}
	recorded, err := f.legs.Legs(ctx, f.userID, intervals, 2*maxPathPoints)
	if err != nil {
		return nil, err
	}
	var drawn []leg
	for i, l := range legs {
		if l.path = l.route(recorded[i]); l.path != nil {
			drawn = append(drawn, l)
		}
	}
	share(drawn, maxPathPoints)
	return drawn, nil
}

// route is what the user has drawn, or what was recorded, or the line from the start to the end; or nil when they are all the same point.
func (l *leg) route(recorded []gps.PathPoint) []PathPoint {
	var drawn, line []PathPoint
	for _, w := range l.Drawn {
		if w.Latitude != nil && w.Longitude != nil && valid(*w.Latitude, *w.Longitude) {
			drawn = append(drawn, PathPoint{Latitude: *w.Latitude, Longitude: *w.Longitude})
		}
	}
	for _, p := range recorded {
		if valid(p.Latitude, p.Longitude) {
			line = append(line, PathPoint{Latitude: p.Latitude, Longitude: p.Longitude, Altitude: p.Altitude, Timestamp: new(p.Timestamp.UTC())})
		}
	}
	ends := []PathPoint{{Latitude: l.StartLatitude, Longitude: l.StartLongitude, Timestamp: new(l.Start.UTC())}, {Latitude: l.EndLatitude, Longitude: l.EndLongitude, Timestamp: new(l.end().UTC())}}
	for _, path := range [][]PathPoint{drawn, line, ends} {
		if slices.ContainsFunc(path, func(p PathPoint) bool { return p.Latitude != path[0].Latitude || p.Longitude != path[0].Longitude }) {
			return path
		}
	}
	return nil
}

func valid(lat, lon float64) bool { return math.Abs(lat) <= 90 && math.Abs(lon) <= 180 }

// share shortens the paths together to most points. Each leg keeps its ends, and longer ones keep more of the rest.
func share(legs []leg, most int) {
	total, inner, spare := 0, 0, most
	for i := range legs {
		n := len(legs[i].path)
		total, inner, spare = total+n, inner+n-2, spare-2
	}
	if total <= most {
		return
	}
	spare, inner = max(spare, 0), max(inner, 1)
	shares, rests, order, left := make([]int, len(legs)), make([]int, len(legs)), make([]int, len(legs)), spare
	for i := range legs {
		weighted := (len(legs[i].path) - 2) * spare
		shares[i], rests[i], order[i] = weighted/inner, weighted%inner, i
		left -= shares[i]
	}
	slices.SortStableFunc(order, func(a, b int) int { return rests[b] - rests[a] }) // what is left goes to those that lost most by rounding
	for _, i := range order[:left] {
		shares[i]++
	}
	for i := range legs {
		legs[i].path = sample(legs[i].path, 2+shares[i])
	}
}

// sample takes points at equal distances in the list, with the first and the last.
func sample(path []PathPoint, count int) []PathPoint {
	if len(path) <= count {
		return path
	}
	sampled := make([]PathPoint, count)
	for i := range sampled {
		sampled[i] = path[int(math.Floor(float64(i)*float64(len(path)-1)/float64(count-1)+0.5))]
	}
	return sampled
}

func join(legs []leg, withTimes bool) (path []PathPoint) {
	for i := range legs {
		for j, p := range legs[i].path {
			p.Break = i > 0 && j == 0
			if !withTimes {
				p.Timestamp = nil
			}
			path = append(path, p)
		}
	}
	return path
}
