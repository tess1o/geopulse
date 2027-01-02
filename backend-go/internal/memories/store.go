package memories

import (
	"context"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/journey"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct {
	db     pg.DB
	userID uuid.UUID
}

// stay has "" for what is not known.
type stay struct {
	ID                  int64
	Start               time.Time
	Seconds             int64
	Latitude, Longitude float64
	Name                string
	FavoriteID          *int64
	HistoryID           *string // of the favorite, which survives that the favorite is made anew
	GeocodingID         *int64
	City, Country       string
	Personal            bool // the name is one the user has chosen

	place journey.Stay `db:"-"`
}

func (s *stay) end() time.Time { return s.Start.Add(time.Duration(s.Seconds) * time.Second) }

func (s *stay) placeKey() string { return placeKey(s.HistoryID, s.FavoriteID, s.GeocodingID) }
func (s *stay) hasCity() bool    { return s.City != "" && s.Country != "" }
func (s *stay) hasName() bool    { return strings.TrimSpace(s.Name) != "" }

func (s *stay) locate(c *candidate) {
	c.at(s.placeKey(), s.Name, s.City, s.Country)
}

type trip struct {
	ID                            int64
	Start                         time.Time
	Seconds, Meters               int64
	Movement                      *string
	StartLatitude, StartLongitude float64
}

func (t *trip) end() time.Time { return t.Start.Add(time.Duration(t.Seconds) * time.Second) }

type noted struct {
	ID                  int64
	Title, Snippet      string
	Time                time.Time
	Latitude, Longitude *float64
}

// namedPeriod is a planned trip or a label.
type namedPeriod struct {
	ID      int64
	Name    string
	Start   time.Time
	End     *time.Time
	LabelID *int64
}

type nameds []namedPeriod

func (n *namedPeriod) endOr(t time.Time) time.Time {
	if n.End == nil {
		return t
	}
	return *n.End
}

var forever = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)

// firstVisit is that of a country, or of a city in it.
type firstVisit struct {
	Country, City       string
	StayID              int64
	Start               time.Time
	Latitude, Longitude float64
}

// visited is a place where the user was often, but not for a long time.
type visited struct {
	Favorite                       bool
	PlaceID                        int64
	Name, City, Country            string
	HistoryID                      *string
	VisitDays                      int
	Seconds                        int64
	FirstStart, LastStart, LastEnd time.Time
}

func (s store) args(periods []period) pg.Args {
	froms, tos := make([]time.Time, len(periods)), make([]time.Time, len(periods))
	for i, p := range periods {
		froms[i], tos[i] = p.from, p.to
	}
	return pg.Args{"user": s.userID, "froms": froms, "tos": tos}
}

const periods = `WITH r AS (SELECT * FROM unnest(@froms::timestamptz[], @tos::timestamptz[]) AS r(f, t)) `

// historyStart returns nil when nothing was ever recorded.
func (s store) historyStart(ctx context.Context) (t *time.Time, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT least((SELECT min(timestamp) FROM timeline_stays WHERE user_id = @user), (SELECT min(timestamp) FROM timeline_trips WHERE user_id = @user),
			(SELECT min(event_time) FROM timeline_notes WHERE user_id = @user AND deleted_at IS NULL),
			(SELECT min(start_time) FROM trips WHERE user_id = @user AND status NOT IN ('UPCOMING', 'CANCELLED')),
			(SELECT min(start_time) FROM timeline_labels WHERE user_id = @user))`, pg.Args{"user": s.userID}).Scan(&t)
	return t, err
}

// regular returns places with visits in at least three weeks, all of them before a moment. Of addresses only those to which the user has given a name are theirs.
func (s store) regular(ctx context.Context, zone string, before time.Time) ([]visited, error) {
	return pg.List[visited](ctx, s.db, `
		WITH days AS (
			SELECT favorite_id, CASE WHEN favorite_id IS NULL THEN geocoding_id END AS geocoding_id, (timestamp AT TIME ZONE @zone)::date AS day,
				sum(stay_duration) AS seconds, min(timestamp) AS first_start, max(timestamp) AS last_start, max(timestamp + stay_duration * interval '1 second') AS last_end
			FROM timeline_stays WHERE user_id = @user AND (favorite_id IS NOT NULL OR geocoding_id IS NOT NULL) GROUP BY 1, 2, 3),
		places AS (
			SELECT favorite_id, geocoding_id, count(*) AS visit_days, sum(seconds) AS seconds, min(first_start) AS first_start, max(last_start) AS last_start, max(last_end) AS last_end
			FROM days GROUP BY 1, 2
			HAVING max(last_end) < @before AND count(DISTINCT date_trunc('week', day)) >= 3 AND (count(*) >= 5 OR sum(seconds) >= 43200 AND count(*) >= 2))
		SELECT p.favorite_id IS NOT NULL AS favorite, coalesce(p.favorite_id, p.geocoding_id) AS place_id, coalesce(f.name, g.display_name, '') AS name,
			coalesce(f.city, g.city, '') AS city, coalesce(f.country, g.country, '') AS country, f.history_id::text AS history_id, p.visit_days::int AS visit_days, p.seconds::bigint AS seconds,
			p.first_start, p.last_start, p.last_end
		FROM places p LEFT JOIN favorite_locations f ON f.id = p.favorite_id LEFT JOIN reverse_geocoding_location g ON g.id = p.geocoding_id
		WHERE p.favorite_id IS NOT NULL OR g.name_edited ORDER BY 1, 2`, pg.Args{"user": s.userID, "zone": zone, "before": before})
}

// stays returns those that begin in the periods, and the last one before each.
func (s store) stays(ctx context.Context, in []period) ([]stay, error) {
	all, err := pg.List[stay](ctx, s.db, periods+`, ids AS (
			SELECT s.id FROM r JOIN timeline_stays s ON s.user_id = @user AND s.timestamp >= r.f AND s.timestamp < r.t
			UNION SELECT b.id FROM r CROSS JOIN LATERAL (
				SELECT id FROM timeline_stays WHERE user_id = @user AND location IS NOT NULL AND timestamp < r.f ORDER BY timestamp DESC LIMIT 1) b)
		SELECT s.id, s.timestamp AS start, s.stay_duration AS seconds, st_y(s.location) AS latitude, st_x(s.location) AS longitude,
			coalesce(nullif(trim(s.visit_name), ''), s.location_name, '') AS name, f.id AS favorite_id, f.history_id::text AS history_id, g.id AS geocoding_id,
			coalesce(f.city, g.city, '') AS city, coalesce(f.country, g.country, '') AS country,
			nullif(trim(s.visit_name), '') IS NOT NULL OR f.id IS NOT NULL OR coalesce(g.name_edited, false) AS personal
		FROM ids JOIN timeline_stays s USING (id) LEFT JOIN favorite_locations f ON f.id = s.favorite_id LEFT JOIN reverse_geocoding_location g ON g.id = s.geocoding_id
		WHERE s.location IS NOT NULL ORDER BY s.timestamp, s.id`, s.args(in))
	for i := range all {
		a := &all[i]
		a.place = journey.Stay{Start: a.Start, End: a.end(), Latitude: a.Latitude, Longitude: a.Longitude, Name: a.Name, FavoriteID: a.FavoriteID, GeocodingID: a.GeocodingID}
		if a.City != "" {
			a.place.City = &a.City
		}
	}
	return all, err
}

// trips returns those that touch the periods. None is longer than two days, which the index needs to know.
func (s store) trips(ctx context.Context, in []period) ([]trip, error) {
	return pg.List[trip](ctx, s.db, periods+`
		SELECT DISTINCT ON (x.timestamp, x.id) x.id, x.timestamp AS start, x.trip_duration AS seconds, x.distance_meters AS meters, x.movement_type AS movement,
			st_y(x.start_point) AS start_latitude, st_x(x.start_point) AS start_longitude
		FROM r JOIN timeline_trips x ON x.user_id = @user AND x.timestamp < r.t AND x.timestamp >= r.f - interval '2 days' AND x.timestamp + x.trip_duration * interval '1 second' > r.f
		ORDER BY x.timestamp, x.id`, s.args(in))
}

func (s store) notes(ctx context.Context, in []period) ([]noted, error) {
	return pg.List[noted](ctx, s.db, periods+`
		SELECT DISTINCT ON (n.event_time, n.id) n.id, coalesce(n.title, '') AS title, coalesce(n.snippet, '') AS snippet, n.event_time AS time, st_y(n.location) AS latitude, st_x(n.location) AS longitude
		FROM r JOIN timeline_notes n ON n.user_id = @user AND n.deleted_at IS NULL AND n.event_time >= r.f AND n.event_time < r.t ORDER BY n.event_time, n.id`, s.args(in))
}

func (s store) labels(ctx context.Context, in []period) (nameds, error) {
	return pg.List[namedPeriod](ctx, s.db, periods+`
		SELECT l.id, l.name, l.start_time AS start, l.end_time AS "end", NULL::bigint AS label_id FROM timeline_labels l
		WHERE l.user_id = @user AND EXISTS (SELECT 1 FROM r WHERE l.start_time < r.t AND coalesce(l.end_time, 'infinity') > r.f) ORDER BY l.start_time, l.id`, s.args(in))
}

func (s store) namedTrips(ctx context.Context, in []period) (nameds, error) {
	return pg.List[namedPeriod](ctx, s.db, periods+`
		SELECT x.id, x.name, x.start_time AS start, x.end_time AS "end", x.timeline_label_id AS label_id FROM trips x
		WHERE x.user_id = @user AND x.start_time IS NOT NULL AND x.status NOT IN ('UPCOMING', 'CANCELLED')
		  AND EXISTS (SELECT 1 FROM r WHERE x.start_time < r.t AND coalesce(x.end_time, 'infinity') > r.f) ORDER BY x.start_time, x.id`, s.args(in))
}

// firstVisits returns those of all countries, with "" as the city, and of all cities.
func (s store) firstVisits(ctx context.Context) ([]firstVisit, error) {
	return pg.List[firstVisit](ctx, s.db, `
		WITH located AS (
			SELECT s.id, s.timestamp, s.location, coalesce(f.country, g.country) AS country, coalesce(f.city, g.city) AS city FROM timeline_stays s
			LEFT JOIN favorite_locations f ON f.id = s.favorite_id LEFT JOIN reverse_geocoding_location g ON g.id = s.geocoding_id
			WHERE s.user_id = @user AND s.location IS NOT NULL AND coalesce(f.country, g.country) IS NOT NULL),
		firsts AS (
			(SELECT DISTINCT ON (country) country, NULL AS city, id, timestamp, location FROM located ORDER BY country, timestamp, id)
			UNION ALL (SELECT DISTINCT ON (country, city) country, city, id, timestamp, location FROM located WHERE city IS NOT NULL ORDER BY country, city, timestamp, id))
		SELECT country, coalesce(city, '') AS city, id AS stay_id, timestamp AS start, st_y(location) AS latitude, st_x(location) AS longitude FROM firsts ORDER BY country, firsts.city`,
		pg.Args{"user": s.userID})
}

//openapi:schema HiddenMemoryDto
//openapi:about A rule that hides memories.
type Rule struct {
	ID   int64    `json:"id" example:"12"`
	Kind ruleKind `json:"kind"` // MEMORY, EVENT, PLACE, CITY, COUNTRY or DATES
	// What the rule hides, as given by a card's hide targets.
	SubjectKey string `json:"subjectKey" example:"city:Portugal:Lisbon"`
	// How the rule is shown in the hidden list.
	Label string `json:"label" example:"Lisbon"`
	// First local date, for EVENT and DATES rules.
	DateFrom *day `json:"dateFrom" example:"2023-12-14"`
	// Last local date (inclusive), for EVENT and DATES rules.
	DateTo    *day      `json:"dateTo" example:"2023-12-17"`
	CreatedAt time.Time `json:"createdAt"`
}

const selectRules = `SELECT id, kind, subject_key, label, date_from - date '1970-01-01' AS date_from, date_to - date '1970-01-01' AS date_to, created_at FROM memory_hidden WHERE user_id = @user `

func (s store) rules(ctx context.Context) ([]Rule, error) {
	return pg.List[Rule](ctx, s.db, selectRules+`ORDER BY created_at DESC, id DESC`, pg.Args{"user": s.userID})
}

// addRule returns the one there is when the same is hidden already.
func (s store) addRule(ctx context.Context, r *Rule) (saved *Rule, created bool, err error) {
	args := pg.Args{"user": s.userID, "kind": r.Kind, "key": r.SubjectKey, "label": r.Label, "from": r.DateFrom, "to": r.DateTo}
	tag, err := s.db.Exec(ctx, `
		INSERT INTO memory_hidden (user_id, kind, subject_key, label, date_from, date_to)
		VALUES (@user, @kind, @key, @label, date '1970-01-01' + @from::int, date '1970-01-01' + @to::int) ON CONFLICT (user_id, kind, md5(subject_key)) DO NOTHING`, args)
	if err != nil {
		return nil, false, err
	}
	saved, err = pg.One[Rule](ctx, s.db, selectRules+`AND kind = @kind AND md5(subject_key) = md5(@key)`, args)
	return saved, tag.RowsAffected() > 0, err
}

func (s store) deleteRule(ctx context.Context, id int64) (bool, error) {
	tag, err := s.db.Exec(ctx, `DELETE FROM memory_hidden WHERE user_id = @user AND id = @id`, pg.Args{"user": s.userID, "id": id})
	return tag.RowsAffected() > 0, err
}
