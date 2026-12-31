package search_test

import (
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

const path = "/timeline/search"

type evidence struct {
	Kind, AssetID, Title string
	ID                   int64
	Matched              []string
	StartUtc, EndUtc     string
	Metrics              M
}

type day struct {
	Date, StartUtc, EndUtc string
	Counts                 struct {
		Stays, Trips, Notes int
		Photos              *int
	}
	Evidence []evidence
	HasMore  map[string]bool
}

type result struct {
	Query                   M
	Timezone                string
	Days                    []day
	NextCursor, RetryCursor string
	SourceStatus            struct{ Weather, Photos string }
	Complete, Approximate   bool
	SourceLimitDay          string
}

func (d day) of(kind string) (all []evidence) {
	for _, e := range d.Evidence {
		if e.Kind == kind {
			all = append(all, e)
		}
	}
	return all
}

type fixture struct {
	t *testing.T
	b *testkit.Backend
	u *testkit.User
}

func start(t *testing.T, zone string) fixture {
	t.Parallel()
	b := testkit.Start(t)
	f := fixture{t, b, b.User("owner")}
	f.zone(zone)
	return f
}

func (f fixture) zone(name string) {
	f.b.Exec(`UPDATE users SET timezone = $2 WHERE id = $1`, f.u.ID, name)
}

func (f fixture) post(body M) result {
	f.t.Helper()
	r := f.u.Post(path, body).Want(200)
	return testkit.JSON[result](r)
}

func (f fixture) search(query M) result {
	f.t.Helper()
	return f.post(M{"query": query})
}

// find wants exactly these days.
func (f fixture) find(query M, days ...string) result {
	f.t.Helper()
	r := f.search(query)
	r.want(f.t, days...)
	return r
}

func (r result) want(t *testing.T, days ...string) {
	t.Helper()
	var found []string
	for _, d := range r.Days {
		found = append(found, d.Date)
	}
	if !slices.Equal(found, days) {
		t.Errorf("found %v for %v, want %v", found, r.Query, days)
	}
}

func (f fixture) refused(body any, field string) {
	f.t.Helper()
	p := f.u.Post(path, body).WantProblem(400, "INVALID_TIMELINE_REQUEST")
	if !strings.Contains(p["detail"].(string), field) {
		f.t.Errorf("%v: %v does not name %s", body, p["detail"], field)
	}
}

func (f fixture) favorite(u *testkit.User, name string, city, country any) int64 {
	return testkit.Value[int64](f.b, `INSERT INTO favorite_locations (user_id, name, city, country, type, geometry)
		VALUES ($1, $2, $3, $4, 'POINT', st_setsrid(st_makepoint(30, 50), 4326)) RETURNING id`, u.ID, name, city, country)
}

func (f fixture) address(owner any, name, city, country string) int64 {
	return testkit.Value[int64](f.b, `INSERT INTO reverse_geocoding_location (id, user_id, request_coordinates, result_coordinates, display_name, provider_name, city, country, created_at, last_accessed_at)
		VALUES (nextval('reverse_geocoding_location_seq'), $1, st_setsrid(st_makepoint(30, length($2::text)), 4326), st_setsrid(st_makepoint(30, 45), 4326), $2::text, 'test', $3, $4, now(), now()) RETURNING id`, owner, name, city, country)
}

func (f fixture) stay(u *testkit.User, start string, seconds int, favorite, address any) int64 {
	return testkit.Value[int64](f.b, `INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, favorite_id, geocoding_id, location_source, created_at, last_updated)
		VALUES ($1, $2::text::timestamptz, $3, st_setsrid(st_makepoint(30, 50), 4326), coalesce((SELECT name FROM favorite_locations WHERE id = $4),
			(SELECT display_name FROM reverse_geocoding_location WHERE id = $5), 'Somewhere'), $4, $5,
			CASE WHEN $4 IS NOT NULL THEN 'FAVORITE' WHEN $5 IS NOT NULL THEN 'GEOCODING' ELSE 'HISTORICAL' END, now(), now()) RETURNING id`, u.ID, start, seconds, favorite, address)
}

func (f fixture) trip(u *testkit.User, start string, meters, seconds int, movement string) {
	f.b.Exec(`INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, movement_type, start_point, end_point, created_at, last_updated)
		VALUES ($1, $2::text::timestamptz, $3, $4, $5, st_setsrid(st_makepoint(30, 50), 4326), st_setsrid(st_makepoint(31, 50), 4326), now(), now())`, u.ID, start, seconds, meters, movement)
}

func (f fixture) note(u *testkit.User, title, at string) {
	f.b.Exec(`INSERT INTO timeline_notes (user_id, title, content_markdown, event_time) VALUES ($1, $2::text, $2::text, $3::text::timestamptz)`, u.ID, title, at)
}

func (f fixture) label(u *testkit.User, name, start string, end any) int64 {
	return testkit.Value[int64](f.b, `INSERT INTO timeline_labels (user_id, name, start_time, end_time) VALUES ($1, $2, $3::text::timestamptz, $4::text::timestamptz) RETURNING id`, u.ID, name, start, end)
}

// sample is the weather at 50° north and 30° east. In June the sun is up there from about 02:00 to 18:00 UTC.
func (f fixture) sample(u *testkit.User, at string, temperature float64, code, rain, snow any) {
	f.b.Exec(`INSERT INTO weather_samples (user_id, provider, source, requested_latitude, requested_longitude, latitude_bucket, longitude_bucket, observed_at, temperature, weather_code, rain, snowfall)
		VALUES ($1, 'OPEN_METEO', 'ONGOING', 50, 30, 50, 30, $2::text::timestamptz, $3, $4, $5, $6)`, u.ID, at, temperature, code, rain, snow)
}

// sky is a day with a note and samples at 10:00, 12:00 and 14:00.
func (f fixture) sky(date string, codes ...int) {
	f.note(f.u, "Sky "+date, date+"T15:00:00Z")
	for i, code := range codes {
		f.sample(f.u, fmt.Sprintf("%sT1%d:00:00Z", date, 2*i), float64(20+3*i), code, nil, nil)
	}
}

func weather(filter M) M { return M{"weather": filter} }

func (r result) sample(t *testing.T) evidence {
	t.Helper()
	if len(r.Days) == 0 || len(r.Days[0].of("WEATHER")) != 1 {
		t.Fatalf("no weather in %+v", r.Days)
	}
	return r.Days[0].of("WEATHER")[0]
}

func TestCapabilities(t *testing.T) {
	f := start(t, "UTC")
	want := func(weather bool) {
		t.Helper()
		c := testkit.JSON[M](f.u.Get(path + "/capabilities").Want(200))
		if c["weather"] != weather || c["photos"] != false || c["photoTextSearch"] != false {
			t.Errorf("got %v", c)
		}
	}
	want(true)
	f.b.Set("weather.enabled", "false")
	want(false)
}

func TestWhoMaySearch(t *testing.T) {
	f := start(t, "UTC")
	f.b.Anonymous().Get(path + "/capabilities").Want(401)
	f.b.Anonymous().Get(path + "/text-match?text=x").Want(401)
	reader, tracker := f.u.WithAPIToken("read"), f.u.WithAPIToken("gps:ingest")
	reader.Get(path + "/capabilities").Want(200)
	reader.Post(path, M{"query": M{}}).Want(200)
	tracker.Get(path + "/capabilities").Want(403)
	tracker.Post(path, M{"query": M{}}).Want(403)
}

func TestDaysBeginAtMidnightOfTheUser(t *testing.T) {
	f := start(t, "America/New_York")
	f.stay(f.u, "2025-01-01T04:50:00Z", 1200, nil, nil)
	f.stay(f.u, "2025-01-02T04:50:00Z", 600, nil, nil)
	f.stay(f.u, "2025-01-03T05:00:00Z", 0, nil, nil)
	f.trip(f.u, "2025-01-04T05:00:00Z", 0, 0, "WALK")
	r := f.find(M{}, "2025-01-04", "2025-01-03", "2025-01-01", "2024-12-31")
	if e := r.Days[3].Evidence[0]; r.Timezone != "America/New_York" || r.Days[2].Counts.Stays != 2 || e.StartUtc != "2025-01-01T04:50:00Z" || e.EndUtc != "2025-01-01T05:00:00Z" {
		t.Errorf("got %+v", r)
	}
	f.find(M{"fromDate": "2025-01-03", "toDate": "2025-01-03"}, "2025-01-03")
	f.find(M{"fromDate": "2025-01-04", "toDate": "2025-01-04"}, "2025-01-04")
}

func TestDaysWithAnotherLengthThanUsual(t *testing.T) {
	f := start(t, "America/New_York")
	for _, at := range []string{"2025-03-09T05:00:00Z", "2025-03-10T03:59:59Z", "2025-11-02T04:00:00Z", "2025-11-03T04:59:59Z"} {
		f.note(f.u, "At "+at, at)
	}
	r := f.find(M{}, "2025-11-02", "2025-03-09")
	for i, want := range []string{"2025-11-02T04:00:00Z to 2025-11-03T05:00:00Z", "2025-03-09T05:00:00Z to 2025-03-10T04:00:00Z"} {
		if got := r.Days[i].StartUtc + " to " + r.Days[i].EndUtc; got != want || r.Days[i].Counts.Notes != 2 {
			t.Errorf("got %s with %d notes, want %s", got, r.Days[i].Counts.Notes, want)
		}
	}
}

func TestAnOffsetThatIsNoWholeHour(t *testing.T) {
	f := start(t, "+05:30")
	f.stay(f.u, "2025-03-01T18:29:59Z", 1, nil, nil)
	f.stay(f.u, "2025-03-01T19:00:00Z", 60, nil, nil)
	r := f.find(M{"fromDate": "2025-03-01", "toDate": "2025-03-02"}, "2025-03-02", "2025-03-01")
	if r.Timezone != "+05:30" || r.Days[0].StartUtc != "2025-03-01T18:30:00Z" || r.Days[0].Evidence[0].StartUtc != "2025-03-01T19:00:00Z" ||
		r.Days[0].Counts.Stays != 1 || r.Days[1].Counts.Stays != 1 || r.Days[1].Evidence[0].EndUtc != "2025-03-01T18:30:00Z" {
		t.Errorf("got %+v", r)
	}
}

func TestClocksThatGoBackOverMidnight(t *testing.T) {
	f := start(t, "America/St_Johns")
	f.note(f.u, "In the hour that is there twice", "2009-11-01T02:45:00Z")
	r := f.find(M{"fromDate": "2009-10-31", "toDate": "2009-11-01"}, "2009-11-01")
	if r.Days[0].StartUtc != "2009-11-01T02:30:00Z" || r.Days[0].Counts.Notes != 1 {
		t.Errorf("got %+v", r.Days[0])
	}
	f.find(M{"fromDate": "2009-11-01", "toDate": "2009-11-01"}, "2009-11-01")
}

func TestNotesCountWhenTheyHappenedAndLabelsUntilTheirEnd(t *testing.T) {
	f := start(t, "America/New_York")
	stay := f.stay(f.u, "2025-08-01T12:00:00Z", 60, nil, nil)
	f.b.Exec(`INSERT INTO timeline_notes (user_id, title, content_markdown, event_time, anchor_type, stay_id) VALUES ($1, 'Anchored note', 'x', '2025-08-02T12:00:00Z', 'STAY', $2)`, f.u.ID, stay)
	f.note(f.u, "Third", "2025-08-03T12:00:00Z")
	first := f.label(f.u, "First", "2025-08-01T04:00:00Z", "2025-08-02T04:00:00Z")
	second := f.label(f.u, "Second", "2025-08-02T04:00:00Z", nil)
	f.find(M{"text": "Anchored note"}, "2025-08-02")
	f.find(M{"labelIds": []any{first}}, "2025-08-01")
	f.find(M{"labelIds": []any{second}}, "2025-08-03", "2025-08-02")
	f.find(M{"labelIds": []any{first, second, first}}, "2025-08-03", "2025-08-02", "2025-08-01")
}

func TestOneStayOneTripAndOneSampleMustFit(t *testing.T) {
	f := start(t, "America/New_York")
	park, home := f.favorite(f.u, "Park", "Cambridge", "United States"), f.favorite(f.u, "Home", "Cambridge", "United Kingdom")
	f.stay(f.u, "2025-05-01T09:00:00Z", 60, park, nil)
	f.stay(f.u, "2025-05-01T10:00:00Z", 3600, home, nil)
	f.trip(f.u, "2025-05-01T12:00:00Z", 500, 400, "WALK")
	f.trip(f.u, "2025-05-01T13:00:00Z", 20000, 1000, "CAR")
	f.sample(f.u, "2025-05-01T12:00:00Z", 5, nil, 1, nil)
	f.sample(f.u, "2025-05-01T13:00:00Z", 20, nil, nil, nil)
	f.stay(f.u, "2025-05-02T09:00:00Z", 3600, park, nil)
	f.trip(f.u, "2025-05-02T12:00:00Z", 12000, 9000, "WALK")
	f.sample(f.u, "2025-05-02T12:00:00Z", 21, 51, nil, nil)
	f.note(f.u, "Picnic", "2025-05-02T12:20:00Z")

	places, stay := []M{{"type": "FAVORITE", "id": park}}, M{"minDurationSeconds": 900}
	trip := M{"types": []string{"WALK", "BOAT"}, "minDistanceMeters": 10000, "minDurationSeconds": 500}
	rainy := M{"conditions": []string{"RAIN"}, "minTempC": 15, "maxTempC": 22}
	f.find(M{"places": places, "stay": stay}, "2025-05-02")
	f.find(M{"trip": trip}, "2025-05-02")
	f.find(weather(rainy), "2025-05-02")
	r := f.find(M{"text": "Picnic", "weather": rainy, "places": places, "stay": stay, "trip": trip, "hasNote": true}, "2025-05-02")
	for kind, want := range map[string]string{"STAY": "[places stay]", "TRIP": "[trip]", "NOTE": "[text hasNote]", "WEATHER": "[weather]"} {
		if got := fmt.Sprint(r.Days[0].of(kind)[0].Matched); got != want {
			t.Errorf("%s matched %s, want %s", kind, got, want)
		}
	}
	f.find(M{"places": []M{{"type": "CITY", "name": "cambridge", "country": "United Kingdom"}}}, "2025-05-01")
	f.find(M{"places": []M{{"type": "COUNTRY", "name": "United States"}}}, "2025-05-02", "2025-05-01")
	f.find(M{"hasNote": false}, "2025-05-01")
}

func TestTextIsTakenLiterally(t *testing.T) {
	f := start(t, "America/New_York")
	stay := f.stay(f.u, "2025-02-01T15:00:00Z", 60, f.favorite(f.u, "Museum Favorite", "Québec", "Canada"), nil)
	f.b.Exec(`UPDATE timeline_stays SET location_name = 'Main Hall', visit_name = 'Afternoon tour' WHERE id = $1`, stay)
	f.note(f.u, `Pack list 100%_done\trail`, "2025-02-02T15:00:00Z")
	f.note(f.u, "Pack list 100AxDonetrail", "2025-02-03T15:00:00Z")
	f.note(f.u, "Deleted diary", "2025-02-01T18:00:00Z")
	f.b.Exec(`UPDATE timeline_notes SET deleted_at = now() WHERE title = 'Deleted diary'`)
	f.note(f.u, "Future plan", time.Now().AddDate(0, 0, 3).Format(time.RFC3339))
	f.label(f.u, "Winter trip", "2025-02-03T05:00:00Z", "2025-02-04T05:00:00Z")
	f.label(f.u, "Empty label", "2024-06-01T05:00:00Z", "2024-06-02T05:00:00Z")
	f.note(f.b.User("other"), "Other note", "2025-02-01T15:00:00Z")

	for text, days := range map[string][]string{"mAiN hAlL": {"2025-02-01"}, "museum favorite": {"2025-02-01"}, "québec": {"2025-02-01"}, "afternoon tour": {"2025-02-01"},
		"canada": {"2025-02-01"}, `pack list 100%_done\trail`: {"2025-02-02"}, "%": {"2025-02-02"}, "_": {"2025-02-02"}, `\`: {"2025-02-02"}, "  Winter trip ": {"2025-02-03"},
		"Main\x00Hall": nil, "Deleted diary": nil, "Future plan": nil, "Empty label": nil, "Other note": nil, "QWE": nil} {
		f.find(M{"text": text}, days...)
		answer := testkit.JSON[M](f.u.Get(path + "/text-match?text=" + escape(text)).Want(200))
		if answer["matches"] != (days != nil) {
			t.Errorf("%q: %v", text, answer)
		}
	}
	f.find(M{"places": []M{{"type": "CITY", "name": "Qué\x00bec"}}})
	for _, text := range []string{"", "  ", strings.Repeat("x", 201)} {
		p := f.u.Get(path+"/text-match?text="+escape(text)).WantProblem(400, "INVALID_TIMELINE_REQUEST")
		if !strings.Contains(p["detail"].(string), "text") {
			t.Errorf("got %v", p)
		}
	}
	f.u.Get(path+"/text-match").WantProblem(400, "INVALID_TIMELINE_REQUEST")
}

func escape(text string) string {
	var s strings.Builder
	for _, b := range []byte(text) {
		fmt.Fprintf(&s, "%%%02x", b)
	}
	return s.String()
}

func TestSpacesAroundATextDoNotCount(t *testing.T) {
	f := start(t, "America/New_York")
	f.note(f.u, "Picnic", "2025-05-02T12:00:00Z")
	f.note(f.u, "Picnic  basket", "2025-05-01T12:00:00Z")
	first := f.post(M{"query": M{"text": "  Picnic  "}, "limit": 1})
	first.want(t, "2025-05-02")
	if first.Query["text"] != "Picnic" {
		t.Errorf("got %v", first.Query)
	}
	f.post(M{"query": M{"text": "Picnic"}, "cursor": first.NextCursor}).want(t, "2025-05-01")
	f.find(M{"text": "  Picnic  basket  "}, "2025-05-01")
	f.find(M{"text": "Picnic basket"})
}

func TestNothingOfOthersIsFound(t *testing.T) {
	f := start(t, "America/New_York")
	other := f.b.User("other")
	theirs := f.favorite(other, "Other stay", "City", "Country")
	shared, hidden, unused := f.address(nil, "Shared streets", "Boston", "United States"), f.address(nil, "Other shared streets", "Lviv", "Ukraine"), f.address(f.u.ID, "Owned copy", "Kyiv", "Ukraine")
	f.stay(f.u, "2025-04-01T12:00:00Z", 600, nil, shared)
	f.stay(other, "2025-04-01T12:00:00Z", 600, nil, hidden)
	f.stay(other, "2025-04-01T15:00:00Z", 500, theirs, nil)
	f.trip(other, "2025-04-01T15:00:00Z", 12000, 9000, "WALK")
	f.note(other, "Other note", "2025-04-01T15:00:00Z")
	label := f.label(other, "Other label", "2025-04-01T10:00:00Z", nil)
	f.sample(other, "2025-04-01T13:00:00Z", 20, nil, 10, nil)

	if r := f.find(M{}, "2025-04-01"); len(r.Days[0].Evidence) != 1 || r.Days[0].Evidence[0].Kind != "STAY" {
		t.Errorf("got %+v", r.Days[0].Evidence)
	}
	for _, text := range []string{"Other stay", "Other note", "Other label", "Other shared streets"} {
		f.find(M{"text": text})
	}
	f.find(weather(M{"conditions": []string{"RAIN"}}))
	f.find(M{"trip": M{"types": []string{"WALK"}}})
	place := func(kind string, id int64) M { return M{"places": []M{{"type": kind, "id": id}}} }
	f.find(place("GEOCODING", shared), "2025-04-01")
	f.find(place("GEOCODING", unused))
	f.refused(M{"query": place("GEOCODING", hidden)}, "places")
	f.refused(M{"query": place("GEOCODING", -1)}, "places")
	f.refused(M{"query": place("FAVORITE", theirs)}, "places")
	f.refused(M{"query": M{"labelIds": []int64{label}}}, "labelIds")
}

func TestLabelsAndWeatherAloneMakeNoDay(t *testing.T) {
	f := start(t, "America/New_York")
	label := f.label(f.u, "Label day", "2025-06-01T08:00:00Z", "2025-06-02T04:00:00Z")
	f.sample(f.u, "2025-06-02T13:00:00Z", 20, nil, nil, 1)
	f.note(f.u, "Solo note", "2025-06-03T15:00:00Z")
	f.find(M{"fromDate": "2025-06-01", "toDate": "2025-06-04"}, "2025-06-03")
	f.find(M{"fromDate": "2025-06-01", "labelIds": []int64{label}})
	f.find(M{"fromDate": "2025-06-01", "weather": M{"conditions": []string{"SNOW"}}})
	f.find(M{"hasNote": true}, "2025-06-03")
}

func TestUnknownWeatherAndWeatherThatIsSwitchedOff(t *testing.T) {
	f := start(t, "America/New_York")
	for title, at := range map[string]string{"No weather": "2025-07-01T15:00:00Z", "No precipitation": "2025-07-02T15:00:00Z", "Snow showers": "2025-07-03T15:00:00Z", "Long ago": "2024-01-01T15:00:00Z"} {
		f.note(f.u, title, at)
	}
	f.sample(f.u, "2025-07-02T12:00:00Z", 1, nil, nil, nil)
	f.sample(f.u, "2025-07-03T12:00:00Z", 0, 85, nil, nil)
	snowy := weather(M{"conditions": []string{"SNOW"}})
	f.find(snowy, "2025-07-03")
	f.b.Set("weather.enabled", "false")
	if r := f.find(snowy); r.SourceStatus.Weather != "DISABLED" || !r.Complete {
		t.Errorf("got %+v", r)
	}
	for _, d := range f.find(M{}, "2025-07-03", "2025-07-02", "2025-07-01", "2024-01-01").Days {
		if d.of("WEATHER") != nil {
			t.Errorf("%s has weather", d.Date)
		}
	}
}

func TestASkyNeedsMostOfTheDaylight(t *testing.T) {
	f := start(t, "America/New_York")
	f.sky("2025-06-10", 0, 1, 3)
	f.sample(f.u, "2025-06-10T23:00:00Z", 15, 3, nil, nil) // at night
	f.sample(f.u, "2025-06-11T00:30:00Z", 15, 3, nil, nil)
	f.sky("2025-06-11", 0, 3, 3)
	f.sky("2025-06-12", 0, 2, 3)
	f.sample(f.u, "2025-06-12T16:00:00Z", 9, nil, 2, nil)
	f.sky("2025-06-13", 2, 2, 0)
	f.note(f.u, "Clear night", "2025-06-14T15:00:00Z")
	f.sample(f.u, "2025-06-14T23:00:00Z", 15, 0, nil, nil)

	sky := func(names ...string) M { return M{"conditions": names} }
	r := f.find(weather(sky("SUNNY")), "2025-06-10")
	if e := r.sample(t); e.StartUtc != "2025-06-10T10:00:00Z" || e.Metrics["weatherCode"] != 0.0 || !slices.Equal(e.Matched, []string{"weather"}) {
		t.Errorf("got %+v", e)
	}
	f.find(weather(sky("CLOUDY")), "2025-06-11")
	f.find(weather(sky("PARTLY_CLOUDY")), "2025-06-13")
	f.find(weather(sky("SUNNY", "CLOUDY")), "2025-06-11", "2025-06-10")
	f.find(weather(sky("RAIN")), "2025-06-12")
	// The only sample of the 10th with 26 °C is cloudy.
	f.find(weather(M{"conditions": []string{"SUNNY"}, "minTempC": 25}))
	f.find(weather(M{"conditions": []string{"SUNNY"}, "minTempC": 22}), "2025-06-10")
	f.find(weather(M{"conditions": []string{"RAIN"}, "minTempC": 10}))
}

func TestTheSampleShownIsTheOneThatCounts(t *testing.T) {
	f := start(t, "America/New_York")
	f.note(f.u, "Warm cloud", "2025-06-20T15:00:00Z")
	f.sample(f.u, "2025-06-20T08:00:00Z", 25, 3, nil, nil)
	f.sample(f.u, "2025-06-20T10:00:00Z", 15, 0, nil, nil)
	f.sample(f.u, "2025-06-20T12:00:00Z", 15, 1, nil, nil)
	f.note(f.u, "Warm sun", "2025-06-21T15:00:00Z")
	f.sample(f.u, "2025-06-21T08:00:00Z", 26, 3, nil, nil)
	f.sample(f.u, "2025-06-21T10:00:00Z", 15, 0, nil, nil)
	f.sample(f.u, "2025-06-21T12:00:00Z", 22, 1, nil, nil)
	warm := f.find(weather(M{"conditions": []string{"SUNNY"}, "minTempC": 20}), "2025-06-21").sample(t)
	if warm.StartUtc != "2025-06-21T12:00:00Z" || warm.Metrics["weatherCode"] != 1.0 {
		t.Errorf("got %+v", warm)
	}
	either := f.find(M{"toDate": "2025-06-20", "weather": M{"conditions": []string{"SUNNY", "CLOUDY"}}}, "2025-06-20").sample(t)
	if either.StartUtc != "2025-06-20T10:00:00Z" || either.Metrics["weatherCode"] != 0.0 {
		t.Errorf("got %+v", either)
	}
}

func TestWeatherIsNamedAfterWhatWasAskedFor(t *testing.T) {
	f := start(t, "America/New_York")
	f.note(f.u, "Sleet", "2025-06-25T15:00:00Z")
	f.sample(f.u, "2025-06-25T12:00:00Z", 1, 3, 1, .5)
	f.note(f.u, "Sunny", "2025-06-26T15:00:00Z")
	f.sample(f.u, "2025-06-26T10:00:00Z", 20, 1, nil, nil)
	f.sample(f.u, "2025-06-26T12:00:00Z", 20, 0, nil, nil)
	for _, c := range []string{"RAIN", "SNOW"} {
		if e := f.find(M{"fromDate": "2025-06-25", "toDate": "2025-06-25", "weather": M{"conditions": []string{c}}}, "2025-06-25").sample(t); e.Title != c {
			t.Errorf("%s is called %s", c, e.Title)
		}
	}
	if e := f.find(M{"fromDate": "2025-06-26", "weather": M{"conditions": []string{"RAIN", "SUNNY"}}}, "2025-06-26").sample(t); e.Title != "SUNNY" || e.Metrics["weatherCode"] != 1.0 {
		t.Errorf("got %+v", e)
	}
	if e := f.find(M{"toDate": "2025-06-25"}, "2025-06-25").sample(t); e.Title != "" {
		t.Errorf("nothing was asked for, got %s", e.Title)
	}
}

func TestTheMostNotableWeatherOfADay(t *testing.T) {
	f := start(t, "America/New_York")
	f.note(f.u, "Weather check", "2025-07-04T15:00:00Z")
	f.sample(f.u, "2025-07-04T10:00:00Z", 30, nil, nil, nil)
	f.sample(f.u, "2025-07-04T11:00:00Z", 2, nil, nil, 4)
	f.sample(f.u, "2025-07-04T12:00:00Z", 5, nil, 3, 1)
	f.sample(f.u, "2025-07-04T13:00:00Z", 15, nil, 3, nil)
	if e := f.search(M{}).sample(t); e.StartUtc != "2025-07-04T12:00:00Z" {
		t.Errorf("got %+v", e)
	}
	if e := f.search(weather(M{"conditions": []string{"RAIN"}, "minTempC": 10})).sample(t); e.StartUtc != "2025-07-04T13:00:00Z" {
		t.Errorf("got %+v", e)
	}
}

func TestWhatFitsIsShownBeforeTheRest(t *testing.T) {
	f := start(t, "America/New_York")
	place := f.favorite(f.u, "Gallery", "Boston", "United States")
	for i := range 6 {
		start := fmt.Sprintf("2025-08-02T05:%d0:00Z", i)
		f.stay(f.u, start, 500, place, nil)
		f.trip(f.u, start, 100, 500, "WALK")
		f.note(f.u, fmt.Sprint("Visit ", i), start)
		f.label(f.u, fmt.Sprint("Label ", i), start, nil)
		f.sample(f.u, start, 15, nil, nil, nil)
	}
	f.sample(f.u, "2025-08-03T00:00:00Z", 20, nil, 1, nil)
	long := f.stay(f.u, "2025-08-03T03:00:00Z", 7200, place, nil)
	d := f.find(M{"toDate": "2025-08-02", "stay": M{"minDurationSeconds": 7000}, "weather": M{"conditions": []string{"RAIN"}}}, "2025-08-02").Days[0]
	if c := d.Counts; c.Stays != 7 || c.Trips != 6 || c.Notes != 6 {
		t.Errorf("got %+v", c)
	}
	for kind, most := range map[string]int{"STAY": 5, "TRIP": 5, "NOTE": 3, "LABEL": 5, "WEATHER": 1} {
		if n := len(d.of(kind)); n != most || !d.HasMore[kind] {
			t.Errorf("%d of %s, more: %v", n, kind, d.HasMore)
		}
	}
	first := d.of("STAY")[0]
	if first.ID != long || first.StartUtc != "2025-08-03T03:00:00Z" || first.EndUtc != "2025-08-03T04:00:00Z" || first.Metrics["durationSeconds"] != 7200.0 ||
		first.Metrics["clippedDurationSeconds"] != 3600.0 || !slices.Equal(first.Matched, []string{"stay"}) {
		t.Errorf("got %+v", first)
	}
	if e := d.of("WEATHER")[0]; e.StartUtc != "2025-08-03T00:00:00Z" {
		t.Errorf("got %+v", e)
	}
}

func TestPages(t *testing.T) {
	f := start(t, "America/New_York")
	for title, at := range map[string]string{"Third": "2025-09-03T15:00:00Z", "Second": "2025-09-02T15:00:00Z", "First": "2025-09-01T15:00:00Z"} {
		f.note(f.u, title, at)
	}
	first := f.post(M{"query": M{"places": []M{}, "trip": M{"types": []string{}}, "stay": M{}, "weather": M{}}, "limit": 1})
	first.want(t, "2025-09-03")
	if len(first.Query) != 1 || first.Query["version"] != 1.0 || !first.Complete || first.NextCursor == "" {
		t.Errorf("got %+v", first)
	}
	f.note(f.u, "Added before the first", "2025-08-30T15:00:00Z")
	second := f.post(M{"query": M{}, "limit": 2, "cursor": first.NextCursor})
	second.want(t, "2025-09-02", "2025-09-01")
	if second.NextCursor != "" {
		t.Error("there is no more")
	}

	other := f.b.User("other")
	other.Post(path, M{"query": M{}, "cursor": first.NextCursor}).WantProblem(400, "INVALID_TIMELINE_REQUEST")
	f.refused(M{"query": M{"text": "First"}, "cursor": first.NextCursor}, "cursor")
	f.zone("UTC")
	f.refused(M{"query": M{}, "cursor": first.NextCursor}, "cursor")
}

// The first page was made yesterday, before midnight.
func TestTheNextPageKeepsThePeriodAfterMidnight(t *testing.T) {
	f := start(t, "UTC")
	today := time.Now().UTC()
	date := func(ago int) string { return today.AddDate(0, 0, -ago).Format(time.DateOnly) }
	for i := range 4 {
		f.note(f.u, "Note", date(i)+"T00:00:00Z")
	}
	cursor := decode(t, f.post(M{"query": M{}, "limit": 1}).NextCursor)
	if cursor["toDate"] != date(0) || cursor["fromDate"] != date(3) || cursor["beforeDay"] != date(0) {
		t.Errorf("got %v", cursor)
	}
	cursor["toDate"], cursor["beforeDay"] = date(1), date(1)
	next := f.post(M{"query": M{}, "limit": 1, "cursor": encode(t, cursor)})
	next.want(t, date(2))
	if c := decode(t, next.NextCursor); c["toDate"] != date(1) || c["fromDate"] != date(3) || c["beforeDay"] != date(2) {
		t.Errorf("got %v", c)
	}
	cursor["beforeDay"] = date(-1)
	f.refused(M{"query": M{}, "cursor": encode(t, cursor)}, "cursor")
}

func decode(t *testing.T, cursor string) (v M) {
	t.Helper()
	text, err := base64.RawURLEncoding.DecodeString(cursor)
	if err == nil {
		err = json.Unmarshal(text, &v)
	}
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func encode(t *testing.T, cursor M) string {
	t.Helper()
	text, err := json.Marshal(cursor)
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(text)
}

func TestInvalidRequests(t *testing.T) {
	f := start(t, "UTC")
	long := strings.Repeat("x", 201)
	for _, c := range [][2]string{
		{`null`, "query"},
		{`{"query":{},"maxResults":10}`, "maxResults"},
		{`{"query":{"hasNotes":true}}`, "query.hasNotes"},
		{`{"query":{"trip":{"minDistance":10}}}`, "query.trip.minDistance"},
		{`{"query":{"version":2}}`, "version"},
		{`{"query":{"fromDate":"2025-2-01"}}`, "fromDate"},
		{`{"query":{"toDate":"2025-02-29"}}`, "toDate"},
		{`{"query":{"fromDate":"2025-05-02","toDate":"2025-05-01"}}`, "fromDate"},
		{`{"query":{},"limit":0}`, "limit"},
		{`{"query":{},"limit":51}`, "limit"},
		{`{"query":{},"limit":2.5}`, "limit"},
		{`{"query":{"text":""}}`, "text"},
		{`{"query":{"text":"  \t  "}}`, "text"},
		{`{"query":{"text":123}}`, "text"},
		{`{"query":{"text":"` + long + `"}}`, "text"},
		{`{"query":{"stay":{"minDurationSeconds":-1}}}`, "minDurationSeconds"},
		{`{"query":{"trip":{"minDurationSeconds":-1}}}`, "minDurationSeconds"},
		{`{"query":{"trip":{"minDistanceMeters":-1}}}`, "minDistanceMeters"},
		{`{"query":{"trip":{"types":["HIKE"]}}}`, "types"},
		{`{"query":{"trip":{"types":[0]}}}`, "types"},
		{`{"query":{"trip":{"types":[null]}}}`, "trip.types must not contain null"},
		{`{"query":{"places":[{"type":"UNKNOWN"}]}}`, "type"},
		{`{"query":{"places":[{"type":"CITY","town":"x"}]}}`, "query.places.town"},
		{`{"query":{"places":[{"type":"CITY"}]}}`, "name"},
		{`{"query":{"places":[{"type":"COUNTRY","name":" "}]}}`, "name"},
		{`{"query":{"places":[{"type":"FAVORITE"}]}}`, "id"},
		{`{"query":{"labelIds":[` + strings.Repeat("1,", 20) + `1]}}`, "labelIds"},
		{`{"query":{"weather":{"minTempC":5,"maxTempC":4}}}`, "minTempC"},
		{`{"query":{"weather":{"conditions":["HAIL"]}}}`, "conditions"},
		{`{"query":{"weather":{"conditions":"RAIN"}}}`, "conditions"},
		{`{"query":{"hasNote":"true"}}`, "hasNote"},
		{`{"query":{"weather":{"rain":true}}}`, "query.weather.rain"},
		{`{"query":{"photos":{"hasPhotos":false,"text":"beach"}}}`, "photos.hasPhotos"},
		{`{"query":{"photos":{"hasPhotos":"true"}}}`, "photos.hasPhotos"},
		{`{"query":{"photos":{"text":"  "}}}`, "photos.text"},
		{`{"query":{"photos":{"text":123}}}`, "photos.text"},
		{`{"query":{"photos":{"text":"` + long + `"}}}`, "photos.text"},
		{`{"query":{},"cursor":"invalid!"}`, "cursor"},
	} {
		f.refused(jsonText(c[0]), c[1])
	}
}

type jsonText string

func (t jsonText) MarshalJSON() ([]byte, error) { return []byte(t), nil }

func TestPhotosWithoutImmich(t *testing.T) {
	f := start(t, "UTC")
	f.note(f.u, "Photo trip", "2025-07-01T15:00:00Z")
	for _, photos := range []any{nil, M{}} {
		if r := f.find(M{"photos": photos}, "2025-07-01"); r.Query["photos"] != nil || r.SourceStatus.Photos != "NOT_CONFIGURED" {
			t.Errorf("got %+v", r)
		}
	}
	r := f.find(M{"photos": M{"text": "  mountains  "}})
	if got := fmt.Sprint(r.Query["photos"], r.SourceStatus.Photos, r.Approximate); got != "map[hasPhotos:true text:mountains]NOT_CONFIGUREDfalse" {
		t.Errorf("got %s", got)
	}
}
