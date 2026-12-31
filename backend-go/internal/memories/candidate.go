package memories

import (
	"net/url"
	"regexp"
	"strings"
	"time"
)

// kind is what a memory is about. The order is that in which one gives a card its headline when several belong together.
type kind int

const (
	namedTrip kind = iota
	label
	away // a journey
	cityVisit
	longTrip
	note
	firstCountry
	firstCity
	rediscover
	week // all of it, when nothing in it stands out
)

var subjects = []string{"NAMED_TRIP", "LABEL", "JOURNEY", "CITY_VISIT", "LONG_TRIP", "NOTE", "FIRST_COUNTRY", "FIRST_CITY", "PLACE", "WEEK"}

// inferred memories come from the timeline, which may be rebuilt. They have no ID that stays.
func (k kind) inferred() bool { return k == away || k == cityVisit || k == longTrip }

type location struct{ key, label string }

// candidate is something that may become a card, or a part of one.
type candidate struct {
	kind       kind
	id         int64
	start, end time.Time
	headline   string
	address    string
	anchor     *point // where it began, which decides about the time zone

	zone         *time.Location
	zoneUnknown  bool // then that of the user is used
	first, last  day
	qualifies    bool // is in the week
	yearsAgo     int
	startsInWeek bool

	key         string // of memories that keep their ID, to hide them
	target      string // of the others: what, without when
	locations   []location
	city        string
	country     string
	fromHome    *float64 // meters
	places      []string
	notRoutine  int64 // seconds
	nights      *int
	atLeast     bool // it is not known when the user came back
	meters      int64
	movement    string
	seconds     int64
	visitDays   *int
	firstVisit  *day
	lastVisit   *day
	focus       *time.Time
	placeCount  *int   // of a week, without home
	longest     *visit // of a week, to a place that is not routine
	labelID     *int64
	title, text string // of a note
	placeType   string
	placeID     int64
	weight      int64
	second      int64
}

type point struct{ lat, lon float64 }

func newCandidate(k kind, id int64, start, end time.Time) *candidate {
	if end.Before(start) {
		end = start
	}
	return &candidate{kind: k, id: id, start: start, end: end}
}

func (c *candidate) contains(t time.Time) bool {
	return !t.Before(c.start) && (t.Before(c.end) || t.Equal(c.start))
}

// overlaps counts something without a duration as a moment.
func (c *candidate) overlaps(start, end time.Time) bool {
	moment := func(from, to time.Time) time.Time {
		if to.Equal(from) {
			return to.Add(1)
		}
		return to
	}
	return c.start.Before(moment(start, end)) && start.Before(moment(c.start, c.end))
}

func (c *candidate) lastMoment() time.Time {
	if c.end.After(c.start) {
		return c.end.Add(-1)
	}
	return c.start
}

// at says where it was. What is not known is "".
func (c *candidate) at(placeKey, name, city, country string) {
	c.city, c.country = city, country
	add := func(key, label string) {
		for _, l := range c.locations {
			if l.key == key {
				return
			}
		}
		c.locations = append(c.locations, location{key, label})
	}
	if placeKey != "" {
		add(placeKey, name)
	}
	if city != "" && country != "" {
		add(cityKey(country, city), city)
	}
	if country != "" {
		add(countryKey(country), country)
	}
}

func (c *candidate) isAt(key string) bool {
	for _, l := range c.locations {
		if l.key == key {
			return true
		}
	}
	return false
}

// The keys are in the database of users who have hidden something, so they stay as they are. This is how Java encodes parts of them.
func encode(text string) string {
	return strings.NewReplacer("~", "%7E", "%2A", "*").Replace(url.QueryEscape(text))
}

func cityKey(country, city string) string { return "city:" + encode(country) + ":" + encode(city) }
func countryKey(country string) string    { return "country:" + encode(country) }

var withAddress = regexp.MustCompile(`^(.+?) \(([^()]+)\)$`)

// splitName separates the address that geocoders put behind a name. Names users have chosen stay as they are.
func splitName(name string, personal bool) (short, address string) {
	if m := withAddress.FindStringSubmatch(name); m != nil && !personal {
		return strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
	}
	return name, ""
}

// isName tells whether a text is a name and not only an address.
func isName(name string, personal bool) bool {
	return strings.TrimSpace(name) != "" && (personal || withAddress.MatchString(name))
}

func firstText(texts ...string) string {
	for _, t := range texts {
		if strings.TrimSpace(t) != "" {
			return t
		}
	}
	return texts[len(texts)-1]
}
