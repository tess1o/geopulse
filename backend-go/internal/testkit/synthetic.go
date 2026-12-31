package testkit

import (
	"math"
	"math/rand"
	"time"

	_ "time/tzdata"
)

// Places of the synthetic days. NamedAreas makes favorites of them; stays anywhere else get an address.
var (
	Home   = Place{49.8420, 24.0310}
	Office = Place{49.8350, 24.0750}
	Cafe   = Place{49.8372, 24.0784}
	Shop   = Place{49.8505, 24.0205}
	Gym    = Place{49.8452, 24.0602}
	Park   = Place{49.8302, 24.0498}
)

const metersPerDegree = 111_320.0

// Shift returns the place some meters to the north and east.
func (p Place) Shift(north, east float64) Place {
	return Place{p.Lat + north/metersPerDegree, p.Lon + east/(metersPerDegree*math.Cos(p.Lat*math.Pi/180))}
}

// Area adds a favorite area, a square around a place with sides of twice this many meters.
func (u *User) Area(name string, center Place, half float64) {
	u.b.t.Helper()
	sw, ne := center.Shift(-half, -half), center.Shift(half, half)
	u.b.Exec(`INSERT INTO favorite_locations (user_id, name, type, geometry) VALUES ($1, $2, 'AREA', st_makeenvelope($3, $4, $5, $6, 4326))`,
		u.ID, name, sw.Lon, sw.Lat, ne.Lon, ne.Lat)
}

// NamedAreas makes favorites of the places of the synthetic days.
func (u *User) NamedAreas() {
	for name, p := range map[string]Place{"Home": Home, "Office": Office, "Cafe": Cafe, "Shop": Shop, "Gym": Gym, "Park": Park} {
		u.Area(name, p, 90)
	}
}

// Days are recordings like those of a real phone: nights at home with outliers and lost signals, drives to work, walks at
// lunch, errands, loops in the park, and evenings on which the phone seems to wander around the house. The same seed gives the same days.
func Days(seed int64, first time.Time, days int) []Message {
	zone, err := time.LoadLocation("Europe/Kyiv")
	if err != nil {
		panic(err)
	}
	s := &synthetic{random: rand.New(rand.NewSource(seed)), at: Home}
	for i := range days {
		y, m, d := first.AddDate(0, 0, i).Date()
		s.midnight = time.Date(y, m, d, 0, 0, 0, 0, zone)
		s.clock = later(s.clock, s.midnight)
		if day := s.midnight.Weekday(); day == time.Saturday || day == time.Sunday {
			s.weekend()
		} else {
			s.workday()
		}
	}
	return s.messages
}

type synthetic struct {
	random   *rand.Rand
	messages []Message
	at       Place
	clock    time.Time
	midnight time.Time // when the day began
}

func later(a, b time.Time) time.Time {
	if a.Before(b) {
		return b
	}
	return a
}

func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func (s *synthetic) likely(p float64) bool { return s.random.Float64() < p }

// minutes is a random number of them.
func (s *synthetic) minutes(least, more int) time.Duration {
	return time.Duration(least+s.random.Intn(more)) * minute
}

func (s *synthetic) today(hour int, more time.Duration) time.Time {
	return s.midnight.Add(time.Duration(hour)*time.Hour + more)
}

func (s *synthetic) workday() {
	s.night(s.today(7, s.minutes(20, 50)))
	s.drive(Office)
	s.stay(Office, s.today(11, s.minutes(45, 40)), 3, 10, 15)
	if s.likely(0.7) {
		s.walk(Cafe)
		s.stay(Cafe, s.clock.Add(s.minutes(25, 25)), 3, 8, 12)
		s.walk(Office)
	}
	s.stay(Office, s.today(17, s.minutes(10, 70)), 4, 12, 15)
	if s.likely(0.5) {
		s.drive(Shop)
		s.stay(Shop, s.clock.Add(s.minutes(12, 14)), 2, 6, 12)
	}
	if s.likely(0.25) {
		s.drive(Gym)
		s.stay(Gym, s.clock.Add(s.minutes(50, 30)), 4, 10, 15)
	}
	s.drive(Home)
	s.evening()
}

func (s *synthetic) weekend() {
	s.night(s.today(9, s.minutes(0, 90)))
	s.stay(Home, s.today(11, s.minutes(0, 60)), 8, 20, 20)
	if s.likely(0.6) {
		s.drive(Park)
		for _, corner := range []Place{Park.Shift(350, 0), Park.Shift(350, 400), Park.Shift(0, 400), Park} {
			s.walk(corner)
		}
		s.stay(Park, s.clock.Add(s.minutes(5, 10)), 2, 5, 10)
		s.drive(Home)
	}
	if s.likely(0.6) {
		s.drive(Shop)
		s.stay(Shop, s.clock.Add(s.minutes(15, 25)), 2, 6, 12)
		s.drive(Home)
	}
	s.evening()
}

func (s *synthetic) night(until time.Time) {
	if s.likely(0.3) { // the signal is lost for hours
		lost := later(s.clock, s.today(1, s.minutes(0, 120)))
		s.stay(Home, lost, 10, 20, 25)
		s.clock = later(s.clock, earlier(until.Add(-30*minute), lost.Add(s.minutes(90, 150))))
	}
	s.stay(Home, until, 10, 20, 25)
}

func (s *synthetic) evening() {
	end := s.midnight.AddDate(0, 0, 1)
	if s.likely(0.5) {
		s.stay(Home, earlier(end.Add(-200*minute), s.clock.Add(s.minutes(30, 60))), 5, 12, 15)
		for until := earlier(end.Add(-60*minute), s.clock.Add(s.minutes(60, 90))); s.clock.Before(until); {
			s.clock = s.clock.Add(s.minutes(8, 12))
			s.point(s.around(Home, 35+float64(s.random.Intn(55))), 20+float64(s.random.Intn(40)), s.random.Float64()*2)
		}
	}
	s.stay(Home, end.Add(-minute), 8, 20, 20)
}

// stay records a point every few minutes, some of them far from where the phone is.
func (s *synthetic) stay(at Place, until time.Time, least, most int, jitter float64) {
	for s.clock.Add(time.Duration(least) * minute).Before(until) {
		s.clock = s.clock.Add(time.Duration(least)*minute + time.Duration(s.random.Intn((most-least)*60+1))*time.Second)
		if s.likely(0.03) {
			s.point(s.around(at, 150+float64(s.random.Intn(250))), 80+float64(s.random.Intn(220)), 0)
		} else {
			s.point(s.around(at, s.random.Float64()*jitter), 8+float64(s.random.Intn(20)), 0)
		}
	}
}

func (s *synthetic) drive(to Place) { s.move(to, 9+s.random.Float64()*5, 20, 10) }
func (s *synthetic) walk(to Place)  { s.move(to, 1.25+s.random.Float64()*0.3, 30, 6) }

// move goes in a line, at a speed in m/s, with a point at least every minute.
func (s *synthetic) move(to Place, speed float64, least int, noise float64) {
	from, start := s.at, s.clock
	north := (to.Lat - from.Lat) * metersPerDegree
	east := (to.Lon - from.Lon) * metersPerDegree * math.Cos(from.Lat*math.Pi/180)
	takes := max(minute, time.Duration(math.Hypot(north, east)/speed)*time.Second)
	for s.clock.Sub(start) < takes {
		s.clock = s.clock.Add(time.Duration(least+s.random.Intn(61-least)) * time.Second)
		done := min(1, s.clock.Sub(start).Seconds()/takes.Seconds())
		at := from.Shift(north*done+s.random.NormFloat64()*noise, east*done+s.random.NormFloat64()*noise)
		s.point(at, 5+float64(s.random.Intn(10)), speed*(0.8+s.random.Float64()*0.4))
	}
	s.at = to
}

func (s *synthetic) around(p Place, meters float64) Place {
	angle := s.random.Float64() * 2 * math.Pi
	return p.Shift(meters*math.Sin(angle), meters*math.Cos(angle))
}

func (s *synthetic) point(at Place, accuracy, metersPerSecond float64) {
	s.messages = append(s.messages, Message{Lat: at.Lat, Lon: at.Lon, Time: s.clock.UTC(), Arrived: s.clock.UTC(), Accuracy: accuracy, Speed: metersPerSecond * 3.6})
}

// Messages returns the points of a track as a phone would send them.
func (t *Track) Messages() []Message {
	messages := make([]Message, len(t.points))
	for i, p := range t.points {
		messages[i] = Message{Lat: p.Lat, Lon: p.Lon, Time: p.at, Arrived: p.at, Accuracy: 10, Speed: p.speed}
	}
	return messages
}
