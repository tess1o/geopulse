package overlap_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
	"github.com/tess1o/geopulse/backend-go/internal/timeline"
)

var noon = time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)

// A day in the middle of the history must not cost more than that day, or old users wait longer for every page.
func TestADayIsReadWithoutTheHistoryBeforeIt(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("anna")
	insert(b, u, `generate_series(-4000, 1000) n`, `n * interval '1 hour'`, `1500 + n % 300`)
	b.Exec(`ANALYZE timeline_stays, timeline_trips, timeline_data_gaps`)
	from, to := noon, noon.Add(24*time.Hour)
	for name, read := range map[string]func(tx pg.DB) error{
		"the page": func(tx pg.DB) error {
			s := timeline.NewStore(tx)
			if stays, err := s.Stays(t.Context(), u.ID, from, to, true); err != nil || len(stays) != 25 {
				return fmt.Errorf("%d stays, %w", len(stays), err)
			}
			if trips, err := s.Trips(t.Context(), u.ID, from, to, true); err != nil || len(trips) != 25 {
				return fmt.Errorf("%d trips, %w", len(trips), err)
			}
			_, err := s.DataGaps(t.Context(), u.ID, from, to, true)
			return err
		},
		"a correction": func(tx pg.DB) error {
			s, err := b.Timelines.In(t.Context(), tx, u.ID)
			if err == nil {
				_, err = s.Events(t.Context(), generation.Micros(from.UnixMicro()), generation.Micros(to.UnixMicro()))
			}
			return err
		},
	} {
		err := pg.InTx(t.Context(), b.DB, func(tx pg.DB) error {
			tables := []string{"timeline_stays", "timeline_trips", "timeline_data_gaps"}
			before, err := rowsRead(t.Context(), tx, tables) // of what this connection did for the test
			if err != nil {
				return err
			}
			if err := read(tx); err != nil {
				return err
			}
			after, err := rowsRead(t.Context(), tx, tables)
			for i, table := range tables {
				if rows := after[i] - before[i]; rows > 200 {
					t.Errorf("%s reads %d rows of %s", name, rows, table)
				}
			}
			return err
		})
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func rowsRead(ctx context.Context, tx pg.DB, tables []string) ([]int64, error) {
	rows := make([]int64, len(tables))
	for i, table := range tables {
		if err := tx.QueryRow(ctx, `SELECT coalesce(seq_tup_read, 0) + coalesce(idx_tup_fetch, 0) FROM pg_stat_xact_user_tables WHERE relname = $1`, table).Scan(&rows[i]); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// Whatever overlaps what, a period has every event that goes on in it.
func TestPeriodsHaveEverythingThatGoesOnInThem(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u, other := b.User("anna"), b.User("ben")
	insert(b, u, `(VALUES (-960, 2678400), (-480, 1728000), (-2, 7201), (-2.5, 3600), (-1, 3600), (-0.5, 1), (0, 900), (0.25, 86400), (1, 60), (300, 600), (-9600, 600)) e(n, seconds)`,
		`n * interval '1 hour'`, `seconds`)
	insert(b, other, `(VALUES (-9000)) e(n)`, `n * interval '1 hour'`, `90000000`) // must not count for anna
	r := rand.New(rand.NewPCG(1, 2))
	for range 60 {
		from := noon.Add(time.Duration(r.IntN(2000)-1000) * 30 * time.Minute)
		to := from.Add(time.Duration(r.IntN(100)) * 30 * time.Minute)
		s := timeline.NewStore(b.DB)
		stays, e1 := s.Stays(t.Context(), u.ID, from, to, true)
		trips, e2 := s.Trips(t.Context(), u.ID, from, to, true)
		gaps, e3 := s.DataGaps(t.Context(), u.ID, from, to, true)
		if e1 != nil || e2 != nil || e3 != nil {
			t.Fatal(e1, e2, e3)
		}
		events := testkit.Value[int](b, `SELECT count(*)::int FROM timeline_stays WHERE user_id = $1 AND timestamp <= $3 AND (timestamp >= $2 OR timestamp + stay_duration * interval '1 second' > $2)`, u.ID, from, to)
		touching := testkit.Value[int](b, `SELECT count(*)::int FROM timeline_data_gaps WHERE user_id = $1 AND start_time <= $3 AND end_time >= $2`, u.ID, from, to)
		if len(stays) != events || len(trips) != events || len(gaps) != touching {
			t.Errorf("%v to %v: %d stays and %d trips of %d, %d gaps of %d", from, to, len(stays), len(trips), events, len(gaps), touching)
		}
	}
}

// insert gives a user a stay, a trip and a gap for each of these.
func insert(b *testkit.Backend, u *testkit.User, rows, start, seconds string) {
	b.T().Helper()
	b.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, created_at, last_updated)
		SELECT $1, $2::timestamptz + `+start+`, `+seconds+`, st_setsrid(st_makepoint(24, 49), 4326), 'Home', now(), now() FROM `+rows, u.ID, noon)
	b.Exec(`INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, movement_type, start_point, end_point, created_at, last_updated)
		SELECT user_id, timestamp, stay_duration, 100, 'WALK', location, location, now(), now() FROM timeline_stays WHERE user_id = $1`, u.ID)
	b.Exec(`INSERT INTO timeline_data_gaps (user_id, start_time, end_time, duration_seconds, created_at)
		SELECT user_id, timestamp, timestamp + stay_duration * interval '1 second', stay_duration, now() FROM timeline_stays WHERE user_id = $1`, u.ID)
}
