package memories_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

const sunday = "2025-12-14"

// life is somebody in Kyiv.
type life struct {
	t    *testing.T
	b    *testkit.Backend
	u    *testkit.User
	zone *time.Location
	home int64 // a favorite
}

func (l *life) at(text string) time.Time {
	l.t.Helper()
	if len(text) == len("2006-01-02") {
		text += " 00:00"
	}
	at, err := time.ParseInLocation("2006-01-02 15:04", text, l.zone)
	if err != nil {
		l.t.Fatal(err)
	}
	return at
}

// place is an address, which belongs to the user or to everybody. The city may be "".
func (l *life) place(own bool, name, city, country string, lat, lon float64) int64 {
	return testkit.Value[int64](l.b, `INSERT INTO reverse_geocoding_location (id, user_id, request_coordinates, result_coordinates, display_name, provider_name, city, country, created_at, last_accessed_at, name_edited)
		VALUES (nextval('reverse_geocoding_location_seq'), CASE WHEN $1 THEN $2::uuid END, st_setsrid(st_makepoint($4, $3), 4326), st_setsrid(st_makepoint($4, $3), 4326), $5, 'x', nullif($6, ''), nullif($7, ''), now(), now(), $1) RETURNING id`,
		own, l.u.ID, lat, lon, name, city, country)
}

func (l *life) lisbon() int64 {
	return l.place(true, "Hotel Lisbon", "Lisbon", "Portugal", 38.7223, -9.1393)
}

func (l *life) stay(place int64, at time.Time, long time.Duration) {
	l.b.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, geocoding_id, created_at, last_updated)
		SELECT $1, $2, $3, request_coordinates, display_name, id, now(), now() FROM reverse_geocoding_location WHERE id = $4`, l.u.ID, at, int(long.Seconds()), place)
}

// days calls visit with each day from the first to the last one.
func (l *life) days(from, to string, visit func(day time.Time)) {
	for d := l.at(from); !d.After(l.at(to)); d = d.AddDate(0, 0, 1) {
		visit(d)
	}
}

func (l *life) atHome(at time.Time, hours int) {
	l.b.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, favorite_id, created_at, last_updated)
		SELECT $1, $2, $4 * 3600, geometry, name, id, now(), now() FROM favorite_locations WHERE id = $3`, l.u.ID, at, l.home, hours)
}

// livesAtHome is every night there but those from one day to the other.
func (l *life) livesAtHome(from, to, away, back string) {
	l.days(from, to, func(day time.Time) {
		if text := day.Format(time.DateOnly); away == "" || text < away || text > back {
			l.atHome(day.Add(19*time.Hour), 13)
		}
	})
}

func (l *life) nights(place int64, from, to string) {
	l.days(from, to, func(day time.Time) { l.stay(place, day.Add(19*time.Hour), 13*time.Hour) })
}

func (l *life) trip(at string, meters int, movement string, toLisbon bool) {
	l.b.Exec(`INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, movement_type, movement_type_source, start_point, end_point, created_at, last_updated)
		VALUES ($1, $2, 3 * 3600, $3, $4, 'AUTO', st_setsrid(st_makepoint(30.5234, 50.4501), 4326), CASE WHEN $5 THEN st_setsrid(st_makepoint(-9.1393, 38.7223), 4326) ELSE st_setsrid(st_makepoint(30.5234, 50.4501), 4326) END, now(), now())`,
		l.u.ID, l.at(at), meters, movement, toLisbon)
}

// note is written at a place, or nowhere.
func (l *life) note(text, at string, place ...float64) {
	place = append(place, 0, 0)
	l.b.Exec(`INSERT INTO timeline_notes (user_id, content_markdown, snippet, event_time, location) VALUES ($1, $2::text, $2::text, $3, CASE WHEN $4 <> 0::float8 THEN st_setsrid(st_makepoint($5, $4), 4326) END)`, l.u.ID, text, l.at(at), place[0], place[1])
}

func (l *life) edition(date string) M {
	l.t.Helper()
	return testkit.JSON[M](l.u.Get("/memories?edition=" + date).Want(200))
}

// card returns the only card with a value, or nil.
func card(t *testing.T, edition M, name, value string) (found M) {
	t.Helper()
	for _, c := range edition["cards"].([]any) {
		if c := c.(M); c[name] == value {
			if found != nil {
				t.Errorf("there are two cards with %s", value)
			}
			found = c
		}
	}
	return found
}

// check compares fields of a card, such as "facts.nights".
func (l *life) check(edition M, cards int, name, value string, want M) M {
	l.t.Helper()
	c := card(l.t, edition, name, value)
	if c == nil || cards >= 0 && len(edition["cards"].([]any)) != cards {
		l.t.Fatalf("got %v", edition["cards"])
	}
	for path, wanted := range want {
		var got any = c
		for _, part := range strings.Split(path, ".") {
			object, _ := got.(M)
			got = object[part]
		}
		if fmt.Sprint(got) != fmt.Sprint(wanted) {
			l.t.Errorf("%s: got %v, want %v", path, got, wanted)
		}
	}
	return c
}

func (l *life) nothing(edition M) {
	l.t.Helper()
	if cards := edition["cards"].([]any); len(cards) != 0 {
		l.t.Errorf("got %v", cards)
	}
}

func subjectKeys(c M) string {
	var keys []string
	for _, target := range c["hideTargets"].([]any) {
		keys = append(keys, target.(M)["subjectKey"].(string))
	}
	return " " + strings.Join(keys, " ") + " "
}

// Lives and the cards of the third week of December that come out of them.
func TestWhatIsWorthAMemory(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	kyiv, err := time.LoadLocation("Europe/Kyiv")
	if err != nil {
		t.Fatal(err)
	}
	for name, live := range map[string]func(l *life){
		"a journey": func(l *life) {
			l.livesAtHome("2022-09-01", "2023-02-28", "2022-12-15", "2022-12-18")
			l.nights(l.lisbon(), "2022-12-15", "2022-12-18")
			l.trip("2022-12-15 09:00", 3_500_000, "FLIGHT", true)
			l.trip("2022-12-19 09:00", 3_500_000, "FLIGHT", false)
			e := l.edition(sunday)
			if got := fmt.Sprint(e["editionDate"], e["nextEditionDate"], e["current"], e["historyStart"]); got != "2025-12-142025-12-21false2022-09-01" {
				l.t.Errorf("got %s", got)
			}
			c := l.check(e, 1, "headline", "Lisbon", M{"type": "PAST_WEEK", "subject": "JOURNEY", "yearsAgo": 3, "startsInWeek": true, "localStart": "2022-12-15", "localEnd": "2022-12-19", "facts.nights": 4, "facts.nightsAtLeast": false, "lead": true,
				"facts.places": "[Hotel Lisbon]", "facts.distanceKm": 7000, "facts.movementType": "FLIGHT", "action.type": "TIMELINE", "action.start": "2022-12-15", "action.end": "2022-12-19"})
			if far := c["facts"].(M)["distanceFromHomeKm"].(float64); far < 3300 || far > 3600 {
				l.t.Errorf("%v km from home", far)
			}
			if !strings.Contains(fmt.Sprint(c["badges"]), "FIRST_COUNTRY") {
				l.t.Errorf("got %v", c["badges"])
			}
			for _, key := range []string{"city:Portugal:Lisbon@2022-12-15/2022-12-19", "city:Portugal:Lisbon", "country:Portugal", "dates:2022-12-15/2022-12-19"} {
				if !strings.Contains(subjectKeys(c), " "+key+" ") {
					l.t.Errorf("%s cannot be hidden, only %s", key, subjectKeys(c))
				}
			}
		},
		"a week of home and work is told as a week": func(l *life) {
			office := l.place(true, "Office", "Kyiv", "Ukraine", 50.44, 30.5)
			l.livesAtHome("2022-09-01", "2023-02-28", "", "")
			l.days("2022-09-01", "2023-02-28", func(day time.Time) {
				if day.Weekday() != time.Saturday && day.Weekday() != time.Sunday {
					l.stay(office, day.Add(9*time.Hour), 8*time.Hour)
				}
			})
			c := l.check(l.edition(sunday), 1, "subject", "WEEK", M{"key": "week:2022-12-14", "type": "PAST_WEEK", "yearsAgo": 3, "localStart": "2022-12-14", "localEnd": "2022-12-20", "headline": nil, "lead": true, "facts.placeCount": 1,
				"facts.places": "[Office]", "facts.longestVisit": nil, "facts.distanceKm": nil, "action.type": "TIMELINE", "action.start": "2022-12-14", "action.end": "2022-12-20",
				"photoWindow.start": "2022-12-13T22:00:00Z", "photoWindow.end": "2022-12-20T22:00:00Z"})
			if got := subjectKeys(c); got != " week:2022-12-14 dates:2022-12-14/2022-12-20 " {
				l.t.Errorf("got %s", got)
			}
		},
		"a week tells what was unusual in it": func(l *life) {
			l.livesAtHome("2022-09-01", "2023-02-28", "", "")
			theatre := l.place(false, "Theatre (Main street 1)", "Kyiv", "Ukraine", 50.4466, 30.5131)
			l.stay(theatre, l.at("2022-12-16 10:00"), 104*time.Minute)
			l.stay(l.place(false, "Second street 5", "Kyiv", "Ukraine", 50.42, 30.52), l.at("2022-12-17 10:00"), time.Hour)
			l.trip("2022-12-17 09:00", 12_000, "CAR", false)
			c := l.check(l.edition(sunday), 1, "subject", "WEEK", M{"facts.placeCount": 2, "facts.places": nil, "facts.distanceKm": 12, "facts.movementType": "CAR", "facts.distanceFromHomeKm": 3,
				"facts.longestVisit.name": "Theatre", "facts.longestVisit.durationMinutes": 104, "facts.longestVisit.date": "2022-12-16"})
			key := fmt.Sprint("geo:", theatre)
			if !strings.Contains(subjectKeys(c), " "+key+" ") {
				l.t.Errorf("got %s", subjectKeys(c))
			}
			// Without the hidden place the week tells of the other one, and no distance, which would tell of the way there.
			l.u.Post("/memories/hidden", M{"kind": "PLACE", "subjectKey": key, "label": "x"}).Want(201)
			l.check(l.edition(sunday), 1, "subject", "WEEK", M{"facts.placeCount": 1, "facts.distanceKm": nil, "facts.longestVisit.name": "Second street 5"})
			l.u.Post("/memories/hidden", M{"kind": "MEMORY", "subjectKey": "week:2022-12-14", "label": "x"}).Want(201)
			if e := l.edition(sunday); len(e["cards"].([]any)) != 0 || e["hiddenCount"] != 1.0 {
				l.t.Errorf("got %v", e)
			}
		},
		"a week with nothing but home": func(l *life) {
			l.livesAtHome("2022-09-01", "2023-02-28", "", "")
			l.check(l.edition(sunday), 1, "subject", "WEEK", M{"facts.placeCount": 0, "facts.places": nil})
		},
		"the last year with something recorded tells the week": func(l *life) {
			l.livesAtHome("2022-09-01", "2023-02-28", "", "")
			l.livesAtHome("2024-01-15", "2024-05-01", "", "")
			l.livesAtHome("2021-12-01", "2021-12-31", "", "")
			l.check(l.edition(sunday), 1, "subject", "WEEK", M{"yearsAgo": 3})
			l.u.Post("/memories/hidden", M{"kind": "DATES", "subjectKey": "dates:2022-12-15/2022-12-15", "label": "x", "dateFrom": "2022-12-15", "dateTo": "2022-12-15"}).Want(201)
			l.check(l.edition(sunday), 1, "subject", "WEEK", M{"yearsAgo": 4})
		},
		"home under another name is no other city": func(l *life) {
			l.livesAtHome("2022-09-01", "2023-02-28", "", "")
			l.stay(l.place(false, "Пляж", "Київ", "Україна", 50.4591, 30.5234), l.at("2022-12-16 10:00"), 6*time.Hour)
			l.check(l.edition(sunday), 1, "subject", "WEEK", M{"facts.longestVisit.name": "Пляж", "facts.distanceFromHomeKm": 1})
		},
		"hours out of town without a city": func(l *life) {
			l.livesAtHome("2022-09-01", "2023-02-28", "", "")
			farm := l.place(false, "Agroland (Farm road)", "", "Ukraine", 50.5671, 30.5234)
			l.stay(farm, l.at("2022-12-17 11:00"), 266*time.Minute)
			c := l.check(l.edition(sunday), 1, "subject", "PLACE_VISIT", M{"type": "PAST_WEEK", "headline": "Agroland", "addressLine": "Farm road", "lead": true, "localStart": "2022-12-17", "facts.durationMinutes": 266, "facts.distanceFromHomeKm": 13, "facts.city": nil})
			if got := subjectKeys(c); got != fmt.Sprintf(" place:geocoding%%3A%d@2022-12-17/2022-12-17 geo:%d country:Ukraine dates:2022-12-17/2022-12-17 ", farm, farm) {
				l.t.Errorf("got %s", got)
			}
		},
		"a note at home": func(l *life) {
			l.livesAtHome("2022-09-01", "2023-02-28", "", "")
			l.note("First snow", "2022-12-16 10:00", 50.4501, 30.5234)
			l.check(l.edition(sunday), 1, "subject", "NOTE", M{"note.snippet": "First snow", "localStart": "2022-12-16", "action.start": "2022-12-16", "action.focusTime": nil})
		},
		"a journey from the week before with its note": func(l *life) {
			l.livesAtHome("2022-09-01", "2023-02-28", "2022-12-09", "2022-12-15")
			l.nights(l.lisbon(), "2022-12-09", "2022-12-15")
			l.trip("2022-12-09 09:00", 3_500_000, "FLIGHT", true)
			l.trip("2022-12-16 09:00", 3_500_000, "FLIGHT", false)
			l.note("best pastel de nata", "2022-12-10 11:00", 38.7223, -9.1393)
			l.check(l.edition(sunday), 1, "subject", "JOURNEY", M{"startsInWeek": false, "localStart": "2022-12-09", "facts.nights": 7, "facts.distanceKm": 7000, "note.snippet": "best pastel de nata"})
		},
		"a long ride from home to home": func(l *life) {
			l.livesAtHome("2022-09-01", "2023-02-28", "", "")
			l.trip("2022-12-17 09:00", 150_000, "BICYCLE", false)
			l.check(l.edition(sunday), 1, "subject", "LONG_TRIP", M{"facts.distanceKm": 150, "facts.movementType": "BICYCLE"})
		},
		"a week over the new year": func(l *life) {
			l.note("New year walk", "2023-01-02 12:00", 50.4501, 30.5234)
			l.check(l.edition("2025-12-28"), 1, "subject", "NOTE", M{"yearsAgo": 3, "localStart": "2023-01-02"})
		},
		"a journey that ends at midnight before is not": func(l *life) {
			l.livesAtHome("2022-09-01", "2022-12-08", "", "")
			l.stay(l.lisbon(), l.at("2022-12-10 12:00"), 84*time.Hour)
			l.atHome(l.at("2022-12-14"), 18)
			l.livesAtHome("2022-12-14", "2023-02-28", "", "")
			if c := card(l.t, l.edition(sunday), "subject", "JOURNEY"); c != nil {
				l.t.Errorf("got %v", c)
			}
		},
		"nothing but notes": func(l *life) {
			l.note("Old diary", "2021-12-15 20:00")
			e := l.edition(sunday)
			l.check(e, 1, "subject", "NOTE", M{"yearsAgo": 4, "timezoneFallback": true})
			if e["historyStart"] != "2021-12-15" {
				l.t.Errorf("got %v", e["historyStart"])
			}
		},
		"a first visit without a journey": func(l *life) {
			l.livesAtHome("2021-09-01", "2021-12-14", "", "")
			l.stay(l.place(true, "Shinjuku hotel", "Tokyo", "Japan", 35.6938, 139.7034), l.at("2021-12-16 15:00"), time.Hour)
			l.check(l.edition(sunday), -1, "type", "FIRST_VISIT", M{"subject": "FIRST_COUNTRY", "headline": "Japan", "yearsAgo": 4, "localStart": "2021-12-16"})
		},
		"trips and labels with a name": func(l *life) {
			label := func(name, from, to string) int64 {
				return testkit.Value[int64](l.b, `INSERT INTO timeline_labels (user_id, name, start_time, end_time, source) VALUES ($1, $2, $3, $4, 'MANUAL') RETURNING id`, l.u.ID, name, l.at(from), l.at(to))
			}
			linked := label("Japan 2022 label", "2022-12-16 06:00", "2022-12-24 20:00")
			label("Winter break", "2022-12-18", "2022-12-30")
			label("Year abroad", "2022-06-01", "2023-06-01")
			l.b.Exec(`INSERT INTO trips (user_id, timeline_label_id, name, start_time, end_time, status) VALUES ($1, $2, 'Japan 2022', $3, $4, 'COMPLETED'), ($1, NULL, 'Cancelled ski trip', $3, $4, 'CANCELLED')`,
				l.u.ID, linked, l.at("2022-12-16 06:00"), l.at("2022-12-24 20:00"))
			e := l.edition(sunday)
			l.check(e, 2, "headline", "Japan 2022", M{"type": "ANNIVERSARY", "subject": "NAMED_TRIP", "action.type": "TRIP"})
			l.check(e, 2, "headline", "Winter break", M{"type": "ANNIVERSARY"})
		},
		"a visit of a city with a gap in it": func(l *life) {
			cafe := l.place(false, "Café Pushka (вулиця Вокзальна 1)", "Bucha", "Ukraine", 50.5436, 30.2125)
			street, grandma := l.place(false, "вулиця Вокзальна 3", "Bucha", "Ukraine", 50.544, 30.213), l.place(false, "вулиця Шевченка 7", "Bucha", "Ukraine", 50.54, 30.21)
			l.livesAtHome("2022-09-01", "2023-02-28", "2022-12-09", "2022-12-16")
			l.stay(cafe, l.at("2022-12-09 10:00"), 3*time.Hour)
			l.stay(cafe, l.at("2022-12-16 10:00"), time.Hour)
			l.stay(street, l.at("2022-12-16 11:30"), 30*time.Minute)
			l.stay(grandma, l.at("2022-12-16 12:30"), 2*time.Hour)
			l.b.Exec(`UPDATE timeline_stays SET visit_name = 'Grandma''s birthday' WHERE user_id = $1 AND geocoding_id = $2`, l.u.ID, grandma)
			c := l.check(l.edition(sunday), -1, "subject", "CITY_VISIT", M{"headline": "Bucha", "localStart": "2022-12-16", "localEnd": "2022-12-16", "lead": false, "facts.durationMinutes": 210,
				"facts.places": "[Grandma's birthday Café Pushka]"}) // a bare address is left out
			if far := c["facts"].(M)["distanceFromHomeKm"].(float64); far < 20 || far > 30 {
				l.t.Errorf("%v km from home", far)
			}
		},
		"a place without a city": func(l *life) {
			hut := l.place(false, "Hütte Alpenblick (Bergweg 3)", "", "", 47.2692, 11.4041)
			l.livesAtHome("2022-09-01", "2023-02-28", "2022-12-15", "2022-12-16")
			l.stay(hut, l.at("2022-12-15 15:00"), 40*time.Hour)
			l.check(l.edition(sunday), -1, "subject", "JOURNEY", M{"headline": "Hütte Alpenblick", "addressLine": "Bergweg 3", "lead": true})
		},
		"what is hidden stays hidden after a rebuild": func(l *life) {
			lisbon := l.lisbon()
			l.livesAtHome("2022-09-01", "2023-02-28", "2022-12-15", "2022-12-18")
			l.nights(lisbon, "2022-12-15", "2022-12-18")
			l.check(l.edition(sunday), 1, "headline", "Lisbon", nil)
			l.u.Post("/memories/hidden", M{"kind": "EVENT", "subjectKey": "city:Portugal:Lisbon@2022-12-15/2022-12-19", "label": "x", "dateFrom": "2022-12-15", "dateTo": "2022-12-19"}).Want(201)
			if e := l.edition(sunday); e["hiddenCount"] != 1.0 {
				l.t.Errorf("got %v", e)
			}
			l.b.Exec(`DELETE FROM timeline_stays WHERE user_id = $1`, l.u.ID)
			l.livesAtHome("2022-09-01", "2023-02-28", "2022-12-14", "2022-12-18")
			l.stay(lisbon, l.at("2022-12-14 23:30"), 8*time.Hour) // the day before
			l.nights(lisbon, "2022-12-15", "2022-12-18")
			l.nothing(l.edition(sunday))
		},
		"a hidden country hides the first journey there": func(l *life) {
			l.livesAtHome("2022-09-01", "2023-02-28", "2022-12-15", "2022-12-18")
			l.nights(l.lisbon(), "2022-12-15", "2022-12-18")
			l.u.Post("/memories/hidden", M{"kind": "COUNTRY", "subjectKey": "country:Portugal", "label": "x"}).Want(201)
			l.nothing(l.edition(sunday))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel() // everybody has their own life in the same database
			live(newLife(t, b, name, kyiv))
		})
	}
}

func newLife(t *testing.T, b *testkit.Backend, name string, zone *time.Location) *life {
	l := &life{t: t, b: b, u: b.User(strings.ReplaceAll(name, " ", "-")), zone: zone}
	b.Exec(`UPDATE users SET timezone = $2 WHERE id = $1`, l.u.ID, zone.String())
	l.home = testkit.Value[int64](b, `INSERT INTO favorite_locations (user_id, name, type, geometry, city, country) VALUES ($1, 'Home', 'POINT', st_setsrid(st_makepoint(30.5234, 50.4501), 4326), 'Kyiv', 'Ukraine') RETURNING id`, l.u.ID)
	return l
}

// Half a year with regular places. The one that is rediscovered is where somebody went by choice, not the office, and not an address that nobody has given a name.
func TestAPlaceIsRediscovered(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	kyiv, _ := time.LoadLocation("Europe/Kyiv")
	for name, own := range map[string]bool{"Cafe Central": true, "Офісний центр (вулиця Богдана Хмельницького 23)": false, "Imported": false} {
		l := newLife(t, b, map[bool]string{true: "cafe", false: "office"}[own]+fmt.Sprint(len(name)), kyiv)
		office, gym, parents := l.place(true, "Office", "Kyiv", "Ukraine", 50.44, 30.5), l.place(true, "Gym", "Kyiv", "Ukraine", 50.46, 30.51), l.place(true, "Parents", "Kyiv", "Ukraine", 50.4, 30.6)
		saturday := l.place(own, name, "Kyiv", "Ukraine", 50.452, 30.53+float64(len(name))/1e5) // shared addresses are never at the same place
		if name == "Imported" {                                                                 // belongs to the user, who has not named it
			b.Exec(`UPDATE reverse_geocoding_location SET user_id = $2 WHERE id = $1`, saturday, l.u.ID)
		}
		l.livesAtHome("2021-01-01", "2021-06-30", "", "")
		l.days("2021-01-01", "2021-06-30", func(day time.Time) {
			switch day.Weekday() {
			case time.Sunday:
				l.stay(parents, day.Add(12*time.Hour), 5*time.Hour)
			case time.Saturday:
				l.stay(saturday, day.Add(11*time.Hour), 2*time.Hour)
			default:
				l.stay(office, day.Add(9*time.Hour), 8*time.Hour)
			}
			if day.Weekday() == time.Monday || day.Weekday() == time.Thursday {
				l.stay(gym, day.Add(17*time.Hour+30*time.Minute), 90*time.Minute)
			}
		})
		var found []M
		for _, week := range []string{"2025-12-14", "2025-12-21", "2025-12-28", "2026-01-04"} {
			if e := l.edition(week); card(t, e, "type", "REDISCOVER") != nil {
				found = append(found, e)
			}
		}
		if own {
			if len(found) != 1 {
				t.Fatalf("%s is in %d weeks", name, len(found))
			}
			l.check(found[0], -1, "type", "REDISCOVER", M{"headline": "Cafe Central", "lead": false, "facts.visitDays": 26, "facts.lastVisit": "2021-06-26", "action.type": "PLACE"})
		} else if len(found) != 0 {
			t.Errorf("%s was rediscovered: %v", name, found[0]["cards"])
		}
	}
}

func TestMemoriesOfAnotherTimeZone(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	honolulu, _ := time.LoadLocation("Pacific/Honolulu")
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	b.Exec(`INSERT INTO geonames_city (geonameid, name, latitude, longitude, country_code, timezone) VALUES (1, 'Tokyo', 35.6895, 139.6917, 'JP', 'Asia/Tokyo'), (2, 'Honolulu', 21.3069, -157.8583, 'US', 'Pacific/Honolulu')`)
	l := newLife(t, b, "traveller", honolulu)
	l.zone = tokyo
	l.note("Late ramen", "2022-12-14 01:00", 35.6938, 139.7034)
	l.check(l.edition(sunday), 1, "subject", "NOTE", M{"localStart": "2022-12-14", "timezone": "Asia/Tokyo", "timezoneFallback": false})
}

func TestEditionsAndPhotosThatDoNotExist(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("anna")
	u.Get("/memories?edition=2025-12-15").WantProblem(400, "INVALID_MEMORY_EDITION") // a Monday
	next := time.Now().UTC().AddDate(0, 0, 14)
	next = next.AddDate(0, 0, -int(next.Weekday()))
	u.Get("/memories?edition="+next.Format(time.DateOnly)).WantProblem(400, "INVALID_MEMORY_EDITION")
	if e := testkit.JSON[M](u.Get("/memories").Want(200)); e["current"] != true || len(e["cards"].([]any)) != 0 || e["historyStart"] != nil {
		t.Errorf("got %v", e)
	}
	if p := testkit.JSON[M](u.Get("/memories/photos?start=2022-12-15T00:00:00Z&end=2022-12-19T00:00:00Z").Want(200)); len(p["photos"].([]any)) != 0 || p["found"] != 0.0 || p["complete"] != true {
		t.Errorf("got %v", p)
	}
	for _, query := range []string{"start=2022-12-15T00:00:00Z&end=2022-12-19T00:00:00Z&limit=7", "start=2022-12-19T00:00:00Z&end=2022-12-15T00:00:00Z", "start=yesterday&end=2022-12-15T00:00:00Z", "start=2020-01-01T00:00:00Z&end=2022-01-01T00:00:00Z"} {
		u.Get("/memories/photos?"+query).WantProblem(400, "INVALID_MEMORY_PHOTO_RANGE")
	}
}
