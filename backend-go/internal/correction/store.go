package correction

import (
	"context"
	"encoding/json/v2"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// store has the SQL of corrections. The timeline itself belongs to package generation.
type store struct{ db pg.DB }

// list returns the user's corrections, oldest first; with ids only these, in that order.
func (s store) list(ctx context.Context, userID uuid.UUID, ids []int64) ([]Correction, error) {
	corrections, err := pg.List[Correction](ctx, s.db, `
		SELECT e.id, e.group_id, e.seq, e.kind, e.anchor_start, e.anchor_end, e.affected_from, e.affected_to, e.payload_version,
			e.payload, e.before_values, e.created_at, e.updated_at,
			CASE e.status WHEN 'ACTIVE' THEN 'IN_EFFECT' WHEN 'REVERTED' THEN 'UNDONE' ELSE 'REPLACED' END AS status,
			effects.list IS NOT NULL AS applied, effects.list->0 AS target, coalesce(effects.list, '[]') AS effects,
			CASE WHEN e.status = 'SUPERSEDED' THEN newer.group_id END AS replaced_by_group_id
		FROM timeline_edits e
		LEFT JOIN timeline_edits newer ON newer.id = e.superseded_by
		LEFT JOIN LATERAL (
			SELECT jsonb_agg(jsonb_build_object('type', c.target_type, 'id', c.target_id) ORDER BY c.id) AS list
			FROM timeline_correction_effects c WHERE c.correction_id = e.id) effects ON true
		WHERE e.user_id = @user AND (@ids::int8[] IS NULL OR e.id = ANY(@ids))
		ORDER BY array_position(@ids, e.id), e.seq`, pg.Args{"user": userID, "ids": ids})
	for i := range corrections {
		corrections[i].Op = opOf(corrections[i].Kind)
	}
	return corrections, err
}

// countPoints returns how many points a period has and the highest ID, which together tell whether there are others now.
func (s store) countPoints(ctx context.Context, userID uuid.UUID, from, to Micros) (count [2]int64, err error) {
	err = s.db.QueryRow(ctx, `SELECT count(*), coalesce(max(id), 0) FROM gps_points WHERE user_id = $1 AND timestamp >= $2 AND timestamp < $3`,
		userID, from.Time(), to.Time()).Scan(&count[0], &count[1])
	return count, err
}

// insert stores a new edit and sets its ID.
func (s store) insert(ctx context.Context, userID uuid.UUID, edit *generation.Edit) error {
	payload, err := json.Marshal(edit.Payload)
	if err != nil {
		return err
	}
	var before *string
	if edit.BeforeValues != nil {
		text, err := json.Marshal(edit.BeforeValues)
		if err != nil {
			return err
		}
		before = new(string(text))
	}
	return s.db.QueryRow(ctx, `
		INSERT INTO timeline_edits (user_id, group_id, seq, kind, anchor_start, anchor_end, affected_from, affected_to, payload, before_values,
			place_favorite_id, place_geocoding_id, place_latitude, place_longitude, place_name, status, created_at, updated_at)
		VALUES (@user, @group, @seq, @kind, @anchorStart, @anchorEnd, @affectedFrom, @affectedTo, @payload, @before,
			@favorite, @geocoding, @lat, @lon, @name, 'ACTIVE', clock_timestamp(), clock_timestamp()) RETURNING id`, pg.Args{
		"user": userID, "group": edit.GroupID, "seq": edit.Seq, "kind": string(edit.Kind), "anchorStart": edit.AnchorStart.Time(),
		"anchorEnd": edit.AnchorEnd.Time(), "affectedFrom": edit.AffectedFrom.Time(), "affectedTo": edit.AffectedTo.Time(),
		"payload": string(payload), "before": before, "favorite": edit.PlaceFavoriteID, "geocoding": edit.PlaceGeocodingID,
		"lat": edit.PlaceLatitude, "lon": edit.PlaceLongitude, "name": edit.PlaceName}).Scan(&edit.ID)
}

// makersOf returns the edits that made or changed some events, given by kind and ID.
func (s store) makersOf(ctx context.Context, kinds []string, ids []int64) ([]int64, error) {
	rows, err := s.db.Query(ctx, `SELECT DISTINCT c.correction_id FROM timeline_correction_effects c
		JOIN unnest(@kinds::text[], @ids::int8[]) AS t(kind, id) ON c.target_type = t.kind AND c.target_id = t.id`, pg.Args{"kinds": kinds, "ids": ids})
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

func (s store) saveBefore(ctx context.Context, edit *generation.Edit) error {
	before, err := json.Marshal(edit.BeforeValues)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `UPDATE timeline_edits SET before_values = $2 WHERE id = $1`, edit.ID, string(before))
	return err
}

// saveStatus also forgets what an edit did when it does not apply any more.
func (s store) saveStatus(ctx context.Context, edit *generation.Edit) error {
	if _, err := s.db.Exec(ctx, `UPDATE timeline_edits SET status = @status, superseded_by = @by, updated_at = clock_timestamp() WHERE id = @id`,
		pg.Args{"id": edit.ID, "status": edit.Status, "by": edit.SupersededBy}); err != nil || edit.Status == active {
		return err
	}
	_, err := s.db.Exec(ctx, `DELETE FROM timeline_correction_effects WHERE correction_id = $1`, edit.ID)
	return err
}

// found is a place a correction refers to.
type found struct {
	Name     string
	Lat, Lon *float64
}

func (s store) favorite(ctx context.Context, userID uuid.UUID, id int64) (*found, error) {
	return pg.One[found](ctx, s.db, `SELECT name, st_y(p.point) AS lat, st_x(p.point) AS lon
		FROM favorite_locations, LATERAL (SELECT st_pointonsurface(geometry) AS point) p WHERE id = @id AND user_id = @user`, pg.Args{"id": id, "user": userID})
}

func (s store) address(ctx context.Context, userID uuid.UUID, id int64) (*found, error) {
	return pg.One[found](ctx, s.db, `SELECT display_name AS name, st_y(p.point) AS lat, st_x(p.point) AS lon
		FROM reverse_geocoding_location, LATERAL (SELECT coalesce(result_coordinates, request_coordinates) AS point) p
		WHERE id = @id AND (user_id IS NULL OR user_id = @user)`, pg.Args{"id": id, "user": userID})
}

type plannedTrip struct{ StartTime, EndTime *time.Time }

func (s store) plannedTrip(ctx context.Context, userID uuid.UUID, id int64) (*plannedTrip, error) {
	return pg.One[plannedTrip](ctx, s.db, `SELECT start_time, end_time FROM trips WHERE id = @id AND user_id = @user`, pg.Args{"id": id, "user": userID})
}

// restoreState gives an imported correction the state and times it had.
func (s store) restoreState(ctx context.Context, args pg.Args) error {
	_, err := s.db.Exec(ctx, `UPDATE timeline_edits SET status = @status, created_at = coalesce(@created, now()), updated_at = coalesce(@updated, now()) WHERE id = @id`, args)
	return err
}
