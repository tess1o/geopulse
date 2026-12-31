package assistant

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/overlap"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/zone"
)

type store struct{ db pg.DB }

// settings returns two empty texts for a user who has never saved any.
func (s store) settings(ctx context.Context, userID uuid.UUID) (sealed, keyID string, err error) {
	err = s.db.QueryRow(ctx, `SELECT coalesce(ai_settings_encrypted, ''), coalesce(ai_settings_key_id, '') FROM users WHERE id = @user`, pg.Args{"user": userID}).Scan(&sealed, &keyID)
	return sealed, keyID, err
}

func (s store) lockUser(ctx context.Context, userID uuid.UUID) error {
	_, err := s.db.Exec(ctx, `SELECT 1 FROM users WHERE id = @user FOR UPDATE`, pg.Args{"user": userID})
	return err
}

func (s store) saveSettings(ctx context.Context, userID uuid.UUID, sealed, keyID string) error {
	_, err := s.db.Exec(ctx, `UPDATE users SET ai_settings_encrypted = @sealed, ai_settings_key_id = @key WHERE id = @user`, pg.Args{"user": userID, "sealed": sealed, "key": keyID})
	return err
}

func (s store) hasUser(ctx context.Context, email string) (found bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE lower(email) = @email)`, pg.Args{"email": email}).Scan(&found)
	return found, err
}

// period is from the beginning of one day to that of another one.
type period struct{ from, to time.Time }

func (p period) of(userID uuid.UUID) pg.Args {
	return pg.Args{"user": userID, "from": p.from.UTC(), "to": p.to.UTC()}
}

type stay struct {
	ID       int64     `json:"id"`
	Start    time.Time `json:"timestamp" db:"timestamp"`
	Place    string    `json:"locationName" db:"location_name"`
	Duration int64     `json:"stayDurationSeconds" db:"stay_duration"`
	City     *string   `json:"city"`
	Country  *string   `json:"country"`
}

func (s *stay) end() time.Time { return s.Start.Add(time.Duration(s.Duration) * time.Second) }

// stays has those that began before the period and last into it as well.
func (s store) stays(ctx context.Context, userID uuid.UUID, p period) ([]stay, error) {
	return pg.List[stay](ctx, s.db, `
		SELECT s.id, s.timestamp, coalesce(s.location_name, '') AS location_name, s.stay_duration, coalesce(f.city, g.city) AS city, coalesce(f.country, g.country) AS country
		FROM timeline_stays s
		LEFT JOIN favorite_locations f ON f.id = s.favorite_id
		LEFT JOIN reverse_geocoding_location g ON g.id = s.geocoding_id
		WHERE s.user_id = @user AND s.timestamp >= `+overlap.EarliestStay+` AND s.timestamp <= @to AND (s.timestamp >= @from OR s.timestamp + s.stay_duration * interval '1 second' > @from)
		ORDER BY s.timestamp`, p.of(userID))
}

type trip struct {
	ID          int64     `json:"id"`
	Start       time.Time `json:"timestamp" db:"timestamp"`
	Duration    int64     `json:"tripDuration" db:"trip_duration"`
	Distance    int64     `json:"distanceMeters" db:"distance_meters"`
	Type        *string   `json:"movementType" db:"movement_type"`
	Origin      *string   `json:"originLocationName" db:"-"`
	Destination *string   `json:"destinationLocationName" db:"-"`
}

func (t *trip) end() time.Time { return t.Start.Add(time.Duration(t.Duration) * time.Second) }

func (s store) trips(ctx context.Context, userID uuid.UUID, p period) ([]trip, error) {
	return pg.List[trip](ctx, s.db, `
		SELECT id, timestamp, trip_duration, distance_meters, movement_type FROM timeline_trips
		WHERE user_id = @user AND timestamp >= `+overlap.EarliestTrip+` AND timestamp <= @to AND (timestamp >= @from OR timestamp + trip_duration * interval '1 second' > @from)
		ORDER BY timestamp`, p.of(userID))
}

// Days, weeks and months are those of the user who asks, like the period.
var (
	stayGroups = map[string]string{
		"LOCATION_NAME": `s.location_name`, "CITY": `coalesce(f.city, g.city)`, "COUNTRY": `coalesce(f.country, g.country)`,
		"DAY": `to_char(s.timestamp AT TIME ZONE @zone::text, 'YYYY-MM-DD')`, "WEEK": `to_char(s.timestamp AT TIME ZONE @zone::text, 'IYYY"-W"IW')`, "MONTH": `to_char(s.timestamp AT TIME ZONE @zone::text, 'YYYY-MM')`,
	}
	tripGroups = map[string]string{
		"MOVEMENT_TYPE": `movement_type`, "DAY": `to_char(timestamp AT TIME ZONE @zone::text, 'YYYY-MM-DD')`, "WEEK": `to_char(timestamp AT TIME ZONE @zone::text, 'IYYY"-W"IW')`, "MONTH": `to_char(timestamp AT TIME ZONE @zone::text, 'YYYY-MM')`,
	}
)

// latestFirst tells how groups are sorted: periods by time, everything else by how often it comes.
func latestFirst(groupBy string) bool {
	return groupBy == "DAY" || groupBy == "WEEK" || groupBy == "MONTH"
}

type stayStats struct {
	Key       string    `json:"groupKey"`
	Type      string    `json:"groupType" db:"-"`
	Count     int64     `json:"stayCount"`
	Total     int64     `json:"totalDurationSeconds"`
	Average   float64   `json:"avgDurationSeconds"`
	Shortest  int64     `json:"minDurationSeconds"`
	Longest   int64     `json:"maxDurationSeconds"`
	Cities    int64     `json:"uniqueCityCount"`
	Places    int64     `json:"uniqueLocationCount"`
	Countries int64     `json:"uniqueCountryCount"`
	First     time.Time `json:"firstStayStart"`
	Dominant  *string   `json:"dominantLocation"` // where most of the time was spent
}

func (s store) stayStats(ctx context.Context, userID uuid.UUID, p period, in *time.Location, groupBy string) ([]stayStats, error) {
	args := p.of(userID)
	args["latest_first"], args["zone"] = latestFirst(groupBy), zone.ForPostgres(in)
	return pg.List[stayStats](ctx, s.db, `
		WITH stays AS (
			SELECT `+stayGroups[groupBy]+` AS key, s.timestamp, s.stay_duration, s.location_name, coalesce(f.city, g.city) AS city, coalesce(f.country, g.country) AS country
			FROM timeline_stays s
			LEFT JOIN favorite_locations f ON f.id = s.favorite_id
			LEFT JOIN reverse_geocoding_location g ON g.id = s.geocoding_id
			WHERE s.user_id = @user AND s.timestamp BETWEEN @from AND @to
		), dominant AS (
			SELECT DISTINCT ON (key) key, location_name FROM stays GROUP BY key, location_name ORDER BY key, sum(stay_duration) DESC, location_name
		)
		SELECT s.key, count(*) AS count, sum(s.stay_duration)::bigint AS total, avg(s.stay_duration)::float8 AS average, min(s.stay_duration) AS shortest,
			max(s.stay_duration) AS longest, count(DISTINCT s.city) AS cities, count(DISTINCT s.location_name) AS places, count(DISTINCT s.country) AS countries,
			min(s.timestamp) AS first, min(d.location_name) AS dominant
		FROM stays s JOIN dominant d ON d.key = s.key
		GROUP BY s.key
		ORDER BY CASE WHEN @latest_first::bool THEN s.key END DESC, count DESC, total DESC, s.key`, args)
}

type tripStats struct {
	Key             string  `json:"groupKey"`
	Type            string  `json:"groupType" db:"-"`
	Count           int64   `json:"tripCount"`
	Distance        int64   `json:"totalDistanceMeters"`
	AverageDistance float64 `json:"avgDistanceMeters"`
	MinDistance     int64   `json:"minDistanceMeters"`
	MaxDistance     int64   `json:"maxDistanceMeters"`
	Duration        int64   `json:"totalDurationSeconds"`
	AverageDuration float64 `json:"avgDurationSeconds"`
	MinDuration     int64   `json:"minDurationSeconds"`
	MaxDuration     int64   `json:"maxDurationSeconds"`
	Speed           float64 `json:"avgSpeedKmh" db:"-"`
}

func (s store) tripStats(ctx context.Context, userID uuid.UUID, p period, in *time.Location, groupBy string) ([]tripStats, error) {
	args := p.of(userID)
	args["latest_first"], args["zone"] = latestFirst(groupBy), zone.ForPostgres(in)
	return pg.List[tripStats](ctx, s.db, `
		SELECT key, count(*) AS count, sum(distance_meters)::bigint AS distance, avg(distance_meters)::float8 AS average_distance, min(distance_meters) AS min_distance,
			max(distance_meters) AS max_distance, sum(trip_duration)::bigint AS duration, avg(trip_duration)::float8 AS average_duration, min(trip_duration) AS min_duration,
			max(trip_duration) AS max_duration
		FROM (SELECT `+tripGroups[groupBy]+` AS key, distance_meters, trip_duration FROM timeline_trips WHERE user_id = @user AND timestamp BETWEEN @from AND @to) trips
		WHERE key IS NOT NULL
		GROUP BY key
		ORDER BY CASE WHEN @latest_first::bool THEN key END DESC, count DESC, distance DESC, key`, args)
}
