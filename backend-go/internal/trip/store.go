package trip

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

// statusNow is the status of a trip t. The stored one only matters for trips that were cancelled or never planned; for the others it follows from the dates.
const statusNow = `CASE WHEN t.status = 'CANCELLED' THEN 'CANCELLED'
	WHEN t.status = 'UNPLANNED' OR (t.start_time IS NULL AND t.end_time IS NULL) THEN 'UNPLANNED'
	WHEN now() < t.start_time THEN 'UPCOMING'
	WHEN now() > t.end_time THEN 'COMPLETED'
	ELSE 'ACTIVE' END`

// selectTrips are the user's own trips and those friends have shared with them.
const selectTrips = `
	SELECT t.id, t.user_id, owner.full_name AS owner_full_name, t.timeline_label_id, t.name, t.start_time, t.end_time, ` + statusNow + ` AS status,
		t.color, t.notes, t.user_id = @user AS is_owner, CASE WHEN t.user_id = @user THEN 'OWNER' ELSE shared.access_role END AS access_role, t.created_at, t.updated_at
	FROM trips t
	JOIN users owner ON owner.id = t.user_id
	LEFT JOIN trip_collaborators shared ON shared.trip_id = t.id AND shared.collaborator_user_id = @user
		AND EXISTS (SELECT 1 FROM user_friends f WHERE f.user_id = t.user_id AND f.friend_id = @user)
	WHERE (t.user_id = @user OR shared.id IS NOT NULL)`

func (s store) trips(ctx context.Context, userID uuid.UUID, status string) ([]Trip, error) {
	return pg.List[Trip](ctx, s.db, selectTrips+` AND (@status = '' OR `+statusNow+` = @status) ORDER BY t.start_time DESC NULLS LAST, t.id DESC`,
		pg.Args{"user": userID, "status": status})
}

func (s store) trip(ctx context.Context, userID uuid.UUID, id int64) (*Trip, error) {
	return pg.One[Trip](ctx, s.db, selectTrips+` AND t.id = @id`, pg.Args{"user": userID, "id": id})
}

// lock makes others wait who want to change the same trip.
func (s store) lock(ctx context.Context, id int64) error {
	_, err := s.db.Exec(ctx, `SELECT FROM trips WHERE id = @id FOR NO KEY UPDATE`, pg.Args{"id": id})
	return err
}

// statusFor is what is stored for new dates.
const statusFor = `CASE WHEN @status = 'CANCELLED' THEN @status WHEN @start::timestamptz IS NULL THEN 'UNPLANNED'
	WHEN now() < @start THEN 'UPCOMING' WHEN now() > @end THEN 'COMPLETED' ELSE 'ACTIVE' END`

func (v *Values) args() pg.Args {
	return pg.Args{"name": v.Name, "start": v.Start, "end": v.End, "color": v.Color, "notes": v.Notes, "status": v.Status}
}

func (s store) insert(ctx context.Context, userID uuid.UUID, v Values, label *int64) (id int64, err error) {
	args := v.args()
	args["user"], args["label"] = userID, label
	err = s.db.QueryRow(ctx, `INSERT INTO trips (user_id, timeline_label_id, name, start_time, end_time, status, color, notes)
		VALUES (@user, @label, @name, @start, @end, `+statusFor+`, @color, @notes) RETURNING id`, args).Scan(&id)
	return id, err
}

func (s store) update(ctx context.Context, id int64, v Values, label *int64) error {
	args := v.args()
	args["id"], args["label"] = id, label
	_, err := s.db.Exec(ctx, `UPDATE trips SET timeline_label_id = @label, name = @name, start_time = @start, end_time = @end, status = `+statusFor+`,
		color = @color, notes = @notes, updated_at = now() WHERE id = @id`, args)
	return err
}

func (s store) unlink(ctx context.Context, id int64) error {
	_, err := s.db.Exec(ctx, `UPDATE trips SET timeline_label_id = NULL, updated_at = now() WHERE id = @id AND timeline_label_id IS NOT NULL`, pg.Args{"id": id})
	return err
}

func (s store) delete(ctx context.Context, id int64) error {
	_, err := s.db.Exec(ctx, `DELETE FROM trips WHERE id = @id`, pg.Args{"id": id})
	return err
}

func (s store) hasTrip(ctx context.Context, labelID int64) (has bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM trips WHERE timeline_label_id = @label)`, pg.Args{"label": labelID}).Scan(&has)
	return has, err
}

// collaborators returns those of a trip, or only one of them.
func (s store) collaborators(ctx context.Context, tripID int64, only *uuid.UUID) ([]Collaborator, error) {
	return pg.List[Collaborator](ctx, s.db, `
		SELECT u.id AS user_id, u.full_name, u.email, u.avatar, c.access_role, c.created_at, c.updated_at
		FROM trip_collaborators c JOIN users u ON u.id = c.collaborator_user_id
		WHERE c.trip_id = @trip AND (@only::uuid IS NULL OR u.id = @only) ORDER BY c.created_at, c.id`, pg.Args{"trip": tripID, "only": only})
}

// share returns false when the two are no friends.
func (s store) share(ctx context.Context, owner uuid.UUID, tripID int64, friend uuid.UUID, role string) (bool, error) {
	done, err := s.db.Exec(ctx, `
		INSERT INTO trip_collaborators (trip_id, collaborator_user_id, access_role)
		SELECT @trip, f.friend_id, @role FROM user_friends f WHERE f.user_id = @owner AND f.friend_id = @friend LIMIT 1
		ON CONFLICT (trip_id, collaborator_user_id) DO UPDATE SET access_role = excluded.access_role, updated_at = now()`,
		pg.Args{"trip": tripID, "owner": owner, "friend": friend, "role": role})
	return done.RowsAffected() > 0, err
}

func (s store) stopSharing(ctx context.Context, tripID int64, friend uuid.UUID) error {
	_, err := s.db.Exec(ctx, `DELETE FROM trip_collaborators WHERE trip_id = @trip AND collaborator_user_id = @friend`, pg.Args{"trip": tripID, "friend": friend})
	return err
}

// inTrip selects what starts during a trip, and what is still going on when it starts. Without dates that is nothing.
func inTrip(start, seconds string) string {
	return `(` + start + ` BETWEEN @start AND @end OR ` + start + ` < @start AND ` + start + ` + ` + seconds + ` * interval '1 second' > @start)`
}

// summary counts what was planned and what happened. A place counts when it has enough visits.
func (s store) summary(ctx context.Context, t *Trip, minVisits, maxPlaces int) (*Summary, error) {
	return pg.One[Summary](ctx, s.db, `
		SELECT @trip::bigint AS trip_id, @name::text AS trip_name, @status::text AS status, @start::timestamptz AS start_time, @end::timestamptz AS end_time,
			plan.total AS plan_items_total, plan.visited AS plan_items_visited, stays.total AS timeline_stays,
			trips.total AS timeline_trips, trips.distance AS total_distance, trips.duration AS total_duration, least(places.total, @most) AS actual_places
		FROM (SELECT count(*) AS total, count(*) FILTER (WHERE is_visited) AS visited FROM trip_plan_items WHERE trip_id = @trip) plan
		CROSS JOIN (SELECT count(*) AS total FROM timeline_stays s WHERE s.user_id = @owner AND `+inTrip("s.timestamp", "s.stay_duration")+`) stays
		CROSS JOIN (SELECT count(*) AS total, coalesce(sum(t.distance_meters), 0)::bigint AS distance, coalesce(sum(t.trip_duration), 0)::bigint AS duration
			FROM timeline_trips t WHERE t.user_id = @owner AND `+inTrip("t.timestamp", "t.trip_duration")+`) trips
		CROSS JOIN (SELECT count(*) AS total FROM (
			SELECT FROM timeline_stays s WHERE s.user_id = @owner AND s.timestamp BETWEEN @start AND @end AND coalesce(s.favorite_id, s.geocoding_id) IS NOT NULL
			GROUP BY s.favorite_id IS NOT NULL, coalesce(s.favorite_id, s.geocoding_id) HAVING count(*) >= @least) p) places`,
		pg.Args{"trip": t.ID, "name": t.Name, "status": t.Status, "start": t.StartTime, "end": t.EndTime, "owner": t.UserID, "least": minVisits, "most": int64(maxPlaces)})
}

// FromLabels keeps trips in line with the timeline labels they were made from. All of it runs in the transaction that
// changes the label.
type FromLabels struct{}

func (FromLabels) FollowLabel(ctx context.Context, tx pg.DB, labelID int64, name string, start, end time.Time, color *string) error {
	_, err := tx.Exec(ctx, `
		UPDATE trips SET name = @name, start_time = @start, end_time = @end, color = @color, updated_at = now(), status = CASE
			WHEN status = 'CANCELLED' THEN status WHEN now() < @start THEN 'UPCOMING' WHEN now() > @end THEN 'COMPLETED' ELSE 'ACTIVE' END
		WHERE timeline_label_id = @label`, pg.Args{"label": labelID, "name": name, "start": start, "end": end, "color": color})
	return err
}

func (FromLabels) DeleteOfLabel(ctx context.Context, tx pg.DB, labelID int64) error {
	_, err := tx.Exec(ctx, `DELETE FROM trips WHERE timeline_label_id = @label`, pg.Args{"label": labelID})
	return err
}
