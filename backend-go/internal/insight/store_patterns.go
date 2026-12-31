package insight

import (
	"context"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// busiest are the month, the day of the week and the hour in which most stays and trips begin.
type busiest struct {
	Month *time.Time // the first day of it
	Count int        // of that month
	Now   int        // this month
	Today time.Time
	Day   *int
	Hour  *int
}

func (s store) busiestTimes(ctx context.Context) (*busiest, error) {
	return pg.One[busiest](ctx, s.db, `
		WITH hours AS (
			SELECT date_trunc('hour', timestamp AT TIME ZONE @zone::text) AS hour, count(*) AS count
			FROM (SELECT timestamp FROM timeline_stays WHERE user_id = @user UNION ALL SELECT timestamp FROM timeline_trips WHERE user_id = @user) begun GROUP BY 1
		), months AS (SELECT date_trunc('month', hour)::date AS month, sum(count)::bigint AS count FROM hours GROUP BY 1)
		SELECT best.month, coalesce(best.count, 0) AS count, coalesce((SELECT sum(count) FROM months WHERE month >= date_trunc('month', now() AT TIME ZONE @zone::text)), 0)::bigint AS now, (now() AT TIME ZONE @zone::text)::date AS today,
			(SELECT extract(isodow FROM hour)::int FROM hours GROUP BY 1 ORDER BY sum(count) DESC, 1 LIMIT 1) AS day,
			(SELECT extract(hour FROM hour)::int FROM hours GROUP BY 1 ORDER BY sum(count) DESC, 1 LIMIT 1) AS hour
		FROM (SELECT) one LEFT JOIN LATERAL (SELECT * FROM months ORDER BY count DESC, month LIMIT 1) best ON true`, s.args())
}

func (s store) distances(ctx context.Context) (d Distances, err error) {
	sums, err := pg.List[struct {
		Type string
		Km   int64
	}](ctx, s.db, `SELECT coalesce(nullif(movement_type, ''), 'UNKNOWN') AS type, trunc(sum(distance_meters) / 1000)::bigint AS km FROM (
		SELECT movement_type, distance_meters FROM timeline_trips WHERE user_id = @user) trips GROUP BY 1`, s.args())
	fields := map[string]*int64{"CAR": &d.Car, "MOTORCYCLE": &d.Motorcycle, "PUBLIC_TRANSPORT": &d.PublicTransport, "WALK": &d.Walk, "BICYCLE": &d.Bicycle, "RUNNING": &d.Running,
		"TRAIN": &d.Train, "FLIGHT": &d.Flight, "BOAT": &d.Boat, "UNKNOWN": &d.Unknown}
	for _, sum := range sums {
		if field := fields[sum.Type]; field != nil {
			*field = sum.Km
			d.Total += sum.Km
		}
	}
	return d, err
}
