package favorite

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// store reads and writes the favorites of one user. Within a transaction it is made with the DB of the transaction.
//
// The database keeps the histories in order: a favorite saved without a history gets a new one, a history goes with its
// last version, and overlapping periods are refused when the transaction commits.
type store struct {
	db     pg.DB
	userID uuid.UUID
}

const selectVersions = `
	SELECT f.id, f.user_id, f.history_id, h.revision, f.type, f.name, f.city, f.country, f.valid_from, f.valid_until,
		CASE WHEN f.valid_until <= now() THEN 'PAST' WHEN f.valid_from > now() THEN 'SCHEDULED' ELSE 'ACTIVE' END AS status,
		(SELECT p.id FROM favorite_locations p WHERE p.history_id = f.history_id AND p.valid_until = f.valid_from
			ORDER BY p.valid_from NULLS FIRST, p.id LIMIT 1) AS predecessor_id,
		(SELECT n.id FROM favorite_locations n WHERE n.history_id = f.history_id AND n.valid_from = f.valid_until
			ORDER BY n.id LIMIT 1) AS successor_id,
		st_y(inside.point) AS latitude, st_x(inside.point) AS longitude,
		st_ymax(f.geometry) AS north, st_xmax(f.geometry) AS east, st_ymin(f.geometry) AS south, st_xmin(f.geometry) AS west,
		st_asgeojson(f.geometry, 15, 0)::jsonb AS geometry
	FROM favorite_locations f
	JOIN favorite_history h ON h.id = f.history_id
	CROSS JOIN LATERAL (SELECT CASE WHEN f.type = 'POINT' THEN f.geometry ELSE st_pointonsurface(f.geometry) END AS point) inside
	WHERE f.user_id = @user`

const oldestFirst = ` ORDER BY f.valid_from NULLS FIRST, f.id`

// all returns every version of every favorite. A version and the revision of its history come from one statement: read
// separately, an old version could get the revision of a change it does not show.
func (s store) all(ctx context.Context) ([]*Version, error) {
	return pg.Refs[Version](ctx, s.db, selectVersions+oldestFirst, pg.Args{"user": s.userID})
}

func (s store) byID(ctx context.Context, ids []int64) ([]*Version, error) {
	return pg.Refs[Version](ctx, s.db, selectVersions+` AND f.id = ANY(@ids)`+oldestFirst, pg.Args{"user": s.userID, "ids": ids})
}

func (s store) ofHistories(ctx context.Context, ids ...uuid.UUID) ([]*Version, error) {
	return pg.Refs[Version](ctx, s.db, selectVersions+` AND f.history_id = ANY(@ids)`+oldestFirst, pg.Args{"user": s.userID, "ids": ids})
}

type owner struct {
	ID        int64
	UserID    uuid.UUID
	HistoryID uuid.UUID
}

// owners returns to whom favorites belong. Unlike the other methods it finds those of other users too.
func (s store) owners(ctx context.Context, ids []int64) (map[int64]owner, error) {
	rows, err := pg.List[owner](ctx, s.db, `SELECT id, user_id, history_id FROM favorite_locations WHERE id = ANY(@ids)`, pg.Args{"ids": ids})
	owners := map[int64]owner{}
	for _, o := range rows {
		owners[o.ID] = o
	}
	return owners, err
}

// lock keeps others from changing histories until the transaction ends, and returns their revisions. The order of the
// IDs prevents that two changes wait for each other.
func (s store) lock(ctx context.Context, histories []uuid.UUID) (map[uuid.UUID]int64, error) {
	type row struct {
		ID       uuid.UUID
		Revision int64
	}
	rows, err := pg.List[row](ctx, s.db, `SELECT id, revision FROM favorite_history
		WHERE user_id = @user AND id = ANY(@ids) ORDER BY id FOR UPDATE`, pg.Args{"user": s.userID, "ids": histories})
	revisions := map[uuid.UUID]int64{}
	for _, r := range rows {
		revisions[r.ID] = r.Revision
	}
	return revisions, err
}

func (s store) increaseRevisions(ctx context.Context, histories []uuid.UUID) error {
	_, err := s.db.Exec(ctx, `UPDATE favorite_history SET revision = revision + 1 WHERE id = ANY(@ids)`, pg.Args{"ids": histories})
	return err
}

// insert saves a new version and sets its ID and history. Without a history it starts a new one.
func (s store) insert(ctx context.Context, v *Version) error {
	var history *uuid.UUID
	if v.HistoryID != uuid.Nil() {
		history = &v.HistoryID
	}
	return s.db.QueryRow(ctx, `
		INSERT INTO favorite_locations (user_id, history_id, type, name, city, country, valid_from, valid_until, geometry)
		VALUES (@user, @history, @type, @name, @city, @country, @from, @until, st_geomfromgeojson(@geometry::text))
		RETURNING id, history_id`,
		pg.Args{"user": s.userID, "history": history, "type": v.Type, "name": v.Name, "city": v.City, "country": v.Country,
			"from": v.ValidFrom, "until": v.ValidUntil, "geometry": string(v.Geometry)}).Scan(&v.ID, &v.HistoryID)
}

// update saves everything about a version but its location.
func (s store) update(ctx context.Context, v *Version) error {
	_, err := s.db.Exec(ctx, `
		UPDATE favorite_locations SET name = @name, city = @city, country = @country, valid_from = @from, valid_until = @until
		WHERE id = @id`, pg.Args{"id": v.ID, "name": v.Name, "city": v.City, "country": v.Country, "from": v.ValidFrom, "until": v.ValidUntil})
	return err
}

// move changes the location. It returns false when the new one is the same place, for example the same area drawn from
// another corner.
func (s store) move(ctx context.Context, v *Version, geometry jsontext.Value) (moved bool, err error) {
	v.Geometry = geometry
	err = s.db.QueryRow(ctx, `
		UPDATE favorite_locations f SET geometry = st_geomfromgeojson(@geometry::text)
		FROM (SELECT id, geometry FROM favorite_locations WHERE id = @id) before
		WHERE f.id = before.id RETURNING NOT st_equals(f.geometry, before.geometry)`,
		pg.Args{"id": v.ID, "geometry": string(geometry)}).Scan(&moved)
	return moved, err
}

func (s store) delete(ctx context.Context, id int64) error {
	_, err := s.db.Exec(ctx, `DELETE FROM favorite_locations WHERE id = @id`, pg.Args{"id": id})
	return err
}

// inside returns a point inside an area, or ok = false when its edges cross or it has no surface.
func (s store) inside(ctx context.Context, area jsontext.Value) (lat, lon float64, ok bool, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT coalesce(st_y(point), 0), coalesce(st_x(point), 0), valid
		FROM (SELECT valid, CASE WHEN valid THEN st_pointonsurface(area) END AS point
			FROM (SELECT area, st_isvalid(area) AND st_area(area) > 0 AS valid FROM st_geomfromgeojson(@area::text) area) a) p`,
		pg.Args{"area": string(area)}).Scan(&lat, &lon, &ok)
	return lat, lon, ok, err
}

// Version is a favorite during one period. A place that was renamed or moved has several, which form its history. A
// period includes its start and not its end; nil means that it has none.
type Version struct {
	ID            int64
	UserID        uuid.UUID
	HistoryID     uuid.UUID
	Revision      int64 // of the history
	Type          Type
	Name          string
	City          *string
	Country       *string
	ValidFrom     *time.Time
	ValidUntil    *time.Time
	Status        string // ACTIVE, PAST or SCHEDULED
	PredecessorID *int64 // the version that ends where this one begins
	SuccessorID   *int64
	Latitude      float64 // of an area: of a point inside
	Longitude     float64
	North, East   float64
	South, West   float64
	Geometry      jsontext.Value // GeoJSON
}

//openapi:schema FavoriteLocationType
type Type string

const (
	Point Type = "POINT"
	Area  Type = "AREA"
)

func geoJSON(kind string, coordinates any) jsontext.Value {
	text, err := json.Marshal(map[string]any{"type": kind, "coordinates": coordinates})
	if err != nil {
		panic(err) // coordinates are finite numbers
	}
	return text
}

type known struct {
	ID            int64
	HistoryID     uuid.UUID
	City, Country *string
}

// same finds a version with the same name, place and period.
func (s store) same(ctx context.Context, v *Version) (*known, error) {
	return pg.One[known](ctx, s.db, `SELECT id, history_id, city, country FROM favorite_locations WHERE user_id = @user AND name = @name AND type = @type
		AND st_equals(geometry, st_geomfromgeojson(@geometry::text)) AND valid_from IS NOT DISTINCT FROM @from AND valid_until IS NOT DISTINCT FROM @until ORDER BY id LIMIT 1`,
		pg.Args{"user": s.userID, "name": v.Name, "type": v.Type, "geometry": string(v.Geometry), "from": v.ValidFrom, "until": v.ValidUntil})
}

func (s store) completePlace(ctx context.Context, id int64, city, country *string) error {
	_, err := s.db.Exec(ctx, `UPDATE favorite_locations SET city = coalesce(city, @city), country = coalesce(country, @country) WHERE id = @id`, pg.Args{"id": id, "city": city, "country": country})
	return err
}

// isFree tells whether no version of a history applies in a period.
func (s store) isFree(ctx context.Context, history uuid.UUID, from, until *time.Time) (free bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM favorite_locations WHERE history_id = @history
		AND tstzrange(valid_from, valid_until) && tstzrange(@from, @until))`, pg.Args{"history": history, "from": from, "until": until}).Scan(&free)
	return free, err
}
