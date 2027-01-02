package insight

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/zone"
)

// store reads everything one user has recorded.
type store struct {
	db     pg.DB
	userID uuid.UUID
	zone   string // of the user, for PostgreSQL
}

// open returns false when there is no such user.
func open(ctx context.Context, db pg.DB, userID uuid.UUID) (s store, found bool, err error) {
	names, err := pg.List[struct{ Timezone string }](ctx, db, `SELECT coalesce(timezone, '') AS timezone FROM users WHERE id = @user`, pg.Args{"user": userID})
	if err != nil || len(names) == 0 {
		return s, false, err
	}
	return store{db, userID, zone.ForPostgres(zone.OrUTC(names[0].Timezone))}, true, nil
}

func (s store) args() pg.Args { return pg.Args{"user": s.userID, "zone": s.zone} }

// City is one with a stay.
//
//openapi:schema City
type City struct {
	Name   string `json:"name"`
	Visits int64  `json:"visits" openapi:"format=int32"`
}

//openapi:schema Country
type Country struct {
	Name string `json:"name"`
}

//openapi:schema GeographicInsights
type Regions struct {
	Countries []Country `json:"countries"`
	Cities    []City    `json:"cities"`
}

const staysWithRegion = ` FROM timeline_stays s LEFT JOIN favorite_locations f ON f.id = s.favorite_id LEFT JOIN reverse_geocoding_location g ON g.id = s.geocoding_id WHERE s.user_id = @user `

func (s store) regions(ctx context.Context) (r Regions, err error) {
	if r.Countries, err = pg.List[Country](ctx, s.db, `SELECT DISTINCT coalesce(f.country, g.country) AS name`+staysWithRegion+`AND coalesce(f.country, g.country) IS NOT NULL ORDER BY name`, s.args()); err != nil {
		return r, err
	}
	r.Cities, err = pg.List[City](ctx, s.db, `SELECT coalesce(f.city, g.city) AS name, count(*) AS visits`+staysWithRegion+`AND coalesce(f.city, g.city) IS NOT NULL
		GROUP BY coalesce(f.city, g.city) ORDER BY visits DESC, name`, s.args())
	return r, err
}

// places counts the places, and the visits to the one with the most.
func (s store) places(ctx context.Context) (places, visits int, err error) {
	err = s.db.QueryRow(ctx, `SELECT count(*), coalesce(max(visits), 0) FROM (
		SELECT count(*) AS visits FROM timeline_stays WHERE user_id = @user
		GROUP BY favorite_id, CASE WHEN favorite_id IS NULL THEN geocoding_id END, CASE WHEN favorite_id IS NULL AND geocoding_id IS NULL THEN st_astext(location) END) places`, s.args()).Scan(&places, &visits)
	return places, visits, err
}

func (s store) distance(ctx context.Context) (meters int64, err error) {
	err = s.db.QueryRow(ctx, `SELECT coalesce(sum(distance_meters), 0)::bigint FROM timeline_trips WHERE user_id = @user`, s.args()).Scan(&meters)
	return meters, err
}

type moment struct {
	Value int
	Start *time.Time
}

// most returns the highest value of a column, and the start of the first trip that has it.
func (s store) most(ctx context.Context, column string) (int, *time.Time, error) {
	m, err := pg.One[moment](ctx, s.db, `SELECT `+column+` AS value, timestamp AS start FROM timeline_trips WHERE user_id = @user ORDER BY `+column+` DESC, timestamp LIMIT 1`, s.args())
	if m == nil {
		return 0, nil, err
	}
	return m.Value, m.Start, nil
}

func (s store) firstTrip(ctx context.Context, meters int) (start *time.Time, err error) {
	args := s.args()
	args["least"] = meters
	err = s.db.QueryRow(ctx, `SELECT min(timestamp) FROM timeline_trips WHERE user_id = @user AND distance_meters >= @least`, args).Scan(&start)
	return start, err
}

// firstOfType counts the trips of a type, and returns when the first ones began.
func (s store) firstOfType(ctx context.Context, movement string, most int) (count int, starts []time.Time, err error) {
	args := s.args()
	args["movement"], args["most"] = movement, most
	err = s.db.QueryRow(ctx, `SELECT count(*), coalesce((array_agg(timestamp ORDER BY timestamp))[1:@most::int], '{}') FROM timeline_trips WHERE user_id = @user AND movement_type = @movement`, args).Scan(&count, &starts)
	return count, starts, err
}

type firsts struct{ Before5, Before6, From22 *time.Time }

func (s store) firstAtHours(ctx context.Context) (*firsts, error) {
	return pg.One[firsts](ctx, s.db, `
		SELECT min(timestamp) FILTER (WHERE hour < 5) AS before5, min(timestamp) FILTER (WHERE hour < 6) AS before6, min(timestamp) FILTER (WHERE hour >= 22) AS from22
		FROM (SELECT timestamp, extract(hour FROM timestamp AT TIME ZONE @zone::text) AS hour FROM timeline_trips WHERE user_id = @user) trips`, s.args())
}

// busiest returns the distance of the best day, and the number of trips of the best month.
func (s store) busiest(ctx context.Context) (meters, trips int, month *time.Time, err error) {
	err = s.db.QueryRow(ctx, `
		WITH days AS (SELECT (timestamp AT TIME ZONE @zone::text)::date AS day, sum(distance_meters) AS meters, count(*) AS trips FROM timeline_trips WHERE user_id = @user GROUP BY 1),
		months AS (SELECT date_trunc('month', day)::date AS month, sum(trips) AS trips FROM days GROUP BY 1 ORDER BY trips DESC, month LIMIT 1)
		SELECT coalesce((SELECT max(meters) FROM days), 0)::bigint, coalesce((SELECT trips FROM months), 0)::bigint, (SELECT month FROM months)`, s.args()).Scan(&meters, &trips, &month)
	return meters, trips, month, err
}

// streak returns the most days in a row for which a table has something, and the first of these days.
func (s store) streak(ctx context.Context, table string) (days int, start *time.Time, err error) {
	runs, err := pg.List[struct {
		Days  int
		Start *time.Time
	}](ctx, s.db, `
		SELECT count(*) AS days, min(day) AS start
		FROM (SELECT day, day - (row_number() OVER (ORDER BY day))::int AS run FROM (SELECT DISTINCT (timestamp AT TIME ZONE @zone::text)::date AS day FROM `+table+` WHERE user_id = @user) days) runs
		GROUP BY run ORDER BY days DESC, start LIMIT 1`, s.args())
	if err != nil || len(runs) == 0 {
		return 0, nil, err
	}
	return runs[0].Days, runs[0].Start, nil
}

// tracked counts the days in UTC that have points.
func (s store) tracked(ctx context.Context) (days int, first *time.Time, err error) {
	err = s.db.QueryRow(ctx, `SELECT count(DISTINCT (timestamp AT TIME ZONE 'UTC')::date), min(timestamp) FROM gps_points WHERE user_id = @user`, s.args()).Scan(&days, &first)
	return days, first, err
}

// highestSpeed is the highest between two points in km/h. Jumps of two kilometers and speeds from 210 km/h on are taken for errors.
func (s store) highestSpeed(ctx context.Context) (speed int, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT coalesce(trunc(max(speed)), 0)::int FROM (
			SELECT meters / seconds * 3.6 AS speed FROM (
				SELECT st_distancesphere(coordinates, lag(coordinates) OVER points) AS meters, extract(epoch FROM timestamp - lag(timestamp) OVER points)::float8 AS seconds
				FROM gps_points WHERE user_id = @user AND coordinates IS NOT NULL WINDOW points AS (ORDER BY timestamp)) steps
			WHERE seconds BETWEEN 3 AND 120 AND meters < 2000) speeds
		WHERE speed < 210`, s.args()).Scan(&speed)
	return speed, err
}

type weatherFirsts struct {
	Samples, Rainy, Seasons                              int
	Highest                                              *float64
	First, TenthRainy, FirstHeat, FirstFrost, AllSeasons *time.Time
}

func (s store) weatherFirsts(ctx context.Context) (*weatherFirsts, error) {
	return pg.One[weatherFirsts](ctx, s.db, `
		WITH samples AS (
			SELECT observed_at, temperature, precipitation, (extract(month FROM observed_at AT TIME ZONE @zone::text)::int % 12) / 3 AS season FROM weather_samples WHERE user_id = @user
		), seasons AS (SELECT min(observed_at) AS first FROM samples GROUP BY season)
		SELECT count(*) AS samples, min(observed_at) AS first, max(temperature) AS highest,
			count(*) FILTER (WHERE precipitation > 0) AS rainy, (SELECT observed_at FROM samples WHERE precipitation > 0 ORDER BY observed_at OFFSET 9 LIMIT 1) AS tenth_rainy,
			min(observed_at) FILTER (WHERE temperature >= 30) AS first_heat, min(observed_at) FILTER (WHERE temperature <= 0) AS first_frost,
			(SELECT count(*) FROM seasons) AS seasons, (SELECT max(first) FROM seasons) AS all_seasons
		FROM samples`, s.args())
}

// Badge is a badge as it was calculated last.
//
//openapi:schema Badge
type Badge struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Icon        string     `json:"icon"`
	Earned      bool       `json:"earned"`
	EarnedDate  *time.Time `json:"earnedDate" openapi:"as=string"`
	Progress    *int       `json:"progress"`
	Current     *int       `json:"current"`
	Target      *int       `json:"target"`
}

// badges returns those that are missing first, then the ones earned last.
func (s store) badges(ctx context.Context) ([]Badge, error) {
	badges, err := pg.List[Badge](ctx, s.db, `
		SELECT badge_id AS id, title, coalesce(description, '') AS description, coalesce(icon, '') AS icon, earned, earned_date, progress, current_value AS current, target_value AS target
		FROM user_badges WHERE user_id = @user ORDER BY earned, earned_date DESC NULLS LAST, badge_id`, s.args())
	for i := range badges {
		if date := badges[i].EarnedDate; date != nil {
			*date = date.UTC()
		}
	}
	return badges, err
}

// save stores a badge.
func (s store) save(ctx context.Context, g goal, r result) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO user_badges (user_id, badge_id, title, description, icon, earned, earned_date, progress, current_value, target_value, last_calculated, created_at, updated_at)
		VALUES (@user, @id, @title, @text, @icon, @earned, @date, @progress, @current, @target, now(), now(), now())
		ON CONFLICT (user_id, badge_id) DO UPDATE SET title = excluded.title, description = excluded.description, icon = excluded.icon, earned = excluded.earned, earned_date = excluded.earned_date,
			progress = excluded.progress, current_value = excluded.current_value, target_value = excluded.target_value, last_calculated = now(), updated_at = now()`,
		pg.Args{"user": s.userID, "id": g.id, "title": g.title, "text": g.text, "icon": g.icon, "earned": r.Earned, "date": r.Date, "progress": r.Progress, "current": r.Current, "target": r.Target})
	return err
}

// activeUsers are those whose badges are calculated regularly.
func activeUsers(ctx context.Context, db pg.DB) ([]uuid.UUID, error) {
	users, err := pg.List[struct{ ID uuid.UUID }](ctx, db, `SELECT id FROM users WHERE is_active ORDER BY id`, nil)
	ids := make([]uuid.UUID, len(users))
	for i := range users {
		ids[i] = users[i].ID
	}
	return ids, err
}
