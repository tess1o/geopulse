package generation

import (
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/migrate"
	"github.com/tess1o/geopulse/backend-go/internal/pgtest"
)

// An L-shaped area applies until noon, another one of the same shape from then on.
func TestStaysGetTheFavoriteThatAppliesWhenTheyBegin(t *testing.T) {
	t.Parallel()
	fingerprint, err := migrate.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	db, err := pgx.ConnectConfig(t.Context(), pgtest.Copy(t, "gp_schema_"+fingerprint, migrate.Run))
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	user, noon := uuid.New(), time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC)
	if _, err := tx.Exec(t.Context(), `INSERT INTO users (id, email, emailverified) VALUES ($1, 'user@example.com', true)`, user); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `INSERT INTO favorite_locations (user_id, type, name, valid_from, valid_until, geometry)
		SELECT $1, 'AREA', v.name, v.valid_from, v.valid_until, st_geomfromtext('POLYGON((30 50, 30.03 50, 30.03 50.01, 30.01 50.01, 30.01 50.03, 30 50.03, 30 50))', 4326)
		FROM (VALUES ('before', NULL, $2::timestamptz), ('after', $2, NULL)) v (name, valid_from, valid_until)`, user, noon); err != nil {
		t.Fatal(err)
	}
	stay := func(lat, lon float64, at time.Time) *Event {
		return &Event{Kind: Stay, Lat: lat, Lon: lon, Start: Micros(at.UnixMicro())}
	}
	for name, c := range map[string]struct {
		stay *Event
		want string
	}{
		"inside":                {stay(50.02, 30.005, noon.Add(-time.Hour)), "before"},
		"just before noon":      {stay(50.02, 30.005, noon.Add(-time.Microsecond)), "before"},
		"at noon":               {stay(50.02, 30.005, noon), "after"},
		"on the edge":           {stay(50.02, 30.01, noon), "after"},
		"on a vertex":           {stay(50, 30, noon), "after"},
		"a meter outside":       {stay(50.02, 30.01001, noon), "after"},
		"30 meters outside":     {stay(50.02, 30.0104, noon), ""},
		"in the missing corner": {stay(50.02, 30.02, noon), ""},
	} {
		if err := matchFavorites(t.Context(), tx, user, 50, []*Event{c.stay}); err != nil {
			t.Fatal(err)
		}
		if got := c.stay.Place.Name; got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
	other := stay(50.02, 30.005, noon)
	if err := matchFavorites(t.Context(), tx, uuid.New(), 50, []*Event{other}); err != nil || other.Place.Name != "" {
		t.Errorf("another user got %q, %v", other.Place.Name, err)
	}
}
