package immich_test

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/immich"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

const (
	path   = "/integrations/immich"
	albumA = "a0000000-0000-4000-8000-000000000001"
	albumB = "b0000000-0000-4000-8000-000000000002"
)

// photo has an ID that looks like one of Immich.
func photo(n int) string { return fmt.Sprintf("c%07d-0000-4000-8000-000000000000", n) }

// server is an Immich of version 4 with photos in albums. It does not say how many there are.
type server struct {
	*httptest.Server
	photos   []M
	pageSize int

	mu       sync.Mutex
	instead  http.HandlerFunc // answers all requests, if it is not nil
	requests []string
	searches []M
}

func startServer(t *testing.T) *server {
	s := &server{pageSize: 3}
	s.Server = httptest.NewServer(s)
	t.Cleanup(s.Close)
	return s
}

// add adds a photo and returns its ID.
func (s *server) add(taken string, lat, lon float64, albums ...string) string {
	id := photo(len(s.photos) + 1)
	s.photos = append(s.photos, M{"id": id, "type": "IMAGE", "ownerId": "me", "visibility": "timeline", "originalFileName": id + ".jpg", "fileCreatedAt": taken, "albums": albums,
		"width": 3024, "height": 4032, "isFavorite": true, "exifInfo": M{"latitude": lat, "longitude": lon, "rating": 4, "city": "Kyiv"}})
	return id
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, r.Method+" "+r.URL.RequestURI())
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Header.Get("X-Api-Key") != "key":
		w.WriteHeader(401)
	case s.instead != nil:
		s.instead(w, r)
	case r.URL.Path == "/api/users/me":
		io.WriteString(w, `{"id": "me"}`)
	case r.URL.Path == "/api/albums":
		io.WriteString(w, `[{"id": "`+albumA+`", "albumName": "Summer", "assetCount": 4}]`)
	case r.URL.Path == "/api/search/metadata":
		var q M
		json.UnmarshalRead(r.Body, &q)
		s.searches = append(s.searches, q)
		s.search(w, q)
	case strings.HasPrefix(r.URL.Path, "/api/assets/"):
		w.Header().Set("Content-Type", "image/jpeg")
		io.WriteString(w, "a picture")
	default:
		w.WriteHeader(404)
	}
}

func (s *server) search(w http.ResponseWriter, q M) {
	text := func(name string) string { v, _ := q[name].(string); return v }
	var found []M
	for _, p := range s.photos {
		at := p["fileCreatedAt"].(string)
		in := text("takenAfter") <= at && (text("takenBefore") == "" || at <= text("takenBefore")) && (text("city") == "" || p["exifInfo"].(M)["city"] == text("city"))
		wanted, _ := q["albumIds"].([]any)
		for _, album := range wanted { // the photo must be in all of them
			in = in && slices.Contains(p["albums"].([]string), album.(string))
		}
		if in {
			found = append(found, p)
		}
	}
	page := 1
	if n, ok := q["page"].(float64); ok {
		page = int(n)
	}
	first := min((page-1)*s.pageSize, len(found))
	last := min(first+s.pageSize, len(found))
	assets := M{"count": last - first, "items": append([]M{}, found[first:last]...), "nextPage": nil}
	if last < len(found) {
		assets["nextPage"] = strconv.Itoa(page + 1)
	}
	json.MarshalWrite(w, M{"assets": assets})
}

func (s *server) took() (requests []string, searches []M) {
	s.mu.Lock()
	defer s.mu.Unlock()
	requests, searches = s.requests, s.searches
	s.requests, s.searches = nil, nil
	return requests, searches
}

func (s *server) answer(h http.HandlerFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.instead = h
}

func (s *server) say(status int, text string) {
	s.answer(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status); io.WriteString(w, text) })
}

func (s *server) connect(u *testkit.User) {
	u.Put(path, M{"serverUrl": s.URL + "/", "apiKey": "key", "enabled": true}).Want(204)
	s.took()
}

func TestTheConnection(t *testing.T) {
	t.Parallel()
	b, s := testkit.Start(t), startServer(t)
	anna := b.User("anna")
	anna.Get(path).Want(204)
	s.connect(anna)
	if c := testkit.JSON[M](anna.Get(path).Want(200)); c["apiKey"] == "key" || c["apiKey"] == nil || c["serverUrl"] != s.URL || c["enabled"] != true {
		t.Errorf("got %v", c)
	}
	mask := testkit.JSON[M](anna.Get(path).Want(200))["apiKey"]
	anna.Put(path, M{"serverUrl": s.URL, "apiKey": mask, "enabled": true}).Want(204)
	if albums := testkit.JSON[[]M](anna.Get(path + "/albums").Want(200)); len(albums) != 1 || albums[0]["albumName"] != "Summer" { // the key is still the same
		t.Errorf("got %v", albums)
	}
	for _, refused := range []string{"http://169.254.169.254", "http://169.254.170.2:80", "http://[fd00:ec2::254]", "http://[::ffff:169.254.169.254]", "http://100.100.100.200", "ftp://immich.example.com", "immich.example.com:2283"} {
		anna.Put(path, M{"serverUrl": refused, "apiKey": "key", "enabled": true}).WantProblem(400, "INVALID_IMMICH_CONFIG")
	}
	for _, usual := range []string{"http://192.168.1.10:2283", "http://10.0.0.5:2283", "http://localhost:2283", "http://127.0.0.1:2283", "http://100.64.12.7:2283", "http://[fd12:3456::10]:2283"} {
		anna.Put(path, M{"serverUrl": usual, "apiKey": "key", "enabled": true}).Want(204)
	}
	// An earlier version has stored it
	b.Exec(`UPDATE users SET immich_preferences = '{"serverUrl": "http://169.254.169.254", "apiKey": "key", "enabled": true}' WHERE id = $1`, anna.ID)
	anna.Get(path+"/albums").WantProblem(502, "BAD_GATEWAY")
	anna.Get(path+"/photos/"+photo(1)+"/thumbnail").WantProblem(404, "IMMICH_PHOTO_NOT_FOUND")
}

func TestTestingAConnection(t *testing.T) {
	t.Parallel()
	b, s := testkit.Start(t), startServer(t)
	anna := b.User("anna")
	for i := range 5 {
		s.add(fmt.Sprintf("2015-06-0%dT10:00:00Z", i+1), 50, 30)
	}
	test := func(address string) M {
		return testkit.JSON[M](anna.Post(path+"/connection-tests", M{"serverUrl": address, "apiKey": "key"}).Want(200))
	}
	if r := test(s.URL); r["success"] != true || r["totalAssets"] != 3.0 { // those of the first page
		t.Errorf("got %v", r)
	}
	s.say(418, "teapot with a secret")
	if r := test(s.URL); r["success"] != false || strings.Contains(fmt.Sprint(r), "secret") || !strings.Contains(fmt.Sprint(r["details"]), "418") {
		t.Errorf("got %v", r)
	}
	s.say(401, `{"message": "Invalid API key"}`)
	if r := test(s.URL); r["status"] != "AUTHENTICATION_FAILED" {
		t.Errorf("got %v", r)
	}
	s.answer(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "http://169.254.169.254/latest/meta-data/")
		w.WriteHeader(303)
	})
	if r := test(s.URL); r["success"] != false {
		t.Errorf("got %v", r)
	}
	if r := test("http://169.254.169.254"); r["success"] != false || !strings.Contains(fmt.Sprint(r["details"]), "not allowed") {
		t.Errorf("got %v", r)
	}
	if r := test("http://127.0.0.1:1"); r["success"] != false || r["status"] != "CONNECTION_TIMEOUT" {
		t.Errorf("got %v", r)
	}
	if r := testkit.JSON[M](anna.Post(path+"/connection-tests", M{"serverUrl": s.URL}).Want(200)); r["status"] != "API_KEY_REQUIRED" {
		t.Errorf("got %v", r)
	}
}

func TestFilesOfPhotos(t *testing.T) {
	t.Parallel()
	b, s := testkit.Start(t), startServer(t)
	anna := b.User("anna")
	s.connect(anna)
	for variant, want := range map[string]string{"thumbnail": "/thumbnail?size=thumbnail", "preview": "/thumbnail?size=preview", "download": "/original"} {
		r := anna.Get(path + "/photos/" + photo(1) + "/" + variant).Want(200)
		if requests, _ := s.took(); string(r.Body) != "a picture" || r.Header.Get("Content-Type") != "image/jpeg" || !slices.Equal(requests, []string{"GET /api/assets/" + photo(1) + want}) {
			t.Errorf("%s: got %q for %v", variant, r.Body, requests)
		}
	}
	for _, id := range []string{"x", "..%2Fusers%2Fme", photo(1) + "%3Fa=b", photo(1) + "%2F..%2F.."} { // would be another address at Immich
		if r := anna.Get(path + "/photos/" + id + "/thumbnail"); r.Status != 404 {
			t.Errorf("%s: got %d", id, r.Status)
		}
	}
	if requests, _ := s.took(); len(requests) != 0 {
		t.Errorf("asked %v", requests)
	}
	s.answer(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("size") == "thumbnail" {
			w.Header().Set("Location", "/api/assets/"+photo(1)+"/thumbnail?size=preview")
			w.WriteHeader(302)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		io.WriteString(w, "the other one")
	})
	if r := anna.Get(path + "/photos/" + photo(1) + "/thumbnail").Want(200); string(r.Body) != "the other one" {
		t.Errorf("got %q", r.Body)
	}
}

func TestSearching(t *testing.T) {
	t.Parallel()
	b, s := testkit.Start(t), startServer(t)
	anna := b.User("anna")
	const period = "?from=2015-06-01T00:00:00Z&to=2015-06-30T00:00:00Z"
	if r := testkit.JSON[M](anna.Get(path + "/photos/search" + period).Want(200)); len(r["photos"].([]any)) != 0 {
		t.Errorf("without a server: %v", r)
	}
	single := s.add("2015-06-01T10:00:00Z", 50.123456, 30.5)
	s.add("2015-06-02T10:00:00Z", 50.2, 30.5)
	latest := s.add("2015-06-03T10:00:00Z", 50.2, 30.5)
	far := s.add("2015-06-04T10:00:00Z", 51, 30.5)
	s.add("2015-08-01T10:00:00Z", 50.2, 30.5)
	s.connect(anna)
	type photos struct {
		Photos []struct {
			ID, ThumbnailURL      string
			Width, Height, Rating int
			IsFavorite            bool
			TakenAt               time.Time
		}
		TotalCount int
		Truncated  bool
	}
	all := testkit.JSON[photos](anna.Get(path + "/photos/search" + period).Want(200))
	if len(all.Photos) != 4 || all.Photos[0].ID != far || all.TotalCount != 4 || all.Truncated {
		t.Fatalf("got %+v", all)
	}
	if p := all.Photos[3]; p.ID != single || p.Width != 3024 || p.Height != 4032 || p.Rating != 4 || !p.IsFavorite || p.ThumbnailURL != "/api/v1/integrations/immich/photos/"+single+"/thumbnail" {
		t.Errorf("got %+v", p)
	}
	if _, searches := s.took(); len(searches) != 2 || searches[0]["withExif"] != true || searches[0]["albumIds"] != nil || searches[0]["takenAfter"] != "2015-06-01T00:00:00Z" {
		t.Errorf("asked %v", searches)
	}
	near := testkit.JSON[photos](anna.Get(path + "/photos/search" + period + "&latitude=50.2&longitude=30.5&radiusMeters=500").Want(200))
	if len(near.Photos) != 2 || near.Photos[0].ID != latest {
		t.Errorf("got %+v", near)
	}

	type markers struct {
		Markers []struct {
			Latitude, Longitude float64
			Count               int
			LatestTakenAt       time.Time
			SinglePhoto         *struct{ ID, ThumbnailURL string }
		}
		TotalPhotos, GeotaggedPhotos int
	}
	m := testkit.JSON[markers](anna.Get(path + "/photos/map-markers" + period).Want(200))
	if len(m.Markers) != 3 || m.TotalPhotos != 4 || m.GeotaggedPhotos != 4 {
		t.Fatalf("got %+v", m)
	}
	for _, marker := range m.Markers {
		if (marker.Count == 1) != (marker.SinglePhoto != nil) || marker.Latitude == 50.2 && (marker.Count != 2 || marker.LatestTakenAt.Day() != 3) || marker.Count == 1 && marker.Latitude < 50.2 && (marker.Latitude != 50.1235 || marker.SinglePhoto.ID != single) {
			t.Errorf("got %+v", marker)
		}
	}
	at := testkit.JSON[photos](anna.Get(path + "/photos/by-marker" + period + "&markerLatitude=50.2&markerLongitude=30.5&limit=1").Want(200))
	if len(at.Photos) != 1 || at.Photos[0].ID != latest || at.TotalCount != 2 {
		t.Errorf("got %+v", at)
	}
	anna.Get(path+"/photos/search?from=yesterday&to=x").WantProblem(400, "INVALID_IMMICH_SEARCH")
	anna.Get(path+"/photos/by-marker"+period).WantProblem(400, "INVALID_IMMICH_SEARCH")
	for _, status := range []int{401, 403, 500} {
		s.say(status, "a secret of the server")
		if p := anna.Get(path+"/photos/search"+period+"&city="+fmt.Sprint("x", status)).WantProblem(502, "BAD_GATEWAY"); strings.Contains(fmt.Sprint(p), "secret") {
			t.Errorf("got %v", p)
		}
	}
}

// Of a period a card shows only some photos, and it must not wait for the server.
func TestPreviews(t *testing.T) {
	t.Parallel()
	b, s := testkit.Start(t), startServer(t)
	anna := b.User("anna")
	from, to := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC)
	photos := immich.NewService(b.DB, config.Immich{SearchTimeout: time.Minute, FileTimeout: time.Minute, CacheTTL: time.Minute, CacheEntries: 100}, nil, nil)
	ids := func(count int) string {
		sample := photos.Preview(t.Context(), anna.ID, from, to, count)
		var numbers []string
		for _, p := range sample.Photos {
			numbers = append(numbers, strings.TrimLeft(p.ID[1:8], "0"))
		}
		return fmt.Sprint(strings.Join(numbers, " "), ", looked at ", sample.Looked, ", complete: ", sample.Complete)
	}
	const none = ", looked at 0, complete: true"
	if got := ids(3); got != none {
		t.Errorf("without a server: %s", got)
	}
	for i := range 12 {
		s.add(fmt.Sprintf("2026-01-%02dT10:00:00Z", 10+i), 50, 30)
	}
	s.pageSize = 50
	s.connect(anna)
	if got := ids(3); got != "1 6 10, looked at 10, complete: true" {
		t.Errorf("got %s", got)
	}
	if _, searches := s.took(); len(searches) != 1 || searches[0]["size"] != 50.0 || searches[0]["page"] != 1.0 || searches[0]["takenAfter"] != "2026-01-10T00:00:00Z" {
		t.Errorf("asked %v", searches)
	}
	s.pageSize = 9
	if got := ids(9); got != "1 3 4 6 7 9, looked at 9, complete: false" { // never more than six
		t.Errorf("got %s", got)
	}
	s.connect(anna) // forgets the answers
	s.say(500, "")
	if got := ids(3); got != none {
		t.Errorf("the server fails: %s", got)
	}
	s.connect(anna)
	s.answer(func(http.ResponseWriter, *http.Request) { time.Sleep(5 * time.Second) }) // longer than anybody waits for a preview
	begin := time.Now()
	if got := ids(3); got != none || time.Since(begin) > 6*time.Second {
		t.Errorf("the server is slow: %s after %v", got, time.Since(begin))
	}
}

func TestAnAlbumIsShared(t *testing.T) {
	t.Parallel()
	b, s := testkit.Start(t), startServer(t)
	anna := b.User("anna")
	var in []string
	for i := range 5 {
		in = append(in, s.add(fmt.Sprintf("2015-06-0%dT10:00:00Z", i+1), 50, 30, albumA))
	}
	other := s.add("2015-06-02T12:00:00Z", 50, 30, albumB)
	s.connect(anna)
	link := testkit.JSON[M](anna.Post("/share-links", M{"name": "Trip", "share_type": "TIMELINE", "expires_at": time.Now().Add(2 * time.Hour), "start_date": "2015-06-01T00:00:00Z", "end_date": "2015-06-30T00:00:00Z",
		"show_current_location": false, "show_photos": true, "immich_album_id": albumA}).Want(201))["id"].(string)
	public := "/public/share-links/" + link
	guest := b.Bearer(testkit.JSON[M](b.Anonymous().Post(public+"/access-tokens", M{"password": ""}).Want(200))["access_token"].(string))
	var got []string
	for _, p := range testkit.JSON[struct{ Photos []struct{ ID string } }](guest.Get(public + "/photos").Want(200)).Photos {
		got = append(got, p.ID)
	}
	if slices.Sort(got); !slices.Equal(got, in) {
		t.Errorf("got %v, want %v", got, in)
	}
	requests, searches := s.took()
	if len(searches) != 2 || slices.ContainsFunc(searches, func(q M) bool { return fmt.Sprint(q["albumIds"]) != "["+albumA+"]" }) {
		t.Errorf("asked %v", searches)
	}
	guest.Get(public + "/photos/" + in[0] + "/thumbnail").Want(200)
	guest.Get(public + "/photos/" + other + "/thumbnail").Want(404)
	if requests, _ = s.took(); slices.ContainsFunc(requests, func(r string) bool { return strings.Contains(r, other) }) {
		t.Errorf("asked for a photo of another album: %v", requests)
	}
}

// Photos fill the days on which nothing was recorded.
func TestPhotosBecomeStays(t *testing.T) {
	t.Parallel()
	b, s := testkit.Start(t), startServer(t)
	anna := b.User("anna")
	const latA, lonA, latB, lonB = 50.45, 30.52, 50.50, 30.60
	first := s.add("2015-06-01T10:00:00Z", latA, lonA, albumA)
	second := s.add("2015-06-01T11:00:00Z", latB, lonB, albumB)
	s.add("2015-06-03T12:00:00Z", latA, lonA)
	b.Exec(`INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, accuracy, source_type, created_at)
		SELECT $1, 'x', st_setsrid(st_makepoint($2, $3), 4326), '2015-06-03T08:00Z'::timestamptz + n * interval '1 minute', 10, 'OWNTRACKS', now() FROM generate_series(0, 60) n`, anna.ID, lonB, latB)
	anna.Get(path+"/timeline-imports/preview").WantProblem(400, "INVALID_IMMICH_CONFIG")
	s.connect(anna)

	type plan struct {
		PhotosFound, StayCount int
		Skipped                struct{ DayHasTracking int }
		Stays                  []struct{ PhotoID string }
	}
	p := testkit.JSON[plan](anna.Get(path + "/timeline-imports/preview").Want(200))
	if p.PhotosFound != 3 || p.StayCount != 2 || p.Skipped.DayHasTracking != 1 || p.Stays[0].PhotoID != first || p.Stays[1].PhotoID != second {
		t.Errorf("got %+v", p)
	}
	albums := url.Values{"albumIds": {albumA, albumB}, "startTime": {"2015-06-01T00:00:00Z"}, "endTime": {"2015-06-30T00:00:00Z"}}
	if p := testkit.JSON[plan](anna.Get(path + "/timeline-imports/preview?" + albums.Encode()).Want(200)); p.PhotosFound != 2 { // those of either album
		t.Errorf("got %+v", p)
	}
	anna.Get(path+"/timeline-imports/preview?startTime=2015-06-01T00:00:00Z").WantProblem(400, "INVALID_DATE_RANGE")

	take := func(body M) {
		t.Helper()
		job := testkit.JSON[M](anna.Post(path+"/timeline-imports", body).Want(200))
		if inner, ok := job["job"].(M); ok {
			job = inner
		}
		b.Eventually("the import has ended", func() bool {
			status := testkit.JSON[M](anna.Get("/imports/" + job["importJobId"].(string)).Want(200))["status"]
			if status == "failed" {
				t.Fatal("the import has failed")
			}
			return status == "completed"
		})
		anna.WaitForRebuild()
	}
	count := func(source string) int {
		return testkit.Value[int](b, `SELECT count(*)::int FROM gps_points WHERE user_id = $1 AND source_type = $2`, anna.ID, source)
	}
	take(M{"albumIds": []string{}})
	const day = `timestamp >= '2015-06-01' AND timestamp < '2015-06-02'`
	if got := testkit.Value[string](b, `SELECT string_agg(to_char(timestamp AT TIME ZONE 'UTC', 'HH24:MI') || ' ' || stay_duration, ', ' ORDER BY timestamp) FROM timeline_stays WHERE `+day); got != "10:00 900, 11:00 900" {
		t.Errorf("stays: %s", got)
	}
	if n := testkit.Value[int](b, `SELECT count(*)::int FROM timeline_trips WHERE timestamp < '2015-06-02'`); n != 0 {
		t.Errorf("%d trips: nobody knows how the user got there", n)
	}
	if n := testkit.Value[int](b, `SELECT count(*)::int FROM timeline_data_gaps WHERE start_time = '2015-06-01T10:15Z' AND end_time = '2015-06-01T11:00Z'`); n != 1 {
		t.Error("the time between the photos is no gap")
	}
	if count("IMMICH") != 8 || count("OWNTRACKS") != 61 {
		t.Errorf("%d points of photos and %d others", count("IMMICH"), count("OWNTRACKS"))
	}

	s.photos[0]["exifInfo"].(M)["latitude"], s.photos[0]["exifInfo"].(M)["longitude"] = latB, lonB // was corrected in Immich
	take(M{"albumIds": []string{albumA}, "startTime": "2015-06-01T00:00:00Z", "endTime": "2015-06-30T23:59:59Z"})
	if got := testkit.Value[string](b, `SELECT count(*) || ' ' || min(st_y(coordinates)) || ' ' || max(st_y(coordinates)) FROM gps_points WHERE source_type = 'IMMICH'`); got != "4 50.5 50.5" {
		t.Errorf("after importing the period again: %s", got)
	}
	anna.Delete("/gps/points/sources/IMMICH")
}
