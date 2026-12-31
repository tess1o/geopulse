package share_test

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

const secret = "secret1"

func ago(d time.Duration) string { return time.Now().Add(-d).UTC().Format(time.RFC3339Nano) }

func live(name string) M {
	return M{"name": name, "expires_at": ago(-time.Hour), "show_history": true, "history_hours": 24, "share_type": "LIVE_LOCATION"}
}

func timeline(name string) M {
	return M{"name": name, "password": secret, "share_type": "TIMELINE", "start_date": ago(time.Hour), "end_date": ago(-time.Hour)}
}

func with(body M, name string, value any) M {
	body[name] = value
	return body
}

func create(u *testkit.User, body M) (path string) {
	return "/public/share-links/" + testkit.JSON[M](u.Post("/share-links", body).Want(201))["id"].(string)
}

// visitor is somebody without an account who knows the password.
func visitor(b *testkit.Backend, path, password string) *testkit.User {
	token := testkit.JSON[M](b.Anonymous().Post(path+"/access-tokens", M{"password": password}).Want(200))["access_token"].(string)
	return b.Bearer(token)
}

func point(b *testkit.Backend, u *testkit.User, at string, lat float64, accuracy any) {
	b.Exec(`INSERT INTO gps_points (user_id, coordinates, timestamp, accuracy, source_type, created_at) VALUES ($1, st_setsrid(st_makepoint(30.52, $2), 4326), $3::text::timestamptz, $4::text::float8, 'OWNTRACKS', now())`, u.ID, lat, at, accuracy)
}

func get(u *testkit.User, path string) M { return testkit.JSON[M](u.Get(path).Want(200)) }

// row writes values in a line.
func row(values ...any) string { return strings.TrimSuffix(fmt.Sprintln(values...), "\n") }

func want(t *testing.T, what string, got, want any) {
	t.Helper()
	if g, w := fmt.Sprint(got), fmt.Sprint(want); g != w {
		t.Errorf("%s:\n got %s\nwant %s", what, g, w)
	}
}

func TestManaging(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_SHARE_BASE_URL": "https://example.invalid"})
	u, other := b.User("owner"), b.User("other")
	links := get(u, "/share-links")
	want(t, "none", links, M{"links": []any{}, "active_count": 0, "max_links": 10, "base_url": "https://example.invalid"})

	id := strings.TrimPrefix(create(u, with(with(live("Mine"), "password", secret), "immich_album_id", "album")), "/public/share-links/")
	l := get(u, "/share-links")["links"].([]any)[0].(M)
	want(t, "link", row(l["id"], l["has_password"], l["is_active"], l["view_count"], l["show_current_location"], l["show_photos"], l["map_render_mode"], l["immich_album_id"], l["timeline_status"]), id+" true true 0 true false RASTER album <nil>")
	if hash := testkit.Value[string](b, `SELECT password FROM shared_link`); !strings.HasPrefix(hash, "$2") {
		t.Errorf("the password is stored as %q", hash)
	}

	// What is not given stays, except for the history, the album, addresses of maps and the password.
	changed := testkit.JSON[M](u.Put("/share-links/"+id, M{"share_type": "TIMELINE", "start_date": ago(2 * time.Hour), "end_date": ago(time.Hour), "map_render_mode": "VECTOR"}).Want(200))
	want(t, "changed", row(changed["name"], changed["has_password"], changed["show_history"], changed["history_hours"], changed["immich_album_id"], changed["timeline_status"], changed["map_render_mode"], changed["expires_at"] != nil),
		"Mine false false 0 <nil> completed VECTOR true")
	changed = testkit.JSON[M](u.Put("/share-links/"+id, M{"share_type": "LIVE_LOCATION", "start_date": ago(time.Hour)}).Want(200)) // Java fails
	want(t, "a live location has no dates", row(changed["share_type"], changed["start_date"], changed["end_date"]), "LIVE_LOCATION <nil> <nil>")
	want(t, "with a password again", testkit.JSON[M](u.Put("/share-links/"+id, M{"name": "New", "password": "ab"}).Want(200))["has_password"], true)
	visitor(b, "/public/share-links/"+id, "ab")

	other.Put("/share-links/"+id, M{"name": "x"}).WantProblem(404, "SHARED_LINK_NOT_FOUND")
	other.Delete("/share-links/"+id).WantProblem(404, "SHARED_LINK_NOT_FOUND")
	want(t, "of others", get(other, "/share-links")["links"], "[]")
	u.Delete("/share-links/" + id).Want(204)
	u.Delete("/share-links/"+id).WantProblem(404, "SHARED_LINK_NOT_FOUND")
	b.Anonymous().Get("/public/share-links/"+id).WantProblem(404, "SHARED_LINK_NOT_FOUND")
	b.Anonymous().Get("/share-links").WantProblem(401, "AUTHENTICATION_REQUIRED")
	u.WithAPIToken("read").Post("/share-links", live("x")).Want(403)
}

func TestInvalidLinks(t *testing.T) {
	t.Parallel()
	u := testkit.Start(t).User("owner")
	id := strings.TrimPrefix(create(u, live("Mine")), "/public")
	for name, body := range map[string]M{
		"timeline without dates": {"name": "x", "share_type": "TIMELINE"},
		"unknown type":           with(live("x"), "share_type", "EVERYTHING"),
		"end before start":       with(timeline("x"), "end_date", ago(2*time.Hour)),
		"tiles without x":        with(live("x"), "custom_map_tile_url", "https://example.com/{z}/{y}.png"),
		"tiles from a file":      with(live("x"), "custom_map_tile_url", "file:///{z}/{x}/{y}.png"),
		"script as a style":      with(live("x"), "custom_map_style_url", "javascript:alert(1)/style.json"),
		"style without a style":  with(live("x"), "custom_map_style_url", "https://example.com/map"),
	} {
		t.Run(name, func(t *testing.T) {
			u.Post("/share-links", body).WantProblem(400, "INVALID_SHARE_LINK")
			u.Put(id, body).WantProblem(400, "INVALID_SHARE_LINK")
		})
	}
	for _, body := range []M{{}, {"name": " "}, with(live("x"), "expires_at", ago(time.Minute)), with(live("x"), "password", "short"), with(live("x"), "name", strings.Repeat("x", 256))} {
		u.Post("/share-links", body).WantProblem(400, "VALIDATION_FAILED")
	}
	u.Put(id, M{"password": "x"}).WantProblem(400, "VALIDATION_FAILED")
	want(t, "none was stored", len(get(u, "/share-links")["links"].([]any)), 1)
}

func TestLimit(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_SHARING_MAX_LINKS_PER_USER": "3"})
	u := b.User("owner")
	var all sync.WaitGroup
	statuses := make(chan int, 8)
	for range 8 {
		all.Go(func() { statuses <- u.Post("/share-links", live("x")).Status })
	}
	all.Wait()
	close(statuses)
	created := 0
	for status := range statuses {
		if status == 201 {
			created++
		} else if status != 429 {
			t.Errorf("status %d", status)
		}
	}
	want(t, "created at the same time", created, 3)
	u.Post("/share-links", live("x")).WantProblem(429, "SHARED_LINK_LIMIT_EXCEEDED")
	create(u, timeline("the other kind has its own limit"))
	b.Exec(`UPDATE shared_link SET expires_at = now() - interval '1 hour' WHERE id = (SELECT id FROM shared_link WHERE share_type = 'LIVE_LOCATION' LIMIT 1)`)
	create(u, live("expired ones do not count"))
}

func TestVisiting(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u, anyone := b.User("Olena"), b.Anonymous()
	u.Put("/preferences/timeline-display", M{"pathWidth": 6, "customMapTileUrl": "https://tiles.example.com/{z}/{x}/{y}.png?key=private"}).Want(200)
	path := create(u, with(live("Trip"), "password", secret))
	for views := range 2 {
		l := get(anyone, path)
		want(t, "link", row(l["name"], l["shared_by"], l["has_password"], l["view_count"]), fmt.Sprintf("Trip Olena true %d", views))
		appearance := l["map_appearance"].(M)
		want(t, "appearance", row(appearance["pathWidth"], appearance["colorScheme"], appearance["pathColorMode"]), "6 DEFAULT SINGLE")
		if body := fmt.Sprint(l); strings.Contains(body, "private") || strings.Contains(body, u.ID.String()) || strings.Contains(body, "$2") {
			t.Errorf("a visitor sees too much: %s", body)
		}
	}
	b.Exec(`UPDATE users SET full_name = NULL`)
	if by := get(anyone, path)["shared_by"].(string); !strings.Contains(by, "@") {
		t.Errorf("without a name: %q", by)
	}
	anyone.Post(path+"/access-tokens", M{"password": "wrong-password"}).WantProblem(403, "SHARED_LINK_PASSWORD_INVALID")
	anyone.Post(path+"/access-tokens", M{}).WantProblem(403, "SHARED_LINK_PASSWORD_INVALID")
	anyone.Get(path+"/location").WantProblem(401, "SHARED_LINK_TOKEN_REQUIRED")
	visitor(b, create(u, live("without a password")), "")

	guest := visitor(b, path, secret)
	b.Exec(`UPDATE shared_link SET expires_at = now() - interval '1 second'`)
	anyone.Get(path).WantProblem(404, "SHARED_LINK_NOT_FOUND")
	anyone.Post(path+"/access-tokens", M{"password": secret}).WantProblem(404, "SHARED_LINK_NOT_FOUND")
	guest.Get(path+"/location").WantProblem(404, "SHARED_LINK_NOT_FOUND")
}

func TestTokens(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_SHARING_TEMP_TOKEN_LIFESPAN": "1", "GEOPULSE_SHARING_TEMP_TOKEN_TIMELINE_LIFESPAN": "60"})
	u := b.User("owner")
	first, second := create(u, live("a")), create(u, timeline("b"))
	answer := testkit.JSON[M](b.Anonymous().Post(second+"/access-tokens", M{"password": secret}).Want(200))
	want(t, "lasts", answer["expires_in"], 60)
	token := answer["access_token"].(string)
	b.Bearer(token).Get(second + "/timeline").Want(200)
	b.Bearer(token).Get(first+"/location").WantProblem(403, "SHARED_LINK_ACCESS_DENIED")

	payload, signature, _ := strings.Cut(token, ".")
	text, _ := base64.RawURLEncoding.DecodeString(payload)
	longer := base64.RawURLEncoding.EncodeToString([]byte(strings.Split(string(text), ":")[0] + ":99999999999"))
	for _, forged := range []string{"", ".", "x", payload, payload + ".", "." + signature, longer + "." + signature, payload + "." + signature[:10], "%." + signature} {
		if status := b.Bearer(forged).Get(second + "/timeline").Status; status != http.StatusForbidden && status != http.StatusUnauthorized {
			t.Errorf("%q: status %d", forged, status)
		}
	}
	guest := visitor(b, first, "")
	b.Eventually("the token ends", func() bool { return guest.Get(first+"/location").Status == 403 })
}

func TestLiveLocation(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("owner")
	path, alone := create(u, live("with history")), create(u, with(live("without"), "show_history", false))
	guest, other := visitor(b, path, ""), visitor(b, alone, "")
	want(t, "no points", get(guest, path+"/location"), M{"current": nil, "history": []any{}})
	point(b, u, ago(25*time.Hour), 49, "5")
	point(b, u, ago(2*time.Hour), 50, "5")
	point(b, u, ago(time.Hour), 51, nil)
	point(b, b.User("somebody else"), ago(time.Minute), 10, "5")
	where := get(guest, path+"/location")
	want(t, "current", row(where["current"].(M)["latitude"], where["current"].(M)["accuracy"]), "51 <nil>")
	history := where["history"].([]any)
	want(t, "history", row(len(history), history[0].(M)["latitude"], history[1].(M)["latitude"]), "2 50 51")
	where = get(other, alone+"/location")
	want(t, "without history", row(where["current"].(M)["accuracy"], where["history"]), "0 []")
	for _, more := range []string{"/timeline", "/path", "/notes"} {
		guest.Get(path+more).WantProblem(400, "INVALID_SHARED_TIME_RANGE")
	}
	guest.Get(path+"/current-location").WantProblem(400, "INVALID_SHARE_LINK")
}

func TestTimeline(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("owner")
	path := create(u, timeline("t"))
	guest := visitor(b, path, secret)
	guest.Get(path+"/current-location").WantProblem(404, "SHARED_LOCATION_NOT_FOUND")
	point(b, u, ago(2*time.Hour), 49, "5")
	point(b, u, ago(30*time.Minute), 50, "5")
	b.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location_name, location, created_at, last_updated)
		SELECT $1, now() - n * interval '40 minutes', 60, 'Place ' || n, st_setsrid(st_makepoint(30, 50), 4326), now(), now() FROM generate_series(1, 5) n`, u.ID)
	b.Exec(`INSERT INTO timeline_notes (user_id, title, content_markdown, event_time, anchor_type, created_at, updated_at) SELECT $1, 'n', 'text', now() - n * interval '40 minutes', 'TIMESTAMP', now(), now() FROM generate_series(1, 5) n`, u.ID)

	shown := get(guest, path+"/timeline")
	want(t, "timeline", row(shown["staysCount"], shown["stays"].([]any)[0].(M)["locationName"]), "1 Place 1")
	want(t, "path", get(guest, path+"/path")["pointCount"], 1)
	want(t, "current", get(guest, path+"/current-location")["latitude"], 50)
	want(t, "notes", get(guest, path+"/notes"), M{"notes": []any{}, "totalCount": 0, "geopulseCount": 0, "memosCount": 0})
	guest.Get(path+"/location").WantProblem(403, "SHARED_LINK_ACCESS_DENIED")

	want(t, "a part", get(guest, path+"/timeline?from="+ago(20*time.Minute))["staysCount"], 0)
	for _, query := range []string{"from=" + ago(3*time.Hour), "to=" + ago(-3*time.Hour), "from=x", "to=x", "from=" + ago(0) + "&to=" + ago(time.Minute)} {
		guest.Get(path+"/timeline?"+query).WantProblem(400, "INVALID_SHARED_TIME_RANGE")
		guest.Get(path+"/path?"+query).WantProblem(400, "INVALID_SHARED_TIME_RANGE")
	}

	hidden := create(u, with(with(timeline("h"), "show_current_location", false), "show_notes", true))
	guest = visitor(b, hidden, secret)
	guest.Get(hidden+"/current-location").WantProblem(404, "SHARED_LOCATION_NOT_FOUND")
	notes := get(guest, hidden+"/notes")
	want(t, "notes", row(notes["totalCount"], notes["geopulseCount"]), "1 1")
	guest.Get(hidden+"/notes?from="+ago(3*time.Hour)).WantProblem(400, "INVALID_SHARED_TIME_RANGE")

	over := create(u, with(with(timeline("o"), "start_date", ago(3*time.Hour)), "end_date", ago(time.Hour)))
	visitor(b, over, secret).Get(over+"/current-location").WantProblem(404, "SHARED_LOCATION_NOT_FOUND")
}

// Visitors see the timeline as its owner has corrected it, but not that it was corrected.
func TestCorrectionsBehindALink(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, ben := b.User("anna"), b.User("ben")
	at := func(clock string) time.Time {
		v, err := time.Parse(time.RFC3339, "2026-09-15T"+clock+":00Z")
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	home, office := testkit.Place{Lat: 49.8420, Lon: 24.0310}, testkit.Place{Lat: 49.8350, Lon: 24.0750}
	anna.Record(new(testkit.Track).Stay(home, at("06:00"), at("08:00")).Drive(home, office, at("08:01"), at("08:40")).Stay(office, at("08:41"), at("12:00")))
	anna.Rebuild()
	const corrections = "/timeline/corrections"
	stop := M{"segmentType": "STAY", "startTime": at("08:16"), "endTime": at("08:20"), "latitude": 49.8385, "longitude": 24.053, "locationName": "Bakery"}
	group := testkit.JSON[M](anna.Post(corrections, M{"activities": []M{stop}}).Want(200))["groupId"].(string)
	anna.WaitForRebuild()
	anna.Post(corrections, M{"op": "SET_LABEL", "anchorStart": at("08:16"), "anchorEnd": at("08:20"), "payload": M{"visitName": "Breakfast"}}).Want(200)
	anna.WaitForRebuild()
	type stays struct {
		Stays []struct {
			LocationName, VisitName string
			ActiveEditCount         int
		}
	}
	find := func(what string, s stays, edited bool) {
		t.Helper()
		found := false
		for _, stay := range s.Stays {
			if stay.LocationName == "Bakery" && stay.VisitName == "Breakfast" {
				found = true
				if (stay.ActiveEditCount > 0) != edited {
					t.Errorf("%s: %d corrections", what, stay.ActiveEditCount)
				}
			} else if stay.ActiveEditCount > 0 && !edited {
				t.Errorf("%s: %+v", what, stay)
			}
		}
		if !found {
			t.Errorf("%s: got %+v", what, s)
		}
	}
	find("the owner", testkit.JSON[stays](anna.Get("/timeline?from=2026-09-15T00:00:00Z&to=2026-09-15T23:59:00Z").Want(200)), true)
	path := create(anna, M{"name": "Commute", "share_type": "TIMELINE", "expires_at": ago(-2 * time.Hour), "start_date": at("00:00"), "end_date": at("23:59"), "password": "secret"})
	answer := visitor(b, path, "secret").Get(path + "/timeline").Want(200)
	find("a visitor", testkit.JSON[stays](answer), false)
	for _, private := range []string{"beforeValues", "supersededBy", "editApplications", group} {
		if strings.Contains(string(answer.Body), private) {
			t.Errorf("visitors see %s", private)
		}
	}
	if list := testkit.JSON[[]M](ben.Get(corrections).Want(200)); len(list) != 0 {
		t.Errorf("ben sees %v", list)
	}
	if status := ben.Post(corrections+"/"+group+"/undo", nil).Status; status != 404 {
		t.Errorf("ben undoes it: %d", status)
	}
}

func TestAPasswordOfSpacesOpensTheLink(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("owner")
	path := create(u, live("a"))
	id := strings.TrimPrefix(path, "/public/share-links/")
	u.Put("/share-links/"+id, M{"share_type": "LIVE_LOCATION", "password": "   "}).Want(200)
	if stored := testkit.Value[string](b, `SELECT password FROM shared_link`); strings.TrimSpace(stored) == "" {
		t.Error("the password is stored as it is")
	}
	visitor(b, path, "   ")
	b.Anonymous().Post(path+"/access-tokens", M{"password": "  "}).WantProblem(403, "SHARED_LINK_PASSWORD_INVALID")
}

func TestALiveLocationNeedsDatesToBecomeATimeline(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("owner")
	link := "/share-links/" + strings.TrimPrefix(create(u, live("a")), "/public/share-links/")
	u.Put(link, M{"share_type": "TIMELINE"}).Want(400)
	u.Put(link, M{"share_type": "TIMELINE", "start_date": ago(time.Hour)}).Want(400)
	u.Put(link, M{"share_type": "TIMELINE", "start_date": ago(time.Hour), "end_date": ago(0)}).Want(200)
}
