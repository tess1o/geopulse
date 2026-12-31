package memories_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/geonames"
	"github.com/tess1o/geopulse/backend-go/internal/memories"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

type fixture struct {
	*testkit.Backend
	t    *testing.T
	anna *testkit.User
}

// start has a user who lives in Kyiv all the time around a journey to Krakow, three years ago.
func start(t *testing.T) fixture {
	t.Parallel()
	b := testkit.Start(t)
	f := fixture{b, t, b.User("anna")}
	for id, place := range map[int][5]any{1: {"Home", 50.45, 30.52, "Kyiv", "Ukraine"}, 2: {"Wawel (Krakow)", 50.054, 19.935, "Krakow", "Poland"}} {
		b.Exec(`INSERT INTO reverse_geocoding_location (id, request_coordinates, result_coordinates, display_name, provider_name, city, country, created_at, last_accessed_at)
			VALUES ($1, st_setsrid(st_makepoint($4, $3), 4326), st_setsrid(st_makepoint($4, $3), 4326), $2, 'x', $5, $6, now(), now())`, append([]any{id}, place[:]...)...)
	}
	for d := date(2023, 9, 1); d.Before(date(2024, 3, 1)); d = d.AddDate(0, 0, 1) {
		if away := !d.Before(date(2023, 12, 12)) && d.Before(date(2023, 12, 15)); away {
			f.stay(2, d.Add(10*time.Hour), 22)
		} else {
			f.stay(1, d.Add(18*time.Hour), 14)
		}
	}
	return f
}

func date(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func (f fixture) stay(place int, at time.Time, hours int) {
	f.t.Helper()
	f.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, geocoding_id, created_at, last_updated)
		SELECT $1, $2, $3, request_coordinates, display_name, id, now(), now() FROM reverse_geocoding_location WHERE id = $4`, f.anna.ID, at, hours*3600, place)
}

func (f fixture) edition(sunday string) (edition M, cards []M) {
	f.t.Helper()
	edition = testkit.JSON[M](f.anna.Get("/memories?edition=" + sunday).Want(200))
	for _, c := range edition["cards"].([]any) {
		cards = append(cards, c.(M))
	}
	return edition, cards
}

const week = "2026-12-13" // with December 13

func TestAJourneyIsRemembered(t *testing.T) {
	f := start(t)
	edition, cards := f.edition(week)
	if len(cards) != 1 || edition["historyStart"] != "2023-09-01" || edition["nextEditionDate"] != "2026-12-20" {
		t.Fatalf("got %v", edition)
	}
	c, facts := cards[0], cards[0]["facts"].(M)
	if c["headline"] != "Krakow" || c["subject"] != "JOURNEY" || c["yearsAgo"] != 3.0 || c["lead"] != true || c["localStart"] != "2023-12-12" || facts["nights"] != 3.0 || facts["country"] != "Poland" ||
		fmt.Sprint(facts["places"]) != "[Wawel]" || len(c["badges"].([]any)) != 2 || c["action"].(M)["type"] != "TIMELINE" {
		t.Errorf("got %v", c)
	}
	if _, home := f.edition("2026-10-11"); len(home) != 1 || home[0]["subject"] != "WEEK" || home[0]["localStart"] != "2023-10-11" {
		t.Errorf("a week at home is not told: %v", home)
	}
	f.Exec(`INSERT INTO timeline_notes (user_id, title, content_markdown, snippet, event_time) VALUES ($1, 'New chair', 'x', 'It is blue', '2023-10-12T20:00:00Z')`, f.anna.ID)
	if _, notes := f.edition("2026-10-11"); len(notes) != 1 || notes[0]["note"].(M)["snippet"] != "It is blue" || notes[0]["headline"] != "New chair" {
		t.Errorf("got %v", notes)
	}
	f.anna.Get("/memories?edition=2026-12-14").WantProblem(400, "INVALID_MEMORY_EDITION")
	f.anna.Get("/memories?edition=2099-01-04").WantProblem(400, "INVALID_MEMORY_EDITION")
	f.anna.Get("/memories/photos?start=2023-12-12T00:00:00Z").WantProblem(400, "INVALID_MEMORY_PHOTO_RANGE")
}

func TestWhatIsHiddenStaysHidden(t *testing.T) {
	f := start(t)
	_, cards := f.edition(week)
	const path = "/memories/hidden"
	for _, target := range cards[0]["hideTargets"].([]any) {
		rule := testkit.JSON[M](f.anna.Post(path, target).Want(201))
		if again := testkit.JSON[M](f.anna.Post(path, target).Want(200)); again["id"] != rule["id"] {
			t.Errorf("got %v and %v", rule, again)
		}
		// A rebuild moves the journey a little.
		f.Exec(`UPDATE timeline_stays SET id = DEFAULT, timestamp = timestamp + interval '1 minute'`)
		if edition, left := f.edition(week); len(left) != 0 || edition["hiddenCount"] != 1.0 {
			t.Errorf("%v: got %v", target, edition)
		}
		one := fmt.Sprint(path, "/", rule["id"])
		f.User("ben-"+rule["kind"].(string)).Delete(one).WantProblem(404, "HIDDEN_MEMORY_NOT_FOUND")
		f.anna.Delete(one).Want(204)
	}
	if _, back := f.edition(week); len(back) != 1 {
		t.Errorf("got %v", back)
	}
}

func TestTheWeekIsAnnounced(t *testing.T) {
	f := start(t)
	check := func(at time.Time, want int) {
		t.Helper()
		if err := f.Notifications.AnnounceMemories(t.Context(), at); err != nil {
			t.Fatal(err)
		}
		if n := testkit.Value[int](f.Backend, `SELECT count(*)::int FROM user_notifications WHERE type = 'MEMORIES_READY'`); n != want {
			t.Errorf("%s: %d messages, want %d", at, n, want)
		}
	}
	sunday := date(2026, 12, 13)
	check(sunday.Add(10*time.Hour), 0) // is not switched on
	f.Exec(`UPDATE users SET notification_preferences = '{"memoriesEnabled": true}'`)
	check(sunday.Add(8*time.Hour), 0)
	check(sunday.Add(33*time.Hour), 0) // Monday at nine
	check(sunday.Add(10*time.Hour), 1)
	check(sunday.Add(11*time.Hour), 1)
	if text := testkit.Value[string](f.Backend, `SELECT title || ' ' || (metadata->>'targetRoute') FROM user_notifications`); text != "You have 1 memory this week /app/memories?edition=2026-12-13" {
		t.Errorf("got %s", text)
	}
	empty := date(2026, 10, 11).Add(10 * time.Hour)
	check(empty, 1)
	f.Exec(`INSERT INTO timeline_notes (user_id, title, content_markdown, event_time) VALUES ($1, 'x', 'x', '2023-10-12T20:00:00Z')`, f.anna.ID)
	check(empty.Add(30*time.Minute), 1) // was looked at a moment ago
	check(empty.Add(time.Hour), 2)
}

func TestRulesThatHideMemories(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, ben := b.User("anna"), b.User("ben")
	const path = "/memories/hidden"
	rule := func(kind, key, label string, dates ...string) M {
		q := M{"kind": kind, "subjectKey": key, "label": label}
		if len(dates) > 0 {
			q["dateFrom"], q["dateTo"] = dates[0], dates[1]
		}
		return q
	}
	long := "city:" + strings.Repeat("c", 100) + ":" + strings.Repeat("x", 200) + "@2023-12-14/2023-12-17"
	var ids []any
	for _, q := range []M{rule("MEMORY", "note:55", "Lisbon note"), rule("CITY", "city:Portugal:Lisbon", "Lisbon"), rule("EVENT", "city:Portugal:Lisbon@2023-12-14/2023-12-17", "Lisbon, Dec 2023", "2023-12-14", "2023-12-17"),
		rule("DATES", "dates:2020-03-01/2020-03-31", "March 2020", "2020-03-01", "2020-03-31"), rule("EVENT", long, "Long city", "2023-12-14", "2023-12-17"), rule("COUNTRY", "country:Japan", "Japan")} {
		saved := testkit.JSON[M](anna.Post(path, q).Want(201))
		ids = append(ids, saved["id"])
		for name, value := range q {
			if saved[name] != value {
				t.Errorf("%s is %v, want %v", name, saved[name], value)
			}
		}
		if saved["createdAt"] == nil || q["dateFrom"] == nil && saved["dateFrom"] != nil {
			t.Errorf("got %v", saved)
		}
		q["label"] = "Another name"
		if again := testkit.JSON[M](anna.Post(path, q).Want(200)); again["id"] != saved["id"] || again["label"] != saved["label"] {
			t.Errorf("got %v, want %v", again, saved)
		}
	}
	if list := testkit.JSON[[]M](anna.Get(path).Want(200)); len(list) != len(ids) {
		t.Errorf("got %v", list)
	}
	for _, q := range []M{rule("MEMORY", "note:1", "Note", "2023-12-14", "2023-12-17"), rule("DATES", "dates:2023-12-14/2023-12-17", "Dates"), rule("DATES", "dates:2023-12-17/2023-12-14", "Backwards", "2023-12-17", "2023-12-14"),
		rule("DATES", "dates:2020-01-01/2020-01-31", "Wrong key", "2023-12-14", "2023-12-17"), rule("EVENT", "city:Portugal:Lisbon", "No dates in key", "2023-12-14", "2023-12-17"),
		rule("CITY", " ", "Lisbon"), rule("CITY", "city:Portugal:Lisbon", " ")} {
		anna.Post(path, q).WantProblem(400, "INVALID_HIDDEN_MEMORY")
	}
	anna.Post(path, rule("PLANET", "planet:Mars", "Mars")).Want(400)
	one := fmt.Sprint(path, "/", ids[0])
	if list := testkit.JSON[[]M](ben.Get(path).Want(200)); len(list) != 0 {
		t.Errorf("got %v", list)
	}
	ben.Delete(one).WantProblem(404, "HIDDEN_MEMORY_NOT_FOUND")
	anna.Delete(one).Want(204)
	anna.Delete(one).WantProblem(404, "HIDDEN_MEMORY_NOT_FOUND")
	b.Anonymous().Get(path).WantProblem(401, "AUTHENTICATION_REQUIRED")
	b.Anonymous().Get("/memories").WantProblem(401, "AUTHENTICATION_REQUIRED")
}

// counter counts the statements of a pool.
type counter struct{ n atomic.Int64 }

func (c *counter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if q.SQL != "" && !strings.HasPrefix(q.SQL, "begin") && !strings.HasPrefix(q.SQL, "commit") {
		c.n.Add(1)
	}
	return ctx
}

func (*counter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

type kyiv struct{}

func (kyiv) Zone(context.Context, uuid.UUID) (*time.Location, error) {
	return time.LoadLocation("Europe/Kyiv")
}

// However much there is to remember, an edition is read with a few statements.
func TestAnEditionOfTenYearsNeedsFewStatements(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("anna")
	b.Exec(`INSERT INTO reverse_geocoding_location (id, request_coordinates, result_coordinates, display_name, provider_name, city, country, created_at, last_accessed_at)
		SELECT n, p, p, 'Place ' || n, 'x', CASE WHEN n <= 40 THEN 'Kyiv' ELSE 'City ' || n END, CASE WHEN n <= 40 THEN 'Ukraine' ELSE 'Country ' || n % 7 END, now(), now()
		FROM generate_series(0, 60) n, st_setsrid(st_makepoint(CASE WHEN n <= 40 THEN 30.5 + n * 0.01 ELSE n * 0.7 - 25 END, CASE WHEN n <= 40 THEN 50.45 ELSE n * 0.5 + 20 END), 4326) p`)
	const stay = `INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, geocoding_id, created_at, last_updated) SELECT $1, date '2016-01-01' + d + `
	b.Exec(stay+`time '17:00', 46800, request_coordinates, display_name, id, now(), now() FROM generate_series(0, 3649) d JOIN reverse_geocoding_location ON id = CASE WHEN d % 60 >= 5 THEN 0 ELSE 41 + d / 60 % 20 END`, u.ID)
	b.Exec(stay+`time '06:30' + k * interval '75 minutes', 3000, request_coordinates, display_name, id, now(), now() FROM generate_series(0, 3649) d, generate_series(0, 8) k, reverse_geocoding_location
		WHERE d % 60 >= 5 AND id = 1 + (d * 9 + k * 7) % 40`, u.ID)
	b.Exec(`INSERT INTO timeline_trips (user_id, timestamp, trip_duration, start_point, end_point, distance_meters, movement_type, movement_type_source, created_at, last_updated)
		SELECT user_id, timestamp - interval '20 minutes', 1200, location, location, 1000 + id % 9000, CASE WHEN id % 3 = 0 THEN 'WALK' ELSE 'CAR' END, 'AUTO', now(), now() FROM timeline_stays`)
	b.Exec(`INSERT INTO timeline_notes (user_id, title, content_markdown, event_time) SELECT $1, 'Note ' || n, 'Content', date '2016-01-03' + n * 7 + time '10:00' FROM generate_series(0, 499) n`, u.ID)
	b.Exec(`ANALYZE timeline_stays, timeline_trips, timeline_notes`)

	cfg, count := b.DB.Config().Copy(), &counter{}
	cfg.ConnConfig.Tracer = count
	db, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := memories.NewService(db, kyiv{}, geonames.NewZones(db, config.LocationZones{}), nil)
	first := time.Date(2025, 1, 5, 12, 0, 0, 0, time.UTC)
	cards, times := 0, []time.Duration{}
	for week := range 21 {
		before, begun := count.n.Load(), time.Now()
		n, err := service.Ready(t.Context(), u.ID, time.UTC, first.AddDate(0, 0, 14*week), time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC))
		if err != nil {
			t.Fatal(err)
		}
		times = append(times, time.Since(begun))
		if used := count.n.Load() - before; used > 12 || used < 3 {
			t.Errorf("%d statements", used)
		}
		cards += n
	}
	if cards < 21 {
		t.Errorf("only %d cards", cards)
	}
	slices.Sort(times)
	t.Logf("%d cards, median %s", cards, times[len(times)/2])
}
