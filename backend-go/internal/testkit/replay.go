package testkit

import (
	"archive/zip"
	"bytes"
	"embed"
	"encoding/json/v2"
	"io"
	"slices"
	"time"
)

//go:embed testdata/*.zip
var recordings embed.FS

// Message is a point as a phone sends it.
type Message struct {
	Lat, Lon float64
	Time     time.Time
	Arrived  time.Time
	Accuracy float64
	Speed    float64 // km/h
	OnWater  *bool   // as the server found that had the points
}

// Recording is what somebody has attached to an issue: a day with their options and favorites. The places are moved and have
// other names.
type Recording struct {
	Messages  []Message
	options   M
	areas     []area
	addresses []address
}

type area struct {
	Name                                                   string
	NorthEastLat, NorthEastLon, SouthWestLat, SouthWestLon float64
}

type address struct {
	RequestLatitude, RequestLongitude, ResultLatitude, ResultLongitude                                                       float64
	DisplayName, ProviderName, City, Country                                                                                 string
	BoundingBoxNorthEastLatitude, BoundingBoxNorthEastLongitude, BoundingBoxSouthWestLatitude, BoundingBoxSouthWestLongitude *float64
}

// Recording reads the attachment of an issue, such as "627".
func (b *Backend) Recording(issue string) *Recording {
	b.t.Helper()
	data, err := recordings.ReadFile("testdata/issue-" + issue + "-debug-export.zip")
	if err != nil {
		b.t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		b.t.Fatal(err)
	}
	read := func(name string, v any) {
		b.t.Helper()
		file, err := archive.Open(name)
		if err != nil {
			return // not all have addresses
		}
		defer file.Close()
		content, err := io.ReadAll(file)
		if err == nil {
			err = json.Unmarshal(content, v, json.MatchCaseInsensitiveNames(true))
		}
		if err != nil {
			b.t.Fatalf("%s: %v", name, err)
		}
	}
	r := &Recording{}
	var points []struct {
		Lat, Lon  float64
		Tst       int64
		Acc, Vel  float64
		CreatedAt *int64 `json:"created_at"`
		OnWater   *bool  `json:"on_water"`
	}
	var addresses struct{ Locations []address }
	read("gps_data.json", &points)
	read("timeline_config.json", &r.options)
	read("favorite_areas.json", &r.areas)
	read("reverse_geocoding.json", &addresses)
	r.addresses = addresses.Locations
	for _, p := range points {
		m := Message{p.Lat, p.Lon, time.Unix(p.Tst, 0).UTC(), time.Unix(p.Tst, 0).UTC(), p.Acc, p.Vel, p.OnWater}
		if p.CreatedAt != nil {
			m.Arrived = time.Unix(*p.CreatedAt, 0).UTC()
		}
		r.Messages = append(r.Messages, m)
	}
	slices.SortStableFunc(r.Messages, func(a, b Message) int { return a.Time.Compare(b.Time) })
	return r
}

// WithoutBoats is for tests that are not about boats, because these need a map of water surfaces.
func (r *Recording) WithoutBoats() *Recording {
	r.options["boatEnabled"] = false
	return r
}

// NewUser returns a user with the options, favorites and addresses of the recording, but without the points.
func (r *Recording) NewUser(b *Backend, name string) *User {
	b.t.Helper()
	u := b.User(name)
	b.Exec(`UPDATE users SET timeline_preferences = $2 WHERE id = $1`, u.ID, r.options)
	for _, a := range r.areas {
		b.Exec(`INSERT INTO favorite_locations (user_id, name, type, geometry) VALUES ($1, $2, 'AREA', st_makeenvelope($3, $4, $5, $6, 4326))`,
			u.ID, a.Name, a.SouthWestLon, a.SouthWestLat, a.NorthEastLon, a.NorthEastLat)
	}
	for _, a := range r.addresses {
		b.Exec(`INSERT INTO reverse_geocoding_location (id, user_id, request_coordinates, result_coordinates, bounding_box, display_name, provider_name, city, country, created_at, last_accessed_at)
			VALUES (nextval('reverse_geocoding_location_seq'), $1, st_setsrid(st_makepoint($2, $3), 4326), st_setsrid(st_makepoint($4, $5), 4326), st_makeenvelope($6, $7, $8, $9, 4326), $10, $11, $12, $13, now(), now())`,
			u.ID, a.RequestLongitude, a.RequestLatitude, a.ResultLongitude, a.ResultLatitude, a.BoundingBoxSouthWestLongitude, a.BoundingBoxSouthWestLatitude,
			a.BoundingBoxNorthEastLongitude, a.BoundingBoxNorthEastLatitude, a.DisplayName, a.ProviderName, a.City, a.Country)
	}
	return u
}

// Deliver sends points in one request, as the app does.
func (u *User) Deliver(messages []Message) {
	u.b.t.Helper()
	points := make([]M, len(messages))
	for i, m := range messages {
		points[i] = M{"timestamp": m.Time, "coordinates": M{"lat": m.Lat, "lng": m.Lon}, "accuracy": m.Accuracy, "battery": 80, "velocity": m.Speed / 3.6, "altitude": 280} // the app sends m/s
	}
	for part := range slices.Chunk(points, 500) {
		u.Post("/gps/points", M{"points": part}).Want(200)
	}
}

// Uploads are the requests of a phone that sends its points every so often.
func Uploads(messages []Message, every time.Duration) (requests [][]Message) {
	var latest int64
	for _, m := range messages {
		if n := m.Time.UnixNano() / int64(every); len(requests) == 0 || n != latest {
			requests, latest = append(requests, nil), n
		}
		requests[len(requests)-1] = append(requests[len(requests)-1], m)
	}
	return requests
}

// Replay delivers the requests, and does the work of the regular job after each.
func (u *User) Replay(requests [][]Message) {
	u.b.t.Helper()
	for _, r := range requests {
		u.Deliver(r)
		u.Update()
	}
}
