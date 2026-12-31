package export

import (
	"context"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct {
	db     pg.DB
	userID uuid.UUID
}

func (s store) args(from, to time.Time) pg.Args {
	return pg.Args{"user": s.userID, "from": from, "to": to}
}

type point struct {
	ID         int64
	Time       time.Time
	Lat, Lon   float64
	Accuracy   *float64
	Altitude   *float64
	Velocity   *float64 // km/h
	Battery    *float64
	DeviceID   *string
	SourceType *string
	Telemetry  *string // JSON
	CreatedAt  *time.Time
}

const pointColumns = `id, timestamp AS time, st_y(coordinates) AS lat, st_x(coordinates) AS lon, accuracy, altitude, velocity, battery, device_id, source_type,
	nullif(telemetry, '{}')::text AS telemetry, created_at`

// points gives all points of a period to a function, one after the other, so that a long history needs no memory. The total says how many there are.
func (s store) points(ctx context.Context, from, to time.Time, each func(p *point, number, total int64) error) (total int64, err error) {
	const where = ` FROM gps_points WHERE user_id = @user AND timestamp BETWEEN @from AND @to AND coordinates IS NOT NULL`
	if err := s.db.QueryRow(ctx, `SELECT count(*)`+where, s.args(from, to)).Scan(&total); err != nil {
		return 0, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+pointColumns+where+` ORDER BY timestamp, id`, s.args(from, to))
	if err != nil {
		return total, err
	}
	var number int64
	var p point
	_, err = pgx.ForEachRow(rows, []any{&p.ID, &p.Time, &p.Lat, &p.Lon, &p.Accuracy, &p.Altitude, &p.Velocity, &p.Battery, &p.DeviceID, &p.SourceType, &p.Telemetry, &p.CreatedAt}, func() error {
		number++
		return each(&p, number, total)
	})
	return total, err
}

func (s store) count(ctx context.Context, from, to time.Time) (n int64, err error) {
	err = s.db.QueryRow(ctx, `SELECT count(*) FROM gps_points WHERE user_id = @user AND timestamp BETWEEN @from AND @to AND coordinates IS NOT NULL`, s.args(from, to)).Scan(&n)
	return n, err
}

func (s store) firstPoints(ctx context.Context, from, to time.Time, limit int) ([]point, error) {
	args := s.args(from, to)
	args["limit"] = limit
	return pg.List[point](ctx, s.db, `SELECT `+pointColumns+` FROM gps_points WHERE user_id = @user AND timestamp BETWEEN @from AND @to AND coordinates IS NOT NULL
		ORDER BY timestamp, id LIMIT @limit`, args)
}

type stay struct {
	ID       int64
	Start    time.Time
	Seconds  int64
	Name     string
	Lat, Lon float64
}

func (s *stay) end() time.Time { return s.Start.Add(time.Duration(s.Seconds) * time.Second) }

type trip struct {
	ID               int64
	Start            time.Time
	Seconds          int64
	Meters           int64
	Movement         string
	StartLat, EndLat float64
	StartLon, EndLon float64
}

func (t *trip) end() time.Time { return t.Start.Add(time.Duration(t.Seconds) * time.Second) }

const (
	stayColumns = `SELECT id, timestamp AS start, stay_duration AS seconds, coalesce(location_name, '') AS name, st_y(location) AS lat, st_x(location) AS lon FROM timeline_stays WHERE user_id = @user AND `
	tripColumns = `SELECT id, timestamp AS start, trip_duration AS seconds, distance_meters AS meters, coalesce(movement_type, 'Unknown') AS movement,
		st_y(start_point) AS start_lat, st_x(start_point) AS start_lon, st_y(end_point) AS end_lat, st_x(end_point) AS end_lon FROM timeline_trips WHERE user_id = @user AND `
)

// touching is for what is at least partly in the period.
func touching(duration string) string {
	return `(timestamp BETWEEN @from AND @to OR timestamp < @from AND timestamp + make_interval(secs => ` + duration + `) > @from)`
}

func (s store) stays(ctx context.Context, from, to time.Time) ([]stay, error) {
	return pg.List[stay](ctx, s.db, stayColumns+touching("stay_duration")+` ORDER BY timestamp`, s.args(from, to))
}

func (s store) trips(ctx context.Context, from, to time.Time) ([]trip, error) {
	return pg.List[trip](ctx, s.db, tripColumns+touching("trip_duration")+` ORDER BY timestamp`, s.args(from, to))
}

func (s store) stay(ctx context.Context, id int64) (*stay, error) {
	return pg.One[stay](ctx, s.db, stayColumns+`id = @id`, pg.Args{"user": s.userID, "id": id})
}

func (s store) trip(ctx context.Context, id int64) (*trip, error) {
	return pg.One[trip](ctx, s.db, tripColumns+`id = @id`, pg.Args{"user": s.userID, "id": id})
}

// objects gives the rows of a statement, which are JSON objects, to a function.
func (s store) objects(ctx context.Context, sql string, args pg.Args, each func(object []byte) error) error {
	rows, err := s.db.Query(ctx, sql, args)
	if err != nil {
		return err
	}
	var object []byte
	_, err = pgx.ForEachRow(rows, []any{&object}, func() error { return each(object) })
	return err
}

// jsonObject is SQL for a JSON object with these fields, each as "name expression".
func jsonObject(fields ...string) string {
	parts := make([]string, len(fields))
	for i, f := range fields {
		name, expression, _ := strings.Cut(f, " ")
		parts[i] = "'" + name + "', " + expression
	}
	return `json_build_object(` + strings.Join(parts, ", ") + `)::text`
}

// utc is SQL for a time as the Java backend writes it.
func utc(name, column string) string {
	return name + ` to_char(` + column + ` AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"')`
}

// end is SQL for the end of something with a duration.
func end(start, duration string) string {
	return utc("endTime", fmt.Sprintf("(%s + make_interval(secs => %s))", start, duration))
}
